package dto

// 上游对账（运营工作台）：上传上游账单按 request_id 与本地消费日志逐条比对。
// 本地口径与渠道账单中心一致：consume 且非 task_settle、非 cache_hit 行；
// tokens 用上游真实值（upstream 列优先，为 0 回退计费列）；费用用日志
// other.admin_info.upstream_paid_quota 快照按平台展示货币汇率换算。

// 异常类型代码（前端按代码映射 i18n 文案）。
const (
	UpstreamReconIssueUpstreamOnly   = "upstream_only"   // 上游有本地无
	UpstreamReconIssueLocalOnly      = "local_only"      // 本地有上游无
	UpstreamReconIssueTokenMismatch  = "token_mismatch"  // token 不一致
	UpstreamReconIssueCostMismatch   = "cost_mismatch"   // 费用不一致
	UpstreamReconIssueTimeMismatch   = "time_mismatch"   // 时间不符
	UpstreamReconIssueModelMismatch  = "model_mismatch"  // 模型不一致
	UpstreamReconIssueNoLocalCost    = "no_local_cost"   // 本地无上游成本但上游有金额
	UpstreamReconIssueDuplicateLocal = "duplicate_local" // 同一 request_id 本地多行
)

// UpstreamReconSummary 对账汇总。金额均为平台展示货币（与账单中心一致），
// CurrencyRate 为换算依据：1 USD = CurrencyRate 展示货币，
// 本地金额 = upstream_paid_quota / QuotaPerUnit × CurrencyRate。
type UpstreamReconSummary struct {
	ChannelID            int     `json:"channel_id"`
	ChannelName          string  `json:"channel_name"`
	Start                int64   `json:"start"`
	End                  int64   `json:"end"`
	TimeToleranceMinutes int     `json:"time_tolerance_minutes"`
	CostTolerance        float64 `json:"cost_tolerance"`
	CurrencyRate         float64 `json:"currency_rate"`
	QuotaPerUnit         float64 `json:"quota_per_unit"`

	UploadRows     int `json:"upload_rows"`       // 文件有效行数
	InvalidRows    int `json:"invalid_rows"`      // 文件无效行数（解析失败/重复 request_id）
	LocalRows      int `json:"local_rows"`        // 本地范围内参与对账的消费行数
	LocalNoRIDRows int `json:"local_no_rid_rows"` // 范围内无 request_id、无法参与匹配的本地行数
	MatchedRows    int `json:"matched_rows"`      // 按 request_id 匹配上的上游行数
	OKRows         int `json:"ok_rows"`           // 匹配且全部维度一致
	AnomalyRows    int `json:"anomaly_rows"`      // 匹配但存在异常的上游行数
	LocalOnlyRows  int `json:"local_only_rows"`   // 本地有上游无

	IssueCounts map[string]int `json:"issue_counts"`

	UpstreamCostTotal float64 `json:"upstream_cost_total"` // 文件全部有效行费用合计
	LocalCostTotal    float64 `json:"local_cost_total"`    // 匹配行本地有成本快照的金额合计
	CostDiffTotal     float64 `json:"cost_diff_total"`     // 匹配且双方有金额行的（上游−本地）合计
	NoLocalCostRows   int     `json:"no_local_cost_rows"`  // 注明「本地无上游成本」的匹配行数
}

// UpstreamReconSide 一侧（上游账单行 / 本地日志行）的比对字段。
// Time 为秒级时间戳；CostKnown=false 表示本地无上游成本快照（测试渠道/未配置折扣）。
type UpstreamReconSide struct {
	Time                int64   `json:"time"`
	Model               string  `json:"model"`
	InputTokens         int     `json:"input_tokens"`
	OutputTokens        int     `json:"output_tokens"`
	CacheHitTokens      int     `json:"cache_hit_tokens"`
	CacheCreationTokens int     `json:"cache_creation_tokens"`
	Cost                float64 `json:"cost"`
	CostKnown           bool    `json:"cost_known"`
	PaidQuota           int     `json:"paid_quota,omitempty"` // 仅本地侧：上游实付额度快照
}

// UpstreamReconDetail 一行对账结果。Source=upstream 表示上游账单行（含匹配与
// 上游有本地无）；Source=local 表示本地有上游无行。一行可同时命中多种异常。
type UpstreamReconDetail struct {
	RequestID       string             `json:"request_id"`
	Source          string             `json:"source"` // upstream | local
	Status          string             `json:"status"` // ok | anomaly
	Issues          []string           `json:"issues,omitempty"`
	Note            string             `json:"note,omitempty"`
	Upstream        *UpstreamReconSide `json:"upstream,omitempty"`
	Local           *UpstreamReconSide `json:"local,omitempty"`
	CostDiff        float64            `json:"cost_diff"`
	CostDiffKnown   bool               `json:"cost_diff_known"`
	TimeDiffSeconds int64              `json:"time_diff_seconds"`
	TimeDiffKnown   bool               `json:"time_diff_known"`
}

// UpstreamReconFileIssue 文件级问题行（Row 为数据行号，不含表头，从 1 起）。
type UpstreamReconFileIssue struct {
	Row    int    `json:"row"`
	Reason string `json:"reason"`
}

// UpstreamReconResult 对账结果：汇总 + 明细 + 文件问题行。
// run 接口的明细/文件问题有截断上限（见 DetailsTruncated/FileIssuesTruncated），
// export 接口重新对账并输出全量。
type UpstreamReconResult struct {
	Summary             UpstreamReconSummary     `json:"summary"`
	Details             []UpstreamReconDetail    `json:"details"`
	DetailsTruncated    bool                     `json:"details_truncated"`
	FileIssues          []UpstreamReconFileIssue `json:"file_issues"`
	FileIssuesTruncated bool                     `json:"file_issues_truncated"`
}

// UpstreamReconChannelOption 渠道下拉选项。
type UpstreamReconChannelOption struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}
