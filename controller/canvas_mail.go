package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"net/http"
)

// CanvasMail 只接受同源 JSON，重置成功后的随机密码不缓存、不写日志。
func CanvasMail(c *gin.Context) {
	var in struct {
		Email   string `json:"email"`
		Purpose string `json:"purpose"`
		Token   string `json:"token"`
	}
	c.Header("Cache-Control", "private, no-store")
	login, registration := passwordAccess()
	if !login || !model.CanvasMembershipReady() || c.ContentType() != "application/json" || http.NewCrossOriginProtection().Check(c.Request) != nil || common.DecodeJson(c.Request.Body, &in) != nil {
		canvasError(c, model.ErrPointInput)
		return
	}
	if c.FullPath() == "/api/user/reset" {
		password, err := model.ResetCanvasPassword(c.Request.Context(), model.NormalizeEmail(in.Email), in.Token)
		if err != nil {
			canvasError(c, err)
			return
		}
		common.ApiSuccess(c, struct {
			Password string `json:"password"`
		}{password})
		return
	}
	if in.Purpose != "reset" && (in.Purpose != "register" || !registration) {
		canvasError(c, model.ErrPointInput)
		return
	}
	if err := service.SendCanvasVerification(c.Request.Context(), in.Email, in.Purpose); err != nil {
		canvasError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
