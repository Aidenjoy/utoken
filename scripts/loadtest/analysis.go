package main

import (
	"fmt"
	"math"
	"strings"
)

// observed 仅保存达标阶段的实测下限及按安全系数折算的值，并发与吞吐可来自不同档。
type observed struct {
	Topology          string
	Peak, PeakAtQPS   int
	QPS, SafeQPS, RPS float64
	SafeConcurrency   int
	Knee              string
}

// forecast 描述假设下的增量与安全业务量，仅按吞吐及峰值系数估算，最终接单量还需检查并发和 HTTP。
type forecast struct {
	Servers                                         int
	QPS, Increment, SafeQPS, SafeDaily, SafeMonthly float64
}

// capacity 区分实测、计算值、假设预测与监控证据，未取到的比值保留 null。
type capacity struct {
	Single, Cluster, Failover, Recovery observed
	SharedAlerts                        []string
	EfficiencyPct                       *float64
	SerialFraction                      float64
	Forecast                            []forecast
	Evidence, Assumptions               []string
}

// measured 汇总指定拓扑的达标吞吐和实际峰值并发，拒绝把单节点结果记为双节点。
func (s Summary) measured(topology string) observed {
	o := observed{Topology: topology}
	if !s.Isolated || !s.Audit.Passed || !s.Cleaned {
		return o
	}
	if s.Search != nil && (topology == "single" || topology == "cluster") {
		// 探测档可能有短时尖峰。扩容及安全折算只采信另行复测的同一档。
		if st, ok := s.confirmedTopology(topology); ok {
			o.RPS = st.RPS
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
		if (topology == "cluster" || topology == "recovery") && (st.Nodes["node1"] == 0 || st.Nodes["node2"] == 0) {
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
			o.QPS, o.RPS = st.QPS, st.RPS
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
	c := capacity{Single: s.measured("single"), Cluster: s.measured("cluster"), Failover: s.measured("failover"), Recovery: s.measured("recovery")}
	// 步骤1、列出瓶颈信号。主机指标包含客户端和 Mock，无法单独归因给服务端。
	var cpu, memory, pool, redis, net float64 = -1, -1, -1, -1, -1
	var mysqlAlarm, redisAlarm, growing bool
	var appCPU, toolCPU float64
	l := s.Thresholds
	pending := -1
	for i, m := range s.Samples {
		cpu = max(cpu, m.CPU, m.PeerCPU)
		for _, proc := range m.Processes {
			switch proc.Name {
			case "node1", "node2":
				appCPU = max(appCPU, proc.CPU)
			case "client", "mock":
				toolCPU = max(toolCPU, proc.CPU)
			}
		}
		memory = max(memory, m.Memory, m.PeerMemory)
		mysqlAlarm = mysqlAlarm || m.MySQLWaiting > 0 || m.MySQLLockWait > 0 || m.MySQLDeadlocks > 0 || m.MySQLLong > 0
		redisAlarm = redisAlarm || m.RedisBlocked > 0 || m.RedisMB >= 240 || l.RedisMS > 0 && m.RedisMS >= l.RedisMS*0.9
		if i >= 3 && m.Pending >= max(4, l.Pending/5) {
			a, b, d := s.Samples[i-3].Pending, s.Samples[i-2].Pending, s.Samples[i-1].Pending
			growing = growing || a < b && b < d && d < m.Pending
		}
		redis = max(redis, m.RedisMS)
		net = max(net, m.NetMB, m.PeerNetMB)
		pending = max(pending, m.Pending)
		if m.DBMax > 0 && m.DBInUse >= 0 {
			pool = max(pool, m.PeakPool, 100*float64(m.DBInUse)/float64(m.DBMax))
		}
	}
	if len(s.Samples) == 0 {
		c.Evidence = []string{"没有取得有效监控采样。请检查预检结果和结束原因。"}
	} else {
		c.Evidence = append(c.Evidence, fmt.Sprintf("采样峰值为主机 CPU %s%%、内存 %s%%、连接池使用率 %s%%、Redis %s ms、网络 %s MiB/s、待处理任务 %s。", metric(cpu), metric(memory), metric(pool), metric(redis), metric(net), metric(float64(pending))))
	}
	if l.Pool > 0 && pool >= l.Pool*0.9 {
		c.SharedAlerts = append(c.SharedAlerts, "数据库连接池")
	}
	if mysqlAlarm {
		c.SharedAlerts = append(c.SharedAlerts, "MySQL 锁等待、长事务或死锁")
	}
	if redisAlarm {
		c.SharedAlerts = append(c.SharedAlerts, "Redis")
	}
	if l.Network > 0 && net >= l.Network*0.9 {
		c.SharedAlerts = append(c.SharedAlerts, "网络")
	}
	if growing || l.Pending > 0 && pending*10 >= l.Pending*9 {
		c.SharedAlerts = append(c.SharedAlerts, "异步队列")
	}
	if len(c.SharedAlerts) > 0 {
		c.Evidence = append(c.Evidence, "共享瓶颈信号涉及"+strings.Join(c.SharedAlerts, "、")+"。先排查或升级后复测，升级报价待确认。")
	}
	if l.CPU > 0 && appCPU >= 2*l.CPU*0.9 {
		c.Evidence = append(c.Evidence, fmt.Sprintf("应用 CPU 瓶颈信号。单个网关峰值 %.1f%%，接近两核保护线。", appCPU))
	}
	if l.ToolCPU > 0 && toolCPU >= l.ToolCPU*0.9 {
		c.Evidence = append(c.Evidence, fmt.Sprintf("客户端或 Mock 峰值 %.1f%%，接近工具保护线，建议独立发压。", toolCPU))
	}
	if l.CPU > 0 && cpu >= 0.9*l.CPU || l.Memory > 0 && memory >= 0.9*l.Memory {
		c.Evidence = append(c.Evidence, "应用主机 CPU 或内存接近保护线。对照进程采样排查网关、客户端和 Mock 的资源争用。")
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
	// 步骤2、只在成对的单、双实例样本间比较效率。外部参考值不混入实测。
	q1, q2 := c.Single.QPS, c.Cluster.QPS
	if q1 > 0 && q2 > 0 {
		eff := 100 * q2 / (2 * q1)
		c.EfficiencyPct = &eff
		c.Assumptions = append(c.Assumptions, fmt.Sprintf("双实例吞吐效率 %.1f%%，按双实例 QPS 除以单实例 QPS 的两倍计算。受加压上限、同机开销和分流方式影响。", eff))
	}
	if s.Mode == "离线测算" && s.Planning.Reference != nil {
		ref := s.Planning.Reference
		q1, q2 = ref.Single.QPS, ref.Dual.QPS
		c.Assumptions = append(c.Assumptions, fmt.Sprintf("外部参考来源为%s，单机 %.2f QPS、双机 %.2f QPS，效率 %.1f%%。仅供预测。", ref.Source, q1, q2, 50*q2/q1))
	} else if !s.Completed || !s.DualHost || s.Search == nil || c.Failover.QPS <= 0 || c.Recovery.QPS <= 0 {
		c.Assumptions = append(c.Assumptions, "缺少完整的双机容量复测、故障与恢复证据，不从单机或本地双进程推算多机。")
		return c
	}
	if q1 <= 0 || q2 <= 0 || len(c.SharedAlerts) > 0 {
		c.Assumptions = append(c.Assumptions, "缺少成对复测或出现共享资源瓶颈，停止扩容外推。")
		return c
	}
	c.SerialFraction = max(0.1, min(1, 2*q1/q2-1))
	c.Assumptions = append(c.Assumptions, fmt.Sprintf("扩容以双机复测或外部参考为基准。Amdahl 串行占比取 2×单机 QPS÷双机 QPS−1，限制为 10%% 至 100%%，本轮为 %.1f%%。3–20 台均为预测。", 100*c.SerialFraction))
	bound, _ := s.Costs.SharedQPS.limit()
	last := q2
	for n := 3; n <= 20; n++ {
		factor := float64(n) * (1 + c.SerialFraction) / (2 * (1 + float64(n-1)*c.SerialFraction))
		q := min(bound, q2*factor)
		safe := q * s.Safety
		daily := safe * 86400 / s.Planning.PeakFactor
		c.Forecast = append(c.Forecast, forecast{n, q, q - last, safe, daily, daily * 30})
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
	case "recovery":
		return "恢复双端"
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
