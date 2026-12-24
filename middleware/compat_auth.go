package middleware

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// compatAuthError 区分服务故障和凭证失败，沿用桌面与模型客户端各自的错误结构。
func compatAuthError(c *gin.Context, kind string, err error) {
	status, code := http.StatusUnauthorized, "invalid_token"
	if errors.Is(err, model.ErrDatabase) {
		status, code = http.StatusInternalServerError, "server_error"
		common.SysError("compat credential lookup failed")
	}
	if kind == "api" {
		c.AbortWithStatusJSON(status, gin.H{"error": gin.H{"type": code, "message": code, "code": code}})
		return
	}
	if kind == "management" {
		c.AbortWithStatusJSON(status, gin.H{"success": false, "message": code})
		return
	}
	c.AbortWithStatusJSON(status, gin.H{"error": code})
}

// compatTokenValue 从指定协议的唯一认证头取值。鉴权头冲突、空值、URL 凭证均不能用作绕过手段。
func compatTokenValue(c *gin.Context, kind string) string {
	headers := c.Request.Header.Values("Authorization")
	if kind == "api" {
		switch c.FullPath() {
		case "/v1/models", "/v1/modelsinfo/canvas", "/v1/messages":
			headers = append(headers, c.Request.Header.Values("X-Api-Key")...)
			if c.FullPath() == "/v1/models" {
				headers = append(headers, c.Request.Header.Values("X-Goog-Api-Key")...)
			}
		}
	}
	if len(headers) != 1 || len(headers[0]) > 256 {
		return ""
	}
	scheme, token, hasScheme := strings.Cut(headers[0], " ")
	if !hasScheme && kind != "desktop" {
		token = scheme
	} else if !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	if strings.ContainsAny(token, " \r\n\t,") {
		return ""
	}
	if kind == "desktop" {
		decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
		if err != nil || len(token) != 43 || len(decoded) != 32 {
			return ""
		}
	} else if kind == "api" {
		token = strings.TrimPrefix(token, "sk-")
	}
	return token
}

// compatAuthenticate 验证指定凭证或桌面派生会话，强制使用绑定后的本地 ID 和普通角色。
func compatAuthenticate(c *gin.Context, kind string, credentialID int64, owner int) bool {
	c.Header("Cache-Control", "no-store")
	// 步骤1。Cookie 不存令牌摘要。只有签名 Cookie 才能从服务内传入授权记录 ID。
	digest := ""
	if credentialID == 0 {
		token := compatTokenValue(c, kind)
		if token == "" {
			compatAuthError(c, kind, model.ErrInvalidCredentials)
			return false
		}
		digest = model.CompatDigest(token)
	}
	identity, err := model.ResolveCompatIdentity(kind, digest, credentialID, owner)
	if err != nil {
		compatAuthError(c, kind, err)
		return false
	}
	// 只有新授权派生的 Cookie 可走全部普通用户路由。历史授权和导入凭证仍按原清单放行。
	if kind == "desktop" && credentialID > 0 && !identity.CreativeSession && !compatSessionRoute(c) {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "桌面会话不具备此权限"})
		return false
	}
	// 步骤2。用户头仅用于核对身份，不允许它替换凭证的实际归属。
	if !compatUserHeaderMatches(c, kind, identity) {
		compatAuthError(c, kind, model.ErrInvalidCredentials)
		return false
	}
	if kind == "api" {
		if identity.TokenID == nil || *identity.TokenID <= 0 || !identity.AllowsIP(c.RemoteIP()) {
			compatAuthError(c, kind, model.ErrInvalidCredentials)
			return false
		}
		c.Set("token_id", *identity.TokenID)
		c.Set("compat_api", &identity.CompatCredential)
	}
	// 桌面派生 Cookie 不携带可自行修改的权限，工作台每次按原授权记录判断是否允许扣分。
	if kind == "desktop" {
		c.Set("creative_session", identity.CreativeSession)
		c.Set("desktop_canvas_consent", identity.CreativeSession && identity.AllowPoints)
		// 历史桌面凭证也可能有绑定，只允许已授权本人原站 Key 的会话查询原站钱包。
		if identity.CreativeSession && identity.UtokenUserID > 0 {
			c.Set("desktop_utoken_user_id", identity.UtokenUserID)
		}
	}
	// 步骤3。上下文不注入密钥，不继承原站管理员或本地运营角色。
	c.Set("id", identity.UserID)
	c.Set("utoken_user_id", int(identity.UtokenUserID))
	c.Set("username", identity.Username)
	c.Set("display_name", identity.DisplayName)
	c.Set("role", common.RoleCommonUser)
	c.Set("compat_credential_id", identity.ID)
	c.Set("use_access_token", kind == "management")
	return true
}

