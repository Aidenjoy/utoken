package model

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// AccountPolicy 始终要求验证邮箱。公开注册关闭时只接受有效活动邀请码。
type AccountPolicy struct {
	PointAudit
	Scope               string `gorm:"size:16;uniqueIndex:uk_account_policy_config_scope" json:"-"`
	Legacy              bool   `gorm:"column:is_legacy;not null"`
	Local               bool   `gorm:"column:is_local;not null"`
	Register            bool   `gorm:"column:is_register;not null"`
	Public              bool   `gorm:"column:is_public;not null"`
	Terms, Privacy      string `gorm:"type:text"`
	Rate, TTL, Attempts int
	Revision            int64
	Welcome             string `gorm:"size:20"`
}

// TableName 固定全局登录策略配置的数据库表名。
func (AccountPolicy) TableName() string { return "account_policy_config" }

// AccountCredential 仅保存已验证的独立登录方式，创作和资产仍只关联 users.id。
type AccountCredential struct {
	PointAudit
	UserID           int    `gorm:"uniqueIndex:uk_account_credential_info_user_id;not null"`
	LoginName        string `gorm:"size:64;uniqueIndex:uk_account_credential_info_login_name;not null"`
	Email            string `gorm:"size:128;uniqueIndex:uk_account_credential_info_email;not null" json:"-"`
	PasswordHash     string `gorm:"size:128;not null" json:"-"`
	AcceptedRevision int64
}

// TableName 固定独立凭证的数据库表名。
func (AccountCredential) TableName() string { return "account_credential_info" }

// AccountCode 保存特定验证用途的最新邮箱挑战摘要、过期时间和剩余尝试次数。
type AccountCode struct {
	PointAudit
	Target    string `gorm:"size:64;uniqueIndex:uk_account_code_record_target" json:"-"`
	Digest    string `gorm:"size:64" json:"-"`
	Expires   int64
	Remaining int
}

// TableName 固定邮箱验证记录的数据库表名。
func (AccountCode) TableName() string { return "account_code_record" }

// AccountSession 对应一台设备的登录会话，只持久化令牌摘要，支持逐个撤销。
type AccountSession struct {
	PointAudit
	UserID  int    `gorm:"index:idx_account_session_info_user_id"`
	Digest  string `gorm:"size:64;uniqueIndex:uk_account_session_info_digest" json:"-"`
	Device  string `gorm:"size:255"`
	Method  string `gorm:"size:16"`
	Expires int64
	Revoked bool `gorm:"column:is_revoked;not null"`
}

// TableName 固定登录设备会话的数据库表名。
func (AccountSession) TableName() string { return "account_session_info" }

// AccountLog 记录安全操作与完成结果，来源和主体使用摘要参与跨实例限流。
type AccountLog struct {
	PointAudit
	UserID  int    `gorm:"index:idx_account_security_log_user_id"`
	Action  string `gorm:"size:32"`
	Origin  string `gorm:"size:64;index:idx_account_security_log_origin" json:"-"`
	Subject string `gorm:"size:64;index:idx_account_security_log_subject" json:"-"`
	Success bool   `gorm:"column:is_success;not null"`
}

// TableName 固定安全操作日志的数据库表名。
func (AccountLog) TableName() string { return "account_security_log" }

var accountDB atomic.Pointer[gorm.DB]
var accountASCIIEmail = regexp.MustCompile("^[!-~]+$")
var accountName = regexp.MustCompile("^[a-z0-9][a-z0-9_.-]{2,31}$")

// InitAccounts 迁移独立登录表并在首次启用时保留原站登录，已有策略不覆盖。
func InitAccounts() error {
	if err := DB.AutoMigrate(&AccountCredential{}, &AccountCode{}, &AccountSession{}, &AccountLog{}, &AccountPolicy{}); err != nil {
		return err
	}
	p := AccountPolicy{PointAudit: pointAudit("system"), Scope: "global", Legacy: true, Revision: 1, Rate: 5, TTL: 600, Attempts: 5}
	if err := DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&p).Error; err != nil {
		return err
	}
	// 多实例启动时，仅在全局记录确实存在后启用。主键碰撞本身不能证明配置已经创建。
	var existing AccountPolicy
	if err := DB.Select("id").Where("scope=?", "global").First(&existing).Error; err != nil {
		return err
	}
	accountDB.Store(DB)
	return nil
}

