package service

import (
	"bytes"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

// 上游对账核心规则：request_id 匹配、token 精确相等、时间/金额容差、
// 「本地无上游成本」口径、本地有上游无与容差扩窗。金额换算固定为
// CNY 7.3、QuotaPerUnit 500000，与账单中心同口径。

var reconBaseTime = time.Date(2026, 12, 1, 10, 35, 0, 0, time.Local).Unix()

const reconMatchOther = `{"cache_tokens":2048,"cache_write_tokens":0,"admin_info":{"upstream_paid_quota":1750}}`

// reconFixture 显式初始化渠道、货币与配额换算状态，测试后恢复。
func reconFixture(t *testing.T) {
	t.Helper()
	truncate(t)
	model.InitCol()
	seedChannel(t, 1)
	gs := operation_setting.GetGeneralSetting()
	oldType, oldRate, oldUnit := gs.QuotaDisplayType, operation_setting.USDExchangeRate, common.QuotaPerUnit
	gs.QuotaDisplayType = operation_setting.QuotaDisplayTypeCNY
	operation_setting.USDExchangeRate = 7.3
	common.QuotaPerUnit = 500000
	t.Cleanup(func() {
		gs.QuotaDisplayType = oldType
		operation_setting.USDExchangeRate = oldRate
		common.QuotaPerUnit = oldUnit
	})
}

func seedReconLog(t *testing.T, createdAt int64, rid string, mutate func(*model.Log)) {
	t.Helper()
	log := &model.Log{
		UserId: 1, ChannelId: 1, CreatedAt: createdAt, Type: model.LogTypeConsume,
		RequestId: rid, ModelName: "deepseek-v4.1",
		PromptTokens: 10337, CompletionTokens: 142, Other: reconMatchOther,
	}
	if mutate != nil {
		mutate(log)
	}
	require.NoError(t, model.DB.Create(log).Error)
}

func reconRow(rid string) UpstreamReconRow {
	return UpstreamReconRow{
		RowNum: 1, RequestID: rid, Time: reconBaseTime, Model: "deepseek-v4.1",
		InputTokens: 10337, OutputTokens: 142, CacheHitTokens: 2048, CacheCreationTokens: 0,
		Cost: 0.02555, // 1750 / 500000 × 7.3
	}
}

func runRecon(t *testing.T, start, end int64, rows ...UpstreamReconRow) *dto.UpstreamReconResult {
	t.Helper()
	result, err := RunUpstreamRecon(1, start, end, UpstreamReconOptions{}, &UpstreamReconParsedFile{Rows: rows})
	require.NoError(t, err)
	return result
}

func TestRunUpstreamRecon_ExactMatch(t *testing.T) {
	reconFixture(t)
	seedReconLog(t, reconBaseTime, "rid-ok", nil)

	result := runRecon(t, reconBaseTime-3600, reconBaseTime+3600, reconRow("rid-ok"))
	s := result.Summary
	assert.Equal(t, 1, s.UploadRows)
	assert.Equal(t, 1, s.LocalRows)
	assert.Equal(t, 1, s.MatchedRows)
	assert.Equal(t, 1, s.OKRows)
	assert.Equal(t, 0, s.AnomalyRows)
	assert.Equal(t, 0, s.LocalOnlyRows)
	assert.Equal(t, 0, s.NoLocalCostRows)
	assert.Equal(t, "test_channel", s.ChannelName)
	assert.InDelta(t, 7.3, s.CurrencyRate, 1e-9)
	assert.InDelta(t, 500000, s.QuotaPerUnit, 1e-9)
	assert.InDelta(t, 0.02555, s.UpstreamCostTotal, 1e-9)
	assert.InDelta(t, 0.02555, s.LocalCostTotal, 1e-9)
	assert.InDelta(t, 0, s.CostDiffTotal, 1e-9)

	require.Len(t, result.Details, 1)
	d := result.Details[0]
	assert.Equal(t, "ok", d.Status)
	assert.Empty(t, d.Issues)
	assert.True(t, d.CostDiffKnown)
	assert.InDelta(t, 0, d.CostDiff, 1e-9)
	assert.True(t, d.TimeDiffKnown)
	assert.EqualValues(t, 0, d.TimeDiffSeconds)
	require.NotNil(t, d.Local)
	assert.Equal(t, 1750, d.Local.PaidQuota)
	assert.True(t, d.Local.CostKnown)
	assert.Equal(t, 2048, d.Local.CacheHitTokens)
}

func TestRunUpstreamRecon_AnomalyRules(t *testing.T) {
	cases := []struct {
		name       string
		skipLocal  bool
		mutateLog  func(*model.Log)
		mutateRow  func(*UpstreamReconRow)
		wantStatus string
		wantIssues []string
		wantNote   string
	}{
		{
			name:       "输入token不一致",
			mutateRow:  func(r *UpstreamReconRow) { r.InputTokens = 10000 },
			wantStatus: "anomaly", wantIssues: []string{dto.UpstreamReconIssueTokenMismatch},
			wantNote: "输入token：上游 10000 / 本地 10337",
		},
		{
			name:       "输出token不一致",
			mutateRow:  func(r *UpstreamReconRow) { r.OutputTokens = 143 },
			wantStatus: "anomaly", wantIssues: []string{dto.UpstreamReconIssueTokenMismatch},
		},
		{
			name:       "缓存命中token不一致",
			mutateRow:  func(r *UpstreamReconRow) { r.CacheHitTokens = 0 },
			wantStatus: "anomaly", wantIssues: []string{dto.UpstreamReconIssueTokenMismatch},
		},
		{
			name:       "缓存创建token不一致",
			mutateRow:  func(r *UpstreamReconRow) { r.CacheCreationTokens = 5 },
			wantStatus: "anomaly", wantIssues: []string{dto.UpstreamReconIssueTokenMismatch},
		},
		{
			name:       "费用超出容差",
			mutateRow:  func(r *UpstreamReconRow) { r.Cost = 0.05 },
			wantStatus: "anomaly", wantIssues: []string{dto.UpstreamReconIssueCostMismatch},
		},
		{
			name:       "费用在容差内",
			mutateRow:  func(r *UpstreamReconRow) { r.Cost = 0.0256 },
			wantStatus: "ok",
		},
		{
			name:       "时间超出容差",
			mutateRow:  func(r *UpstreamReconRow) { r.Time = reconBaseTime + 121 },
			wantStatus: "anomaly", wantIssues: []string{dto.UpstreamReconIssueTimeMismatch},
		},
		{
			name:       "时间恰在容差边界",
			mutateRow:  func(r *UpstreamReconRow) { r.Time = reconBaseTime + 120 },
			wantStatus: "ok",
		},
		{
			name:       "模型不一致",
			mutateRow:  func(r *UpstreamReconRow) { r.Model = "other-model" },
			wantStatus: "anomaly", wantIssues: []string{dto.UpstreamReconIssueModelMismatch},
		},
		{
			name:       "模型忽略大小写",
			mutateRow:  func(r *UpstreamReconRow) { r.Model = "DeepSeek-V4.1" },
			wantStatus: "ok",
		},
		{
			name:       "上游有本地无",
			skipLocal:  true,
			wantStatus: "anomaly", wantIssues: []string{dto.UpstreamReconIssueUpstreamOnly},
		},
		{
			name:       "本地无成本快照且上游有金额",
			mutateLog:  func(l *model.Log) { l.Other = `{"cache_tokens":2048}` },
			mutateRow:  func(r *UpstreamReconRow) { r.Cost = 0.01 },
			wantStatus: "anomaly", wantIssues: []string{dto.UpstreamReconIssueNoLocalCost},
			wantNote: "本地无上游成本",
		},
		{
			name:       "本地无成本快照且上游零金额",
			mutateLog:  func(l *model.Log) { l.Other = `{"cache_tokens":2048}` },
			mutateRow:  func(r *UpstreamReconRow) { r.Cost = 0 },
			wantStatus: "ok", wantNote: "本地无上游成本",
		},
		{
			name:       "快照为0视为无成本",
			mutateLog:  func(l *model.Log) { l.Other = `{"cache_tokens":2048,"admin_info":{"upstream_paid_quota":0}}` },
			mutateRow:  func(r *UpstreamReconRow) { r.Cost = 0.01 },
			wantStatus: "anomaly", wantIssues: []string{dto.UpstreamReconIssueNoLocalCost},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reconFixture(t)
			if !tc.skipLocal {
				seedReconLog(t, reconBaseTime, "rid-x", tc.mutateLog)
			}
			row := reconRow("rid-x")
			if tc.mutateRow != nil {
				tc.mutateRow(&row)
			}
			result := runRecon(t, reconBaseTime-3600, reconBaseTime+3600, row)
			require.Len(t, result.Details, 1)
			d := result.Details[0]
			assert.Equal(t, tc.wantStatus, d.Status)
			assert.ElementsMatch(t, tc.wantIssues, d.Issues)
			if tc.wantNote != "" {
				assert.Contains(t, d.Note, tc.wantNote)
			}
			if tc.wantStatus == "ok" {
				assert.Equal(t, 1, result.Summary.OKRows)
			} else if tc.skipLocal {
				// 未匹配行不计入「匹配但异常」，单独按异常类型计数
				assert.Equal(t, 0, result.Summary.MatchedRows)
				assert.Equal(t, 1, result.Summary.IssueCounts[dto.UpstreamReconIssueUpstreamOnly])
			} else {
				assert.Equal(t, 1, result.Summary.AnomalyRows)
			}
		})
	}
}

