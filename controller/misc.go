package controller

import (
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// LocalUploadFile 按文件名中的归属与有效会话交叉校验，支持图片、视频及范围请求。
func LocalUploadFile(c *gin.Context) {
	name := c.Param("name")
	_, owner, ok := common.LocalUploadPath(name)
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	if !ok || owner != c.GetInt("id") {
		c.Status(http.StatusNotFound)
		return
	}
	f, err := os.OpenInRoot(common.LocalUploadDir, name)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		c.Status(http.StatusNotFound)
		return
	}
	kind := mime.TypeByExtension(filepath.Ext(name))
	if kind == "" {
		kind = "application/octet-stream"
	}
	c.Header("Content-Type", kind)
	http.ServeContent(c.Writer, c.Request, name, info.ModTime(), io.NewSectionReader(f, 0, info.Size()))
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
	login, registration := passwordAccess()
	common.OptionMapRWMutex.RLock()
	systemName, logo, footer := common.SystemName, common.Logo, common.Footer
	turnstile, siteKey := common.TurnstileCheckEnabled, common.TurnstileSiteKey
	common.OptionMapRWMutex.RUnlock()
	if name := os.Getenv("CREATIVE_SITE_NAME"); name != "" {
		systemName = name
	}
	if value := os.Getenv("CREATIVE_LOGO_URL"); value != "" {
		logo = value
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"version":                common.Version,
			"app_mode":               "creative",
			"unified_assets":         !model.SharedCreativeDB(),
			"start_time":             common.StartTime,
			"system_name":            systemName,
			"company_name":           os.Getenv("CREATIVE_COMPANY_NAME"),
			"logo":                   logo,
			"footer_html":            footer,
			"server_address":         common.CreativeOrigin,
			"password_login":         login,
			"local_login_enabled":    login && constant.Setup,
			"password_register":      registration,
			"register_enabled":       registration,
			"turnstile_check":        turnstile,
			"turnstile_site_key":     siteKey,
			"github_oauth":           false,
			"linuxdo_oauth":          false,
			"discord_oauth":          false,
			"telegram_oauth":         false,
			"oidc_enabled":           false,
			"wechat_login":           false,
			"passkey_login":          false,
			"email_verification":     common.GetEnvOrDefaultBool("CANVAS_EMAIL_VERIFICATION", true),
			"phone_verification":     false,
			"oauth_register_enabled": false,
			"user_agreement_enabled": strings.TrimSpace(os.Getenv("CREATIVE_USER_AGREEMENT")) != "",
			"privacy_policy_enabled": strings.TrimSpace(os.Getenv("CREATIVE_PRIVACY_POLICY")) != "",
			"setup":                  constant.Setup,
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
	// 未挂载的接口也会经过静态缓存中间件，避免浏览器长期保存旧的素材 404。
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusNotFound, gin.H{
		"error": gin.H{
			"message": "该接口不存在",
			"type":    "not_found",
		},
	})
}
