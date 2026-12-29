package model

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// 保留原有冲突语义，发信接口可区分邮箱占用和短时间重复发送。
var (
	ErrCanvasEmailRegistered = fmt.Errorf("email already registered: %w", ErrPointConflict)
	ErrCanvasMailCooldown    = fmt.Errorf("email resend cooldown: %w", ErrPointConflict)
)

// canvasEmailRecord 每个邮箱唯一的绑定及短时校验凭证。只保存摘要，同一事务消费令牌和更新账号。
type canvasEmailRecord struct {
	PointAudit
	Email      string `gorm:"size:128;uniqueIndex:uk_canvas_email_record_email"`
	UserID     int
	Purpose    string `gorm:"size:16"`
	Digest     string `gorm:"size:64"`
	ExpiresAt  int64
	SentAt     int64
	InviteCode string `gorm:"size:128"`
}

// TableName 对所有数据库使用统一表名。
func (canvasEmailRecord) TableName() string { return "canvas_email_record" }

// ValidCanvasEmail 只接受单个纯邮箱地址，拒绝显示名称、换行和超长输入。
func ValidCanvasEmail(email string) bool {
	addr, e := mail.ParseAddress(email)
	return e == nil && addr.Address == email && len(email) <= 128 && !strings.ContainsAny(email, "\r\n")
}

// lockCanvasEmail 先占用唯一键，再锁定邮箱绑定。历史账号也必须通过重复检查。
func lockCanvasEmail(tx *gorm.DB, email string) (canvasEmailRecord, error) {
	var row canvasEmailRecord
	if !ValidCanvasEmail(email) {
		return row, ErrPointInput
	}
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&canvasEmailRecord{PointAudit: pointAudit("system"), Email: email}).Error; err != nil {
		return row, err
	}
	err := lockForUpdate(tx).Where("email=?", email).First(&row).Error
	return row, err
}

// IssueCanvasCode 按邮箱和用途签发凭证，返回是否发信。注册区分占用和重发，重置不披露账号归属。
func IssueCanvasCode(ctx context.Context, email, purpose, code string) (bool, error) {
	send := false
	err := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		row, e := lockCanvasEmail(tx, email)
		if e != nil {
			return e
		}
		// 刚注册成功时仍在重发间隔内，优先告知邮箱已绑定。
		if purpose == "register" && row.UserID != 0 {
			return ErrCanvasEmailRegistered
		}
		now := tx.NowFunc().Unix()
		if row.Purpose == purpose && row.SentAt > now-60 {
			return ErrCanvasMailCooldown
		}
		var targets []User
		if e := tx.Where("LOWER(email)=?", email).Limit(2).Find(&targets).Error; e != nil {
			return e
		}
		switch purpose {
		case "register":
			if len(targets) > 0 {
				return ErrCanvasEmailRegistered
			}
		case "reset":
			if len(targets) != 1 || !targets[0].IsLocalAccount() || targets[0].Status != common.UserStatusEnabled {
				return nil
			}
			row.UserID = targets[0].Id
		default:
			return ErrPointInput
		}
		row.SentAt, row.ExpiresAt = now, now+int64(common.VerificationValidMinutes*60)
		row.Purpose, row.Digest = purpose, CompatDigest(email+"/"+purpose+"/"+code)
		send = true
		return tx.Save(&row).Error
	})
	return send, err
}

// CanvasRegistration 仅在验证码校验通过且用户落库时绑定邮箱。
type CanvasRegistration struct {
	Email      string
	Code       string
	InviteCode string
}

// verifyRegistration 持锁核对邮箱，禁止注册接口认领原站身份。
func (v CanvasRegistration) verifyRegistration(tx *gorm.DB, user *User) error {
	row, err := lockCanvasEmail(tx, v.Email)
	if err != nil {
		return err
	}
	if row.UserID != 0 || row.Purpose != "register" || row.ExpiresAt <= tx.NowFunc().Unix() || row.Digest != CompatDigest(v.Email+"/register/"+v.Code) {
		return ErrInvalidCredentials
	}
	var n int64
	if err = tx.Model(&User{}).Where("LOWER(email)=? AND id<>?", v.Email, user.Id).Count(&n).Error; err != nil {
		return err
	}
	if n != 0 {
		return ErrLocalUsernameUnavailable
	}
	row.UserID, row.Digest, row.InviteCode = user.Id, "", v.InviteCode
	return tx.Save(&row).Error
}

// ResetCanvasPassword 用一次性令牌重置单个已确认的本站账号，令牌清除与密码落库同时提交。
func ResetCanvasPassword(ctx context.Context, email, token string) (string, error) {
	if !ValidCanvasEmail(email) || len(token) < 24 || len(token) > 128 {
		return "", ErrPointInput
	}
	password := rand.Text()[:18]
	err := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		var row canvasEmailRecord
		if err := lockForUpdate(tx).Where("email=? AND purpose=? AND digest=? AND expires_at>?", email, "reset", CompatDigest(email+"/reset/"+token), tx.NowFunc().Unix()).First(&row).Error; err != nil {
			return ErrPointInput
		}
		var u User
		if err := lockForUpdate(tx).Where("id=? AND LOWER(email)=?", row.UserID, email).First(&u).Error; err != nil || !u.IsLocalAccount() || u.Status != common.UserStatusEnabled {
			return ErrPointInput
		}
		hash, e := localPasswordHash(password)
		if e != nil {
			return e
		}
		res := tx.Model(&row).Where("digest=?", row.Digest).Update("digest", "")
		if res.Error != nil || res.RowsAffected != 1 {
			return ErrPointConflict
		}
		if err := tx.Model(&u).Update("password", hash).Error; err != nil {
			return err
		}
		return auditOperation(tx, &u, "account.reset", fmt.Sprintf("user/%d", u.Id), "", fmt.Sprintf("reset:%d:%d", row.ID, row.SentAt), nil, struct {
			Changed bool `json:"password_changed"`
		}{true})
	})
	if err != nil {
		return "", err
	}
	return password, nil
}

// BindCanvasInvitation 沿用已有首登事实和签名校验。绑定失败不影响登录，也不授予任何权益。
func BindCanvasInvitation(ctx context.Context, u *User) {
	if u.Email == "" || !CanvasMembershipReady() {
		return
	}
	var row canvasEmailRecord
	if DB.WithContext(ctx).Where("email=? AND user_id=? AND invite_code<>''", NormalizeEmail(u.Email), u.Id).Limit(1).Find(&row).Error != nil || row.InviteCode == "" {
		return
	}
	if err := BindInvite(ctx, u.Id, row.InviteCode); err != nil {
		common.SysError(fmt.Sprintf("canvas invite user=%d error=%T", u.Id, err))
		if time.Now().Unix()-u.CreatedAt < 86400 {
			return
		}
	}
	DB.WithContext(ctx).Model(&row).Update("invite_code", "")
}
