package model

import (
	"context"
	"errors"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// UsageCostToken 直接核对完整密钥和有效账号，只返回对账所需的归属及 IP 限制。额度耗尽仍可只读查询。
func UsageCostToken(ctx context.Context, key string) (*Token, error) {
	var token Token
	err := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Model(&Token{}).
		Select("tokens.id, tokens.user_id, tokens."+commonKeyCol+", tokens.allow_ips").
		Joins("JOIN users ON users.id = tokens.user_id AND users.deleted_at IS NULL AND users.status = ?", common.UserStatusEnabled).
		Where("tokens."+commonKeyCol+" = ? AND tokens.status IN ?", key, []int{common.TokenStatusEnabled, common.TokenStatusExhausted}).
		Where("(tokens.expired_time = -1 OR tokens.expired_time > ?)", common.GetTimestamp()).
		Take(&token).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrTokenInvalid
	}
	if err != nil {
		return nil, ErrDatabase
	}
	// 数据库排序规则可能忽略大小写，必须再比对一次原值。
	if token.Id <= 0 || token.UserId <= 0 || token.Key != key {
		return nil, ErrTokenInvalid
	}
	token.Clean()
	return &token, nil
}