// compatUserRoute 仅列出本次迁移的原 UserAuth 入口，不给新旧令牌放行其他用户或管理路由。
func compatUserRoute(c *gin.Context) bool {
	switch c.Request.Method + " " + c.FullPath() {
	case "GET /api/director/project/list", "GET /api/director/character/list", "GET /api/director/scene/list",
		"GET /api/director/prop/list", "GET /api/prompt/", "GET /pg/source-assets", "POST /pg/source-assets/upload",
		"POST /pg/files/upload", "POST /api/token/:tokenID/access-key", "POST /api/token/:id/access-key":
		return true
	}
	return false
}

// compatSessionRoute 保留历史桌面 Cookie 的访问清单，不扩大旧授权的使用范围。
func compatSessionRoute(c *gin.Context) bool {
	switch c.Request.Method + " " + c.FullPath() {
	case "GET /api/user/self", "GET /api/points", "GET /api/points/history", "GET /api/operation/user/wallet",
		"GET /api/operation/user/ledger", "GET /api/billing/orders", "GET /api/desktop-auth/balance",
		"POST /api/desktop-auth/ark/action", "GET /v1/videos/:id/content":
		return true
	}
	return compatUserRoute(c)
}

// compatRestrictedUser 仅在没有原生登录会话时校验桌面 Cookie 或受限管理令牌。
func compatRestrictedUser(c *gin.Context) bool {
	session := sessions.Default(c)
	if credID, ok := session.Get("compat_credential_id").(int64); ok && credID > 0 {
		uid, _ := session.Get("compat_user_id").(int)
		if compatAuthenticate(c, "desktop", credID, uid) {
			c.Next()
		}
		return true
	}
	if compatUserRoute(c) && c.GetHeader("Authorization") != "" {
		if compatAuthenticate(c, "management", 0, 0) {
			c.Next()
		}
		return true
	}
	return false
}

// CompatDesktopAuth 只接受有效桌面 Bearer，不接受 Cookie、管理令牌或模型 API Key。
func CompatDesktopAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if compatAuthenticate(c, "desktop", 0, 0) {
			c.Next()
		}
	}
}

// CompatDesktopOrUserAuth 允许余额与 Ark 使用网页会话或桌面凭证，显式提供凭证失败时不切换身份。
func CompatDesktopOrUserAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if len(c.Request.Header.Values("Authorization")) == 0 {
			authHelper(c, common.RoleCommonUser)
			return
		}
		if compatAuthenticate(c, "desktop", 0, 0) {
			c.Next()
		}
	}
}

// CompatTokenOrUserAuth 用于视频内容下载。浏览器按 Cookie 核权，API 调用仍受模型密钥授权约束。
func CompatTokenOrUserAuth() gin.HandlerFunc {
	tokenAuth := CompatTokenAuth()
	return func(c *gin.Context) {
		if len(c.Request.Header.Values("Authorization")) == 0 {
			authHelper(c, common.RoleCommonUser)
			return
		}
		tokenAuth(c)
	}
}

// CompatTokenAuth 校验本站、原站及离线导入的模型 Key，通用任务由下游按真实任务类型复核。
func CompatTokenAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !compatAuthenticate(c, "api", 0, 0) {
			return
		}
		path := c.FullPath()
		kind := ""
		switch {
		case strings.HasPrefix(path, "/v1/images/"):
			kind = "image"
		case strings.HasPrefix(path, "/v1/video"), strings.HasPrefix(path, "/api/v3/contents/generations/tasks"), strings.HasPrefix(path, "/api/v1/"):
			kind = "video"
		case strings.HasPrefix(path, "/v1/audio/"):
			kind = "audio"
		case path == "/v1/chat/completions", path == "/v1/messages", path == "/v1/responses":
			kind = "text"
		}
		if kind != "" && !CompatKindAllowed(c, kind) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": gin.H{"type": "access_denied", "message": "当前密钥不能用于该接口"}})
			return
		}
		c.Next()
	}
}

// compatScope 返回已经认证的模型令牌作用域，其他登录方式无法构造该对象。
func compatScope(c *gin.Context) *model.CompatCredential {
	v, _ := c.Get("compat_api")
	row, _ := v.(*model.CompatCredential)
	return row
}