// accountReady 检查账户表是否存在。历史安装在积分初始化或本次迁移失败时仍需遵守已落库的登录策略和会话吊销。
func accountReady() bool {
	if DB == nil {
		return false
	}
	if accountDB.Load() == DB {
		return true
	}
	if !DB.Migrator().HasTable(&AccountPolicy{}) {
		return false
	}
	// 首次迁移仅建表但尚未写入策略时，原站登录继续沿用现有 Cookie。
	var policy AccountPolicy
	row := DB.Select("id").Where("scope=?", "global").Limit(1).Find(&policy)
	if row.Error != nil {
		return true
	}
	if row.RowsAffected == 0 {
		return false
	}
	accountDB.Store(DB)
	return true
}

// AccountSettings 读取全局登录策略，尚未迁移的站点仅保留原站登录。
func AccountSettings() (p AccountPolicy, err error) {
	if !accountReady() {
		return AccountPolicy{Legacy: true}, nil
	}
	err = DB.Where("scope=?", "global").First(&p).Error
	return
}

// accountDigest 按用途隔离验证码、会话和限流键，返回服务器密钥签名的摘要。
func accountDigest(items ...string) string {
	mac := hmac.New(sha256.New, []byte(common.CryptoSecret))
	mac.Write([]byte("account/v1/" + strings.Join(items, "\x00")))
	return hex.EncodeToString(mac.Sum(nil))
}

// accountTx 在事务内锁定全局策略后执行账户短写入，bcrypt、原站重验、发信均在锁外完成。
func accountTx(ctx context.Context, fn func(*gorm.DB, AccountPolicy) error) error {
	if !accountReady() {
		return ErrInvalidCredentials
	}
	return DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).Transaction(func(tx *gorm.DB) error {
		if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			if err := tx.Model(&AccountPolicy{}).Where("scope=?", "global").UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
				return err
			}
		}
		var p AccountPolicy
		if err := lockForUpdate(tx).Where("scope=?", "global").First(&p).Error; err != nil {
			return err
		}
		return fn(tx, p)
	})
}

// ReserveAccountAttempt 先落尝试再做高成本校验，限制跨实例并发猜测与批量发信。
func ReserveAccountAttempt(ctx context.Context, uid int, action, ip, subject string) (AccountLog, error) {
	entry := AccountLog{PointAudit: pointAudit("system"), UserID: uid, Action: action, Origin: accountDigest("ip", ip), Subject: accountDigest("subject", strings.ToLower(strings.TrimSpace(subject)))}
	err := accountTx(ctx, func(tx *gorm.DB, p AccountPolicy) error {
		if !p.Local {
			return ErrInvalidCredentials
		}
		var n int64
		q := tx.Model(&AccountLog{}).Where("action=? AND create_time>=? AND (origin=? OR subject=?)", action, time.Now().Add(-time.Minute), entry.Origin, entry.Subject)
		if action == "login" {
			q = q.Where("is_success=?", false)
		}
		if err := q.Count(&n).Error; err != nil {
			return err
		}
		if n >= int64(p.Rate) {
			return ErrInvalidCredentials
		}
		return tx.Create(&entry).Error
	})
	return entry, err
}

// finishAccountAction 将限流预留记录关联到认证后的本地用户，标记操作成功。
func finishAccountAction(tx *gorm.DB, entry AccountLog, uid int) error {
	return tx.Model(&entry).Updates(map[string]any{"user_id": uid, "is_success": true}).Error
}

// accountCodeTarget 依据用途和邮箱生成验证标识，绑定时额外限定当前用户。
func accountCodeTarget(action, email string, uid int) string {
	if action != "bind" {
		uid = 0
	}
	return accountDigest(action, email, strconv.Itoa(uid))
}

