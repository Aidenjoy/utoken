package service

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 上游账单文件解析：列序无关 + 多余列忽略、别名、无效行/重复行、
// 大小与行数上限、日期格式（含 Excel 序列号）、CSV/XLSX 往返。

func TestParseUpstreamReconFile_CSVHeaderOrderAndExtras(t *testing.T) {
	csv := "费用,用户名,模型名称,输出token,日期,输入token,令牌名称,缓存创建token,request_id,缓存命中token,请求路径\n" +
		"0.0035,alice,deepseek-v4.1,142,2026/12/1 10:35,10337,tk,0,rid-1,2048,/v1/chat/completions\n"
	parsed, err := ParseUpstreamReconFile("bill.csv", []byte(csv))
	require.NoError(t, err)
	require.Len(t, parsed.Rows, 1)
	row := parsed.Rows[0]
	assert.Equal(t, "rid-1", row.RequestID)
	assert.Equal(t, "deepseek-v4.1", row.Model)
	assert.Equal(t, time.Date(2026, 12, 1, 10, 35, 0, 0, time.Local).Unix(), row.Time)
	assert.Equal(t, 10337, row.InputTokens)
	assert.Equal(t, 142, row.OutputTokens)
	assert.Equal(t, 2048, row.CacheHitTokens)
	assert.Equal(t, 0, row.CacheCreationTokens)
	assert.InDelta(t, 0.0035, row.Cost, 1e-9)
	assert.Equal(t, 0, parsed.InvalidCount)
}

func TestParseUpstreamReconFile_EnglishAliasesAndGBK(t *testing.T) {
	csv := "Date,Model,Input Tokens,Output Tokens,Cache Hit Tokens,Cache Creation Tokens,Request ID,Cost\n" +
		"2026-12-01 10:35:00,deepseek-v4.1,\"1,0337\",142,2048,0,rid-en,￥0.0035\n"
	parsed, err := ParseUpstreamReconFile("bill.csv", []byte(csv))
	require.NoError(t, err)
	require.Len(t, parsed.Rows, 1)
	assert.Equal(t, 10337, parsed.Rows[0].InputTokens, "千分位文本")
	assert.InDelta(t, 0.0035, parsed.Rows[0].Cost, 1e-9, "货币符号文本")

	// GBK 编码（中文 Excel 另存 CSV 常见）
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(csv))
	require.NoError(t, err)
	parsed, err = ParseUpstreamReconFile("bill.csv", gbk)
	require.NoError(t, err)
	require.Len(t, parsed.Rows, 1)
	assert.Equal(t, "rid-en", parsed.Rows[0].RequestID)
}

func TestParseUpstreamReconFile_InvalidRows(t *testing.T) {
	csv := "日期,模型名称,输入token,输出token,缓存命中token,缓存创建token,request_id,费用\n" +
		"2026/12/1 10:35,m,1,1,0,0,rid-a,0.01\n" + // 有效
		"2026/12/1 10:35,m,abc,1,0,0,rid-b,0.01\n" + // token 非数字
		"not-a-date,m,1,1,0,0,rid-c,0.01\n" + // 日期无法解析
		"2026/12/1 10:35,m,1,1,0,0,,0.01\n" + // request_id 为空
		"2026/12/1 10:35,m,1,1,0,0,rid-a,0.02\n" + // request_id 重复
		"2026/12/1 10:35,m,-1,1,0,0,rid-e,0.01\n" + // 负数 token
		"2026/12/1 10:35,m,1,1,0,0,rid-f,abc\n" // 费用无法解析
	parsed, err := ParseUpstreamReconFile("bill.csv", []byte(csv))
	require.NoError(t, err)
	require.Len(t, parsed.Rows, 1)
	assert.Equal(t, "rid-a", parsed.Rows[0].RequestID)
	assert.InDelta(t, 0.01, parsed.Rows[0].Cost, 1e-9, "重复行保留首次出现")
	assert.Equal(t, 6, parsed.InvalidCount)
	require.Len(t, parsed.Issues, 6)
	assert.Equal(t, 2, parsed.Issues[0].Row)
	assert.Contains(t, parsed.Issues[0].Reason, "输入token")
	assert.Contains(t, parsed.Issues[1].Reason, "日期无法解析")
	assert.Contains(t, parsed.Issues[2].Reason, "request_id 为空")
	assert.Contains(t, parsed.Issues[3].Reason, "request_id 重复")
	assert.Contains(t, parsed.Issues[4].Reason, "超出范围或不是整数")
	assert.Contains(t, parsed.Issues[5].Reason, "费用无法解析")
}

