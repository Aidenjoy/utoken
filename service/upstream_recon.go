package service

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

// 上游对账（运营工作台）：上传上游账单按 request_id 与本地消费日志逐条匹配。
//
// 本地口径与渠道账单中心一致（model/channel_billing.go 头注）：
//   - 只计 consume 且非 task_settle、非 cache_hit 行；
//   - tokens 用上游真实值（upstream 列优先，为 0 回退计费列）；
//   - 缓存命中 = other.cache_tokens；缓存创建 = other.cache_write_tokens
//     （归一化总量），缺失时回退 max(cache_creation_tokens, 5m+1h)；
//   - 费用 = other.admin_info.upstream_paid_quota 快照 × 展示货币汇率，
//     换算与账单中心/日志展示一致：quota / QuotaPerUnit × GetUsdToCurrencyRate。
//
// 比对规则：token 四项必须完全相等；模型名忽略大小写相等（映射渠道取
// other.upstream_model_name）；时间差绝对值 ≤ 分钟容差（默认 ±2 分钟，本地时区）；
// 费用差绝对值 ≤ 金额容差（默认 0.0001）。本地无上游成本快照（测试渠道/未配置
// 折扣，paid 缺失或为 0）时注明「本地无上游成本」，上游确有金额才单列异常。

// UpstreamReconOptions 对账容差参数。
type UpstreamReconOptions struct {
	TimeToleranceMinutes int
	CostTolerance        float64
}

// 默认容差：时间 ±2 分钟、金额 0.0001（展示货币）。
const (
	UpstreamReconDefaultTimeToleranceMinutes = 2
	UpstreamReconDefaultCostTolerance        = 0.0001
	UpstreamReconMaxTimeToleranceMinutes     = 1440
	UpstreamReconMaxCostTolerance            = 100.0
)

// Normalize 补默认值并收敛到合法范围（非法值由 controller 先行拒绝）。
func (o UpstreamReconOptions) Normalize() UpstreamReconOptions {
	if o.TimeToleranceMinutes <= 0 {
		o.TimeToleranceMinutes = UpstreamReconDefaultTimeToleranceMinutes
	}
	if o.TimeToleranceMinutes > UpstreamReconMaxTimeToleranceMinutes {
		o.TimeToleranceMinutes = UpstreamReconMaxTimeToleranceMinutes
	}
	if o.CostTolerance <= 0 {
		o.CostTolerance = UpstreamReconDefaultCostTolerance
	}
	if o.CostTolerance > UpstreamReconMaxCostTolerance {
		o.CostTolerance = UpstreamReconMaxCostTolerance
	}
	return o
}

// UpstreamReconRow 上游账单一行有效数据（解析层产出）。
type UpstreamReconRow struct {
	RowNum              int // 数据行号（不含表头，从 1 起）
	RequestID           string
	Time                int64 // 秒级时间戳，按本地时区解析
	Model               string
	InputTokens         int
	OutputTokens        int
	CacheHitTokens      int
	CacheCreationTokens int
	Cost                float64
}

// UpstreamReconParsedFile 文件解析结果：有效行 + 无效行问题清单。
type UpstreamReconParsedFile struct {
	Rows         []UpstreamReconRow
	Issues       []dto.UpstreamReconFileIssue
	InvalidCount int
}

// upstreamReconLocal 本地日志行的对账口径字段（other 解析一次）。
type upstreamReconLocal struct {
	log        model.UpstreamReconLog
	model      string
	prompt     int
	completion int
	cacheHit   int
	cacheWrite int
	paidQuota  int
	costKnown  bool
	amount     float64
}

// upstreamReconQuotaPerUnitAmount 配额→展示货币金额，与 controller/billing.go
// 及 logger.FormatQuota 同口径：quota / QuotaPerUnit = USD，再乘展示货币汇率。
func upstreamReconQuotaPerUnitAmount(quota int, rate float64) float64 {
	return float64(quota) / common.QuotaPerUnit * rate
}

// reconOtherInt 读取 other JSON 里的整数字段（兼容 float64/json.Number/int）。
func reconOtherInt(other map[string]interface{}, key string) int {
	switch v := other[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return 0
		}
		return int(f)
	}
	return 0
}

