package controller

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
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

// desktopGrantScope 使旧版仅同意本站密钥的授权码无法兑换原站通用 Key。
func desktopGrantScope() string {
	if model.CanvasBillingEnabled() {
		return "desktop-creative-canvas-points-v2"
	}
	return "desktop-creative-v2"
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

// desktopTokenView 在成功换码时返回桌面身份、用户专属模型密钥和两种独立余额。
type desktopTokenView struct {
	desktopBalances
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

// csrf 同时绑定网页登录 Cookie、原站身份、回调和 PKCE 参数，防止改绑后沿用旧同意。
func (a desktopAuthorization) csrf(cookie string, upstream int64) string {
	mac := hmac.New(sha256.New, []byte(common.SessionSecret))
	values := url.Values{
		"purpose": {desktopGrantScope()}, "session": {cookie}, "client_id": {a.ClientID},
		"upstream":     {strconv.FormatInt(upstream, 10)},
		"redirect_uri": {a.RedirectURI}, "state": {a.State}, "challenge": {a.Challenge},
	}
	mac.Write([]byte(values.Encode()))
	return hex.EncodeToString(mac.Sum(nil))
}

//go:embed desktop_authorization.html
var desktopAuthorizationHTML string

var desktopAuthorizationPage = template.Must(template.New("desktop-authorization").Parse(desktopAuthorizationHTML))

// desktopConsentView 仅供授权页展示，不将账号名作为表单身份凭据。
type desktopConsentView struct {
	Username, DisplayName, Initial, SystemName, AuthorizePath, SignInPath, RefreshPath string
	Authorization                                                                      desktopAuthorization
	Denied, CanvasBilling, Utoken, KeyUnavailable                                      bool
}

// DesktopAuthorize 显示原生网页登录和手动授权页。GET 不签发授权码，不改变网页会话。
func DesktopAuthorize(c *gin.Context) {
	a, ok := desktopRequest(c)
	if !ok {
		desktopOAuthError(c, http.StatusBadRequest, "invalid_request")
		return
	}
	// Chromium 会在表单提交后的 303 跳转继续检查策略，只放行本次校验过的回环地址。
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'self' "+a.RedirectURI+"; frame-ancestors 'none'; base-uri 'none'")
	// 局域网 HTTP 表单可能没有 Sec-Fetch-Site。保留同源 POST 的 Origin，同时禁止向回环回调披露来路。
	c.Header("Referrer-Policy", "same-origin")
	var username, displayName, initial string
	var upstream int64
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
			upstream = binding.UtokenUserID
			username = strings.TrimSpace(binding.UtokenUsername)
			if username == "" {
				username = fmt.Sprintf("原站账号 ID %d", binding.UtokenUserID)
			}
		}
		if name := strings.TrimSpace(user.DisplayName); name != username && name != user.Username {
			displayName = name
		}
		a.CSRF = a.csrf(cookie, upstream)
		for _, r := range username {
			initial = strings.ToUpper(string(r))
			break
		}
	}
	common.OptionMapRWMutex.RLock()
	systemName := common.SystemName
	common.OptionMapRWMutex.RUnlock()
	// 官网默认展示 PLAVO，保留部署方单独配置的站点名称。
	if systemName == "" || systemName == "yunb-creative" {
		systemName = "PLAVO"
	}
	// 只把已校验的六个 GET 参数带回本站。换号成功后重新读取会话，绝不复用上个账号的确认令牌。
	refreshPath := desktopAuthPath + "?" + c.Request.Form.Encode()
	signInPath := "/sign-in?" + url.Values{"redirect": {refreshPath}}.Encode()
	var output strings.Builder
	err := desktopAuthorizationPage.Execute(&output, desktopConsentView{
		Username: username, DisplayName: displayName, Initial: initial, Utoken: upstream > 0, CanvasBilling: upstream == 0 && model.CanvasBillingEnabled(),
		SystemName:    common.GetEnvOrDefaultString("CREATIVE_SITE_NAME", systemName),
		AuthorizePath: desktopAuthPath, SignInPath: signInPath, RefreshPath: refreshPath, Authorization: a,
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
	var upstream int64
	if !user.IsLocalAccount() {
		binding, err := model.GetUtokenBindingByLocalUserID(user.Id)
		if err != nil || binding.UtokenUserID <= 0 {
			desktopAuthorizationDenied(c, user.Id, "binding")
			return
		}
		upstream = binding.UtokenUserID
	}
	if !hmac.Equal([]byte(a.CSRF), []byte(a.csrf(cookie, upstream))) {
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
			Challenge: a.Challenge, ExpiresAt: now + desktopCodeTTL, UtokenUserID: upstream,
		}, now)
		if errors.Is(err, common.ErrUtokenModelKey) {
			desktopAuthorizationDenied(c, user.Id, "utoken_key_unavailable")
			return
		}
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

// DesktopExchange 根据 PKCE 验证串兑换本人桌面凭证和身份，换码成功后附带可用积分和原站余额。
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
	grant, err := model.ExchangeDesktopAuthCode(model.CompatDigest(desktopGrantScope()+":"+v.Get("code")), desktopClientID, v.Get("redirect_uri"),
		base64.RawURLEncoding.EncodeToString(hash[:]), now, model.CompatDigest(token), now+desktopTokenTTL)
	if errors.Is(err, common.ErrUtokenModelKey) {
		common.SysLog("desktop token exchange denied stage=utoken_key_unavailable")
		desktopOAuthError(c, http.StatusConflict, "utoken_key_unavailable")
		return
	}
	if errors.Is(err, model.ErrInvalidCredentials) {
		desktopOAuthError(c, http.StatusBadRequest, "invalid_grant")
		return
	}
	if err != nil || grant == nil || grant.User == nil {
		common.SysError("desktop token exchange unavailable")
		desktopOAuthError(c, http.StatusInternalServerError, "server_error")
		return
	}
	// 步骤3。换码提交后再查余额，不持有用户行锁访问原站，不记录授权材料和余额。
	user := grant.User
	common.SysLog(fmt.Sprintf("desktop authorization user=%d model_key=%t", user.Id, grant.APIKey != ""))
	balances := readDesktopBalances(c.Request.Context(), user.Id, grant.UtokenUserID, grant.APIKey)
	c.JSON(http.StatusOK, desktopTokenView{
		desktopBalances: balances,
		AccessToken:     token, TokenType: "Bearer", ExpiresIn: desktopTokenTTL,
		User: desktopUserView(user.Id, user.Username, user.DisplayName), APIKey: grant.APIKey,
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
		c.Header("Content-Security-Policy", "default-src 'none'; style-src 'self'; img-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'")
		var output strings.Builder
		if err := desktopAuthorizationPage.Execute(&output, desktopConsentView{Denied: true, KeyUnavailable: stage == "utoken_key_unavailable"}); err == nil {
			c.Data(http.StatusForbidden, "text/html; charset=utf-8", []byte(output.String()))
			return
		}
	}
	if stage == "utoken_key_unavailable" {
		desktopOAuthError(c, http.StatusConflict, stage)
		return
	}
	desktopOAuthError(c, http.StatusForbidden, "access_denied")
}
