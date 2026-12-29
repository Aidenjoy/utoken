package controller

import (
	"context"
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
	// 固定使用含积分授权的作用域，旧版未同意扣分的表单和授权码不能换取新凭证。
	desktopGrantScope = "desktop-local-canvas-points-v3"
)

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

// desktopTokenView 在成功换码时返回桌面身份、用户专属模型密钥和本站积分。
type desktopTokenView struct {
	desktopBalances
	AccessToken string            `json:"access_token"`
	TokenType   string            `json:"token_type"`
	ExpiresIn   int               `json:"expires_in"`
	User        compatSessionView `json:"user"`
	APIKey      string            `json:"api_key"`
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
	session := sessions.Default(c)
	id, ok := session.Get("id").(int)
	cookies := c.Request.CookiesNamed("session")
	if !ok || id <= 0 || session.Get("local_web") != true || len(cookies) != 1 || cookies[0].Value == "" {
		return nil, ""
	}
	user, err := model.GetLocalSessionUser(id)
	if err != nil || user.Status != common.UserStatusEnabled || user.Role < common.RoleCommonUser || strings.TrimSpace(user.Username) == "" {
		return nil, ""
	}
	return user, cookies[0].Value
}

// csrf 同时绑定网页登录 Cookie、回调和 PKCE 参数，切换会话后必须重新确认。
func (a desktopAuthorization) csrf(cookie string) string {
	mac := hmac.New(sha256.New, []byte(common.SessionSecret))
	values := url.Values{
		"purpose": {desktopGrantScope}, "session": {cookie}, "client_id": {a.ClientID},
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
	Denied                                                                             bool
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
	if user, cookie := desktopWebUser(c); user != nil {
		username = user.Username
		if name := strings.TrimSpace(user.DisplayName); name != username {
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
	// 官网默认展示 PLAVO，保留部署方单独配置的站点名称。
	if systemName == "" || systemName == "yunb-creative" {
		systemName = "PLAVO"
	}
	// 只把已校验的六个 GET 参数带回本站。换号成功后重新读取会话，绝不复用上个账号的确认令牌。
	refreshPath := desktopAuthPath + "?" + c.Request.Form.Encode()
	signInPath := "/sign-in?" + url.Values{"redirect": {refreshPath}}.Encode()
	var output strings.Builder
	err := desktopAuthorizationPage.Execute(&output, desktopConsentView{
		Username: username, DisplayName: displayName, Initial: initial,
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
			Digest: model.CompatDigest(desktopGrantScope + ":" + code), UserID: user.Id, ClientID: a.ClientID, RedirectURI: a.RedirectURI,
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

// DesktopExchange 校验 PKCE 后返回本人登录令牌、模型密钥、身份、会员档位和本站积分。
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
	grant, err := model.ExchangeDesktopAuthCode(model.CompatDigest(desktopGrantScope+":"+v.Get("code")), desktopClientID, v.Get("redirect_uri"),
		base64.RawURLEncoding.EncodeToString(hash[:]), now, model.CompatDigest(token), now+desktopTokenTTL)
	if errors.Is(err, model.ErrInvalidCredentials) {
		desktopOAuthError(c, http.StatusBadRequest, "invalid_grant")
		return
	}
	if err != nil || grant == nil || grant.User == nil || grant.APIKey == "" {
		common.SysError("desktop token exchange unavailable")
		desktopOAuthError(c, http.StatusInternalServerError, "server_error")
		return
	}
	// 步骤3。换码提交后再查积分和会员，查询异常不丢失已签发的凭证。
	user := grant.User
	common.SysLog(fmt.Sprintf("desktop authorization user=%d model_key=%t", user.Id, grant.APIKey != ""))
	ctx := c.Request.Context()
	c.JSON(http.StatusOK, desktopTokenView{
		desktopBalances: readDesktopBalances(ctx, user.Id),
		AccessToken:     token, TokenType: "Bearer", ExpiresIn: desktopTokenTTL,
		User: desktopUserView(ctx, user.Id, user.Username, user.DisplayName), APIKey: grant.APIKey,
	})
}

// desktopUserView 按已认证的本站账号读取会员档位，始终只下发普通用户角色。
func desktopUserView(ctx context.Context, id int, username, displayName string) compatSessionView {
	return compatSessionView{
		ID: id, Username: username, DisplayName: displayName,
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled,
		desktopMembershipView: desktopMembershipInfo(readDesktopMembership(ctx, id)),
	}
}

// DesktopProfile 返回当前桌面凭证对应的本地用户和最新会员档位。
func DesktopProfile(c *gin.Context) {
	common.ApiSuccess(c, desktopUserView(c.Request.Context(), c.GetInt("id"), c.GetString("username"), c.GetString("display_name")))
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
		if err := desktopAuthorizationPage.Execute(&output, desktopConsentView{Denied: true}); err == nil {
			c.Data(http.StatusForbidden, "text/html; charset=utf-8", []byte(output.String()))
			return
		}
	}
	desktopOAuthError(c, http.StatusForbidden, "access_denied")
}

// desktopPlanView 只展示当前生效的会员方案，不向桌面端下发订单价格或完整模型名单。
type desktopPlanView struct {
	PlanID    string `json:"plan_id"`
	Name      string `json:"name"`
	Rank      int64  `json:"rank"`
	Cycle     string `json:"cycle"`
	ExpiresAt int64  `json:"expires_at"`
}

// desktopMembershipView 供登录、会话和模型目录共用。is_member 为 null 表示会员状态未知。
type desktopMembershipView struct {
	IsMember   *bool            `json:"is_member"`
	Membership *desktopPlanView `json:"membership"`
}

// readDesktopMembership 按本人账号读取已履约的会员快照，服务不可用时返回 nil，避免误判为非会员。
func readDesktopMembership(ctx context.Context, uid int) *model.CanvasMembership {
	if !model.CanvasMembershipReady() {
		return nil
	}
	member, err := model.ReadCanvasMembership(ctx, uid)
	if err != nil {
		common.SysError(fmt.Sprintf("desktop membership unavailable user=%d error=%T", uid, err))
		return nil
	}
	return &member
}

// desktopMembershipInfo 只展示有效档位，已过期订单保留的历史方案不能作为当前会员返回。
func desktopMembershipInfo(member *model.CanvasMembership) desktopMembershipView {
	if member == nil {
		return desktopMembershipView{}
	}
	active := member.Status == "active"
	view := desktopMembershipView{IsMember: &active}
	if active {
		view.Membership = &desktopPlanView{
			PlanID: member.PlanID, Name: member.Name, Rank: member.Rank, Cycle: member.Cycle, ExpiresAt: member.ExpiresAt,
		}
	}
	return view
}

// DesktopModels 根据桌面登录凭证查询本人当前会员可选的渠道模型，type 可按能力筛选。
func DesktopModels(c *gin.Context) {
	// 步骤1。仅允许筛选模型类型，账号和会员档位由服务端确定。
	category := strings.ToLower(strings.TrimSpace(c.DefaultQuery("type", "all")))
	switch category {
	case "all":
		category = ""
	case "text", "image", "video":
	default:
		desktopOAuthError(c, http.StatusBadRequest, "invalid_type")
		return
	}

	// 步骤2。每次读取当前权益。只有明确查到非会员或方案不限模型时才允许返回完整目录。
	ctx, uid := c.Request.Context(), c.GetInt("id")
	member := readDesktopMembership(ctx, uid)
	if member == nil {
		desktopOAuthError(c, http.StatusServiceUnavailable, "membership_unavailable")
		return
	}
	channel, err := model.ReadChannel(ctx)
	if err != nil {
		common.SysError(fmt.Sprintf("desktop model catalog unavailable user=%d error=%T", uid, err))
		desktopOAuthError(c, http.StatusServiceUnavailable, "catalog_unavailable")
		return
	}

	// 步骤3。用同一份会员快照生成身份和模型列表，避免切换档位时两者不一致。
	common.ApiSuccess(c, struct {
		desktopMembershipView
		Models []model.DesktopModel `json:"models"`
	}{
		desktopMembershipView: desktopMembershipInfo(member),
		Models:                channel.DesktopModels(*member, category),
	})
}
