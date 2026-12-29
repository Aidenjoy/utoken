package model

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// UsageCostQuery 按创作站请求号或原消费时间（Unix 秒）查询，账号和令牌只取自鉴权结果。
type UsageCostQuery struct {
	ClientRequestIDs []string `form:"client_request_id" binding:"max=100"`
	StartTimestamp   int64    `form:"start_timestamp" binding:"min=0,max=9999999999"`
	EndTimestamp     int64    `form:"end_timestamp" binding:"min=0,max=9999999999"`
	Page             int      `form:"p,default=1" binding:"min=1"`
	PageSize         int      `form:"page_size,default=20" binding:"min=1,max=100"`
}

// ValidUsageCostRequestID 只认创作站的 yh_ 加正整数，避免存入其他客户端的幂等键。
func ValidUsageCostRequestID(value string) bool {
	digits, ok := strings.CutPrefix(value, "yh_")
	if !ok || len(digits) > 19 {
		return false
	}
	id, err := strconv.ParseInt(digits, 10, 64)
	return err == nil && id > 0 && strconv.FormatInt(id, 10) == digits
}

// usageCostTokenAllowed 仅为显式授权的渠道令牌记录请求号和开放实收查询。
func usageCostTokenAllowed(tokenID int) bool {
	for _, value := range strings.Split(os.Getenv("USAGE_COST_TOKEN_IDS"), ",") {
		if tokenID > 0 && strings.TrimSpace(value) == strconv.Itoa(tokenID) {
			return true
		}
	}
	return false
}

// UsageCostToken 只读校验渠道 Key 和用户状态，额度耗尽仍可查询，密钥不进 SQL 日志。
func UsageCostToken(ctx context.Context, key string) (*Token, error) {
	var token Token
	err := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).
		Select("tokens.id, tokens.user_id, tokens."+commonKeyCol+", tokens.allow_ips").
		Joins("JOIN users ON users.id = tokens.user_id AND users.deleted_at IS NULL AND users.status = ?", common.UserStatusEnabled).
		Where("tokens."+commonKeyCol+" = ? AND tokens.status IN ?", key, []int{common.TokenStatusEnabled, common.TokenStatusExhausted}).
		Where("(tokens.expired_time = -1 OR tokens.expired_time > ?)", common.GetTimestamp()).
		Take(&token).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrDatabase
	}
	// 数据库比较可能忽略大小写，必须再核对完整密钥。
	if err != nil || token.Key != key || token.UserId <= 0 || !usageCostTokenAllowed(token.Id) {
		return nil, ErrTokenInvalid
	}
	token.Clean()
	return &token, nil
}

// ListUsageCosts 仅查该 Key 的原消费行，差额结算不重复列出，不关联其他账表。
func ListUsageCosts(ctx context.Context, token *Token, q UsageCostQuery) ([]Log, int64, error) {
	tx := LOG_DB.WithContext(ctx).Model(&Log{}).
		Where("user_id = ? AND token_id = ? AND type = ?", token.UserId, token.Id, LogTypeConsume)
	order := "created_at DESC, id DESC"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		// ClickHouse 日志表没有 task_settle 列，差额行在 other 中记录 actual_quota。
		tx = tx.Where("position(other, ?) = 0", `"actual_quota":`)
		order = clickHouseLogOrder("")
	} else {
		tx = tx.Where("(task_settle IS NULL OR task_settle = ?)", false)
	}
	if len(q.ClientRequestIDs) > 0 {
		tx = tx.Where("client_request_id IN ?", q.ClientRequestIDs)
	}
	if q.StartTimestamp > 0 {
		tx = tx.Where("created_at >= ?", q.StartTimestamp)
	}
	if q.EndTimestamp > 0 {
		tx = tx.Where("created_at <= ?", q.EndTimestamp)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []Log
	err := tx.Select("client_request_id", "request_id", "model_name", "created_at", "other").
		Order(order).Limit(q.PageSize).Offset((q.Page - 1) * q.PageSize).Find(&rows).Error
	return rows, total, err
}
