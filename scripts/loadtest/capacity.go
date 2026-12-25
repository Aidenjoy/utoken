package main

import (
	"errors"
	"fmt"
	"math"
	"time"
)

// CapacitySearch 分开记录单机和双机的探测边界，只有独立复测通过才输出持续承载量。
type CapacitySearch struct {
	Cluster                            *CapacitySearch `json:",omitempty"`
	DrainVerified                      bool
	Budget, ProbePassed, FirstRejected int
	HoldSeconds                        int
	Reason                             string
}

// capacitySweep 只测试已通过核验、签名挑战及对账的隔离节点。双机从头升压，单机档位不参与计算。
// 接近保护线时结束探测。硬保护、失去监控或业务连接恢复时立即退出，不重试。
func (r *run) capacitySweep(topology string, bases []string, search *CapacitySearch) error {
	if !search.DrainVerified || !r.s.Isolated || !r.s.Audit.Passed {
		return errors.New("容量探测缺少隔离证据")
	}
	hold := 2 * time.Minute
	if r.opt.Stability {
		hold = r.cfg.Stability
	}
	search.HoldSeconds = int(hold.Seconds())
	search.Budget = r.cap
	fmt.Printf("%s容量探测 · 每档 %s · 复测 %s · 资源预算最多 %d 并发 · 不限制每秒业务数\n", topologyName(topology), r.cfg.Duration, hold, r.cap)
	// 步骤1、从一项在途业务起步。根据刚完成的实际资源占用控制下一次增量。
	var accepted []Stage
	var reference Stage
	n := 1
	for {
		start := len(r.s.Samples)
		st, err := r.stage(topology, "step", n, r.cfg.Duration, bases)
		if err != nil {
			return err
		}
		if !st.Stable {
			search.FirstRejected, search.Reason = n, fmt.Sprintf("%d 并发停止升压。%s", n, st.Reason)
			if err := r.audit(); err != nil {
				return err
			}
			if n-search.ProbePassed <= 1 || search.ProbePassed == 0 {
				break
			}
			// 软停止时所有在途操作已排空，先核对隔离账本，再试区间内更低的压力。
			n = (search.ProbePassed + n) / 2
			continue
		}
		if st.HTTPPeak == 0 || st.Peak != n {
			last := &r.s.Stages[len(r.s.Stages)-1]
			last.Stable, last.Reason = false, "未观察到目标业务并发或网关在途请求，停止容量探测"
			return errors.New(last.Reason)
		}
		// 步骤2、发现吞吐停滞且延迟恶化，在已达标与出现拐点的两档之间继续缩小区间。
		// 固定拐点前的对照档，防止多次小幅加压掩盖累计的延迟增长。
		if reference.QPS > 0 && (st.QPS < reference.QPS*0.9 || st.QPS <= reference.QPS*1.05 && st.P95 >= reference.P95*1.5) {
			search.FirstRejected = n
			search.Reason = fmt.Sprintf("出现性能拐点信号。%d → %d 并发，%.2f → %.2f QPS，P95 %.1f → %.1f ms", reference.Concurrency, n, reference.QPS, st.QPS, reference.P95, st.P95)
			last := &r.s.Stages[len(r.s.Stages)-1]
			last.Stable, last.Reason = false, search.Reason
		} else {
			search.ProbePassed = n
			accepted = append(accepted, st)
			if search.FirstRejected == 0 && st.QPS > reference.QPS*1.05 {
				reference = st
			}
		}
		var cpu, pool float64
		for _, m := range r.s.Samples[start:] {
			cpu, pool = max(cpu, m.CPU, m.PeerCPU), max(pool, m.PeakPool)
		}
		peak := max(cpu/r.cfg.Limits.CPU, pool/r.cfg.Limits.Pool)
		if peak >= 0.9 {
			if search.FirstRejected == 0 {
				search.Reason = fmt.Sprintf("%d 并发时接近资源保护线，CPU 峰值 %.1f%%，连接池峰值 %.1f%%，未继续升压", n, cpu, pool)
			}
			break
		}
		if search.FirstRejected != 0 {
			if search.FirstRejected-search.ProbePassed <= 1 {
				break
			}
			n = (search.FirstRejected + search.ProbePassed) / 2
			continue
		}
		if n == r.cap {
			search.Reason = fmt.Sprintf("达到配置或主机资源预算 %d 并发，未观察到性能拐点", n)
			break
		}
		growth := 2.0
		if peak > 0 {
			growth = min(growth, 0.9/peak)
		}
		n = min(r.cap, max(n+1, int(math.Floor(float64(n)*growth))))
	}
	// 步骤3、另开稳定性窗口，不能用短档的最高 QPS 代替复测。接近资源线时退回上一达标档。
	fmt.Println(search.Reason)
	for i := len(accepted) - 1; i >= 0; i-- {
		base := accepted[i]
		st, err := r.stage(topology, "stability", base.Concurrency, hold, bases)
		if err != nil {
			return err
		}
		if st.sustained(search.HoldSeconds) && st.QPS >= base.QPS*0.9 {
			r.s.Evidence = append(r.s.Evidence, fmt.Sprintf("%s独立复测通过。%d 并发、%.2f QPS、%.0f 秒。%s", topologyName(topology), st.Peak, st.QPS, st.Seconds, search.Reason))
			return r.audit()
		}
		last := &r.s.Stages[len(r.s.Stages)-1]
		last.Stable = false
		if last.Reason == "" {
			last.Reason = "复测吞吐或平均在途低于目标的 90%，或有效样本不足"
		}
		search.FirstRejected = base.Concurrency
		search.Reason = fmt.Sprintf("%d 并发复测未通过。%s", base.Concurrency, last.Reason)
		fmt.Println(search.Reason)
		if err := r.audit(); err != nil {
			return err
		}
	}
	return errors.New("没有通过持续复测的并发档位")
}

