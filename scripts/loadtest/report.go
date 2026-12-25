package main

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"fmt"
	"html"
	"html/template"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

//go:embed templates/report.html
var reportHTML string

// reportData 在可重放快照上附加分析，重放时始终根据原始观测重新计算。
type reportData struct {
	Summary
	Capacity capacity
	Plan     businessPlan
	Budgets  []budget
}

// reportSection 同时用于离线网页和 Markdown，保证两种格式的口径一致。
type reportSection struct {
	ID, Title string
	Notes     []string
	Tables    []reportTable
	Charts    []chart
}

// reportTable 行列保留独立文本单元，网页模板负责自动转义。
type reportTable struct {
	Lines   []string
	Title   string
	Headers []string
	Rows    [][]string
}

// reportPage 只包含脱敏后的展示信息，管理层摘要可作为单独文件导出。
type reportPage struct {
	Started, Finished, Mode, Topology, Stop string
	Brief, Sections                         []reportSection
}

// writeReports 将本次快照、分析和原始采样导出到指定目录，不加载站外资源。
func writeReports(s Summary) error {
	raw := filepath.Join(s.Directory, "raw")
	if err := os.Mkdir(raw, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	if info, err := os.Lstat(raw); err != nil || !info.IsDir() {
		return fmt.Errorf("报告 raw 目录无效")
	}
	// 步骤1、保存审计与原始数据，避免渲染失败导致观测丢失。
	data := reportData{Summary: s, Capacity: s.analyzeCapacity(), Budgets: s.budgets()}
	data.Plan = s.plan(data.Capacity)
	// 绝对路径可能包含本机账号，仅在写文件时使用。
	data.Directory = ""
	if err := s.writeJSON("summary.json", data); err != nil {
		return err
	}
	data.Directory = s.Directory
	if err := s.writeJSON("consistency.json", s.Audit); err != nil {
		return err
	}
	if err := s.writeMetrics(); err != nil {
		return err
	}
	if err := s.writeRows("cost-analysis.csv", data.Plan.Servers); err != nil {
		return err
	}
	if err := s.writeRows("decisions.csv", data.Plan.Decisions); err != nil {
		return err
	}
	if err := s.writeRows("raw/quotes.csv", s.Pricing.Quotes); err != nil {
		return err
	}
	if len(data.Budgets) > 0 {
		var costs bytes.Buffer
		w := csv.NewWriter(&costs)
		if err := w.Write(strings.Fields("servers daily_requests infrastructure per_10k daily_revenue monthly_revenue upstream fees expenses profit margin_pct break_even_daily incremental_daily server_cost")); err != nil {
			return err
		}
		for _, b := range data.Budgets {
			row := []string{strconv.Itoa(b.Servers), strconv.Itoa(b.Daily)}
			for _, v := range []float64{b.Infrastructure, b.Per10K, b.DailyRevenue, b.Revenue, b.Upstream, b.Fees, b.Expenses, b.Profit} {
				row = append(row, fmt.Sprintf("%.4f", v))
			}
			for _, v := range []*float64{b.Margin, b.BreakEvenDaily, b.ExtraDaily} {
				if v == nil {
					row = append(row, "")
				} else {
					row = append(row, fmt.Sprintf("%.4f", *v))
				}
			}
			row = append(row, fmt.Sprintf("%.4f", s.Costs.Server))
			if err := w.Write(row); err != nil {
				return err
			}
		}
		w.Flush()
		if err := w.Error(); err != nil {
			return err
		}
		if err := s.writeFile("profit-analysis.csv", costs.Bytes()); err != nil {
			return err
		}
	}
	// 步骤2、同一批表格派生普通报告和管理简报，HTML 额外渲染内联曲线。
	p := data.page()
	if err := s.writeFile("executive-summary.md", p.markdown(true)); err != nil {
		return err
	}
	if err := s.writeFile("report.md", p.markdown(false)); err != nil {
		return err
	}
	t, err := template.New("report").Parse(reportHTML)
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := t.Execute(&out, p); err != nil {
		return err
	}
	if err := s.writeFile("report.html", out.Bytes()); err != nil {
		return err
	}
	// 步骤3、Word 复用相同的摘要、决策、容量和技术表，避免多种格式各算一遍。
	var tables []reportTable
	for _, section := range p.Sections {
		if len(section.Notes) > 0 {
			tables = append(tables, reportTable{Title: section.Title, Lines: section.Notes})
		}
		for _, table := range section.Tables {
			if len(table.Rows) > 0 {
				tables = append(tables, table)
			}
		}
	}
	return writeWord(s, tables)
}

// writeFile 在所属目录原子替换单个报告，重放时不会跟随旧文件的符号链接。
func (s Summary) writeFile(name string, data []byte) error {
	path := filepath.Join(s.Directory, name)
	f, err := os.CreateTemp(filepath.Dir(path), ".report-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

// writeJSON 通过统一 JSON 包装器存储可重放、可机器读取的审计数据。
func (s Summary) writeJSON(name string, value any) error {
	data, err := common.Marshal(value)
	if err != nil {
		return err
	}
	return s.writeFile(name, data)
}

// writeMetrics 将固定结构体的标量列导出 CSV，独立的进程行按时间戳关联主机采样。
func (s Summary) writeMetrics() error {
	var host, process, stage bytes.Buffer
	h, p, t := csv.NewWriter(&host), csv.NewWriter(&process), csv.NewWriter(&stage)
	for _, item := range []struct {
		w      *csv.Writer
		value  any
		prefix []string
	}{{h, Sample{}, nil}, {p, Process{}, []string{"At", "Stage"}}, {t, Stage{}, nil}} {
		if err := csvRecord(item.w, item.prefix, item.value, true); err != nil {
			return err
		}
	}
	for _, m := range s.Samples {
		if err := csvRecord(h, nil, m, false); err != nil {
			return err
		}
		for _, proc := range m.Processes {
			if err := csvRecord(p, []string{csvText(m.At), csvText(m.Stage)}, proc, false); err != nil {
				return err
			}
		}
	}
	for _, st := range s.Stages {
		if err := csvRecord(t, nil, st, false); err != nil {
			return err
		}
	}
	for _, w := range []*csv.Writer{h, p, t} {
		w.Flush()
		if err := w.Error(); err != nil {
			return err
		}
	}
	if err := s.writeFile("metrics.csv", host.Bytes()); err != nil {
		return err
	}
	if err := s.writeFile("raw/processes.csv", process.Bytes()); err != nil {
		return err
	}
	return s.writeFile("raw/stages.csv", stage.Bytes())
}

// writeRows 复用采样 CSV 的列名、空值和防公式注入规则。
func (s Summary) writeRows(name string, rows any) error {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	v := reflect.ValueOf(rows)
	if err := csvRecord(w, nil, reflect.Zero(v.Type().Elem()).Interface(), true); err != nil {
		return err
	}
	for i := 0; i < v.Len(); i++ {
		if err := csvRecord(w, nil, v.Index(i).Interface(), false); err != nil {
			return err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return s.writeFile(name, b.Bytes())
}

// csvRecord 按 Go 字段顺序写表头或值，嵌套采样另表存储，防止文本被电子表格解释为公式。
func csvRecord(w *csv.Writer, row []string, record any, header bool) error {
	v := reflect.ValueOf(record)
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if f.Kind() == reflect.Slice {
			continue
		}
		if header {
			row = append(row, v.Type().Field(i).Name)
			continue
		}
		if f.Kind() == reflect.Pointer {
			if f.IsNil() {
				row = append(row, "")
				continue
			}
			f = f.Elem()
		}
		value := fmt.Sprint(f.Interface())
		if f.Kind() == reflect.String {
			value = csvText(value)
		}
		if f.Kind() == reflect.Map {
			b, err := common.Marshal(f.Interface())
			if err != nil {
				return err
			}
			value = string(b)
		}
		row = append(row, value)
	}
	return w.Write(row)
}

// csvText 仅转义文本字段中的公式标记，保留缺测数值的负号。
func csvText(s string) string {
	t := strings.TrimSpace(s)
	if len(t) > 0 && strings.ContainsAny(t[:1], "=+-@") {
		return "'" + s
	}
	return s
}

// history 查找最近一次混合比例、模拟参数、模式及拓扑相同的历史，只比较相同阶梯。
func (s Summary) history() reportSection {
	section := reportSection{ID: "history", Title: "历史对照"}
	if !s.Completed || !s.Cleaned || !s.Isolated || !s.Audit.Passed {
		section.Notes = []string{"本轮隔离或账务证据不完整，已排除历史对照。"}
		return section
	}
	table := reportTable{Title: "相同压力档的达标结果", Headers: strings.Fields("拓扑 并发 上次QPS 本次QPS 变化 上次P95(ms) 本次P95(ms)")}
	dir := filepath.Dir(s.Directory)
	files, _ := os.ReadDir(dir)
	for i := len(files) - 1; i >= 0; i-- {
		f := files[i]
		if !f.IsDir() || f.Name() >= filepath.Base(s.Directory) {
			continue
		}
		path := filepath.Join(dir, f.Name(), "summary.json")
		if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() || fi.Size() > 128<<20 {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var prev struct {
			SharedHost                             bool
			RunID, Started, Commit, Mode, Topology string
			Isolated, Cleaned, Completed           bool
			Audit                                  Audit
			MockConfig                             MockConfig
			Rate                                   int
			Mix                                    map[string]int
			Stages                                 []Stage
		}
		if common.Unmarshal(b, &prev) != nil || !prev.Completed || !prev.Cleaned || !prev.Isolated || !prev.Audit.Passed || prev.RunID == "" || prev.RunID == s.RunID || prev.SharedHost != s.SharedHost || prev.Topology != s.Topology || prev.Mode != s.Mode || prev.Rate != s.Rate || prev.MockConfig != s.MockConfig || !maps.Equal(prev.Mix, s.Mix) {
			continue
		}
		for _, now := range s.Stages {
			if !now.Stable || (now.Name != "step" && now.Name != "stability") {
				continue
			}
			for _, old := range prev.Stages {
				if !old.Stable || old.QPS <= 0 || old.Topology != now.Topology || old.Concurrency != now.Concurrency || old.Name != now.Name || old.Rate != now.Rate {
					continue
				}
				table.Rows = append(table.Rows, []string{topologyName(now.Topology), strconv.Itoa(now.Concurrency), metric(old.QPS), metric(now.QPS), fmt.Sprintf("%+.1f%%", 100*(now.QPS/old.QPS-1)), metric(old.P95), metric(now.P95)})
				break
			}
		}
		if len(table.Rows) > 0 {
			section.Notes = []string{fmt.Sprintf("对照 %s，提交 %s。模式、拓扑、业务比例、模拟参数和目标速率相同。主机负载与时长需另行核对。", prev.Started, prev.Commit)}
			section.Tables = []reportTable{table}
			return section
		}
	}
	section.Notes = []string{"未找到模式、拓扑、业务比例、模拟参数、目标速率和达标阶梯均可比的历史记录。"}
	return section
}

// markdown 按阅读顺序输出中文分析。长时序数据保留在 CSV 并在 HTML 绘制。
func (p reportPage) markdown(brief bool) []byte {
	var out bytes.Buffer
	title, sections := "压力测试报告", p.Sections
	if brief {
		title, sections = "接单与扩容简报", p.Brief
	}
	fmt.Fprintf(&out, "# UToken %s\n\n- %s 至 %s\n- %s · %s\n- 结束原因 %s\n\n", title, p.Started, p.Finished, p.Mode, p.Topology, html.EscapeString(p.Stop))
	for _, section := range sections {
		fmt.Fprintf(&out, "## %s\n\n", section.Title)
		for _, note := range section.Notes {
			fmt.Fprintf(&out, "- %s\n", html.EscapeString(note))
		}
		out.WriteByte('\n')
		for _, table := range section.Tables {
			if len(table.Rows) == 0 {
				continue
			}
			fmt.Fprintf(&out, "### %s\n\n| %s |\n|%s\n", table.Title, strings.Join(table.Headers, " | "), strings.Repeat(" --- |", len(table.Headers)))
			for _, row := range table.Rows {
				for _, cell := range row {
					value := strings.ReplaceAll(strings.ReplaceAll(html.EscapeString(cell), "|", "\\|"), "\n", " ")
					fmt.Fprintf(&out, "| %s ", value)
				}
				out.WriteString("|\n")
			}
			out.WriteByte('\n')
		}
	}
	out.WriteString("[查看离线图表](report.html) · [查看指标](metrics.csv) · [查看成本明细](cost-analysis.csv)\n")
	return out.Bytes()
}
