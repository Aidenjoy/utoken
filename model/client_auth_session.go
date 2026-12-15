package model

import (
	"context"
	"crypto/hmac"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// ClientIdentity 仅用于服务端鉴权上下文。对外只返回其中的 ClientUser。
type ClientIdentity struct {
	ClientUser
	GrantID     int64  `json:"-"`
	ExpiresAt   int64  `json:"-"`
	LastUsedAt  int64  `json:"-"`
	TokenDigest string `json:"-"`
}

// CanvasCookie 签发只可在画布路由使用的短期凭证，不创建可访问运营后台的 Web Session。
func (a ClientIdentity) CanvasCookie() (string, int) {
	now := time.Now().Unix()
	end := min(now+900, a.ExpiresAt)
	payload := fmt.Sprintf("%d.%d", a.GrantID, end)
	return payload + "." + accountDigest("desktop-cookie", payload, a.TokenDigest), int(end - now)
}

// AuthenticateClient 由 Bearer 或画布专用 Cookie 解析真实身份，同时校验开关、账户、授权及来源会话。
func AuthenticateClient(ctx context.Context, credential string, cookie bool) (ClientIdentity, error) {
	var who ClientIdentity
	now := time.Now().Unix()
	db := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	q := db.Table("client_auth_record AS g").Select("g.id AS grant_id,g.expires_at,g.token_digest,g.last_used_at,u.id,u.username,u.display_name").
		Joins("JOIN users AS u ON u.id=g.user_id AND u.status=? AND u.deleted_at IS NULL", common.UserStatusEnabled).
		Joins("JOIN client_auth_config AS p ON p.client_id=g.client_id AND p.revision=g.revision AND p.is_enabled=?", true).
		Joins("JOIN account_session_info AS s ON s.id=g.account_session_id AND s.user_id=g.user_id AND s.is_revoked=? AND s.expires>?", false, now).
		Where("g.client_id=? AND g.status=? AND g.expires_at>? AND g.deleted=0", DesktopClientID, "active", now)
	// 步骤1：专用 Cookie 和 Bearer 使用不同的证明，禁止凭请求中的用户编号授权。
	if cookie {
		parts := strings.Split(credential, ".")
		if len(parts) != 3 || len(parts[2]) != 64 {
			return who, ErrInvalidCredentials
		}
		id, err := strconv.ParseInt(parts[0], 10, 64)
		end, expiryErr := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || expiryErr != nil || id <= 0 || end <= now || q.Where("g.id=?", id).Take(&who).Error != nil {
			return ClientIdentity{}, ErrInvalidCredentials
		}
		expected := accountDigest("desktop-cookie", parts[0]+"."+parts[1], who.TokenDigest)
		if !hmac.Equal([]byte(expected), []byte(parts[2])) {
			return ClientIdentity{}, ErrInvalidCredentials
		}
	} else {
		if len(credential) != 43 || q.Where("g.token_digest=?", accountDigest("desktop-token", credential)).Take(&who).Error != nil {
			return ClientIdentity{}, ErrInvalidCredentials
		}
	}
	// 步骤2：每个授权每分钟最多写一次使用时间，仅用作客户端活跃统计，禁止触发奖励。
	if now-who.LastUsedAt >= 60 {
		if err := db.Model(&ClientGrant{}).Where("id=? AND status=? AND last_used_at<?", who.GrantID, "active", now-59).UpdateColumn("last_used_at", now).Error; err != nil {
			common.SysError(fmt.Sprintf("desktop activity timestamp unavailable grant=%d", who.GrantID))
		}
	}
	return who, nil
}

// ClientMembership 仅包含本期展示和创作相关权益，不返回支付、采购或内部配置。
type ClientMembership struct {
	Active     bool     `json:"active"`
	Level      string   `json:"level"`
	Badge      string   `json:"badge"`
	ExpiresAt  int64    `json:"expires_at"`
	Rate       int      `json:"rate"`
	Jobs       int      `json:"jobs"`
	Models     []string `json:"models"`
	Activities []string `json:"activities"`
}

// CurrentClientMembership 按本地用户读取当前会员快照，不消费权益，也不提前使用续费期。
func CurrentClientMembership(ctx context.Context, uid int) (ClientMembership, error) {
	m, err := memberAt(DB.WithContext(ctx), uid, time.Now().Unix())
	if err != nil {
		return ClientMembership{}, err
	}
	r := m.Terms.Data
	return ClientMembership{Active: m.ID > 0, Level: m.Level, Badge: r.Badge, ExpiresAt: m.End, Rate: r.Rate, Jobs: r.Jobs, Models: r.Models, Activities: r.Activities}, nil
}

// ClientCommand 管理动作必须带版本、原因与确认，个人撤销只接受授权 ID。
type ClientCommand struct {
	ID                int64 `json:",string"`
	Enabled, Confirm  bool
	Hours             int
	Revision          int64
	Reason, RequestID string
}

// ManageClient 仅允许超级管理员变更策略或强制撤销，个人和令牌持有人只能撤销本人授权。
func ManageClient(ctx context.Context, uid int, action string, in ClientCommand) error {
	return clientAuthTx(ctx, func(tx *gorm.DB, p ClientPolicy) error {
		admin := &User{Id: uid}
		if action != "disconnect" {
			if !in.Confirm || strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 || !codePattern.MatchString(in.RequestID) || in.Revision != p.Revision || operationActor(tx, admin, common.RoleRootUser) != nil {
				return ErrOperation
			}
		}
		if action == "policy" {
			if in.Hours < 1 || in.Hours > 24 || in.Enabled == p.Enabled && p.Hours == in.Hours {
				return ErrOperation
			}
			next := p
			next.Enabled, next.Hours, next.Revision, next.UpdateBy = in.Enabled, in.Hours, p.Revision+1, strconv.Itoa(uid)
			update := tx.Model(&ClientPolicy{}).Where("id=? AND revision=?", p.ID, p.Revision).Select("is_enabled", "hours", "revision", "update_by", "update_time").Updates(&next)
			if update.Error != nil || update.RowsAffected != 1 {
				return ErrOperation
			}
			return auditOperation(tx, admin, "desktop_policy", p.ClientID, in.Reason, in.RequestID, p, next)
		}
		if in.ID <= 0 || action != "disconnect" && action != "revoke" {
			return ErrOperation
		}
		var g ClientGrant
		q := lockForUpdate(tx).Where("client_id=?", p.ClientID)
		if action == "disconnect" {
			q = q.Where("user_id=?", uid)
		}
		if err := q.First(&g, in.ID).Error; err != nil {
			return ErrOperation
		}
		if g.Status == "revoked" {
			return nil
		}
		before := g.Status
		g.Status = "revoked"
		if err := tx.Model(&g).Updates(map[string]any{"status": g.Status, "update_by": strconv.Itoa(uid)}).Error; err != nil {
			return err
		}
		if err := auditClientGrant(tx, g, uid); err != nil {
			return err
		}
		if action == "revoke" {
			return auditOperation(tx, admin, "desktop_revoke", fmt.Sprint("client/", g.ID), in.Reason, in.RequestID, before, g.Status)
		}
		return nil
	})
}

// ClientGrantView 显示授权所属用户和派生状态，不包含可重放材料。
type ClientGrantView struct {
	ID                                  int64 `json:",string"`
	UserID                              int
	Username, ClientID, Status          string
	AuthorizedAt, LastUsedAt, ExpiresAt int64
	Revision, SessionExpires            int64 `json:"-"`
	Revoked                             bool  `json:"-"`
	UserStatus                          int   `json:"-"`
}

// ClientUsage 统计指定滚动窗口的首次换票与使用人数，按本地用户去重。
type ClientUsage struct {
	Days                         int
	Users, NewUsers, ActiveUsers int64
}

// ClientGrantList 同时用于个人设备与管理端查询，统计只提供给管理端。
type ClientGrantList struct {
	Policy ClientPolicy
	Rows   []ClientGrantView
	Total  int64
	Usage  *ClientUsage `json:",omitempty"`
}

// ClientGrants 查询已授权设备及真实用户统计，个人入口强制附加本人过滤。过期状态按访问时刻推导。
func ClientGrants(ctx context.Context, uid, page, days int, management bool) (ClientGrantList, error) {
	var result ClientGrantList
	if uid < 0 || !management && uid == 0 || page < 1 || page > 100000 || days != 1 && days != 7 && days != 30 {
		return result, ErrOperation
	}
	db := DB.WithContext(ctx)
	now := time.Now().Unix()
	if err := db.Where("client_id=?", DesktopClientID).First(&result.Policy).Error; err != nil {
		return result, err
	}
	q := db.Table("client_auth_record AS g").Joins("JOIN users AS u ON u.id=g.user_id AND u.deleted_at IS NULL").
		Joins("JOIN account_session_info AS s ON s.id=g.account_session_id AND s.user_id=g.user_id").Where("g.client_id=? AND g.deleted=0", DesktopClientID)
	if uid > 0 {
		q = q.Where("g.user_id=?", uid)
	}
	if err := q.Count(&result.Total).Error; err != nil {
		return result, err
	}
	err := q.Select("g.id,g.user_id,g.client_id,g.status,g.revision,g.authorized_at,g.last_used_at,g.expires_at,u.username,u.status AS user_status,s.expires AS session_expires,s.is_revoked AS revoked").Order("g.id DESC").Limit(20).Offset((page - 1) * 20).Find(&result.Rows).Error
	if err != nil {
		return result, err
	}
	for i := range result.Rows {
		row := &result.Rows[i]
		if row.Status == "revoked" {
			continue
		}
		if row.ExpiresAt <= now || row.SessionExpires <= now {
			row.Status = "expired"
		} else if row.Revoked || row.UserStatus != common.UserStatusEnabled || !result.Policy.Enabled || row.Revision != result.Policy.Revision {
			row.Status = "revoked"
		}
	}
	if !management {
		return result, nil
	}
	usage := &ClientUsage{Days: days}
	start := now - int64(days)*86400
	users := db.Model(&ClientGrant{}).Where("client_id=? AND authorized_at>0 AND deleted=0", DesktopClientID).Session(&gorm.Session{})
	if err := users.Distinct("user_id").Count(&usage.Users).Error; err != nil {
		return result, err
	}
	prior := users.Select("user_id").Where("authorized_at<?", start)
	if err := users.Where("authorized_at>=? AND user_id NOT IN (?)", start, prior).Distinct("user_id").Count(&usage.NewUsers).Error; err != nil {
		return result, err
	}
	if err := users.Where("last_used_at>=?", start).Distinct("user_id").Count(&usage.ActiveUsers).Error; err != nil {
		return result, err
	}
	result.Usage = usage
	return result, nil
}
