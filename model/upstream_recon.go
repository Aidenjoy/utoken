package model

import (
	"fmt"

	"github.com/QuantumNous/new-api/dto"

	"gorm.io/gorm"
)

// 上游对账（运营工作台）本地数据源：按渠道 + 时间范围拉取消费日志行，
// 供 service 层按 request_id 与上游账单逐条匹配。口径与渠道账单中心一致
// （见 channel_billing.go 头注）：只计 consume 且非 task_settle、非 cache_hit 行。

// UpstreamReconLogRowCap 单次对账拉取的本地行数上限。逐条匹配必须把原始行
// 载入内存（不同于渠道账单的 SQL 侧聚合），超限报错提示缩小范围，不静默截断。
const UpstreamReconLogRowCap = 200000

// UpstreamReconLog 对账所需的本地日志列（other 携带上游计费快照与缓存 tokens）。
type UpstreamReconLog struct {
	Id                       int    `gorm:"column:id"`
	RequestId                string `gorm:"column:request_id"`
	CreatedAt                int64  `gorm:"column:created_at"`
	ModelName                string `gorm:"column:model_name"`
	PromptTokens             int    `gorm:"column:prompt_tokens"`
	CompletionTokens         int    `gorm:"column:completion_tokens"`
	UpstreamPromptTokens     int    `gorm:"column:upstream_prompt_tokens"`
	UpstreamCompletionTokens int    `gorm:"column:upstream_completion_tokens"`
	Other                    string `gorm:"column:other"`
}

// GetUpstreamReconLogs 按渠道 + 时间范围拉取对账行。channel_id 与 created_at
// 均有索引，不扫全表；request_id 为空的历史行无法参与匹配，单独计数返回。
// start/end 为秒级闭区间。
func GetUpstreamReconLogs(channelId int, start, end int64) (logs []UpstreamReconLog, noRIDRows int64, err error) {
	base := func() *gorm.DB {
		return LOG_DB.Model(&Log{}).
			Where("channel_id = ?", channelId).
			Where("type = ?", LogTypeConsume).
			Where("COALESCE(task_settle, "+commonFalseVal+") = "+commonFalseVal).
			Where("COALESCE(cache_hit, "+commonFalseVal+") = "+commonFalseVal).
			Where("created_at >= ?", start).
			Where("created_at <= ?", end)
	}
	if err = base().Where("request_id = ''").Count(&noRIDRows).Error; err != nil {
		return nil, 0, err
	}
	err = base().
		Select("id, request_id, created_at, model_name, prompt_tokens, completion_tokens, upstream_prompt_tokens, upstream_completion_tokens, other").
		Where("request_id != ''").
		Order("created_at asc, id asc").
		Limit(UpstreamReconLogRowCap + 1).
		Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	if len(logs) > UpstreamReconLogRowCap {
		return nil, 0, fmt.Errorf("本地日志行数超过上限 %d 行，请缩小时间范围后重试", UpstreamReconLogRowCap)
	}
	return logs, noRIDRows, nil
}

// GetUpstreamReconChannelOptions 渠道下拉选项（含已禁用渠道，历史对账仍可选到）。
func GetUpstreamReconChannelOptions() ([]dto.UpstreamReconChannelOption, error) {
	var rows []dto.UpstreamReconChannelOption
	err := DB.Table("channels").Select("id, name").Order("id asc").Limit(2000).Find(&rows).Error
	return rows, err
}
