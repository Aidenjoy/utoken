package model

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// DesktopClientID 与云画布 yun 分支桌面桥的固定公开标识一致，不作为身份凭证。
const DesktopClientID = "yun-token-desktop"

var desktopState = regexp.MustCompile(`^[A-Za-z0-9_-]{16,128}$`)
var desktopVerifier = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

// ClientPolicy 单独控制桌面授权，版本变化会立即使旧申请、授权码和令牌失效。
type ClientPolicy struct {
	PointAudit `json:"-"`
	ClientID   string `gorm:"size:40;uniqueIndex:uk_client_auth_config_client_id"`
	Enabled    bool   `gorm:"column:is_enabled;not null"`
	Revision   int64
	Hours      int
}

// TableName 固定桌面授权配置表名。
func (ClientPolicy) TableName() string { return "client_auth_config" }

// ClientGrant 绑定发起授权的 Web 会话与同一本地用户。令牌及授权码只存服务端摘要。
type ClientGrant struct {
	PointAudit
	UserID           int    `gorm:"index:idx_client_auth_record_user_id;not null"`
	AccountSessionID int64  `gorm:"index:idx_client_auth_record_account_session_id;not null"`
	ClientID         string `gorm:"size:40;not null"`
	Revision         int64
	StateDigest      string  `gorm:"size:64;uniqueIndex:uk_client_auth_record_state_digest;not null" json:"-"`
	CodeDigest       string  `gorm:"size:64;uniqueIndex:uk_client_auth_record_code_digest;not null" json:"-"`
	TokenDigest      *string `gorm:"size:64;uniqueIndex:uk_client_auth_record_token_digest" json:"-"`
	Challenge        string  `gorm:"size:43;not null" json:"-"`
	RedirectURI      string  `gorm:"size:128;not null" json:"-"`
	Status           string  `gorm:"size:16;not null"`
	ExpiresAt        int64
	AuthorizedAt     int64 `gorm:"index:idx_client_auth_record_authorized_at"`
	LastUsedAt       int64 `gorm:"index:idx_client_auth_record_last_used_at"`
}

// TableName 固定桌面授权记录表名。
func (ClientGrant) TableName() string { return "client_auth_record" }

// InitClientAuth 只迁移客户端表并创建默认关闭的策略，不改动账户或已有策略。
func InitClientAuth() error {
	if err := DB.AutoMigrate(&ClientPolicy{}, &ClientGrant{}); err != nil {
		return err
	}
	config := ClientPolicy{PointAudit: pointAudit("system"), ClientID: DesktopClientID, Hours: 12, Revision: 1}
	if err := DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&config).Error; err != nil {
		return err
	}
	var p ClientPolicy
	return DB.Where("client_id=?", DesktopClientID).First(&p).Error
}

// clientAuthTx 串行化桌面策略和授权状态变更，禁用时拒绝签发和换票。业务失败时审计一起回滚。
func clientAuthTx(ctx context.Context, fn func(*gorm.DB, ClientPolicy) error) error {
	return DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).Transaction(func(tx *gorm.DB) error {
		if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			if err := tx.Model(&ClientPolicy{}).Where("client_id=?", DesktopClientID).UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
				return err
			}
		}
		var p ClientPolicy
		if err := lockForUpdate(tx).Where("client_id=?", DesktopClientID).First(&p).Error; err != nil {
			return err
		}
		return fn(tx, p)
	})
}

// desktopPrompt 仅在站内登录跳转期间携带已校验且有时限的申请，不含用户身份和任何访问凭证。
type desktopPrompt struct {
	State, Challenge, RedirectURI string
	Revision, Deadline            int64
}

// NewClientPrompt 只认可桌面桥固定的回环地址与 S256，签名保护登录前后的参数完整性。
func NewClientPrompt(ctx context.Context, q url.Values) (string, error) {
	for _, key := range []string{"client_id", "response_type", "state", "code_challenge", "code_challenge_method", "redirect_uri"} {
		if len(q[key]) != 1 {
			return "", ErrInvalidCredentials
		}
	}
	if len(q) != 6 || q.Get("client_id") != DesktopClientID || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" || !desktopState.MatchString(q.Get("state")) {
		return "", ErrInvalidCredentials
	}
	callback, err := url.Parse(q.Get("redirect_uri"))
	if err != nil {
		return "", ErrInvalidCredentials
	}
	port, err := strconv.Atoi(callback.Port())
	if err != nil || port < 1024 || port > 65535 || q.Get("redirect_uri") != fmt.Sprintf("http://127.0.0.1:%d/desktop-auth/callback", port) {
		return "", ErrInvalidCredentials
	}
	challenge, err := base64.RawURLEncoding.Strict().DecodeString(q.Get("code_challenge"))
	if err != nil || len(challenge) != sha256.Size || len(q.Get("code_challenge")) != 43 {
		return "", ErrInvalidCredentials
	}
	var p ClientPolicy
	if DB.WithContext(ctx).Where("client_id=?", DesktopClientID).First(&p).Error != nil || !p.Enabled {
		return "", ErrInvalidCredentials
	}
	body, err := common.Marshal(desktopPrompt{State: q.Get("state"), Challenge: q.Get("code_challenge"), RedirectURI: q.Get("redirect_uri"), Revision: p.Revision, Deadline: time.Now().Unix() + 600})
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(body)
	return payload + "." + accountDigest("desktop-request", payload), nil
}

// clientSecret 生成 256 位随机授权码或令牌，编码为无填充 URL 安全字符串。
func clientSecret() (string, error) {
	var data [32]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(data[:]), nil
}