func TestParseUpstreamReconFile_MissingColumnAndFormat(t *testing.T) {
	_, err := ParseUpstreamReconFile("bill.csv", []byte("日期,模型名称,request_id\n2026/12/1,m,rid\n"))
	require.ErrorContains(t, err, "缺少必需列")
	require.ErrorContains(t, err, "费用")

	_, err = ParseUpstreamReconFile("bill.txt", []byte("whatever"))
	require.ErrorContains(t, err, "仅支持 .xlsx / .xls / .csv")

	_, err = ParseUpstreamReconFile("bill.csv", nil)
	require.ErrorContains(t, err, "文件内容为空")
}

func TestParseUpstreamReconFile_Limits(t *testing.T) {
	oversize := bytes.Repeat([]byte("a"), UpstreamReconMaxFileSize+1)
	_, err := ParseUpstreamReconFile("bill.csv", oversize)
	require.ErrorContains(t, err, "文件大小超过上限 10MB")

	var sb strings.Builder
	sb.WriteString("日期,模型名称,输入token,输出token,缓存命中token,缓存创建token,request_id,费用\n")
	for i := 0; i <= UpstreamReconMaxRows; i++ {
		fmt.Fprintf(&sb, "2026/12/1 10:35,m,1,1,0,0,rid-%d,0.01\n", i)
	}
	_, err = ParseUpstreamReconFile("bill.csv", []byte(sb.String()))
	require.ErrorContains(t, err, "账单行数超过上限")
}

func TestParseUpstreamReconFile_XLSXRoundtrip(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	header := []interface{}{"日期", "模型名称", "输入token", "输出token", "缓存命中token", "缓存创建token", "request_id", "费用"}
	require.NoError(t, f.SetSheetRow("Sheet1", "A1", &header))
	// 日期写真实 Excel 日期单元格（序列号），token/费用写数值单元格
	row := []interface{}{time.Date(2026, 12, 1, 10, 35, 0, 0, time.UTC), "deepseek-v4.1", 10337, 142, 2048, 0, "rid-xlsx", 0.0035}
	require.NoError(t, f.SetSheetRow("Sheet1", "A2", &row))
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))

	parsed, err := ParseUpstreamReconFile("bill.xlsx", buf.Bytes())
	require.NoError(t, err)
	require.Len(t, parsed.Rows, 1)
	r := parsed.Rows[0]
	assert.Equal(t, "rid-xlsx", r.RequestID)
	assert.Equal(t, time.Date(2026, 12, 1, 10, 35, 0, 0, time.Local).Unix(), r.Time, "Excel 日期按本地时区重建")
	assert.Equal(t, 10337, r.InputTokens)
	assert.Equal(t, 2048, r.CacheHitTokens)
	assert.InDelta(t, 0.0035, r.Cost, 1e-9)
}

func TestParseReconTime_Layouts(t *testing.T) {
	want := time.Date(2026, 12, 1, 10, 35, 0, 0, time.Local).Unix()
	for _, text := range []string{
		"2026/12/1 10:35", "2026/12/01 10:35:00",
		"2026-12-01 10:35", "2026-12-01 10:35:00",
		"2026.12.01 10:35", "2026年12月1日 10:35",
		"2026-12-01T10:35:00",
	} {
		ts, ok := parseReconTime(reconCell{text: text})
		assert.True(t, ok, text)
		assert.Equal(t, want, ts, text)
	}
	// 仅日期（无时分）按当日零点
	ts, ok := parseReconTime(reconCell{text: "2026/12/1"})
	require.True(t, ok)
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local).Unix(), ts)

	// Excel 序列号：44927 = 2023-01-01，.5 = 当日 12:00（本地墙上时间）
	ts, ok = parseReconTime(reconCell{num: 44927.5, isNum: true})
	require.True(t, ok)
	assert.Equal(t, time.Date(2023, 1, 1, 12, 0, 0, 0, time.Local).Unix(), ts)

	for _, bad := range []reconCell{
		{text: ""}, {text: "hello"}, {num: 0, isNum: true}, {num: -5, isNum: true}, {num: 3000000, isNum: true},
	} {
		_, ok := parseReconTime(bad)
		assert.False(t, ok, "%+v", bad)
	}
}
