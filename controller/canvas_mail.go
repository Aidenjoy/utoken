package controller

import (
	"errors"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// CanvasMail 处理同源发信和重置请求，按发信失败原因返回提示，重置密码不缓存、不写日志。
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
		if errors.Is(err, model.ErrCanvasEmailRegistered) || errors.Is(err, model.ErrCanvasMailCooldown) {
			key := i18n.MsgUserMailCooldown
			if errors.Is(err, model.ErrCanvasEmailRegistered) {
				key = i18n.MsgUserEmailRegistered
			}
			c.Set(common.KeyAPIError, err)
			c.AbortWithStatusJSON(http.StatusConflict, gin.H{"success": false, "code": "CONFLICT", "message": common.TranslateMessage(c, key)})
			return
		}
		// 具体的中继或认证错误仅供超管排查。
		if errors.Is(err, model.ErrSMTPConfig) || errors.Is(err, service.ErrSMTPConnect) ||
			errors.Is(err, service.ErrSMTPAuth) || errors.Is(err, service.ErrSMTPDelivery) {
			message := "邮件发送失败，请稍后再试"
			if errors.Is(err, model.ErrSMTPConfig) {
				message = "邮件服务未配置完整，请联系管理员"
			}
			c.Set(common.KeyAPIError, err)
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"success": false, "code": "UNAVAILABLE", "message": message})
			return
		}
		canvasError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
