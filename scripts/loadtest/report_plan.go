package main

import (
	"fmt"
	"strconv"
	"strings"
)

// number 保留真实零值，对缺失的预算和需求统一显示横线。
func number(v *float64, digits int) string {
	if v == nil {
		return "—"
	}
	if digits < 0 {
		return metric(*v)
	}
	return strconv.FormatFloat(*v, 'f', digits, 64)
}

// count 区分无需新增和缺失台数依据。
func count(n *int) string {
	if n == nil {
		return "—"
	}
	return strconv.Itoa(*n)
}

// management 将最直接的接单结论、规模边界和可追溯的计价口径按决策顺序排列。
func (d reportData) management() []reportSection {
	p, b, c := d.Planning, d.Plan, d.Costs
	n := c.CurrentServers
	current := b.Servers[n-1]
	// 步骤1、先回答基线、剩余额度和扩容起点，未能验证的金额不能当作零。
	summary := reportSection{ID: "decision", Title: "接单与扩容决策"}
	summary.Notes = []string{fmt.Sprintf("当前 %d 台每月 %.2f 元。MySQL %.2f 元，Redis（2 GB）%.2f 元，2 核 4 GB 应用服务器每台 %.2f 元。", n, b.Baseline, c.Database, c.Redis, c.Server)}
	if current.DailyCNY == nil {
		summary.Notes = append(summary.Notes, "当前可承载的日请求量、可接新客金额及扩容起点均待验证。缺失项见下方依据，不能按零负载接单。")
	} else {
		summary.Notes = append(summary.Notes, fmt.Sprintf("按%s容量折算，当前安全线为每日 %s 次业务、合计 %s 元。超过该金额先复测并评估扩容。", current.Confidence, number(current.DailyRequests, 0), number(current.DailyCNY, 2)))
		if current.RemainingCNY != nil {
			label := "仅为预测，接单待验证"
			if current.Confidence == "实测" {
				label = "超出后需要评估扩容"
			}
			summary.Notes = append(summary.Notes, fmt.Sprintf("老客每日 %.2f 元，最多可再承接每日 %.2f 元，%s。", *p.Existing, *current.RemainingCNY, label))
		} else {
			summary.Notes = append(summary.Notes, "老客金额未知，新增接单额度待验证。")
		}
	}
	if b.Price != nil {
		summary.Notes = append(summary.Notes, fmt.Sprintf("按每笔 %.8g 元、峰值 %.2f 倍测算，预留 %.1f%% 容量。", *b.Price, p.PeakFactor, 100*(1-d.Safety)))
	}
	if p.New != nil {
		for _, x := range b.Decisions {
			if x.NewCNY == *p.New {
				summary.Notes = append(summary.Notes, fmt.Sprintf("指定新客每天 %.2f 元，当前接单结论为%s。需 %s 台，新增 %s 台，每月总计 %s 元，增加 %s 元。", x.NewCNY, x.Accept, count(x.Required), count(x.Additional), number(x.Monthly, 2), number(x.Extra, 2)))
			}
		}
	}
	if len(b.Gaps) > 0 {
		summary.Notes = append(summary.Notes, strings.Join(b.Gaps, ""))
	}
	summary.Notes = append(summary.Notes, "下表按新客日消费列出所需台数与月费。横线表示依据不足。保留现有机器，月费仅含未升级的基础设施。")
	decisions := reportTable{Title: "新增客户与扩容预算（人民币）", Headers: strings.Fields(fmt.Sprintf("新客元/日 当前%d台接单 所需台数 新增台数 总计元/月 新增元/月 MySQL及Redis等升级 可信度 老客请求/日 新客请求/日 合计请求/日 平均QPS 峰值QPS 峰值并发 峰值HTTP/s", n))}
	for _, r := range b.Decisions {
		decisions.Rows = append(decisions.Rows, []string{metric(r.NewCNY), r.Accept, count(r.Required), count(r.Additional), number(r.Monthly, 2), number(r.Extra, 2), r.Upgrade, r.Confidence, number(r.ExistingRequests, 0), number(r.NewRequests, 0), number(r.Requests, 0), number(r.AvgQPS, -1), number(r.PeakQPS, -1), number(r.Concurrency, 0), number(r.HTTPRPS, -1)})
	}
	summary.Tables = []reportTable{decisions}
	// 步骤2、每个规模给出累计安全区间，月成本即使没有容量证据也独立可查。
	scale := reportSection{ID: "scaling", Title: "服务器数量与承载范围"}
	ranges := reportTable{Title: "共享资源未升级时的安全范围与月费", Headers: strings.Fields("台数 月费（元） 安全总额（元/日） 可新增元/日 安全请求/日 安全QPS 安全并发 安全HTTP/s 约束 可信度")}
	cost, amount := series{Label: "基础设施月费"}, series{Label: "每日总消费上限"}
	for _, r := range b.Servers {
		v := "—"
		if r.DailyCNY != nil {
			v = "0–" + number(r.DailyCNY, 2)
			amount.Values = append(amount.Values, point{float64(r.Servers), *r.DailyCNY})
		}
		cost.Values = append(cost.Values, point{float64(r.Servers), r.Monthly})
		ranges.Rows = append(ranges.Rows, []string{strconv.Itoa(r.Servers), number(&r.Monthly, 2), v, number(r.RemainingCNY, 2), number(r.DailyRequests, 0), number(r.SafeQPS, -1), number(r.SafeConcurrency, 0), number(r.SafeRPS, -1), r.Constraint, r.Confidence})
	}
	scale.Tables = []reportTable{ranges}
	scale.Charts = []chart{plot("基础设施月费（元）", "应用服务器台数", cost)}
	if len(amount.Values) > 0 {
		scale.Charts = append(scale.Charts, plot("安全日消费折算（元，含预测）", "应用服务器台数", amount))
	}
	// 步骤3、说明单笔计价、折算和所有未核实的依据，防止把模拟额度当作实际售价。
	detail := reportSection{ID: "pricing", Title: "模型售价与测算依据"}
	detail.Notes = []string{fmt.Sprintf("老客每日 %s 元。新老客户按相同的请求组合测算。比例来源为%s。", number(p.Existing, 2), d.MixSource),
		fmt.Sprintf("混合单价按模型请求占比加权。日请求量除以 86400 得平均 QPS，再乘 %.2f 得峰值。峰值并发按在途时间向上取整，HTTP 吞吐另计轮询及下载。请求数按期望值独立取整。", p.PeakFactor),
		"实测标签只表示基础容量来自经确认的等效环境复测。金额、请求量与成本均为折算。外部参考和未测规模只能作为预测。",
		fmt.Sprintf("独立共享上限按同一业务组合的总 QPS 计。MySQL %s，Redis %s，负载均衡 %s，网络 %s，异步队列 %s。", positive(c.SharedQPS.MySQL), positive(c.SharedQPS.Redis), positive(c.SharedQPS.ALB), positive(c.SharedQPS.Network), positive(c.SharedQPS.Async))}
	if p.Equivalent {
		detail.Notes = append(detail.Notes, "操作者提供的等效依据为"+p.Evidence)
	}
	detail.Notes = append(detail.Notes, d.Capacity.Assumptions...)
	models := reportTable{Title: "每笔业务的价格与占用", Headers: strings.Fields("业务 模型 占比 计费规则 元/笔 在途秒 HTTP/笔 来源或缺失原因")}
	for _, q := range d.Pricing.Quotes {
		price, source := strconv.FormatFloat(q.CNY, 'g', 10, 64), q.Source
		if q.Missing != "" {
			price, source = "—", q.Missing
		}
		models.Rows = append(models.Rows, []string{q.Kind, q.Name, fmt.Sprintf("%.2f%%", q.Share*100), q.Rule, price, number(&q.Seconds, 4), metric(q.HTTP), source})
	}
	detail.Tables = []reportTable{models}
	return []reportSection{summary, scale, detail}
}
