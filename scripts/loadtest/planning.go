package main

import (
	"errors"
	"math"
	"slices"
	"strings"
)

// PlanningConfig 只接受业务统计与容量依据。未提供老客金额不能解释成零。
type PlanningConfig struct {
	Existing    *float64           `yaml:"existing_daily_cny"`
	New         *float64           `yaml:"new_daily_cny"`
	Daily       []float64          `yaml:"daily_cny"`
	PeakFactor  float64            `yaml:"peak_factor"`
	MixVerified bool               `yaml:"mix_verified"`
	Equivalent  bool               `yaml:"production_equivalent"`
	Evidence    string             `yaml:"equivalence_basis"`
	Reference   *ReferenceCapacity `yaml:"reference"`
}

// ReferenceCapacity 仅供离线测算录入已有的成对复测下限。不会修改本轮实测数据。
type ReferenceCapacity struct {
	Source string        `yaml:"source"`
	Single CapacityPoint `yaml:"single"`
	Dual   CapacityPoint `yaml:"dual"`
}

// CapacityPoint 三项约束须来自同一稳定窗口，均未扣除规划余量。
type CapacityPoint struct {
	QPS        float64 `yaml:"qps"`
	Concurrent float64 `yaml:"concurrency"`
	HTTP       float64 `yaml:"http_rps"`
}

// defaultPlanning 默认按三倍业务高峰试算。业务分布与生产等效性默认未确认。
func defaultPlanning() PlanningConfig {
	return PlanningConfig{Daily: []float64{100, 500, 1000, 2000, 5000, 10000, 20000, 30000, 50000, 100000}, PeakFactor: 3}
}

// validate 只接受非负有限金额、有效峰值和有来源的完整成对参考。
func (p PlanningConfig) validate() error {
	if len(p.Daily) == 0 || len(p.Daily) > 100 || !(p.PeakFactor >= 1 && p.PeakFactor <= 86400) {
		return errors.New("planning 需要 1–100 档 daily_cny 和 1–86400 的 peak_factor")
	}
	amounts := slices.Clone(p.Daily)
	if p.New != nil {
		amounts = append(amounts, *p.New)
	}
	for _, x := range amounts {
		if !(x > 0 && x <= 1e12) {
			return errors.New("新增客户日消费金额应为不超过 1e12 的正数")
		}
	}
	if p.Existing != nil && !(*p.Existing >= 0 && *p.Existing <= 1e12) {
		return errors.New("已有客户日消费越界")
	}
	if p.Equivalent && strings.TrimSpace(p.Evidence) == "" {
		return errors.New("生产等效确认必须提供 equivalence_basis")
	}
	if r := p.Reference; r != nil {
		if strings.TrimSpace(r.Source) == "" {
			return errors.New("外部复测数据需填写 planning.reference.source")
		}
		for _, pt := range []CapacityPoint{r.Single, r.Dual} {
			if !(pt.QPS >= 1e-9 && pt.QPS <= 1e9 && pt.HTTP >= pt.QPS && pt.HTTP <= 1e12 && pt.Concurrent >= 1 && pt.Concurrent <= 1e9 && math.Trunc(pt.Concurrent) == pt.Concurrent) {
				return errors.New("单、双机参考须同时提供同档有效 qps、整数 concurrency 和不小于 qps 的 http_rps")
			}
		}
	}
	return nil
}

// limit 取所有已知共享上限的最小值，零表示没有该资源的独立测试证据。
func (l sharedCaps) limit() (float64, string) {
	bound := math.Inf(1)
	var names []string
	for i, v := range []float64{l.MySQL, l.Redis, l.ALB, l.Network, l.Async} {
		if v <= 0 || v > bound {
			continue
		}
		if v < bound {
			names = nil
			bound = v
		}
		names = append(names, []string{"MySQL", "Redis", "负载均衡", "网络", "异步队列"}[i])
	}
	return bound, strings.Join(names, "、")
}

// businessPlan 与渲染格式无关，JSON 中的 null 对应未取得依据的值。
type businessPlan struct {
	Price, Seconds, HTTP *float64
	Baseline             float64
	Gaps                 []string
	Servers              []serverRange
	Decisions            []decision
}

// serverRange 描述单一规格在约束下可支持的总业务及扣除存量后的增量。
type serverRange struct {
	Servers                                                                  int
	Monthly                                                                  float64
	SafeQPS, SafeConcurrency, SafeRPS, DailyRequests, DailyCNY, RemainingCNY *float64
	Constraint, Confidence                                                   string
}

// decision 记录同一请求组合下老客与新客叠加的需求和保留现有节点的扩容预算。
type decision struct {
	NewCNY                                                                         float64
	ExistingRequests, NewRequests, Requests, AvgQPS, PeakQPS, Concurrency, HTTPRPS *float64
	Required, Additional                                                           *int
	Monthly, Extra                                                                 *float64
	Accept, Upgrade, Confidence                                                    string
}