func buildUpstreamReconLocal(log model.UpstreamReconLog, rate float64) upstreamReconLocal {
	l := upstreamReconLocal{log: log, model: log.ModelName}
	l.prompt, l.completion = log.PromptTokens, log.CompletionTokens
	if log.UpstreamPromptTokens > 0 {
		l.prompt = log.UpstreamPromptTokens
	}
	if log.UpstreamCompletionTokens > 0 {
		l.completion = log.UpstreamCompletionTokens
	}
	other := map[string]interface{}{}
	if strings.TrimSpace(log.Other) != "" {
		_ = common.UnmarshalJsonStr(log.Other, &other)
	}
	if mapped, _ := other["is_model_mapped"].(bool); mapped {
		if name, _ := other["upstream_model_name"].(string); name != "" {
			l.model = name
		}
	}
	l.cacheHit = reconOtherInt(other, "cache_tokens")
	l.cacheWrite = reconOtherInt(other, "cache_write_tokens")
	if l.cacheWrite == 0 {
		// 与 service/text_quota.go cacheWriteTokensTotal 同规则：
		// cache_creation_tokens 为总量，5m/1h 为拆分，取较大者避免双计。
		creation := reconOtherInt(other, "cache_creation_tokens")
		split := reconOtherInt(other, "cache_creation_tokens_5m") + reconOtherInt(other, "cache_creation_tokens_1h")
		l.cacheWrite = max(creation, split)
	}
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	if adminInfo != nil {
		if v, ok := adminInfo["upstream_paid_quota"]; ok {
			paid := 0
			switch n := v.(type) {
			case int:
				paid = n
			case int64:
				paid = int(n)
			case float64:
				paid = common.QuotaRound(n)
			case json.Number:
				if f, err := n.Float64(); err == nil {
					paid = common.QuotaRound(f)
				}
			}
			l.paidQuota = paid
			// 测试渠道/未配置折扣：快照缺失或为 0 都视为「本地无上游成本」。
			l.costKnown = paid != 0
			l.amount = upstreamReconQuotaPerUnitAmount(paid, rate)
		}
	}
	return l
}

// RunUpstreamRecon 执行对账：拉取本地行、按 request_id 匹配、产出汇总与全量明细。
// 本地拉取窗口向两侧扩展时间容差，避免边界请求因容差落在范围外被误判「上游有本地无」；
// 「本地有上游无」只统计严格落在 [start, end] 内的未匹配行。
func RunUpstreamRecon(channelId int, start, end int64, opts UpstreamReconOptions, parsed *UpstreamReconParsedFile) (*dto.UpstreamReconResult, error) {
	opts = opts.Normalize()
	rate := operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)
	tolSec := int64(opts.TimeToleranceMinutes) * 60
	logs, noRIDRows, err := model.GetUpstreamReconLogs(channelId, start-tolSec, end+tolSec)
	if err != nil {
		return nil, err
	}
	names, err := model.GetChannelNamesByIds([]int{channelId})
	if err != nil {
		return nil, err
	}
	channelName := names[channelId]
	if channelName == "" {
		channelName = fmt.Sprintf("#%d", channelId)
	}

	locals := make([]upstreamReconLocal, len(logs))
	localByRID := make(map[string][]int, len(logs))
	for i, log := range logs {
		locals[i] = buildUpstreamReconLocal(log, rate)
		localByRID[log.RequestId] = append(localByRID[log.RequestId], i)
	}

	summary := dto.UpstreamReconSummary{
		ChannelID:            channelId,
		ChannelName:          channelName,
		Start:                start,
		End:                  end,
		TimeToleranceMinutes: opts.TimeToleranceMinutes,
		CostTolerance:        opts.CostTolerance,
		CurrencyRate:         rate,
		QuotaPerUnit:         common.QuotaPerUnit,
		UploadRows:           len(parsed.Rows),
		InvalidRows:          parsed.InvalidCount,
		LocalRows:            len(logs),
		LocalNoRIDRows:       int(noRIDRows),
		IssueCounts:          map[string]int{},
	}
	details := make([]dto.UpstreamReconDetail, 0, len(parsed.Rows)+len(logs))
	uploadedRID := make(map[string]bool, len(parsed.Rows))
	for _, row := range parsed.Rows {
		uploadedRID[row.RequestID] = true
		summary.UpstreamCostTotal += row.Cost
		detail := matchUpstreamReconRow(row, locals, localByRID[row.RequestID], opts, &summary)
		details = append(details, detail)
	}

	// 本地有上游无：严格范围内、request_id 未出现在账单中的本地行。
	for i, log := range logs {
		if log.CreatedAt < start || log.CreatedAt > end || uploadedRID[log.RequestId] {
			continue
		}
		summary.LocalOnlyRows++
		summary.IssueCounts[dto.UpstreamReconIssueLocalOnly]++
		details = append(details, dto.UpstreamReconDetail{
			RequestID: log.RequestId,
			Source:    "local",
			Status:    "anomaly",
			Issues:    []string{dto.UpstreamReconIssueLocalOnly},
			Local:     upstreamReconLocalSide(locals[i]),
		})
	}

	return &dto.UpstreamReconResult{
		Summary:    summary,
		Details:    details,
		FileIssues: parsed.Issues,
	}, nil
}

