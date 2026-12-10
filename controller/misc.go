package controller

import (
	"net/http"
	"os"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// LocalUploadFile 服务本地回退上传的文件（会话鉴权，仅归属用户可读；
// <img> 请求无法携带自定义头，故不走 UserAuth）
func LocalUploadFile(c *gin.Context) {
	path, owner, ok := common.LocalUploadPath(c.Param("name"))
	if !ok || owner != c.GetInt("id") {
		c.Status(http.StatusNotFound)
		return
	}
	c.File(path)
}

// GetHealth 供负载均衡健康探测使用：只返回进程信息，不查询数据库、Redis 或任何上游。
func GetHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success":    true,
		"message":    "ok",
		"node_name":  common.GetNodeIdentity().Name,
		"is_master":  common.IsMasterNode,
		"version":    common.Version,
		"start_time": common.StartTime,
	})
}

// GetStatus 返回创作平台前端启动所需的站点信息。
// 不下发任何价格、倍率、额度、余额或支付相关字段。
func GetStatus(c *gin.Context) {
	systemName := common.SystemName
	if name := os.Getenv("CREATIVE_SITE_NAME"); name != "" {
		systemName = name
	}
	logo := common.Logo
	if value := os.Getenv("CREATIVE_LOGO_URL"); value != "" {
		logo = value
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"version":                common.Version,
			"app_mode":               "creative",
			"start_time":             common.StartTime,
			"system_name":            systemName,
			"logo":                   logo,
			"footer_html":            common.Footer,
			"server_address":         common.CreativeOrigin,
			"password_login":         common.PasswordLoginEnabled,
			"password_register":      common.PasswordRegisterEnabled,
			"register_enabled":       common.RegisterEnabled,
			"turnstile_check":        common.TurnstileCheckEnabled,
			"turnstile_site_key":     common.TurnstileSiteKey,
			"github_oauth":           false,
			"linuxdo_oauth":          false,
			"discord_oauth":          false,
			"telegram_oauth":         false,
			"oidc_enabled":           false,
			"wechat_login":           false,
			"passkey_login":          false,
			"email_verification":     false,
			"phone_verification":     false,
			"oauth_register_enabled": false,
			"user_agreement_enabled": strings.TrimSpace(os.Getenv("CREATIVE_USER_AGREEMENT")) != "",
			"privacy_policy_enabled": strings.TrimSpace(os.Getenv("CREATIVE_PRIVACY_POLICY")) != "",
			"setup":                  model.GetSetup() != nil,
		},
	})
}

// GetUserAgreement 返回平台配置的用户协议（Markdown、HTML 或外链）。
func GetUserAgreement(c *gin.Context) {
	common.ApiSuccess(c, strings.TrimSpace(os.Getenv("CREATIVE_USER_AGREEMENT")))
}

// GetPrivacyPolicy 返回平台配置的隐私政策（Markdown、HTML 或外链）。
func GetPrivacyPolicy(c *gin.Context) {
	common.ApiSuccess(c, strings.TrimSpace(os.Getenv("CREATIVE_PRIVACY_POLICY")))
}

// RelayNotFound 保证 API 与工作台路径返回 JSON 404，而不是被前端路由接管。
func RelayNotFound(c *gin.Context) {
	c.JSON(http.StatusNotFound, gin.H{
		"error": gin.H{
			"message": "该接口不存在",
			"type":    "not_found",
		},
	})
}