// plan 从单笔价格、占用时间和 HTTP 次数构造业务需求，所有组合使用同一负载口径。
func (s Summary) plan(c capacity) businessPlan {
	p, cost := s.Planning, s.Costs
	b := businessPlan{Baseline: cost.monthly(cost.CurrentServers)}
	// 步骤1、按请求份额加权。任何非零权重模型缺价时，不能用其余模型均价填补。
	var price, seconds, http, weight float64
	missingPrice := false
	for _, q := range s.Pricing.Quotes {
		if q.Missing != "" || !(q.CNY >= 0 && q.CNY <= 1e12) {
			missingPrice = true
			b.Gaps = append(b.Gaps, q.Kind+" "+q.Name+" 缺少有效计费或负载依据。"+q.Missing)
		}
		if !(q.Share > 0 && q.Share <= 1 && q.HTTP >= 1 && q.HTTP <= 1e9 && q.Seconds >= 0 && q.Seconds <= 1e9) {
			missingPrice = true
			continue
		}
		weight += q.Share
		price += q.CNY * q.Share
		seconds += q.Seconds * q.Share
		http += q.HTTP * q.Share
	}
	if math.Abs(weight-1) < 1e-9 {
		b.Seconds, b.HTTP = &seconds, &http
	}
	if b.HTTP != nil && !missingPrice && price >= 1e-12 {
		b.Price = &price
	} else {
		b.Gaps = append(b.Gaps, "完整的模型组合单价未知或为零，不能按金额反推业务量。")
	}
	if !s.Pricing.Verified {
		b.Gaps = append(b.Gaps, "模型售价及计费参数未经业务确认。")
	}
	if !p.MixVerified {
		b.Gaps = append(b.Gaps, "调用比例与峰值系数未校准，负载仅作情景预测。")
	}
	if p.Existing == nil {
		b.Gaps = append(b.Gaps, "未填写老客日消费，不能确认合计负载和剩余接单额度。")
	}
	if !p.Equivalent {
		b.Gaps = append(b.Gaps, "缺少生产等效依据，不能据此承诺接单。")
	}
	// 步骤2、仅以独立复测下限或注明来源的外部参考建立容量曲线。
	var one, two CapacityPoint
	external := s.Mode == "离线测算" && p.Reference != nil
	if external {
		one, two = p.Reference.Single, p.Reference.Dual
		b.Gaps = append(b.Gaps, "引用外部容量资料，仅作预测，未在本轮实测。")
	} else if s.Search != nil && s.Completed && s.Cleaned && s.Isolated && s.Audit.Passed {
		one = CapacityPoint{c.Single.QPS, float64(c.Single.Peak), c.Single.RPS}
		if s.DualHost && c.Failover.QPS > 0 && c.Recovery.QPS > 0 {
			two = CapacityPoint{c.Cluster.QPS, float64(c.Cluster.Peak), c.Cluster.RPS}
		}
	}
	if two.QPS <= 0 {
		b.Gaps = append(b.Gaps, "没有成对的单机、双机持续复测及故障恢复证据，多机承载量待验证。")
	}
	if len(c.SharedAlerts) > 0 {
		b.Gaps = append(b.Gaps, "共享资源需排查或升级，费用待确认。"+strings.Join(c.SharedAlerts, "、"))
	}
	if cost.SharedQPS.MySQL == 0 || cost.SharedQPS.Redis == 0 {
		b.Gaps = append(b.Gaps, "MySQL 或 Redis 独立上限未知，扩容前须复测。")
	}
	bound, resource := cost.SharedQPS.limit()
	verified := p.Equivalent && p.MixVerified && s.Pricing.Verified && !external
	for n := 1; n <= 20; n++ {
		row := serverRange{Servers: n, Monthly: cost.monthly(n), Confidence: "数据不足", Constraint: "待复测"}
		pt := one
		if n == 2 {
			pt = two
		}
		if n > 2 {
			pt = CapacityPoint{}
			if n-3 < len(c.Forecast) && two.QPS > 0 {
				q := c.Forecast[n-3].QPS
				pt = CapacityPoint{q, two.Concurrent * q / two.QPS, two.HTTP * q / two.QPS}
			}
		}
		if pt.QPS > 0 && pt.HTTP > 0 && pt.Concurrent > 0 && len(c.SharedAlerts) == 0 {
			// 业务并发按整数预留，HTTP 放大包含轮询和下载。向下取整避免超出安全线。
			con, rps := math.Floor(pt.Concurrent*s.Safety), pt.HTTP*s.Safety
			q := pt.QPS * s.Safety
			row.Constraint = "业务吞吐"
			if q >= bound*s.Safety {
				q = bound * s.Safety
				row.Constraint = resource
			}
			if b.Seconds != nil && (con == 0 || seconds > 0 && con/seconds < q) {
				q = 0
				if seconds > 0 {
					q = con / seconds
				}
				row.Constraint = "业务并发"
			}
			if b.HTTP != nil && rps/http < q {
				q = rps / http
				row.Constraint = "HTTP 吞吐"
			}
			daily := math.Floor(q * 86400 / p.PeakFactor)
			row.SafeQPS, row.SafeConcurrency, row.SafeRPS, row.DailyRequests = &q, &con, &rps, &daily
			if b.Price == nil {
				b.Servers = append(b.Servers, row)
				continue
			}
			amount := math.Floor(daily*price*100) / 100
			row.DailyCNY = &amount
			row.Confidence = "预测"
			if n <= 2 && verified {
				row.Confidence = "实测"
			}
			if p.Existing != nil {
				left := max(0, amount-*p.Existing)
				row.RemainingCNY = &left
			}
		}
		b.Servers = append(b.Servers, row)
	}
	// 步骤3、逐一评估每笔新增订单。扩容费用不抵扣已有机器，未获报价的升级不填零。
	amounts := slices.Clone(p.Daily)
	if p.New != nil {
		amounts = append(amounts, *p.New)
	}
	slices.Sort(amounts)
	for _, x := range slices.Compact(amounts) {
		b.Decisions = append(b.Decisions, b.evaluateOrder(s, x, c.SharedAlerts))
	}
	return b
}