// auditClientGrant 同事务记录授权状态，关联标识使用摘要，避免输出令牌、授权码或 PKCE 信息。
func auditClientGrant(tx *gorm.DB, g ClientGrant, actor int) error {
	return tx.Create(&AccountLog{PointAudit: pointAudit(strconv.Itoa(actor)), UserID: g.UserID, Action: "desktop_" + g.Status, Subject: accountDigest("desktop-grant", fmt.Sprint(g.ID)), Success: true}).Error
}

// ApproveClient 用户明确同意后用当前 Web 会话签发一次性短码。每个 state 只能绑定一次。
func ApproveClient(ctx context.Context, uid int, session, request string) (string, error) {
	// 步骤1：先验证站内申请签名，再解析其中的回调地址。
	payload, sig, ok := strings.Cut(request, ".")
	if !ok || len(request) > 1024 || session == "" || !hmac.Equal([]byte(sig), []byte(accountDigest("desktop-request", payload))) {
		return "", ErrInvalidCredentials
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	var prompt desktopPrompt
	if err != nil || common.Unmarshal(raw, &prompt) != nil {
		return "", ErrInvalidCredentials
	}
	code, err := clientSecret()
	if err != nil {
		return "", err
	}
	// 步骤2：锁定 Web 会话并校验策略，状态留痕与授权记录一并提交。
	err = clientAuthTx(ctx, func(tx *gorm.DB, p ClientPolicy) error {
		now := time.Now().Unix()
		var owner AccountSession
		if !p.Enabled || p.Revision != prompt.Revision || prompt.Deadline <= now || activeAccountSession(lockForUpdate(tx), uid, session).First(&owner).Error != nil {
			return ErrInvalidCredentials
		}
		grant := ClientGrant{PointAudit: pointAudit(strconv.Itoa(uid)), ClientID: p.ClientID, Revision: p.Revision, AccountSessionID: owner.ID, UserID: uid, StateDigest: accountDigest("desktop-state", prompt.State), CodeDigest: accountDigest("desktop-code", code), Challenge: prompt.Challenge, RedirectURI: prompt.RedirectURI, Status: "pending", ExpiresAt: min(now+90, owner.Expires)}
		if err := tx.Create(&grant).Error; err != nil {
			return err
		}
		return auditClientGrant(tx, grant, uid)
	})
	if err != nil {
		return "", err
	}
	return prompt.RedirectURI + "?" + url.Values{"code": {code}, "state": {prompt.State}}.Encode(), nil
}

// ClientUser 只提供桌面展示所需的本地身份，不携带角色、原站 ID、邮箱及任何服务密钥。
type ClientUser struct {
	ID          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
}

// ClientToken 是仅在成功换票时返回一次的凭证。
type ClientToken struct {
	AccessToken string     `json:"access_token"`
	TokenType   string     `json:"token_type"`
	ExpiresIn   int64      `json:"expires_in"`
	User        ClientUser `json:"user"`
}

// ExchangeClientCode 验证一次性授权码、回调、原设备与 S256 证明，在同一事务内将授权状态转为 active。
func ExchangeClientCode(ctx context.Context, form url.Values) (ClientToken, error) {
	var result ClientToken
	for _, key := range []string{"client_id", "grant_type", "code", "redirect_uri", "code_verifier"} {
		if len(form[key]) != 1 {
			return result, ErrInvalidCredentials
		}
	}
	if len(form) != 5 || form.Get("grant_type") != "authorization_code" || form.Get("client_id") != DesktopClientID || len(form.Get("code")) != 43 || !desktopVerifier.MatchString(form.Get("code_verifier")) {
		return result, ErrInvalidCredentials
	}
	proof := sha256.Sum256([]byte(form.Get("code_verifier")))
	challenge := base64.RawURLEncoding.EncodeToString(proof[:])
	err := clientAuthTx(ctx, func(tx *gorm.DB, p ClientPolicy) error {
		// 步骤1：只匹配当前策略的待换票记录，错误 verifier 不允许取得任何身份。
		now := time.Now().Unix()
		var g ClientGrant
		if !p.Enabled || lockForUpdate(tx).Where("code_digest=? AND status=? AND revision=? AND expires_at>?", accountDigest("desktop-code", form.Get("code")), "pending", p.Revision, now).First(&g).Error != nil || g.RedirectURI != form.Get("redirect_uri") || !hmac.Equal([]byte(g.Challenge), []byte(challenge)) {
			return ErrInvalidCredentials
		}
		var owner AccountSession
		if lockForUpdate(tx).Where("id=? AND user_id=? AND is_revoked=? AND expires>?", g.AccountSessionID, g.UserID, false, now).First(&owner).Error != nil {
			return ErrInvalidCredentials
		}
		if tx.Model(&User{}).Select("id", "username", "display_name").Where("id=? AND status=?", g.UserID, common.UserStatusEnabled).Take(&result.User).Error != nil {
			return ErrInvalidCredentials
		}
		// 步骤2：令牌有效期不超过授权 Web 会话。状态迁移与审计成功后才能发送令牌。
		token, err := clientSecret()
		if err != nil {
			return err
		}
		digest := accountDigest("desktop-token", token)
		g.Status, g.TokenDigest, g.AuthorizedAt, g.LastUsedAt, g.ExpiresAt = "active", &digest, now, now, min(owner.Expires, now+int64(p.Hours)*3600)
		changed := tx.Model(&ClientGrant{}).Where("id=? AND status=?", g.ID, "pending").Select("status", "token_digest", "authorized_at", "last_used_at", "expires_at", "update_time").Updates(&g)
		if changed.Error != nil || changed.RowsAffected != 1 {
			return ErrInvalidCredentials
		}
		result.AccessToken, result.TokenType, result.ExpiresIn = token, "Bearer", g.ExpiresAt-now
		return auditClientGrant(tx, g, g.UserID)
	})
	if err != nil {
		return ClientToken{}, err
	}
	return result, nil
}
