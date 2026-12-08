package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/shopspring/decimal"
)

// 上游成本「重新计算」：按渠道当前进货折扣重算历史日志的上游实付快照
// （other.admin_info.upstream_paid_quota / upstream_discount），并同步任务
// 快照列与 quota_data 聚合列。只改上游成本口径，绝不触碰下游用户计费金额
// （quota/subscription_quota 等）与日志原始内容。
//
// 安全口径：
//   - 官方价基准取日志自带的 upstream_official_quota 快照（带符号，退款冲销
//     为负），无快照/官方价为 0 的行跳过，绝不凭空补记；
//   - 快照折扣显式 0（测试期免费）的行保持 0，不追溯计费；
//   - 渠道当前折扣缺失键或为 0（重新测试中）的模型跳过，不把历史商用成本清零；
//   - 每行从官方价基准重算（非增量叠加），天然幂等：重复执行结果一致。
//
// 限流：id 游标分批扫描 + 批间休眠 + 单次运行行数上限；超限返回 has_more 与
// 游标，由调用方续跑。同渠道并发重算拒绝（进程内守卫）。

const (
	upstreamRecalcBatchSize  = 250
	upstreamRecalcMaxRows    = 5000
	upstreamRecalcBatchPause = 100 * time.Millisecond
)

// UpstreamRecalcResult 一次重算运行的进度/结果反馈。
type UpstreamRecalcResult struct {
	Processed    int  `json:"processed"`     // 扫描的候选日志行数
	Updated      int  `json:"updated"`       // 上游快照有变化并写回的日志行数
	TasksUpdated int  `json:"tasks_updated"` // 同步修正的任务快照行数
	StatsUpdated int  `json:"stats_updated"` // 同步修正的 quota_data 聚合行数
	HasMore      bool `json:"has_more"`      // 触达单次上限，范围未扫完
	LastId       int  `json:"last_id"`       // 续跑游标（下次传入 after_id）
}

var upstreamRecalcRunning sync.Map

