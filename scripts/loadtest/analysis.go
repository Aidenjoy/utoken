package main

import (
	"fmt"
	"math"
	"strings"
)

// observed 仅保存达标阶段的实测下限及按安全系数折算的值，并发与吞吐可来自不同档。
type observed struct {
	Topology        string
	Peak, PeakAtQPS int
	QPS, SafeQPS    float64
	SafeConcurrency int
	Knee            string
}

// forecast 描述假设下的增量与安全业务量，月按 30 天连续满负荷折算。
type forecast struct {
	Servers                                         int
	QPS, Increment, SafeQPS, SafeDaily, SafeMonthly float64
}

// capacity 区分实测、计算值、假设预测与监控证据，未取到的比值保留 null。
type capacity struct {
	Single, Cluster, Failover observed
	EfficiencyPct             *float64
	SerialFraction            float64
	Forecast                  []forecast
	Evidence, Assumptions     []string
}

// measured 汇总指定拓扑的达标吞吐和实际峰值并发，拒绝把单节点结果记为双节点。
func (s Summary) measured(topology string) observed {
	o := observed{Topology: topology}
	if !s.Isolated || !s.Audit.Passed {
		return o
	}
	if s.Search != nil {
		// 探测档可能有短时尖峰。扩容及安全折算只采信另行复测的同一档。
		if st, ok := s.confirmed(); ok && topology == "single" {
			o.Peak, o.PeakAtQPS, o.QPS = st.Peak, st.Peak, st.QPS
			o.SafeConcurrency = int(math.Floor(float64(st.Peak) * s.Safety))
			o.SafeQPS = st.QPS * s.Safety
		}
		return o
	}
	var prev Stage
	for _, st := range s.Stages {
		if st.Topology != topology || (st.Name != "step" && st.Name != "stability") || st.Total == 0 {
			continue
		}
		if topology == "cluster" && (st.Nodes["node1"] == 0 || st.Nodes["node2"] == 0) {
			continue
		}
		if !st.Stable || st.Success == 0 {
			continue
		}
		// 同一拓扑加压后吞吐停滞且尾延迟升高，仅作为拐点信号，不能断言绝对上限。
		if prev.QPS > 0 && st.Rate == 0 && st.Peak > prev.Peak && st.QPS <= prev.QPS*1.05 && prev.P95 > 0 && st.P95 >= prev.P95*1.5 && o.Knee == "" {
			o.Knee = fmt.Sprintf("并发 %d→%d，QPS %.2f→%.2f，P95 %.1f→%.1f ms", prev.Peak, st.Peak, prev.QPS, st.QPS, prev.P95, st.P95)
		}
		if o.Knee != "" {
			break
		}
		o.Peak = max(o.Peak, st.Peak)
		if st.QPS > o.QPS {
			o.QPS = st.QPS
			o.PeakAtQPS = st.Peak
		}
		prev = st
	}
	o.SafeConcurrency = int(math.Floor(float64(o.Peak) * s.Safety))
	o.SafeQPS = o.QPS * s.Safety
	return o
}

