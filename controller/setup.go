package controller

import (
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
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
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "请求参数有误"})
		return
	}
	username := strings.TrimSpace(req.Username)
	if len([]rune(username)) < 3 || len([]rune(username)) > 64 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "用户名长度需在 3 到 64 个字符之间"})
		return
	}
	if req.Password != req.ConfirmPassword {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "两次输入的密码不一致"})
		return
	}
	if len(req.Password) < 8 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "密码长度至少为8个字符"})
		return
	}
	hashed, err := common.Password2Hash(req.Password)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "系统错误: " + err.Error()})
		return
	}
	rootUser := model.User{
		Username:    username,
		Password:    hashed,
		Role:        common.RoleRootUser,
		Status:      common.UserStatusEnabled,
		DisplayName: "Root User",
	}
	if err = model.DB.Create(&rootUser).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "创建管理员账号失败: " + err.Error()})
		return
	}
	if err = model.DB.Create(&model.Setup{Version: common.Version, InitializedAt: time.Now().Unix()}).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "系统初始化失败: " + err.Error()})
		return
	}
	constant.Setup = true
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "系统初始化成功"})
}