// RecalculateChannelUpstreamCost 重算渠道在 [startAt, endAt]（0=不限）内的
// 上游成本快照。afterId 为续跑游标（首次传 0）。
func RecalculateChannelUpstreamCost(channelId int, startAt, endAt int64, afterId int) (*UpstreamRecalcResult, error) {
	if channelId <= 0 {
		return nil, errors.New("channel_id 无效")
	}
	if startAt > 0 && endAt > 0 && endAt < startAt {
		return nil, errors.New("结束时间不能早于开始时间")
	}
	if _, loaded := upstreamRecalcRunning.LoadOrStore(channelId, struct{}{}); loaded {
		return nil, errors.New("该渠道已有重算进行中，请稍后再试")
	}
	defer upstreamRecalcRunning.Delete(channelId)

	discounts, err := model.GetChannelUpstreamDiscountsRaw(channelId)
	if err != nil {
		return nil, err
	}
	result := &UpstreamRecalcResult{LastId: afterId}
	if len(discounts) == 0 {
		return result, nil
	}

	type statKey struct {
		userID   int
		username string
		model    string
		hour     int64
		group    string
		tokenID  int
	}
	type taskUpdate struct {
		paid  int
		ratio float64
	}
	deltas := make(map[statKey]int)
	taskUpdates := make(map[string]taskUpdate)

	for {
		logs := make([]*model.Log, 0, upstreamRecalcBatchSize)
		tx := model.LOG_DB.Model(&model.Log{}).
			Where("channel_id = ? AND type IN (?, ?) AND id > ?", channelId, model.LogTypeConsume, model.LogTypeRefund, result.LastId).
			Where("other LIKE ?", `%"upstream_official_quota"%`)
		if startAt > 0 {
			tx = tx.Where("created_at >= ?", startAt)
		}
		if endAt > 0 {
			tx = tx.Where("created_at <= ?", endAt)
		}
		if err := tx.Order("id").Limit(upstreamRecalcBatchSize).Find(&logs).Error; err != nil {
			return nil, err
		}
		if len(logs) == 0 {
			break
		}
		for _, log := range logs {
			result.LastId = log.Id
			result.Processed++
			other := map[string]interface{}{}
			if err := common.UnmarshalJsonStr(log.Other, &other); err != nil {
				continue
			}
			adminInfo, _ := other["admin_info"].(map[string]interface{})
			if adminInfo == nil {
				continue
			}
			official, ok := upstreamRecalcQuotaValue(adminInfo, "upstream_official_quota")
			if !ok || official == 0 {
				continue
			}
			ratio, configured := discounts[log.ModelName]
			if !configured || ratio <= 0 {
				continue
			}
			oldRatio := upstreamRecalcRatioValue(adminInfo["upstream_discount"])
			if oldRatio == 0 {
				continue // 测试期 0 成本行永不追溯计费
			}
			oldPaid, _ := upstreamRecalcQuotaValue(adminInfo, "upstream_paid_quota")
			newPaid := common.QuotaFromDecimal(decimal.NewFromInt(int64(official)).Mul(decimal.NewFromFloat(ratio)))
			if newPaid == oldPaid && oldRatio == ratio {
				continue
			}
			adminInfo["upstream_paid_quota"] = newPaid
			adminInfo["upstream_discount"] = ratio
			data, err := common.Marshal(other)
			if err != nil {
				continue
			}
			if err := model.LOG_DB.Model(&model.Log{}).Where("id = ?", log.Id).
				Update("other", string(data)).Error; err != nil {
				return nil, fmt.Errorf("重算写回日志 %d 失败: %w", log.Id, err)
			}
			result.Updated++
			key := statKey{
				userID:   log.UserId,
				username: log.Username,
				model:    log.ModelName,
				hour:     log.CreatedAt - log.CreatedAt%3600,
				group:    log.Group,
				tokenID:  log.TokenId,
			}
			deltas[key] += newPaid - oldPaid
			// 任务快照以预扣消费行为准（差额结算行/退款冲销行不回写任务列）。
			if log.Type == model.LogTypeConsume && !log.TaskSettle {
				if taskID, _ := other["task_id"].(string); taskID != "" {
					taskUpdates[taskID] = taskUpdate{paid: newPaid, ratio: ratio}
				}
			}
		}
		if result.Processed >= upstreamRecalcMaxRows {
			var remaining []int
			tx := model.LOG_DB.Model(&model.Log{}).
				Where("channel_id = ? AND type IN (?, ?) AND id > ?", channelId, model.LogTypeConsume, model.LogTypeRefund, result.LastId).
				Where("other LIKE ?", `%"upstream_official_quota"%`)
			if startAt > 0 {
				tx = tx.Where("created_at >= ?", startAt)
			}
			if endAt > 0 {
				tx = tx.Where("created_at <= ?", endAt)
			}
			if err := tx.Order("id").Limit(1).Pluck("id", &remaining).Error; err != nil {
				return nil, err
			}
			result.HasMore = len(remaining) > 0
			break
		}
		if len(logs) < upstreamRecalcBatchSize {
			break
		}
		time.Sleep(upstreamRecalcBatchPause)
	}

	for key, delta := range deltas {
		updated, err := model.ApplyUpstreamPaidDelta(key.userID, key.username, key.model, key.hour, key.group, key.tokenID, channelId, delta)
		if err != nil {
			return nil, fmt.Errorf("重算同步聚合统计失败: %w", err)
		}
		result.StatsUpdated += updated
	}
	for taskID, update := range taskUpdates {
		updated, err := model.UpdateTaskUpstreamPaidByTaskID(taskID, update.paid, update.ratio)
		if err != nil {
			return nil, fmt.Errorf("重算同步任务快照失败: %w", err)
		}
		result.TasksUpdated += int(updated)
	}
	return result, nil
}

// upstreamRecalcQuotaValue 读取 admin_info 里的 quota 快照值（带符号）。
// live 路径为 int；JSON 反序列化回来可能是 float64/json.Number，统一走
// quota 数学 helper；键不存在返回 ok=false，绝不把缺失当 0。
func upstreamRecalcQuotaValue(adminInfo map[string]interface{}, key string) (int, bool) {
	switch v := adminInfo[key].(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return common.QuotaRound(v), true
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return common.QuotaRound(f), true
		}
	}
	return 0, false
}

// upstreamRecalcRatioValue 读取快照折扣 ratio；缺失/非法按 0（测试期口径，
// 调用方据此跳过，保守不改写）。
func upstreamRecalcRatioValue(raw interface{}) float64 {
	switch v := raw.(type) {
	case float64:
		return v
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f
		}
	case int:
		return float64(v)
	}
	return 0
}