// IssueAccountCode 校验策略和频率，替换旧验证记录后通过 send 发信，投递失败即作废本次验证码。
func IssueAccountCode(ctx context.Context, uid int, purpose, email, ip string, send func(string, string, string) error) error {
	email = strings.ToLower(strings.TrimSpace(email))
	a, err := mail.ParseAddress(email)
	if send == nil || len(email) > 128 || err != nil || a.Address != email || !accountASCIIEmail.MatchString(email) {
		return ErrInvalidCredentials
	}
	if purpose != "reset" && purpose != "register" && purpose != "bind" {
		return ErrInvalidCredentials
	}
	if purpose != "bind" {
		uid = 0
	}
	entry, err := ReserveAccountAttempt(ctx, uid, "code", ip, email)
	if err != nil {
		return err
	}
	num, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return err
	}
	code := fmt.Sprintf("%06d", num.Int64())
	target := accountCodeTarget(purpose, email, uid)
	challenge := AccountCode{PointAudit: pointAudit("system"), Target: target, Digest: accountDigest(target, code)}
	err = accountTx(ctx, func(tx *gorm.DB, p AccountPolicy) error {
		if !p.Local || purpose == "register" && !p.Register || purpose == "bind" && uid <= 0 {
			return ErrInvalidCredentials
		}
		challenge.Expires = time.Now().Unix() + int64(p.TTL)
		challenge.Remaining = p.Attempts
		// 策略锁已串行化发码。按用途及收件人更新，避免 MySQL 主键碰撞时误改其他验证记录。
		var old AccountCode
		found := tx.Select("id").Where("target=?", target).Limit(1).Find(&old)
		if found.Error != nil {
			return found.Error
		}
		if found.RowsAffected == 0 {
			return tx.Create(&challenge).Error
		}
		return tx.Model(&old).Where("target=?", target).Select("digest", "expires", "remaining", "update_time").Updates(&challenge).Error
	})
	if err != nil {
		return err
	}
	// 所有合法地址均发送相同类型通知，避免响应泄漏账户存在性。
	if err = send(email, purpose, code); err != nil {
		DB.Model(&AccountCode{}).Where("target=? AND digest=?", target, challenge.Digest).Update("remaining", 0)
		return ErrInvalidCredentials
	}
	return finishAccountAction(DB, entry, uid)
}

// consumeAccountCode 扣减验证次数，成功时作废本次验证码并返回策略版本。业务冲突需重发。
func consumeAccountCode(ctx context.Context, uid int, action, email, code string) (int64, error) {
	target := accountCodeTarget(action, email, uid)
	var revision int64
	err := accountTx(ctx, func(tx *gorm.DB, p AccountPolicy) error {
		var v AccountCode
		if err := tx.Where("target=? AND remaining>0 AND expires>?", target, time.Now().Unix()).First(&v).Error; err != nil {
			return ErrInvalidCredentials
		}
		v.Remaining--
		if hmac.Equal([]byte(v.Digest), []byte(accountDigest(target, code))) {
			v.Remaining = 0
			revision = p.Revision
		}
		return tx.Model(&v).Update("remaining", v.Remaining).Error
	})
	if err != nil || revision == 0 {
		return 0, ErrInvalidCredentials
	}
	return revision, nil
}

// SessionActive 核对签名 Cookie 中的本地用户、令牌、有效期和吊销状态，兼容未迁移站点。
func SessionActive(uid int, value any) bool {
	token, ok := value.(string)
	if !accountReady() {
		// 表探测失败时不得把已签发的设备令牌降级成免撤销检查的历史 Cookie。
		return DB != nil && (value == nil || ok && token == "")
	}
	if !ok || token == "" {
		return false
	}
	var n int64
	return activeAccountSession(DB, uid, token).Count(&n).Error == nil && n == 1
}

// activeAccountSession 限定当前用户持有、未撤销且未过期的设备会话，用于鉴权与敏感操作提交前的再次校验。
func activeAccountSession(db *gorm.DB, uid int, token string) *gorm.DB {
	return db.Model(&AccountSession{}).Where("user_id=? AND digest=? AND is_revoked=? AND expires>?", uid, accountDigest("cookie", token), false, time.Now().Unix())
}

// RevokeAccountSession 在退出或切换账号时按本地用户和原 Cookie 令牌撤销当前会话。
func RevokeAccountSession(uid int, value any) error {
	if !accountReady() || uid <= 0 {
		return nil
	}
	token, _ := value.(string)
	return DB.Model(&AccountSession{}).Where("user_id=? AND digest=?", uid, accountDigest("cookie", token)).Update("is_revoked", true).Error
}

// createAccountSession 在调用方事务内记录设备和登录方式，返回仅交给 Cookie 的随机令牌。
func createAccountSession(tx *gorm.DB, uid int, method, device string) (string, error) {
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return "", err
	}
	value := hex.EncodeToString(token)
	session := AccountSession{PointAudit: pointAudit("system"), UserID: uid, Device: strings.ToValidUTF8(device[:min(240, len(device))], "?"), Method: method, Digest: accountDigest("cookie", value), Expires: time.Now().Add(30 * 24 * time.Hour).Unix()}
	return value, tx.Create(&session).Error
}

