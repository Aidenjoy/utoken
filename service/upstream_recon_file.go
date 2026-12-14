package service

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/dto"

	"github.com/shakinm/xlsReader/xls"
	"github.com/xuri/excelize/v2"
	"golang.org/x/text/encoding/simplifiedchinese"
)

// 上游账单文件解析：.xlsx / .xls / .csv，按列名识别（列顺序无关），
// 多出的列（用户名/令牌名称/请求路径等）自动忽略。统一先读成单元格矩阵
// （文本或原始数值），再走同一套表头映射与行解析，三种格式口径一致。

const (
	// UpstreamReconMaxFileSize 上传文件大小上限（10MB）。
	UpstreamReconMaxFileSize = 10 << 20
	// UpstreamReconMaxRows 数据行数上限（不含表头）。
	UpstreamReconMaxRows = 50000
)

var errUpstreamReconTooManyRows = fmt.Errorf("账单行数超过上限 %d 行，请拆分文件后分批对账", UpstreamReconMaxRows)

// reconCell 一个单元格：文本或原始数值（Excel 日期/数字单元格保留数值，
// 避免依赖各库不一致的日期格式化行为）。
type reconCell struct {
	text  string
	num   float64
	isNum bool
}

// ParseUpstreamReconFile 按扩展名分派解析，产出有效行与无效行清单。
func ParseUpstreamReconFile(filename string, data []byte) (*UpstreamReconParsedFile, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("文件内容为空")
	}
	if len(data) > UpstreamReconMaxFileSize {
		return nil, fmt.Errorf("文件大小超过上限 10MB，请拆分后分批对账")
	}
	var cells [][]reconCell
	var err error
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".csv":
		cells, err = readUpstreamReconCSV(data)
	case ".xlsx":
		cells, err = readUpstreamReconXLSX(data)
	case ".xls":
		cells, err = readUpstreamReconXLS(data)
	default:
		return nil, fmt.Errorf("仅支持 .xlsx / .xls / .csv 格式的对账文件")
	}
	if err != nil {
		return nil, err
	}
	return parseUpstreamReconCells(cells)
}