// CompatUtokenKeyID 只返回本次鉴权确认的原站凭证编号，本站签发和离线导入的令牌返回零。
func CompatUtokenKeyID(c *gin.Context) int {
	if row := compatScope(c); row != nil && row.IsUtokenModelKey() {
		return *row.TokenID
	}
	return 0
}

// CompatLibraryKey 判断令牌是否已获完整视频素材权限。受型号限制的令牌仍须经过目录和白名单校验。
func CompatLibraryKey(c *gin.Context) bool {
	row := compatScope(c)
	return row != nil && CompatKindAllowed(c, "video") && row.VideoModel == "" && row.ModelLimits == ""
}

// CompatKindAllowed 校验目录、任务和模型的真实能力。仅旧导入令牌的空类型兼容所有已支持模态。
func CompatKindAllowed(c *gin.Context, kind string) bool {
	row := compatScope(c)
	if row == nil {
		return false
	}
	if row.IsDesktopModelKey() || row.IsUtokenModelKey() {
		return kind == "text" || kind == "image" || kind == "video"
	}
	switch kind {
	case "audio", "asr", "text":
		return row.KeyType == "" || row.KeyType == "language"
	case "image", "video":
		return row.KeyType == "" || row.KeyType == kind
	}
	return false
}

// CompatModelAllowed 按精确模型名匹配授权白名单和视频绑定，不允许相似名称或自动回退。
func CompatModelAllowed(c *gin.Context, modelName string) bool {
	row := compatScope(c)
	if row == nil || modelName == "" || (row.VideoModel != "" && row.VideoModel != modelName) {
		return false
	}
	if row.ModelLimits == "" {
		return true
	}
	for _, name := range strings.Split(row.ModelLimits, ",") {
		if strings.TrimSpace(name) == modelName {
			return true
		}
	}
	return false
}

// CompatVideoAllowed 对桌面通用 Key 和绑定单模型的请求保留 4K 规格限制，其他请求仍受渠道与模型服务本身的规则约束。
func CompatVideoAllowed(c *gin.Context, modelName, resolution string) bool {
	if !CompatKindAllowed(c, "video") || !CompatModelAllowed(c, modelName) {
		return false
	}
	row := compatScope(c)
	if row.VideoModel == "" && !row.IsDesktopModelKey() && !row.IsUtokenModelKey() {
		return true
	}
	normalized := strings.ToLower(strings.TrimSpace(resolution))
	is4K := normalized == "4k" || normalized == "2160p" || normalized == "3840x2160" || normalized == "2160x3840"
	// 4K 授权是可选能力，普通分辨率和省略规格不要求关闭该权限。
	return !is4K || row.IsVideo4K == 1
}

// CompatDesktopHistory 只向已认证的通用 Key 开放本人旧任务的查询与幂等复用。
func CompatDesktopHistory(c *gin.Context, id int64, kind, key string) (model.CompatRequest, bool, error) {
	if row := compatScope(c); row != nil {
		return row.DesktopHistoryRequest(c.Request.Context(), id, kind, key)
	}
	return model.CompatRequest{}, false, nil
}

// CompatServiceID 返回原站渠道明确映射到的本地个人模型服务 ID，空值表示未绑定单一服务。
func CompatServiceID(c *gin.Context) string {
	if row := compatScope(c); row != nil {
		return row.ServiceCode
	}
	return ""
}

// CompatPointsAllowed 仅显式授权且未限定个人服务的凭证可使用本地积分轨，不决定具体计费方式。
func CompatPointsAllowed(c *gin.Context) bool {
	row := compatScope(c)
	return row != nil && row.AllowPoints && row.ServiceCode == ""
}

// CompatCanvasAccess 只接受本站新同意的桌面密钥或明确授权的导入令牌，不扩大旧独立积分轨权限。
func CompatCanvasAccess(c *gin.Context) (authorized, desktop bool) {
	row := compatScope(c)
	if row == nil {
		return false, false
	}
	return row.CanvasAccess()
}

// compatUserHeaderMatches 校验管理令牌必填的原站用户头和桌面会话可选的本地或原站用户头。
func compatUserHeaderMatches(c *gin.Context, kind string, identity *model.CompatIdentity) bool {
	headers := c.Request.Header.Values("New-Api-User")
	if kind != "management" && (kind != "desktop" || len(headers) == 0) {
		return true
	}
	if len(headers) != 1 {
		return false
	}
	upstream := identity.UtokenUserID > 0 && headers[0] == strconv.FormatInt(identity.UtokenUserID, 10)
	return upstream || kind == "desktop" && headers[0] == strconv.Itoa(identity.UserID)
}