// OpenLegacySession 复核原站开关和本地状态，为已完成原站认证的用户签发会话并记录审计。
func OpenLegacySession(ctx context.Context, uid int, device string) (string, error) {
	if !accountReady() {
		return "", nil
	}
	var token string
	err := accountTx(ctx, func(tx *gorm.DB, p AccountPolicy) error {
		var u User
		if !p.Legacy || tx.Where("status=?", 1).First(&u, uid).Error != nil {
			return ErrInvalidCredentials
		}
		var err error
		token, err = createAccountSession(tx, uid, "legacy", device)
		if err != nil {
			return err
		}
		return tx.Create(&AccountLog{PointAudit: pointAudit("system"), Action: "legacy", UserID: uid, Success: true}).Error
	})
	return token, err
}

// AccountInput 只存在于单次请求中，禁止传入日志和运营审计。
type AccountInput struct {
	SessionToken                                                                 string `json:"-"`
	Username, Email, Password, Code, Invite, Original, OriginalPassword, Current string
	Accept                                                                       bool
}

// LoginAccount 按独立用户名或邮箱验证密码，返回本地用户和会话令牌。
// 不存在的用户名也做相同成本的密码比较，避免通过耗时枚举。
func LoginAccount(ctx context.Context, in AccountInput, ip, device string) (*User, string, error) {
	name := strings.ToLower(strings.TrimSpace(in.Username))
	if len(name) > 128 || len(in.Password) > 72 || name == "" {
		return nil, "", ErrInvalidCredentials
	}
	entry, err := ReserveAccountAttempt(ctx, 0, "login", ip, name)
	if err != nil {
		return nil, "", err
	}
	var cred AccountCredential
	if err := DB.Where("login_name=? OR email=?", name, name).Limit(1).Find(&cred).Error; err != nil {
		return nil, "", err
	}
	if cred.ID == 0 {
		_, _ = common.Password2Hash(in.Password)
		return nil, "", ErrInvalidCredentials
	}
	if !common.ValidatePasswordAndHash(in.Password, cred.PasswordHash) {
		DB.Model(&entry).Update("user_id", cred.UserID)
		return nil, "", ErrInvalidCredentials
	}
	var user User
	var token string
	err = accountTx(ctx, func(tx *gorm.DB, p AccountPolicy) error {
		// 密码变更与会话签发在同一锁序内，避免旧密码校验完成后又签发新会话。
		var current AccountCredential
		if !p.Local || tx.First(&current, cred.ID).Error != nil || current.PasswordHash != cred.PasswordHash || tx.Where("status=?", 1).First(&user, cred.UserID).Error != nil {
			return ErrInvalidCredentials
		}
		var err error
		token, err = createAccountSession(tx, user.Id, "local", device)
		if err != nil {
			return err
		}
		return finishAccountAction(tx, entry, user.Id)
	})
	return &user, token, err
}