func upstreamReconLocalSide(l upstreamReconLocal) *dto.UpstreamReconSide {
	return &dto.UpstreamReconSide{
		Time:                l.log.CreatedAt,
		Model:               l.model,
		InputTokens:         l.prompt,
		OutputTokens:        l.completion,
		CacheHitTokens:      l.cacheHit,
		CacheCreationTokens: l.cacheWrite,
		Cost:                l.amount,
		CostKnown:           l.costKnown,
		PaidQuota:           l.paidQuota,
	}
}

func matchUpstreamReconRow(row UpstreamReconRow, locals []upstreamReconLocal, indexes []int, opts UpstreamReconOptions, summary *dto.UpstreamReconSummary) dto.UpstreamReconDetail {
	upstreamSide := &dto.UpstreamReconSide{
		Time:                row.Time,
		Model:               row.Model,
		InputTokens:         row.InputTokens,
		OutputTokens:        row.OutputTokens,
		CacheHitTokens:      row.CacheHitTokens,
		CacheCreationTokens: row.CacheCreationTokens,
		Cost:                row.Cost,
		CostKnown:           true,
	}
	detail := dto.UpstreamReconDetail{
		RequestID: row.RequestID,
		Source:    "upstream",
		Upstream:  upstreamSide,
	}
	if len(indexes) == 0 {
		detail.Status = "anomaly"
		detail.Issues = []string{dto.UpstreamReconIssueUpstreamOnly}
		summary.IssueCounts[dto.UpstreamReconIssueUpstreamOnly]++
		return detail
	}

	summary.MatchedRows++
	// 同一 request_id 本地多行（异常数据）：取最早一行比对并显式标注。
	l := locals[indexes[0]]
	detail.Local = upstreamReconLocalSide(l)
	var issues []string
	var notes []string
	if len(indexes) > 1 {
		issues = append(issues, dto.UpstreamReconIssueDuplicateLocal)
		notes = append(notes, fmt.Sprintf("本地同一 request_id 有 %d 行，取最早一行比对", len(indexes)))
	}

	if !strings.EqualFold(strings.TrimSpace(row.Model), strings.TrimSpace(l.model)) {
		issues = append(issues, dto.UpstreamReconIssueModelMismatch)
	}

	var tokenDiffs []string
	if row.InputTokens != l.prompt {
		tokenDiffs = append(tokenDiffs, fmt.Sprintf("输入token：上游 %d / 本地 %d", row.InputTokens, l.prompt))
	}
	if row.OutputTokens != l.completion {
		tokenDiffs = append(tokenDiffs, fmt.Sprintf("输出token：上游 %d / 本地 %d", row.OutputTokens, l.completion))
	}
	if row.CacheHitTokens != l.cacheHit {
		tokenDiffs = append(tokenDiffs, fmt.Sprintf("缓存命中token：上游 %d / 本地 %d", row.CacheHitTokens, l.cacheHit))
	}
	if row.CacheCreationTokens != l.cacheWrite {
		tokenDiffs = append(tokenDiffs, fmt.Sprintf("缓存创建token：上游 %d / 本地 %d", row.CacheCreationTokens, l.cacheWrite))
	}
	if len(tokenDiffs) > 0 {
		issues = append(issues, dto.UpstreamReconIssueTokenMismatch)
		notes = append(notes, strings.Join(tokenDiffs, "；"))
	}

	timeDiff := row.Time - l.log.CreatedAt
	detail.TimeDiffSeconds = timeDiff
	detail.TimeDiffKnown = true
	if abs64(timeDiff) > int64(opts.TimeToleranceMinutes)*60 {
		issues = append(issues, dto.UpstreamReconIssueTimeMismatch)
	}

	if !l.costKnown {
		summary.NoLocalCostRows++
		notes = append(notes, "本地无上游成本")
		if row.Cost > 0 {
			issues = append(issues, dto.UpstreamReconIssueNoLocalCost)
		}
	} else {
		summary.LocalCostTotal += l.amount
		diff := row.Cost - l.amount
		detail.CostDiff = diff
		detail.CostDiffKnown = true
		summary.CostDiffTotal += diff
		if math.Abs(diff) > opts.CostTolerance {
			issues = append(issues, dto.UpstreamReconIssueCostMismatch)
		}
	}

	detail.Issues = issues
	detail.Note = strings.Join(notes, "；")
	if len(issues) == 0 {
		detail.Status = "ok"
		summary.OKRows++
	} else {
		detail.Status = "anomaly"
		summary.AnomalyRows++
		for _, issue := range issues {
			summary.IssueCounts[issue]++
		}
	}
	return detail
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