// sustained 要求复测阶段确实维持过目标负载，排除只有瞬时峰值或少数慢请求的情况。
func (st Stage) sustained(seconds int) bool {
	return (st.Name == "stability" || st.Name == "confirm") && (st.Topology == "single" || st.Topology == "cluster" && st.Nodes["node1"] > 0 && st.Nodes["node2"] > 0) &&
		st.Stable && seconds > 0 && st.Seconds >= float64(seconds) &&
		st.Success >= max(30, 2*st.Concurrency) && st.Peak == st.Concurrency && st.MeanActive >= 0.9*float64(st.Concurrency) && st.HTTPPeak > 0
}

// confirmed 保留原单机报告和历史回放入口。
func (s Summary) confirmed() (Stage, bool) {
	return s.confirmedTopology("single")
}

// confirmedTopology 只接受同一拓扑、同一档位的短测和长稳配对，避免故障或恢复阶段覆盖复测结果。
func (s Summary) confirmedTopology(topology string) (Stage, bool) {
	search := s.Search
	if search != nil && topology == "cluster" {
		search = search.Cluster
	}
	if search == nil || !search.DrainVerified || !s.Isolated || !s.Audit.Passed {
		return Stage{}, false
	}
	probes := make(map[int]float64)
	for _, st := range s.Stages {
		if st.Topology != topology || !st.Stable {
			continue
		}
		if st.Name == "step" {
			probes[st.Concurrency] = st.QPS
			continue
		}
		if qps := probes[st.Concurrency]; qps > 0 && st.sustained(search.HoldSeconds) && st.QPS >= qps*0.9 {
			return st, true
		}
	}
	return Stage{}, false
}

// capacityVerdict 为命令行、网页和管理简报提供相同口径，明确分开业务并发、网关并发与吞吐。
func (s Summary) capacityVerdict() string {
	topology := "single"
	if s.Search != nil && s.Search.Cluster != nil {
		topology = "cluster"
	}
	st, ok := s.confirmedTopology(topology)
	if !ok {
		return topologyName(topology) + "持续并发未确认。请查看停止原因、各档实测和隔离对账结果。"
	}
	return fmt.Sprintf("%s复测通过的最高档为 %d 并发，持续 %.0f 秒，每秒成功完成 %.2f 笔业务。P95 %.1f ms，错误率 %.2f%%。平均在途业务 %.2f 笔，网关同时处理的 HTTP 请求平均 %.2f 个、单节点峰值 %d 个。", topologyName(topology), st.Peak, st.Seconds, st.QPS, st.P95, st.ErrorPct, st.MeanActive, st.MeanHTTP, st.HTTPPeak)
}
