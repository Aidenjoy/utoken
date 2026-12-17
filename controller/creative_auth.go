package controller

import (
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// ---------- 创作平台身份接口 ----------
// 只返回身份与界面偏好，不返回任何余额、额度、折扣、组织或代理等资金语义字段。

// CreativeGetSelf 返回当前登录用户的身份信息
func CreativeGetSelf(c *gin.Context) {
	user, err := model.GetUserById(c.GetInt("id"), false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"id":           user.Id,
		"username":     user.Username,
		"display_name": user.DisplayName,
		"email":        user.Email,
		"role":         c.GetInt("role"), // 受限桌面会话只能展示当前授权的角色。
		"status":       user.Status,
		"setting":      user.GetSetting(),
	})
}

// CreativeUpdateSelf 仅允许修改展示名与界面语言
func CreativeUpdateSelf(c *gin.Context) {
	user, err := model.GetUserById(c.GetInt("id"), false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var req struct {
		DisplayName *string `json:"display_name"`
		Language    *string `json:"language"`
	}
	if err = c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	updates := map[string]any{}
	if req.DisplayName != nil {
		name := strings.TrimSpace(*req.DisplayName)
		if runes := []rune(name); len(runes) > 20 {
			common.ApiErrorMsg(c, "展示名不能超过 20 个字符")
			return
		}
		updates["display_name"] = name
	}
	if req.Language != nil {
		setting := user.GetSetting()
		setting.Language = strings.TrimSpace(*req.Language)
		user.SetSetting(setting)
		updates["setting"] = user.Setting
	}
	if len(updates) == 0 {
		common.ApiSuccess(c, nil)
		return
	}
	if err = model.DB.Model(&model.User{}).Where("id = ?", user.Id).Updates(updates).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
