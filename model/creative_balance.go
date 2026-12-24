package model

import (
	"context"
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// CreativeWalletQuota 仅按本人有效的创作通用 Key 读取用户编号和钱包额度，不写令牌状态或缓存。
func CreativeWalletQuota(ctx context.Context, key string) (int, int, error) {
	// 步骤1。同一次查询核对账号和密钥，避免从缓存读取已撤销的密钥或过期余额。
	var wallet struct {
		UserID   int
		Quota    int
		Key      string
		Name     string
		AllowIps string
	}
	err := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Model(&Token{}).
		Select("tokens.user_id, users.quota, tokens."+commonKeyCol+", tokens.name, tokens.allow_ips").
		Joins("JOIN users ON users.id = tokens.user_id AND users.deleted_at IS NULL AND users.status = ?", common.UserStatusEnabled).
		Where("tokens."+commonKeyCol+" = ? AND tokens.status = ? AND tokens.key_type = ?", key, common.TokenStatusEnabled, "").
		Where("tokens.model_limits_enabled = ? AND (tokens.unlimited_quota = ? OR tokens.remain_quota > 0)", false, true).
		Where("tokens.expired_time = -1 OR tokens.expired_time > ?", common.GetTimestamp()).
		Take(&wallet).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, 0, ErrTokenInvalid
	}
	if err != nil {
		return 0, 0, ErrDatabase
	}
	// 步骤2。数据库排序规则可能忽略大小写。严格匹配原值，不放行分项或受限凭据。
	if wallet.UserID <= 0 || wallet.Key != key || wallet.Name != "PLAVO Creative" || strings.TrimSpace(wallet.AllowIps) != "" {
		return 0, 0, ErrTokenInvalid
	}
	return wallet.UserID, wallet.Quota, nil
}
