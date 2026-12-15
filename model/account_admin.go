package model

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// AccountChange 承载登录策略、目标用户或会话及确认信息，操作者身份由服务端会话提供。
type AccountChange struct {
	AccountPolicy
	UserID            int
	SessionID         int64 `json:",string"`
	Reason, RequestID string
	Confirm           bool
}

// ChangeAccount 依据 action 复核本人或超级管理员权限，同一事务应用策略、账户状态或会话变更并记录审计。
func ChangeAccount(ctx context.Context, actor *User, action string, in AccountChange, mailReady bool) error {
	return accountTx(ctx, func(tx *gorm.DB, p AccountPolicy) error {
		self := action == "self"
		if self {
			in.UserID = actor.Id
			if in.SessionID <= 0 {
				return ErrOperation
			}
		} else {
			if operationActor(tx, actor, common.RoleRootUser) != nil || !in.Confirm || strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 || len(in.RequestID) > 128 || in.RequestID == "" {
				return ErrOperation
			}
		}
		if action == "policy" {
			next := in.AccountPolicy
			if next.Revision != p.Revision || !next.Local && !next.Legacy || next.Register && (!next.Local || !mailReady || strings.TrimSpace(next.Terms) == "" || strings.TrimSpace(next.Privacy) == "") || next.Attempts < 1 || next.Attempts > 10 || next.TTL < 60 || next.TTL > 1800 || next.Rate < 1 || next.Rate > 60 || len(next.Terms) > 8192 || len(next.Privacy) > 8192 {
				return ErrOperation
			}
			if next.Welcome != "" {
				id, err := strconv.ParseInt(next.Welcome, 10, 64)
				var a Activity
				if err != nil || id <= 0 || fmt.Sprint(id) != next.Welcome || tx.First(&a, id).Error != nil || a.Rule.Data.Kind != "welcome" || a.Status != "published" {
					return ErrOperation
				}
			}
			if !next.Legacy || !next.Local {
				linked := tx.Model(&UtokenBinding{}).Select("local_user_id").Where("utoken_user_id>0")
				local := tx.Model(&AccountCredential{}).Select("user_id")
				administrators := tx.Model(&User{}).Where("status=? AND role IN ?", common.UserStatusEnabled, []int{common.RoleAdminUser, common.RoleRootUser})
				// 空库初始化的 root 没有任何登录身份。仅排除未使用、未绑定的占位记录，
				// 当前操作者和已绑定任一登录方式的管理员始终需要验证备用凭证。
				administrators = administrators.Where(
					"id=? OR role<>? OR username<>? OR COALESCE(last_login_at,0)<>0 OR id IN (?) OR id IN (?)",
					actor.Id, common.RoleRootUser, "root", linked, local)
				if !next.Local {
					// 原站绑定存在时仍需检查系统级开关及地址，避免关闭唯一可用的登录路径。
					if _, err := common.UtokenLoginEndpoint(); !common.PasswordLoginEnabled || err != nil {
						return ErrOperation
					}
					var missing int64
					if administrators.Where("id NOT IN (?)", linked).Count(&missing).Error != nil || missing != 0 {
						return ErrOperation
					}
				} else {
					// 单纯的非空值无法证明密码哈希可解析。仅批量检查已启用管理用户，不读取普通用户密码。
					var credentials []AccountCredential
					var total int64
					if err := administrators.Count(&total).Error; err != nil {
						return err
					}
					if err := tx.Select("password_hash").Where("user_id IN (?) AND login_name<>? AND email<>?", administrators.Select("id"), "", "").Find(&credentials).Error; err != nil {
						return err
					}
					if int64(len(credentials)) != total {
						return ErrOperation
					}
					for _, cred := range credentials {
						if _, err := bcrypt.Cost([]byte(cred.PasswordHash)); err != nil || len(cred.PasswordHash) != 60 {
							return ErrOperation
						}
					}
				}
			}
			next.PointAudit = p.PointAudit
			next.Scope = p.Scope
			next.Revision++
			next.UpdateBy = strconv.Itoa(actor.Id)
			// 只允许更新已锁定的策略，显式写入 false，避免 Save 在未命中时创建记录。
			updated := tx.Model(&AccountPolicy{}).Where("id=? AND scope=? AND revision=?", p.ID, p.Scope, p.Revision).Select("*").Omit("id", "scope", "create_time", "create_by", "deleted").Updates(&next)
			if updated.Error != nil {
				return updated.Error
			}
			if updated.RowsAffected != 1 {
				return ErrOperation
			}
			return auditOperation(tx, actor, "account.policy", "account", in.Reason, in.RequestID, p, next)
		}
		var u User
		if in.UserID <= 0 || lockForUpdate(tx).First(&u, in.UserID).Error != nil || !self && u.Role >= actor.Role {
			return ErrOperation
		}
		before := u.Status
		switch action {
		case "disable", "enable":
			u.Status = 2
			if action == "enable" {
				u.Status = 1
			}
			if err := tx.Model(&u).Update("status", u.Status).Error; err != nil {
				return err
			}
		case "revoke", "self":
		default:
			return ErrOperation
		}
		q := tx.Model(&AccountSession{}).Where("user_id=?", u.Id)
		if in.SessionID > 0 && (self || action == "revoke") {
			q = q.Where("id=?", in.SessionID)
		}
		result := q.Update("is_revoked", true)
		if result.Error != nil {
			return result.Error
		}
		if in.SessionID > 0 && result.RowsAffected == 0 {
			return ErrOperation
		}
		if err := tx.Create(&AccountLog{PointAudit: pointAudit(strconv.Itoa(actor.Id)), Action: action, UserID: u.Id, Success: true}).Error; err != nil || self {
			return err
		}
		return auditOperation(tx, actor, "account."+action, fmt.Sprintf("user/%d", u.Id), in.Reason, in.RequestID, before, u.Status)
	})
}

// AccountView 仅向已授权查询者展示登录方式、验证状态、设备和安全事件，不暴露密码、邮箱或令牌。
type AccountView struct {
	UserID, Status          int
	Username                string
	Local, Legacy, Verified bool
	Sessions                []AccountSession
	Events                  []AccountLog
}

// LookupAccount 按本地用户 ID 读取登录方式，并分别返回最近 50 个未过期会话和安全事件。
func LookupAccount(ctx context.Context, uid int) (AccountView, error) {
	db := DB.WithContext(ctx)
	var u User
	var n int64
	var result AccountView
	if uid <= 0 || db.First(&u, uid).Error != nil {
		return result, ErrOperation
	}
	result.UserID, result.Status, result.Username = uid, u.Status, u.Username
	if err := db.Model(&AccountCredential{}).Where("user_id=?", uid).Count(&n).Error; err != nil {
		return result, err
	}
	result.Local, result.Verified = n > 0, n > 0
	if err := db.Model(&UtokenBinding{}).Where("local_user_id=?", uid).Count(&n).Error; err != nil {
		return result, err
	}
	result.Legacy = n > 0
	if err := db.Where("user_id=? AND is_revoked=? AND expires>?", uid, false, time.Now().Unix()).Order("id DESC").Limit(50).Find(&result.Sessions).Error; err != nil {
		return result, err
	}
	return result, db.Where("user_id=?", uid).Order("id DESC").Limit(50).Find(&result.Events).Error
}