func TestRunUpstreamRecon_DuplicateLocal(t *testing.T) {
	reconFixture(t)
	seedReconLog(t, reconBaseTime, "rid-dup", nil)
	seedReconLog(t, reconBaseTime+10, "rid-dup", nil)

	result := runRecon(t, reconBaseTime-3600, reconBaseTime+3600, reconRow("rid-dup"))
	require.Len(t, result.Details, 1)
	d := result.Details[0]
	assert.Equal(t, "anomaly", d.Status)
	assert.Contains(t, d.Issues, dto.UpstreamReconIssueDuplicateLocal)
	assert.Contains(t, d.Note, "2 行")
	require.NotNil(t, d.Local)
	assert.Equal(t, reconBaseTime, d.Local.Time, "取最早一行比对")
	assert.Equal(t, 1, result.Summary.MatchedRows)
}

func TestRunUpstreamRecon_LocalOnlyAndToleranceWindow(t *testing.T) {
	reconFixture(t)
	start, end := reconBaseTime, reconBaseTime+100
	// 严格范围内、账单未覆盖 → 本地有上游无
	seedReconLog(t, start+50, "rid-local-only", nil)
	// 范围外但在容差扩窗内：可被账单边界行匹配，且不计本地有上游无
	seedReconLog(t, end+60, "rid-edge", nil)
	// 远超扩窗：账单行匹配不到 → 上游有本地无
	seedReconLog(t, end+1000, "rid-far", nil)

	rows := []UpstreamReconRow{reconRow("rid-edge"), reconRow("rid-far")}
	rows[0].Time = end + 60
	rows[1].Time = end + 1000
	result := runRecon(t, start, end, rows...)

	assert.Equal(t, 2, result.Summary.LocalRows, "扩窗只多拉到 rid-edge")
	assert.Equal(t, 1, result.Summary.LocalOnlyRows)
	assert.Equal(t, 1, result.Summary.OKRows)
	assert.Equal(t, 1, result.Summary.IssueCounts[dto.UpstreamReconIssueUpstreamOnly])
	assert.Equal(t, 1, result.Summary.IssueCounts[dto.UpstreamReconIssueLocalOnly])

	byRID := map[string]dto.UpstreamReconDetail{}
	for _, d := range result.Details {
		byRID[d.RequestID] = d
	}
	assert.Equal(t, "local", byRID["rid-local-only"].Source)
	assert.Equal(t, "ok", byRID["rid-edge"].Status)
	assert.Equal(t, []string{dto.UpstreamReconIssueUpstreamOnly}, byRID["rid-far"].Issues)
}