// evaluateOrder 先换算新老请求，再检查共享上限、当前余量和满足负载的最少节点数。
func (b businessPlan) evaluateOrder(s Summary, x float64, alerts []string) decision {
	p, cost := s.Planning, s.Costs
	d := decision{NewCNY: x, Confidence: "数据不足", Accept: "待验证", Upgrade: "待验证"}
	if len(alerts) > 0 {
		d.Upgrade = strings.Join(alerts, "、") + "需排查或升级，费用待确认"
	}
	if b.Price == nil {
		return d
	}
	added := x / *b.Price
	d.NewRequests = &added
	if p.Existing == nil {
		return d
	}

	old, total := *p.Existing / *b.Price, (*p.Existing+x) / *b.Price
	avg := total / 86400
	peak := avg * p.PeakFactor
	seconds, http := *b.Seconds, *b.HTTP
	con, rps := max(1.0, math.Ceil(peak*seconds)), peak*http
	d.ExistingRequests, d.Requests, d.AvgQPS, d.PeakQPS, d.Concurrency, d.HTTPRPS = &old, &total, &avg, &peak, &con, &rps
	if len(alerts) > 0 {
		return d
	}
	current := b.Servers[cost.CurrentServers-1]
	if blocked := cost.SharedQPS.exceeded(peak / s.Safety); blocked != "" {
		d.Upgrade = blocked + "需升级，费用待确认"
		if current.Confidence == "实测" {
			d.Accept = "不可以"
			d.Confidence = "预测"
		}
		return d
	}
	if current.DailyCNY == nil {
		return d
	}
	fits := *p.Existing+x <= *current.DailyCNY
	d.Confidence = "预测"
	if current.Confidence == "实测" {
		d.Accept = "不可以"
		if fits {
			d.Accept = "可以"
			d.Confidence = "实测"
		}
	}
	d.Upgrade = "MySQL、Redis 上限待验证"
	if cost.SharedQPS.MySQL > 0 && cost.SharedQPS.Redis > 0 {
		d.Upgrade = "均在配置上限内"
	}
	for _, r := range b.Servers {
		if r.DailyCNY == nil || *p.Existing+x > *r.DailyCNY || !fits && r.Servers <= cost.CurrentServers {
			continue
		}
		need := r.Servers
		extra := max(0, need-cost.CurrentServers)
		monthly := cost.monthly(cost.CurrentServers + extra)
		delta := monthly - b.Baseline
		d.Required, d.Additional, d.Monthly, d.Extra = &need, &extra, &monthly, &delta
		return d
	}
	d.Upgrade += "，可验证范围内无方案"
	return d
}

// exceeded 罗列所有已超出安全容量的资源，不能只报告最早饱和的一项。
func (l sharedCaps) exceeded(qps float64) string {
	var names []string
	for i, v := range []float64{l.MySQL, l.Redis, l.ALB, l.Network, l.Async} {
		if v > 0 && qps > v {
			names = append(names, []string{"MySQL", "Redis", "负载均衡", "网络", "异步队列"}[i])
		}
	}
	return strings.Join(names, "、")
}
