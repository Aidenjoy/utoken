package service

import (
	"fmt"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/dto"

	"github.com/xuri/excelize/v2"
)

// 上游对账 Excel 产出：下载模板（必需列 + 填写说明）与对账结果导出
// （汇总 + 全量明细 + 文件问题行）。

// UpstreamReconIssueLabels 异常类型中文文案（导出用；前端另行 i18n 映射）。
var UpstreamReconIssueLabels = map[string]string{
	dto.UpstreamReconIssueUpstreamOnly:   "上游有本地无",
	dto.UpstreamReconIssueLocalOnly:      "本地有上游无",
	dto.UpstreamReconIssueTokenMismatch:  "token不一致",
	dto.UpstreamReconIssueCostMismatch:   "费用不一致",
	dto.UpstreamReconIssueTimeMismatch:   "时间不符",
	dto.UpstreamReconIssueModelMismatch:  "模型不一致",
	dto.UpstreamReconIssueNoLocalCost:    "本地无上游成本",
	dto.UpstreamReconIssueDuplicateLocal: "本地重复记录",
}

// UpstreamReconTemplateColumns 模板必需列（与上传解析的必需列一致）。
var UpstreamReconTemplateColumns = []string{
	"日期", "模型名称", "输入token", "输出token", "缓存命中token", "缓存创建token", "request_id", "费用",
}

func reconTimeString(ts int64) string {
	if ts == 0 {
		return ""
	}
	return time.Unix(ts, 0).Format("2006-01-02 15:04:05")
}

func reconAmountString(v float64) string {
	return strconv.FormatFloat(v, 'f', 6, 64)
}

func newUpstreamReconStyledFile() (*excelize.File, int, error) {
	f := excelize.NewFile()
	style, err := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"#E8EEF7"}, Pattern: 1},
	})
	if err != nil {
		_ = f.Close()
		return nil, 0, err
	}
	return f, style, nil
}

// BuildUpstreamReconTemplate 生成对账模板：数据表只含必需列表头，
// 示例与填写规则放在独立说明表，避免示例行被误当数据上传。
func BuildUpstreamReconTemplate() (*excelize.File, error) {
	f, headerStyle, err := newUpstreamReconStyledFile()
	if err != nil {
		return nil, err
	}
	const dataSheet = "对账数据"
	f.SetSheetName("Sheet1", dataSheet)
	header := make([]interface{}, len(UpstreamReconTemplateColumns))
	for i, name := range UpstreamReconTemplateColumns {
		header[i] = name
	}
	if err := f.SetSheetRow(dataSheet, "A1", &header); err != nil {
		_ = f.Close()
		return nil, err
	}
	lastCol, _ := excelize.ColumnNumberToName(len(UpstreamReconTemplateColumns))
	_ = f.SetCellStyle(dataSheet, "A1", lastCol+"1", headerStyle)
	_ = f.SetColWidth(dataSheet, "A", "A", 22)
	_ = f.SetColWidth(dataSheet, "B", "B", 24)
	_ = f.SetColWidth(dataSheet, "C", "F", 16)
	_ = f.SetColWidth(dataSheet, "G", "G", 44)
	_ = f.SetColWidth(dataSheet, "H", "H", 14)
	_ = f.SetPanes(dataSheet, &excelize.Panes{
		Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft",
		Selection: []excelize.Selection{{SQRef: "A2", ActiveCell: "A2", Pane: "bottomLeft"}},
	})

	const helpSheet = "填写说明"
	if _, err := f.NewSheet(helpSheet); err != nil {
		_ = f.Close()
		return nil, err
	}
	lines := [][]string{
		{"上游对账模板填写说明"},
		{""},
		{"1. 必需列：" + joinReconColumns() + "。列顺序可任意，按列名识别；多出的列（用户名/令牌名称/请求路径等）会被忽略。"},
		{"2. 日期：如 2026/12/1 10:35 或 2026-12-01 10:35:00，按服务器本地时区解析；Excel 日期单元格也可以。"},
		{"3. token：非负整数，四项（输入/输出/缓存命中/缓存创建）与本地记录完全相等才算一致。"},
		{"4. 费用：金额数字（平台展示货币，如人民币元），与本地「上游实付」换算金额比对，默认容差 0.0001。"},
		{"5. request_id：必填且唯一；重复行只保留首次出现的一行。"},
		{"6. 文件：支持 .xlsx / .xls / .csv，大小不超过 10MB，数据行不超过 50000 行。"},
		{""},
		{"示例行（请勿复制到数据表）："},
		{"2026/12/1 10:35 | deepseek-v4.1 | 10337 | 142 | 2048 | 0 | 20261201023555479736228268d9d6S89vm8Zm | 0.0035"},
	}
	for i, line := range lines {
		_ = f.SetCellValue(helpSheet, fmt.Sprintf("A%d", i+1), line[0])
	}
	_ = f.SetColWidth(helpSheet, "A", "A", 110)
	return f, nil
}