func TestRunUpstreamRecon_UpstreamTokensCacheAndModelMapping(t *testing.T) {
	reconFixture(t)
	seedReconLog(t, reconBaseTime, "rid-map", func(l *model.Log) {
		l.ModelName = "alias-model"
		l.PromptTokens = 100
		l.CompletionTokens = 20
		l.UpstreamPromptTokens = 200
		l.UpstreamCompletionTokens = 0 // 未记录 → 回退计费列
		l.Other = `{"cache_tokens":7,"cache_creation_tokens":100,"cache_creation_tokens_5m":60,"cache_creation_tokens_1h":70,"is_model_mapped":true,"upstream_model_name":"real-model","admin_info":{"upstream_paid_quota":1750}}`
	})
	row := reconRow("rid-map")
	row.Model = "real-model"
	row.InputTokens = 200
	row.OutputTokens = 20
	row.CacheHitTokens = 7
	row.CacheCreationTokens = 130 // max(100, 60+70)，与 cacheWriteTokensTotal 同规则

	result := runRecon(t, reconBaseTime-3600, reconBaseTime+3600, row)
	require.Len(t, result.Details, 1)
	assert.Equal(t, "ok", result.Details[0].Status)

	// cache_write_tokens 归一化总量优先于拆分字段
	seedReconLog(t, reconBaseTime, "rid-cw", func(l *model.Log) {
		l.Other = `{"cache_write_tokens":50,"cache_creation_tokens":100,"cache_creation_tokens_5m":60,"cache_creation_tokens_1h":70,"admin_info":{"upstream_paid_quota":1750}}`
	})
	row2 := reconRow("rid-cw")
	row2.CacheHitTokens = 0
	row2.CacheCreationTokens = 50
	result = runRecon(t, reconBaseTime-3600, reconBaseTime+3600, row2)
	assert.Equal(t, "ok", result.Details[0].Status)
}

