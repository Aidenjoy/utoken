package controller

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

const (
	desktopClientID = "yun-token-desktop"
	desktopAuthPath = "/api/desktop-auth/authorize"
	desktopCodeTTL  = 60
	desktopTokenTTL = 90 * 24 * 60 * 60
)

// desktopGrantScope 在确认页、提交与换码之间绑定扣费授权。开关变化后旧同意不能扩大权限。
func desktopGrantScope() string {
	if model.CanvasBillingEnabled() {
		return "desktop-creative-canvas-points-v1"
	}
	return "desktop-creative-v1"
}

var (
	desktopRedirectPattern = regexp.MustCompile(`^http://127\.0\.0\.1:([1-9][0-9]{0,4})/desktop-auth/callback$`)
	desktopStatePattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{22,128}$`)
	desktopVerifierPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)
)

// desktopAuthorization 只承载桌面授权请求。用户身份必须来自当前站点的网页登录会话。
type desktopAuthorization struct {
	ClientID, RedirectURI, State, Challenge string
	CSRF, Decision                          string
}

// desktopTokenView 只在成功换码时返回桌面身份和用户专属模型密钥。
type desktopTokenView struct {
	AccessToken string            `json:"access_token"`
	TokenType   string            `json:"token_type"`
	ExpiresIn   int               `json:"expires_in"`
	User        compatSessionView `json:"user"`
	APIKey      string            `json:"api_key,omitempty"`
}

// desktopParameters 限定请求参数数量及唯一性，禁止表单重复参数或查询串覆盖提交值。
func desktopParameters(c *gin.Context, count int) (url.Values, bool) {
	r := c.Request
	if r.Method == http.MethodPost && c.ContentType() != "application/x-www-form-urlencoded" {
		return nil, false
	}
	if err := r.ParseForm(); err != nil || len(r.Form) != count {
		return nil, false
	}
	for _, v := range r.Form {
		if len(v) != 1 || v[0] == "" {
			return nil, false
		}
	}
	return r.Form, true
}

// desktopRequest 仅接受客户端约定的授权码流程和 S256 挑战。提交时另需同意选项和防伪令牌。
func desktopRequest(c *gin.Context) (desktopAuthorization, bool) {
	count := 6
	if c.Request.Method == http.MethodPost {
		count += 2
	}
	v, ok := desktopParameters(c, count)
	a := desktopAuthorization{
		ClientID: v.Get("client_id"), RedirectURI: v.Get("redirect_uri"), State: v.Get("state"),
		Challenge: v.Get("code_challenge"), CSRF: v.Get("csrf_token"), Decision: v.Get("decision"),
	}
	return a, ok && v.Get("response_type") == "code" && a.ClientID == desktopClientID &&
		validDesktopRedirect(a.RedirectURI) && desktopStatePattern.MatchString(a.State) &&
		v.Get("code_challenge_method") == "S256" && validDesktopRandom(a.Challenge)
}

// validDesktopRedirect 仅开放客户端的 IPv4 回环临时端口，路径固定且不得含额外参数。
func validDesktopRedirect(raw string) bool {
	match := desktopRedirectPattern.FindStringSubmatch(raw)
	if len(match) != 2 {
		return false
	}
	_, err := strconv.ParseUint(match[1], 10, 16)
	return err == nil
}

// validDesktopRandom 验证 SHA-256 挑战或授权码为 32 字节的规范无填充 base64url。
func validDesktopRandom(raw string) bool {
	if len(raw) != 43 {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	return err == nil && len(decoded) == 32
}

// desktopRandom 生成 256 位独立随机授权码或桌面凭证，持久化时只传摘要。
func desktopRandom() string {
	var value [32]byte
	rand.Read(value[:])
	return base64.RawURLEncoding.EncodeToString(value[:])
}

// desktopWebUser 复核网页会话和当前用户状态，禁止桌面派生 Cookie 或请求自报身份签发新授权。
func desktopWebUser(c *gin.Context) (*model.User, string) {
	id, ok := sessions.Default(c).Get("id").(int)
	cookies := c.Request.CookiesNamed("session")
	if !ok || id <= 0 || len(cookies) != 1 || cookies[0].Value == "" {
		return nil, ""
	}
	user, err := model.GetUserById(id, false)
	if err != nil || user.Status != common.UserStatusEnabled || user.Role < common.RoleCommonUser || strings.TrimSpace(user.Username) == "" {
		return nil, ""
	}
	return user, cookies[0].Value
}

// csrf 同时绑定已签名的网页登录 Cookie、回调地址及 PKCE 参数，防止换号或篡改授权目标。
func (a desktopAuthorization) csrf(cookie string) string {
	mac := hmac.New(sha256.New, []byte(common.SessionSecret))
	values := url.Values{
		"purpose": {desktopGrantScope()}, "session": {cookie}, "client_id": {a.ClientID},
		"redirect_uri": {a.RedirectURI}, "state": {a.State}, "challenge": {a.Challenge},
	}
	mac.Write([]byte(values.Encode()))
	return hex.EncodeToString(mac.Sum(nil))
}

var desktopAuthorizationPage = template.Must(template.New("desktop-authorization").Parse(`<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{if .SystemName}}{{.SystemName}} · {{end}}桌面应用授权</title>
<style>
:root{color-scheme:light dark}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;padding:24px;background:#f5f5f7;color:#18181b;font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Hiragino Sans GB","Microsoft YaHei",sans-serif;-webkit-font-smoothing:antialiased}
.card{width:100%;max-width:400px;background:#fff;border:1px solid rgba(24,24,27,.08);border-radius:18px;padding:36px 32px 28px;box-shadow:0 1px 2px rgba(24,24,27,.04),0 16px 40px -16px rgba(24,24,27,.16)}
.mark{width:52px;height:52px;border-radius:15px;display:flex;align-items:center;justify-content:center;background:#f4f4f5;color:#18181b;margin-bottom:22px}
h1{font-size:21px;font-weight:600;letter-spacing:-.01em;line-height:1.3;margin:0 0 8px}
.lede{font-size:13.5px;line-height:1.6;color:#71717a;margin:0 0 22px;text-wrap:balance;overflow-wrap:anywhere}
.account{display:flex;align-items:center;gap:12px;padding:12px 14px;border:1px solid rgba(24,24,27,.07);background:#fafafa;border-radius:12px;margin-bottom:24px}
.avatar{width:34px;height:34px;border-radius:50%;background:#18181b;color:#fff;font-size:13px;font-weight:600;display:flex;align-items:center;justify-content:center;flex:0 0 auto}
.who{display:flex;flex-direction:column;gap:3px;min-width:0}
.who strong{font-size:13.5px;font-weight:600;overflow-wrap:anywhere}
.who span{font-size:12px;line-height:1.5;color:#62626b;overflow-wrap:anywhere}
.consent{font-size:13px;line-height:1.6;margin:-8px 0 18px;text-wrap:pretty}
form,.actions{display:flex;flex-direction:column;gap:9px;margin:0}
.primary,.ghost{height:44px;border-radius:11px;font-size:14px;font-family:inherit;display:flex;align-items:center;justify-content:center;text-decoration:none;transition:background .15s ease,transform .15s ease}
.primary{border:0;background:#18181b;color:#fff;font-weight:500;cursor:pointer}
.primary:hover{background:#27272a}
.primary:active{transform:translateY(1px)}
.ghost{border:1px solid rgba(24,24,27,.12);background:transparent;color:#3f3f46;cursor:pointer}
.ghost:hover{background:#f4f4f5}
.foot{font-size:12px;line-height:1.6;color:#71717a;text-align:center;margin:22px 0 0;text-wrap:balance}
.primary:focus-visible,.ghost:focus-visible{outline:2px solid #18181b;outline-offset:2px}
@media(max-width:440px){body{padding:16px}.card{padding:24px 20px}.mark{margin-bottom:16px}}
@media (prefers-color-scheme: dark){
body{background:#09090b;color:#fafafa}
.card{background:#141416;border-color:rgba(250,250,250,.09);box-shadow:none}
.mark{background:#1f1f23;color:#fafafa}
.lede{color:#a1a1aa}
.account{background:#1a1a1d;border-color:rgba(250,250,250,.08)}
.avatar{background:#fafafa;color:#18181b}
.who span{color:#a1a1aa}
.primary{background:#fafafa;color:#18181b}
.primary:hover{background:#e4e4e7}
.ghost{border-color:rgba(250,250,250,.16);color:#d4d4d8}
.ghost:hover{background:#1f1f23}
.foot{color:#a1a1aa}
.primary:focus-visible,.ghost:focus-visible{outline-color:#fafafa}
}
</style>
</head>
<body>
<main class="card">
<div class="mark">
<svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><rect x="4.5" y="10.5" width="15" height="10" rx="2.6"/><path d="M8 10.5V7.6a4 4 0 018 0v2.9"/><path d="M12 14.6v2"/></svg>
</div>
{{if .Denied}}
<h1>授权未完成</h1>
<p class="lede">无法确认当前登录或请求来源。请在同一浏览器登录正确的账号，再从桌面应用重新发起授权。</p>
{{else if .Username}}
<h1>桌面应用授权</h1>
<p class="lede">{{.SystemName}} 桌面应用请求使用你的账号登录</p>
<div class="account">
<span class="avatar">{{.Initial}}</span>
<div class="who">
<strong><bdi>{{.Username}}</bdi></strong>
{{if .DisplayName}}<span>昵称 · <bdi>{{.DisplayName}}</bdi></span>{{end}}
<span>桌面应用将获得个人模型密钥，可使用网页创作功能、管理素材和个人资料、参与积分活动，并可在充值开放时发起支付。</span>
</div>
</div>
{{if .CanvasBilling}}<p class="consent">授权后，桌面应用生成图片、视频和文本时可<strong>冻结并扣除你的画布积分</strong>。生成失败时，积分按原有效期退回。</p>{{end}}
<form method="post" action="{{.AuthorizePath}}">
<input type="hidden" name="response_type" value="code">
<input type="hidden" name="client_id" value="{{.Authorization.ClientID}}">
<input type="hidden" name="redirect_uri" value="{{.Authorization.RedirectURI}}">
<input type="hidden" name="state" value="{{.Authorization.State}}">
<input type="hidden" name="code_challenge" value="{{.Authorization.Challenge}}">
<input type="hidden" name="code_challenge_method" value="S256">
<input type="hidden" name="csrf_token" value="{{.Authorization.CSRF}}">
<button class="primary" name="decision" value="approve">授权并返回客户端</button>
<button class="ghost" name="decision" value="deny">取消</button>
</form>
<p class="foot">退出桌面登录会结束本次会话。个人模型密钥仍然有效，需单独撤销。</p>
{{else}}
<h1>请先登录</h1>
<p class="lede">{{.SystemName}} 桌面应用需要你的授权。</p>
<div class="actions">
<a class="primary" href="/sign-in" target="_blank" rel="noopener noreferrer">登录或注册</a>
<a class="ghost" href="{{.RefreshPath}}">我已登录，继续授权</a>
</div>
<p class="foot">登录或注册完成后，请返回本页继续授权。</p>
{{end}}
</main>
</body>
</html>`))

// desktopConsentView 仅供授权页展示，不将账号名作为表单身份凭据。
type desktopConsentView struct {
	Username, DisplayName, Initial, SystemName, AuthorizePath, RefreshPath string
	Authorization                                                          desktopAuthorization
	Denied, CanvasBilling                                                  bool
}

// DesktopAuthorize 显示原生网页登录和手动授权页。GET 不签发授权码，不改变网页会话。
func DesktopAuthorize(c *gin.Context) {
	a, ok := desktopRequest(c)
	if !ok {
		desktopOAuthError(c, http.StatusBadRequest, "invalid_request")
		return
	}
	// Chromium 会在表单提交后的 303 跳转继续检查策略，只放行本次校验过的回环地址。
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self' "+a.RedirectURI+"; frame-ancestors 'none'; base-uri 'none'")
	// 局域网 HTTP 表单可能没有 Sec-Fetch-Site。保留同源 POST 的 Origin，同时禁止向回环回调披露来路。
	c.Header("Referrer-Policy", "same-origin")
	var username, displayName, initial string
	if user, cookie := desktopWebUser(c); user != nil {
		username = user.Username
		// 原站用户的本地用户名是防重名用的内部标识，授权时应让本人核对已绑定的登录账号。
		if !user.IsLocalAccount() {
			binding, err := model.GetUtokenBindingByLocalUserID(user.Id)
			if errors.Is(err, model.ErrDatabase) {
				common.SysError(fmt.Sprintf("desktop authorization binding lookup failed user=%d", user.Id))
				desktopOAuthError(c, http.StatusInternalServerError, "server_error")
				return
			}
			if err != nil || binding.UtokenUserID <= 0 {
				desktopAuthorizationDenied(c, user.Id, "binding")
				return
			}
			username = strings.TrimSpace(binding.UtokenUsername)
			if username == "" {
				username = fmt.Sprintf("原站账号 ID %d", binding.UtokenUserID)
			}
		}
		if name := strings.TrimSpace(user.DisplayName); name != username && name != user.Username {
			displayName = name
		}
		a.CSRF = a.csrf(cookie)
		for _, r := range username {
			initial = strings.ToUpper(string(r))
			break
		}
	}
	common.OptionMapRWMutex.RLock()
	systemName := common.SystemName
	common.OptionMapRWMutex.RUnlock()
	var output strings.Builder
	err := desktopAuthorizationPage.Execute(&output, desktopConsentView{
		Username: username, DisplayName: displayName, Initial: initial, CanvasBilling: model.CanvasBillingEnabled(),
		SystemName:    common.GetEnvOrDefaultString("CREATIVE_SITE_NAME", systemName),
		AuthorizePath: desktopAuthPath, RefreshPath: desktopAuthPath + "?" + c.Request.Form.Encode(), Authorization: a,
	})
	if err != nil {
		desktopOAuthError(c, http.StatusInternalServerError, "server_error")
		return
	}
	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(output.String()))
}

// DesktopAuthorizeDecision 仅在本人明确同意后创建一次性授权码，通过回环重定向交给客户端。
func DesktopAuthorizeDecision(c *gin.Context) {
	// 步骤1。重新检查完整请求和站内会话，不能沿用打开页面时的用户信息。
	a, ok := desktopRequest(c)
	if !ok || (a.Decision != "approve" && a.Decision != "deny") {
		desktopOAuthError(c, http.StatusBadRequest, "invalid_request")
		return
	}
	user, cookie := desktopWebUser(c)
	if user == nil {
		desktopAuthorizationDenied(c, 0, "session")
		return
	}
	if http.NewCrossOriginProtection().Check(c.Request) != nil {
		desktopAuthorizationDenied(c, user.Id, "origin")
		return
	}
	if !hmac.Equal([]byte(a.CSRF), []byte(a.csrf(cookie))) {
		desktopAuthorizationDenied(c, user.Id, "csrf")
		return
	}
	// 步骤2。拒绝时只回传错误和原 state，授权码不进入正文或持久化日志。
	params := url.Values{"state": {a.State}}
	if a.Decision == "deny" {
		params.Set("error", "access_denied")
	} else {
		code := desktopRandom()
		now := time.Now().Unix()
		err := model.CreateDesktopAuthCode(&model.DesktopAuthCode{
			Digest: model.CompatDigest(desktopGrantScope() + ":" + code), UserID: user.Id, ClientID: a.ClientID, RedirectURI: a.RedirectURI,
			Challenge: a.Challenge, ExpiresAt: now + desktopCodeTTL,
		}, now)
		if errors.Is(err, model.ErrInvalidCredentials) {
			desktopAuthorizationDenied(c, user.Id, "code")
			return
		}
		if err != nil {
			common.SysError("desktop authorization unavailable")
			desktopOAuthError(c, http.StatusInternalServerError, "server_error")
			return
		}
		params.Set("code", code)
	}
	c.Redirect(http.StatusSeeOther, a.RedirectURI+"?"+params.Encode())
}

// DesktopExchange 根据 PKCE 验证串兑换桌面 Bearer、普通用户身份及当前可用的本站模型密钥。
func DesktopExchange(c *gin.Context) {
	// 步骤1。严格限定参数及授权类型，拒绝回调地址替换或非 PKCE 请求。
	v, ok := desktopParameters(c, 5)
	if !ok || v.Get("grant_type") != "authorization_code" || v.Get("client_id") != desktopClientID ||
		!validDesktopRandom(v.Get("code")) || !validDesktopRedirect(v.Get("redirect_uri")) ||
		!desktopVerifierPattern.MatchString(v.Get("code_verifier")) {
		desktopOAuthError(c, http.StatusBadRequest, "invalid_request")
		return
	}
	// 步骤2。模型层在同一事务内校验挑战、消费授权码并登记新凭证的摘要。
	hash := sha256.Sum256([]byte(v.Get("code_verifier")))
	token := desktopRandom()
	now := time.Now().Unix()
	user, key, err := model.ExchangeDesktopAuthCode(model.CompatDigest(desktopGrantScope()+":"+v.Get("code")), desktopClientID, v.Get("redirect_uri"),
		base64.RawURLEncoding.EncodeToString(hash[:]), now, model.CompatDigest(token), now+desktopTokenTTL)
	if errors.Is(err, model.ErrInvalidCredentials) {
		desktopOAuthError(c, http.StatusBadRequest, "invalid_grant")
		return
	}
	if err != nil || user == nil {
		common.SysError("desktop token exchange unavailable")
		desktopOAuthError(c, http.StatusInternalServerError, "server_error")
		return
	}
	// 步骤3。仅记录签发结果，不记录授权码、密钥、摘要或令牌。
	common.SysLog(fmt.Sprintf("desktop authorization user=%d model_key=%t", user.Id, key != ""))
	c.JSON(http.StatusOK, desktopTokenView{
		AccessToken: token, TokenType: "Bearer", ExpiresIn: desktopTokenTTL,
		User: desktopUserView(user.Id, user.Username, user.DisplayName), APIKey: key,
	})
}

// desktopUserView 只向桌面端下发普通用户身份，不携带原站角色、模型密钥及支付配置。
func desktopUserView(id int, username, displayName string) compatSessionView {
	return compatSessionView{ID: id, Username: username, DisplayName: displayName, Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
}

// DesktopProfile 返回当前有效桌面凭证对应的本地用户。
func DesktopProfile(c *gin.Context) {
	common.ApiSuccess(c, desktopUserView(c.GetInt("id"), c.GetString("username"), c.GetString("display_name")))
}

// DesktopRevoke 只撤销认证中间件核实的本人当前授权，同时使其派生的桌面 Cookie 失效。
func DesktopRevoke(c *gin.Context) {
	err := model.RevokeDesktopCredential(c.GetInt64("compat_credential_id"), c.GetInt("id"))
	if errors.Is(err, model.ErrInvalidCredentials) {
		desktopOAuthError(c, http.StatusUnauthorized, "invalid_token")
		return
	}
	if err != nil {
		common.SysError("desktop credential revocation unavailable")
		desktopOAuthError(c, http.StatusInternalServerError, "server_error")
		return
	}
	c.Status(http.StatusNoContent)
}

// desktopOAuthError 沿用桌面客户端的错误结构，不返回底层错误或凭证。
func desktopOAuthError(c *gin.Context, status int, code string) {
	c.JSON(status, gin.H{"error": code})
}

// desktopAuthorizationDenied 仅记录失败阶段。浏览器导航显示恢复指引，API 调用沿用 OAuth 错误协议。
func desktopAuthorizationDenied(c *gin.Context, userID int, stage string) {
	common.SysLog(fmt.Sprintf("desktop authorization denied user=%d stage=%s", userID, stage))
	if strings.Contains(c.GetHeader("Accept"), "text/html") {
		var output strings.Builder
		if err := desktopAuthorizationPage.Execute(&output, desktopConsentView{Denied: true}); err == nil {
			c.Data(http.StatusForbidden, "text/html; charset=utf-8", []byte(output.String()))
			return
		}
	}
	desktopOAuthError(c, http.StatusForbidden, "access_denied")
}