func readUpstreamReconCSV(data []byte) ([][]reconCell, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if !utf8.Valid(data) {
		decoded, err := simplifiedchinese.GBK.NewDecoder().Bytes(data)
		if err != nil {
			return nil, fmt.Errorf("CSV 编码无法识别（支持 UTF-8 / GBK）")
		}
		data = decoded
	}
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("CSV 解析失败：%v", err)
	}
	rows := make([][]reconCell, 0, len(records))
	for _, record := range records {
		row := make([]reconCell, len(record))
		for j, field := range record {
			row[j] = reconCell{text: strings.TrimSpace(field)}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func readUpstreamReconXLSX(data []byte) ([][]reconCell, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("Excel 文件解析失败：%v", err)
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, fmt.Errorf("Excel 文件没有工作表")
	}
	iter, err := f.Rows(sheets[0])
	if err != nil {
		return nil, fmt.Errorf("Excel 工作表读取失败：%v", err)
	}
	defer iter.Close()
	var rows [][]reconCell
	for iter.Next() {
		// RawCellValue：日期/数字取原始值（日期为序列号），不受单元格显示格式影响。
		cols, err := iter.Columns(excelize.Options{RawCellValue: true})
		if err != nil {
			return nil, fmt.Errorf("Excel 行读取失败：%v", err)
		}
		row := make([]reconCell, len(cols))
		for j, col := range cols {
			row[j] = reconCell{text: strings.TrimSpace(col)}
		}
		rows = append(rows, row)
		if len(rows) > UpstreamReconMaxRows+1 {
			return nil, errUpstreamReconTooManyRows
		}
	}
	return rows, nil
}

func readUpstreamReconXLS(data []byte) ([][]reconCell, error) {
	wb, err := xls.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("xls 文件解析失败：%v", err)
	}
	if wb.GetNumberSheets() == 0 {
		return nil, fmt.Errorf("xls 文件没有工作表")
	}
	sheet, err := wb.GetSheet(0)
	if err != nil {
		return nil, fmt.Errorf("xls 工作表读取失败：%v", err)
	}
	if sheet.GetNumberRows() > UpstreamReconMaxRows+1 {
		return nil, errUpstreamReconTooManyRows
	}
	var rows [][]reconCell
	for _, r := range sheet.GetRows() {
		cols := r.GetCols()
		row := make([]reconCell, len(cols))
		for j, c := range cols {
			switch c.GetType() {
			case "*record.Number", "*record.Rk", "*record.MulRk":
				row[j] = reconCell{text: strings.TrimSpace(c.GetString()), num: c.GetFloat64(), isNum: true}
			default:
				row[j] = reconCell{text: strings.TrimSpace(c.GetString())}
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// normalizeReconHeader 表头归一化：小写并去掉空格/下划线/连字符/括号等装饰字符。
func normalizeReconHeader(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	replacer := strings.NewReplacer(" ", "", "_", "", "-", "", "\u3000", "", "(", "", ")", "", "（", "", "）", "", ".", "")
	return replacer.Replace(s)
}

// upstreamReconHeaderAliases 列名别名 → 字段键。只列必需列的常见写法，
// 未识别的列（用户名/令牌名称/请求路径等）一律忽略。
var upstreamReconHeaderAliases = map[string]string{
	"日期": "date", "date": "date", "时间": "date", "datetime": "date", "请求时间": "date", "交易时间": "date",
	"模型名称": "model", "模型": "model", "模型名": "model", "model": "model", "modelname": "model",
	"输入token": "input", "输入tokens": "input", "input": "input", "inputtoken": "input", "inputtokens": "input", "prompttoken": "input", "prompttokens": "input",
	"输出token": "output", "输出tokens": "output", "output": "output", "outputtoken": "output", "outputtokens": "output", "completiontoken": "output", "completiontokens": "output",
	"缓存命中token": "cache_hit", "缓存命中tokens": "cache_hit", "缓存命中": "cache_hit", "cachehittoken": "cache_hit", "cachehittokens": "cache_hit", "cachedtoken": "cache_hit", "cachedtokens": "cache_hit", "cachereadtoken": "cache_hit", "cachereadtokens": "cache_hit", "cachetokens": "cache_hit",
	"缓存创建token": "cache_create", "缓存创建tokens": "cache_create", "缓存创建": "cache_create", "缓存写入": "cache_create", "cachecreationtoken": "cache_create", "cachecreationtokens": "cache_create", "cachewritetoken": "cache_create", "cachewritetokens": "cache_create",
	"requestid": "request_id", "请求id": "request_id", "reqid": "request_id",
	"费用": "cost", "cost": "cost", "金额": "cost", "fee": "cost", "费用元": "cost", "金额元": "cost",
}

var upstreamReconRequiredFields = []struct{ key, label string }{
	{"date", "日期"},
	{"model", "模型名称"},
	{"input", "输入token"},
	{"output", "输出token"},
	{"cache_hit", "缓存命中token"},
	{"cache_create", "缓存创建token"},
	{"request_id", "request_id"},
	{"cost", "费用"},
}

func isEmptyReconRow(row []reconCell) bool {
	for _, c := range row {
		if c.text != "" || c.isNum {
			return false
		}
	}
	return true
}

func parseUpstreamReconCells(cells [][]reconCell) (*UpstreamReconParsedFile, error) {
	headerIdx := -1
	for i, row := range cells {
		if !isEmptyReconRow(row) {
			headerIdx = i
			break
		}
	}
	if headerIdx < 0 {
		return nil, fmt.Errorf("文件为空或缺少表头")
	}
	colOf := map[string]int{}
	for j, c := range cells[headerIdx] {
		key := upstreamReconHeaderAliases[normalizeReconHeader(c.text)]
		if key == "" {
			continue
		}
		if _, exists := colOf[key]; !exists {
			colOf[key] = j
		}
	}
	var missing []string
	for _, req := range upstreamReconRequiredFields {
		if _, ok := colOf[req.key]; !ok {
			missing = append(missing, req.label)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("缺少必需列：%s", strings.Join(missing, "、"))
	}

	parsed := &UpstreamReconParsedFile{}
	seenRID := map[string]bool{}
	dataRowCount := 0
	for i := headerIdx + 1; i < len(cells); i++ {
		row := cells[i]
		if isEmptyReconRow(row) {
			continue
		}
		dataRowCount++
		if dataRowCount > UpstreamReconMaxRows {
			return nil, errUpstreamReconTooManyRows
		}
		rowNum := dataRowCount
		get := func(key string) reconCell {
			if j := colOf[key]; j < len(row) {
				return row[j]
			}
			return reconCell{}
		}
		fail := func(reason string) {
			parsed.InvalidCount++
			parsed.Issues = append(parsed.Issues, dto.UpstreamReconFileIssue{Row: rowNum, Reason: reason})
		}

		rid := strings.TrimSpace(get("request_id").text)
		if rid == "" {
			fail("request_id 为空")
			continue
		}
		if len(rid) > 128 {
			fail("request_id 超长")
			continue
		}
		modelName := strings.TrimSpace(get("model").text)
		if modelName == "" {
			fail("模型名称为空")
			continue
		}
		ts, ok := parseReconTime(get("date"))
		if !ok {
			fail("日期无法解析：" + get("date").text)
			continue
		}
		input, reason := parseReconToken(get("input"))
		if reason != "" {
			fail("输入token " + reason)
			continue
		}
		output, reason := parseReconToken(get("output"))
		if reason != "" {
			fail("输出token " + reason)
			continue
		}
		cacheHit, reason := parseReconToken(get("cache_hit"))
		if reason != "" {
			fail("缓存命中token " + reason)
			continue
		}
		cacheCreate, reason := parseReconToken(get("cache_create"))
		if reason != "" {
			fail("缓存创建token " + reason)
			continue
		}
		costCell := get("cost")
		if costCell.text == "" && !costCell.isNum {
			fail("费用为空")
			continue
		}
		cost, ok := reconCellFloat(costCell)
		if !ok || math.IsNaN(cost) || math.IsInf(cost, 0) || math.Abs(cost) > 1e9 {
			fail("费用无法解析：" + costCell.text)
			continue
		}
		if seenRID[rid] {
			fail("request_id 重复（保留首次出现的行）")
			continue
		}
		seenRID[rid] = true
		parsed.Rows = append(parsed.Rows, UpstreamReconRow{
			RowNum:              rowNum,
			RequestID:           rid,
			Time:                ts,
			Model:               modelName,
			InputTokens:         input,
			OutputTokens:        output,
			CacheHitTokens:      cacheHit,
			CacheCreationTokens: cacheCreate,
			Cost:                cost,
		})
	}
	if dataRowCount == 0 {
		return nil, fmt.Errorf("文件没有数据行")
	}
	return parsed, nil
}

// reconCellFloat 单元格取数值：原始数值优先，文本去掉千分位与货币符号后解析。
func reconCellFloat(c reconCell) (float64, bool) {
	if c.isNum {
		return c.num, true
	}
	s := strings.TrimSpace(c.text)
	s = strings.NewReplacer(",", "", "，", "", " ", "", "\u3000", "").Replace(s)
	s = strings.TrimLeft(s, "¥￥$")
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// parseReconToken token 必须是非负整数（与本地 int 列同界）。空单元格按 0。
func parseReconToken(c reconCell) (int, string) {
	if c.text == "" && !c.isNum {
		return 0, ""
	}
	v, ok := reconCellFloat(c)
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, "不是数字：" + c.text
	}
	if v < 0 || v > math.MaxInt32 || math.Trunc(v) != v {
		return 0, "超出范围或不是整数：" + c.text
	}
	return int(v), ""
}

var reconTimeLayouts = []string{
	"2006/1/2 15:04:05", "2006/1/2 15:04", "2006/1/2",
	"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02",
	"2006.01.02 15:04:05", "2006.01.02 15:04", "2006.01.02",
	"2006年1月2日 15:04:05", "2006年1月2日 15:04", "2006年1月2日",
	"2006-01-02T15:04:05Z07:00", "2006-01-02T15:04:05",
	"2006/1/2 15:04:05.000", "2006-01-02 15:04:05.000",
	"1/2/2006 15:04:05", "1/2/2006 15:04", "1/2/2006",
}

// parseReconTime 日期解析：文本按常见格式（本地时区），数值按 Excel 日期序列号。
func parseReconTime(c reconCell) (int64, bool) {
	if c.isNum {
		return excelSerialToUnix(c.num)
	}
	text := strings.TrimSpace(c.text)
	if text == "" {
		return 0, false
	}
	for _, layout := range reconTimeLayouts {
		if t, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return t.Unix(), true
		}
	}
	if f, err := strconv.ParseFloat(text, 64); err == nil {
		if ts, ok := excelSerialToUnix(f); ok {
			return ts, true
		}
	}
	return 0, false
}

// excelSerialToUnix Excel 日期序列号 → 秒级时间戳。序列号表示本地墙上时间，
// 用 excelize 换算出年月日时分秒后按本地时区重建（与文本日期口径一致）。
func excelSerialToUnix(serial float64) (int64, bool) {
	if serial < 1 || serial > 2958465 {
		return 0, false
	}
	t, err := excelize.ExcelDateToTime(serial, false)
	if err != nil {
		return 0, false
	}
	return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local).Unix(), true
}