func TestBuildUpstreamReconTemplate_Roundtrip(t *testing.T) {
	f, err := BuildUpstreamReconTemplate()
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))
	require.NoError(t, f.Close())

	reopened, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	defer reopened.Close()
	assert.Contains(t, reopened.GetSheetList(), "对账数据")
	assert.Contains(t, reopened.GetSheetList(), "填写说明")
	header, err := reopened.GetRows("对账数据")
	require.NoError(t, err)
	require.NotEmpty(t, header)
	assert.Equal(t, UpstreamReconTemplateColumns, header[0])

	// 模板表头必须能被上传解析识别（只有表头 → 报「没有数据行」而非「缺少必需列」）
	_, err = ParseUpstreamReconFile("template.xlsx", buf.Bytes())
	require.ErrorContains(t, err, "文件没有数据行")
}

func TestBuildUpstreamReconExport(t *testing.T) {
	result := &dto.UpstreamReconResult{
		Summary: dto.UpstreamReconSummary{
			ChannelID: 1, ChannelName: "test_channel",
			Start: reconBaseTime, End: reconBaseTime + 3600,
			TimeToleranceMinutes: 2, CostTolerance: 0.0001,
			CurrencyRate: 7.3, QuotaPerUnit: 500000,
			UploadRows: 1, LocalRows: 1, MatchedRows: 1, OKRows: 1,
			IssueCounts: map[string]int{},
		},
		Details: []dto.UpstreamReconDetail{
			{
				RequestID: "rid-ok", Source: "upstream", Status: "ok",
				Upstream: &dto.UpstreamReconSide{Time: reconBaseTime, Model: "m", Cost: 0.02555, CostKnown: true},
				Local:    &dto.UpstreamReconSide{Time: reconBaseTime, Model: "m", Cost: 0.02555, CostKnown: true, PaidQuota: 1750},
			},
			{
				RequestID: "rid-local", Source: "local", Status: "anomaly",
				Issues: []string{dto.UpstreamReconIssueLocalOnly},
				Local:  &dto.UpstreamReconSide{Time: reconBaseTime, Model: "m"},
			},
		},
		FileIssues: []dto.UpstreamReconFileIssue{{Row: 3, Reason: "request_id 为空"}},
	}
	f, err := BuildUpstreamReconExport(result)
	require.NoError(t, err)
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))
	require.NoError(t, f.Close())

	reopened, err := excelize.OpenReader(bytes.NewReader(buf.Bytes()))
	require.NoError(t, err)
	defer reopened.Close()
	assert.Equal(t, []string{"对账汇总", "对账明细", "文件问题行"}, reopened.GetSheetList())

	v, err := reopened.GetCellValue("对账汇总", "B1")
	require.NoError(t, err)
	assert.Equal(t, "test_channel (#1)", v)
	v, err = reopened.GetCellValue("对账明细", "A2")
	require.NoError(t, err)
	assert.Equal(t, "rid-ok", v)
	v, err = reopened.GetCellValue("对账明细", "B3")
	require.NoError(t, err)
	assert.Equal(t, "异常", v)
	v, err = reopened.GetCellValue("对账明细", "C3")
	require.NoError(t, err)
	assert.Equal(t, "本地有上游无", v)
	v, err = reopened.GetCellValue("文件问题行", "B2")
	require.NoError(t, err)
	assert.Equal(t, "request_id 为空", v)
}