// analyzeCapacity 使用观测到的单、双实例吞吐拟合共享开销，再按外部容量约束裁剪预测。
func (s Summary) analyzeCapacity() capacity {
	c := capacity{Single: s.measured("single"), Cluster: s.measured("cluster"), Failover: s.measured("failover")}
	// 步骤1、列出瓶颈信号。主机指标包含客户端和 Mock，无法单独归因给服务端。
	var cpu, pool, redis, net float64 = -1, -1, -1, -1
	pending := -1
	for _, m := range s.Samples {
		cpu = max(cpu, m.CPU)
		redis = max(redis, m.RedisMS)
		net = max(net, m.NetMB)
		pending = max(pending, m.Pending)
		if m.DBMax > 0 && m.DBInUse >= 0 {
			pool = max(pool, m.PeakPool, 100*float64(m.DBInUse)/float64(m.DBMax))
		}
	}
	if len(s.Samples) == 0 {
		c.Evidence = []string{"没有取得有效监控采样。请检查预检结果和结束原因。"}
	} else {
		c.Evidence = append(c.Evidence, fmt.Sprintf("采样峰值为主机 CPU %s%%、连接池使用率 %s%%、Redis %s ms、网络 %s MiB/s、待处理任务 %s。", metric(cpu), metric(pool), metric(redis), metric(net), metric(float64(pending))))
	}
	if pool >= 80 {
		c.Evidence = append(c.Evidence, "数据库池峰值达到 80%，先核对连接等待次数与事务时间，再决定是否扩应用。")
	}
	if cpu >= 80 {
		c.Evidence = append(c.Evidence, "主机 CPU 峰值达到 80%，需按进程核对客户端与 Mock 开销并分机复测。")
	}
	for _, st := range s.Stages {
		if st.Name != "step" && st.Name != "stability" {
			continue
		}
		if st.Topology == "cluster" && (st.Nodes["node1"] == 0 || st.Nodes["node2"] == 0) {
			c.Evidence = append(c.Evidence, fmt.Sprintf("双实例并发 %d 缺少两端处理证据，已从容量统计排除。", st.Concurrency))
		}
		if !st.Stable {
			c.Evidence = append(c.Evidence, fmt.Sprintf("%s并发 %d 未达标，错误率 %.2f%%，P95 %.1f ms。%s", topologyName(st.Topology), st.Concurrency, st.ErrorPct, st.P95, st.Reason))
			break
		}
	}
	// 步骤2、按 Amdahl 模型推算边际收益，避免将上限未知的下限值直接按台数相乘。
	q1, q2 := c.Single.QPS, c.Cluster.QPS
	if q1 <= 0 && q2 <= 0 {
		c.Assumptions = []string{"缺少达标的单或双实例阶梯，暂不预测扩容。"}
		return c
	}
	c.SerialFraction = 0.25
	if q1 > 0 && q2 > 0 {
		eff := 100 * q2 / (2 * q1)
		c.EfficiencyPct = &eff
		c.SerialFraction = max(0.1, min(1, 2*q1/q2-1))
		c.Assumptions = append(c.Assumptions, fmt.Sprintf("双实例效率 %.1f%%，按两组达标 QPS 下限之比除以 2 计算。串行占比取 2×单实例 QPS÷双实例 QPS−1，限制在 10%% 至 100%%。", eff))
		if c.Single.Knee == "" || c.Cluster.Knee == "" {
			c.Assumptions = append(c.Assumptions, "至少一组未找到拐点，相同发压上限会掩盖扩容收益。效率只反映本次负载，预测增量为零也不能证明加机器无效。")
		}
	} else {
		c.Assumptions = append(c.Assumptions, "缺少单、双实例成对观测，假设共享串行开销为 25%。")
	}
	base, n0 := q1, 1
	if q2 > 0 {
		base, n0 = q2, 2
	}
	limits := s.Costs.SharedQPS
	bound := math.Inf(1)
	for _, x := range []float64{limits.MySQL, limits.Redis, limits.ALB, limits.Network, limits.Async} {
		if x > 0 {
			bound = min(bound, x)
		}
	}
	c.Assumptions = append(c.Assumptions,
		fmt.Sprintf("按 %d 实例 %.2f QPS 校准，假设串行占比 %.1f%%。预测按 N÷[1+(N−1)×串行占比] 的相对倍率折算。", n0, base, 100*c.SerialFraction),
		fmt.Sprintf("共享资源 QPS 上限假设为 MySQL %s、Redis %s、ALB %s、网络 %s、异步任务 %s。取已填值的最小值，未知项只通过串行占比近似反映。", positive(limits.MySQL), positive(limits.Redis), positive(limits.ALB), positive(limits.Network), positive(limits.Async)))
	if bound < base {
		c.Assumptions = append(c.Assumptions, "配置的共享上限低于已测下限，请复核业务比例和限额。预测仍按较小值约束。")
	}
	last := base
	for n := n0 + 1; n <= 10; n++ {
		q := base * float64(n) / float64(n0) * (1 + float64(n0-1)*c.SerialFraction) / (1 + float64(n-1)*c.SerialFraction)
		q = min(bound, q)
		if c.SerialFraction == 1 {
			q = min(bound, base)
		}
		safe := q * s.Safety
		c.Forecast = append(c.Forecast, forecast{n, q, q - last, safe, safe * 86400, safe * 86400 * 30})
		last = q
	}
	return c
}

// topologyName 将原始拓扑编码转为中文，不把本地多实例解释为多机。
func topologyName(name string) string {
	switch name {
	case "single":
		return "单实例"
	case "cluster":
		return "双实例"
	case "failover":
		return "摘除一端"
	}
	return name
}

// metric 以统一精度展示非负观测值，负数为采集端约定的缺测标识。
func metric(n float64) string {
	if n < 0 {
		return "—"
	}
	if n > 0 && n < 0.01 {
		return "<0.01"
	}
	return strings.TrimSuffix(fmt.Sprintf("%.2f", n), ".00")
}

// positive 仅在观测到正吞吐或已知上限时展示数值。
func positive(n float64) string {
	if n <= 0 {
		return "未知"
	}
	return metric(n)
}