func joinReconColumns() string {
	out := ""
	for i, name := range UpstreamReconTemplateColumns {
		if i > 0 {
			out += "、"
		}
		out += name
	}
	return out
}

// BuildUpstreamReconExport 把对账结果写成 Excel：汇总、全量明细、文件问题行。
func BuildUpstreamReconExport(result *dto.UpstreamReconResult) (*excelize.File, error) {
	f, headerStyle, err := newUpstreamReconStyledFile()
	if err != nil {
		return nil, err
	}
	s := result.Summary
	const summarySheet = "对账汇总"
	f.SetSheetName("Sheet1", summarySheet)
	summaryRows := [][]string{
		{"渠道", fmt.Sprintf("%s (#%d)", s.ChannelName, s.ChannelID)},
		{"时间范围", reconTimeString(s.Start) + " ~ " + reconTimeString(s.End)},
		{"时间容差（分钟）", strconv.Itoa(s.TimeToleranceMinutes)},
		{"金额容差", strconv.FormatFloat(s.CostTolerance, 'f', -1, 64)},
		{"金额换算依据", fmt.Sprintf("本地金额 = upstream_paid_quota / %s × %s（1 USD = %s 展示货币）",
			strconv.FormatFloat(s.QuotaPerUnit, 'f', -1, 64),
			strconv.FormatFloat(s.CurrencyRate, 'f', -1, 64),
			strconv.FormatFloat(s.CurrencyRate, 'f', -1, 64))},
		{"上游账单有效行", strconv.Itoa(s.UploadRows)},
		{"文件无效行", strconv.Itoa(s.InvalidRows)},
		{"本地参与对账行", strconv.Itoa(s.LocalRows)},
		{"本地无request_id行", strconv.Itoa(s.LocalNoRIDRows)},
		{"匹配行", strconv.Itoa(s.MatchedRows)},
		{"一致行", strconv.Itoa(s.OKRows)},
		{"异常行（上游侧）", strconv.Itoa(s.AnomalyRows)},
		{"本地有上游无", strconv.Itoa(s.LocalOnlyRows)},
		{"本地无上游成本行", strconv.Itoa(s.NoLocalCostRows)},
		{"上游费用合计", reconAmountString(s.UpstreamCostTotal)},
		{"本地费用合计（有快照的匹配行）", reconAmountString(s.LocalCostTotal)},
		{"费用差合计（上游−本地）", reconAmountString(s.CostDiffTotal)},
	}
	for _, issue := range []string{
		dto.UpstreamReconIssueUpstreamOnly, dto.UpstreamReconIssueTokenMismatch,
		dto.UpstreamReconIssueCostMismatch, dto.UpstreamReconIssueTimeMismatch,
		dto.UpstreamReconIssueModelMismatch, dto.UpstreamReconIssueNoLocalCost,
		dto.UpstreamReconIssueDuplicateLocal, dto.UpstreamReconIssueLocalOnly,
	} {
		summaryRows = append(summaryRows, []string{"异常：" + UpstreamReconIssueLabels[issue], strconv.Itoa(s.IssueCounts[issue])})
	}
	for i, row := range summaryRows {
		_ = f.SetCellValue(summarySheet, fmt.Sprintf("A%d", i+1), row[0])
		_ = f.SetCellValue(summarySheet, fmt.Sprintf("B%d", i+1), row[1])
	}
	_ = f.SetColWidth(summarySheet, "A", "A", 34)
	_ = f.SetColWidth(summarySheet, "B", "B", 70)

	const detailSheet = "对账明细"
	if _, err := f.NewSheet(detailSheet); err != nil {
		_ = f.Close()
		return nil, err
	}
	detailHeader := []interface{}{
		"request_id", "结果", "异常类型", "说明",
		"上游时间", "上游模型", "上游输入token", "上游输出token", "上游缓存命中token", "上游缓存创建token", "上游费用",
		"本地时间", "本地模型", "本地输入token", "本地输出token", "本地缓存命中token", "本地缓存创建token",
		"本地上游实付额度", "本地费用", "费用差(上游−本地)", "时间差(秒)",
	}
	if err := f.SetSheetRow(detailSheet, "A1", &detailHeader); err != nil {
		_ = f.Close()
		return nil, err
	}
	_ = f.SetCellStyle(detailSheet, "A1", "U1", headerStyle)
	_ = f.SetColWidth(detailSheet, "A", "A", 42)
	_ = f.SetColWidth(detailSheet, "B", "D", 20)
	_ = f.SetColWidth(detailSheet, "E", "U", 16)
	for i, d := range result.Details {
		row := make([]interface{}, 21)
		row[0] = d.RequestID
		if d.Status == "ok" {
			row[1] = "一致"
		} else {
			row[1] = "异常"
		}
		issueText := ""
		for j, issue := range d.Issues {
			if j > 0 {
				issueText += "、"
			}
			label := UpstreamReconIssueLabels[issue]
			if label == "" {
				label = issue
			}
			issueText += label
		}
		row[2] = issueText
		row[3] = d.Note
		if d.Upstream != nil {
			row[4] = reconTimeString(d.Upstream.Time)
			row[5] = d.Upstream.Model
			row[6] = d.Upstream.InputTokens
			row[7] = d.Upstream.OutputTokens
			row[8] = d.Upstream.CacheHitTokens
			row[9] = d.Upstream.CacheCreationTokens
			row[10] = reconAmountString(d.Upstream.Cost)
		}
		if d.Local != nil {
			row[11] = reconTimeString(d.Local.Time)
			row[12] = d.Local.Model
			row[13] = d.Local.InputTokens
			row[14] = d.Local.OutputTokens
			row[15] = d.Local.CacheHitTokens
			row[16] = d.Local.CacheCreationTokens
			row[17] = d.Local.PaidQuota
			if d.Local.CostKnown {
				row[18] = reconAmountString(d.Local.Cost)
			} else {
				row[18] = "本地无上游成本"
			}
		}
		if d.CostDiffKnown {
			row[19] = reconAmountString(d.CostDiff)
		}
		if d.TimeDiffKnown {
			row[20] = d.TimeDiffSeconds
		}
		if err := f.SetSheetRow(detailSheet, fmt.Sprintf("A%d", i+2), &row); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	_ = f.SetPanes(detailSheet, &excelize.Panes{
		Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft",
		Selection: []excelize.Selection{{SQRef: "A2", ActiveCell: "A2", Pane: "bottomLeft"}},
	})

	if len(result.FileIssues) > 0 {
		const issueSheet = "文件问题行"
		if _, err := f.NewSheet(issueSheet); err != nil {
			_ = f.Close()
			return nil, err
		}
		issueHeader := []interface{}{"数据行号", "原因"}
		_ = f.SetSheetRow(issueSheet, "A1", &issueHeader)
		_ = f.SetCellStyle(issueSheet, "A1", "B1", headerStyle)
		_ = f.SetColWidth(issueSheet, "A", "A", 12)
		_ = f.SetColWidth(issueSheet, "B", "B", 60)
		for i, issue := range result.FileIssues {
			_ = f.SetCellValue(issueSheet, fmt.Sprintf("A%d", i+2), issue.Row)
			_ = f.SetCellValue(issueSheet, fmt.Sprintf("B%d", i+2), issue.Reason)
		}
	}
	return f, nil
}
