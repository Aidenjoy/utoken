package controller

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type Setup struct {
	Status       bool   `json:"status"`
	RootInit     bool   `json:"root_init"`
	DatabaseType string `json:"database_type"`
}

func GetSetup(c *gin.Context) {
	setup := Setup{Status: constant.Setup}
	if !constant.Setup {
		setup.RootInit = model.RootUserExists()
		setup.DatabaseType = string(common.MainDatabaseType())
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": setup})
}

// PostSetup 在全新数据库上创建首个管理员账号。
func PostSetup(c *gin.Context) {
	if constant.Setup || model.RootUserExists() {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "系统已经初始化完成"})
		return
	}
	var req struct {
		Username        string `json:"username"`
		Password        string `json:"password"`
		ConfirmPassword string `json:"confirmPassword"`
	}
	if c.ContentType() != "application/json" || http.NewCrossOriginProtection().Check(c.Request) != nil || common.DecodeJson(c.Request.Body, &req) != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "请求参数有误"})
		return
	}
	username := strings.TrimSpace(req.Username)
	if req.Password != req.ConfirmPassword {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "两次输入的密码不一致"})
		return
	}
	if !service.ValidLocalCredentials(username, req.Password) {
		common.ApiErrorMsg(c, "用户名需为 3 到 32 个字符，密码需为 8 到 64 个字符且不超过 72 字节")
		return
	}
	if err := model.SetupLocalRoot(c.Request.Context(), username, req.Password); err != nil {
		common.SysError("local administrator initialization failed")
		common.ApiErrorMsg(c, "初始化失败，请检查安装状态和账号信息")
		return
	}
	constant.Setup = true
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "系统初始化成功"})
}