// SetAccountPassword 按注册、绑定、改密或找回场景核实身份，再事务写入独立密码。
// 仅注册创建本地用户和登录令牌，其他场景保留原 ID 并撤销已有会话。
func SetAccountPassword(ctx context.Context, action string, uid int, in AccountInput, ip, device string) (*User, string, error) {
	name := strings.ToLower(strings.TrimSpace(in.Username))
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if len(in.Password) < 12 || len(in.Password) > 72 || len(strings.TrimSpace(in.Password)) < 12 || len(email) > 128 || len(in.Invite) > 128 {
		return nil, "", ErrInvalidCredentials
	}
	if (action == "register" || action == "bind") && (!accountName.MatchString(name) || strings.HasPrefix(name, "utoken_")) {
		return nil, "", ErrInvalidCredentials
	}
	if action != "bind" && action != "register" && action != "reset" && action != "change" {
		return nil, "", ErrInvalidCredentials
	}
	if action == "register" || action == "reset" {
		uid = 0
	}
	subject := email
	if action == "change" || action == "bind" {
		subject = strconv.Itoa(uid)
	}
	entry, err := ReserveAccountAttempt(ctx, uid, action, ip, subject)
	if err != nil {
		return nil, "", err
	}
	policy, err := AccountSettings()
	if err != nil || !policy.Local || action == "register" && (!policy.Register || !in.Accept || !policy.Public && in.Invite == "") {
		return nil, "", ErrInvalidCredentials
	}
	var previous AccountCredential
	var original int64
	if action == "bind" {
		if uid <= 0 || in.Original == "" || in.OriginalPassword == "" {
			return nil, "", ErrInvalidCredentials
		}
		// 独立用户不能通过绑定接口触发原站认证，原站身份也不能由请求指定。
		binding, err := GetUtokenBindingByLocalUserID(uid)
		if err != nil {
			return nil, "", ErrInvalidCredentials
		}
		upstream, err := common.RecheckUtoken(ctx, strings.TrimSpace(in.Original), in.OriginalPassword)
		if err != nil || upstream.Status != common.UserStatusEnabled || binding.UtokenUserID != upstream.UserID {
			return nil, "", ErrInvalidCredentials
		}
		original = upstream.UserID
	}
	if action == "change" {
		if uid <= 0 || DB.Where("user_id=?", uid).First(&previous).Error != nil || !common.ValidatePasswordAndHash(in.Current, previous.PasswordHash) {
			return nil, "", ErrInvalidCredentials
		}
		email = previous.Email
	} else {
		rev, err := consumeAccountCode(ctx, uid, action, email, in.Code)
		if err != nil || rev != policy.Revision {
			return nil, "", ErrInvalidCredentials
		}
	}
	hash, err := common.Password2Hash(in.Password)
	if err != nil {
		return nil, "", err
	}
	var user User
	var token string
	err = accountTx(ctx, func(tx *gorm.DB, p AccountPolicy) error {
		if !p.Local || p.Revision != policy.Revision {
			return ErrInvalidCredentials
		}
		// 网络重验和 bcrypt 均在事务外完成，提交时锁定原设备记录，避免已登出的请求继续改密。
		if (action == "bind" || action == "change") && in.SessionToken != "" {
			var device AccountSession
			if err := activeAccountSession(lockForUpdate(tx), uid, in.SessionToken).Select("id").First(&device).Error; err != nil {
				return ErrInvalidCredentials
			}
		}
		if action == "change" || action == "reset" {
			var cred AccountCredential
			if tx.Where("email=?", email).First(&cred).Error != nil || action == "change" && previous.PasswordHash != cred.PasswordHash {
				return ErrInvalidCredentials
			}
			uid = cred.UserID
			if tx.Where("status=?", 1).First(&user, uid).Error != nil {
				return ErrInvalidCredentials
			}
			if err := tx.Model(&cred).Update("password_hash", hash).Error; err != nil {
				return err
			}
		} else {
			var count int64
			if err := tx.Unscoped().Model(&User{}).Where("id<>? AND (LOWER(email)=? OR LOWER(username)=?)", uid, email, name).Count(&count).Error; err != nil || count > 0 {
				return ErrInvalidCredentials
			}
			if action == "register" {
				at := time.Now()
				user = User{Username: name, Password: UnusablePasswordHash(), Email: email, Role: 1, Status: 1, DisplayName: name, LastLoginAt: at.Unix()}
				if err := tx.Create(&user).Error; err != nil {
					return err
				}
				uid = user.Id
				if err := tx.Create(&PointAccount{PointAudit: pointAudit("system"), UserID: uid}).Error; err != nil {
					return err
				}
				event := ActivityEvent{PointAudit: pointAudit("system"), Kind: "USER_LOGIN", Source: "session", UserID: uid, LocalRole: 1, OccurredAt: at.UnixMilli(), Object: fmt.Sprint(at.UnixNano()), Status: "pending"}
				if p.Welcome != "" {
					event.Source = "signup/" + p.Welcome
				}
				event.EventKey = fmt.Sprintf("USER_LOGIN:%d:%s", uid, event.Object)
				if err := tx.Create(&event).Error; err != nil {
					return err
				}
				if in.Invite != "" {
					var c OperationConfig
					if err := lockForUpdate(tx).Where("scope=?", "global").First(&c).Error; err != nil {
						return err
					}
					if err := bindInvitation(tx, &c, uid, in.Invite); err != nil {
						return err
					}
				}
				var err error
				token, err = createAccountSession(tx, uid, "local", device)
				if err != nil {
					return err
				}
			} else {
				var binding UtokenBinding
				if tx.Where("local_user_id=? AND utoken_user_id=?", uid, original).First(&binding).Error != nil || tx.Where("status=?", 1).First(&user, uid).Error != nil {
					return ErrInvalidCredentials
				}
			}
			cred := AccountCredential{PointAudit: pointAudit(strconv.Itoa(uid)), UserID: uid, Email: email, LoginName: name, PasswordHash: hash}
			if action == "register" {
				cred.AcceptedRevision = p.Revision
			}
			if err := tx.Create(&cred).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&AccountCode{}).Where("target=?", accountCodeTarget("reset", email, 0)).Update("remaining", 0).Error; err != nil {
			return err
		}
		if action != "register" {
			if err := tx.Model(&AccountSession{}).Where("user_id=?", uid).Update("is_revoked", true).Error; err != nil {
				return err
			}
		}
		return finishAccountAction(tx, entry, uid)
	})
	return &user, token, err
}
