package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var defaultMix = map[string]int{"text": 45, "sse": 25, "image": 12, "audio": 10, "video": 8}

const localOrigin = "http://loadtest.invalid"

// loadConn 把存活的压测连接与控制、监控连接分开统计。
type loadConn struct {
	*countedConn
	gauge *atomic.Int64
	once  sync.Once
}

// Close 关闭底层连接并且只扣减一次计数。
func (c *loadConn) Close() error { c.once.Do(func() { c.gauge.Add(-1) }); return c.Conn.Close() }

// clientFor 创建某个拓扑的专属池，客户端轮询不经过任何系统代理。
func (r *run) clientFor(bases []string) (*http.Client, *http.Transport) {
	cl := localClient(r.cfg.Timeout)
	t := cl.Transport.(*http.Transport)
	t.MaxIdleConns = r.cap * 2
	t.MaxIdleConnsPerHost = r.cap
	t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, e := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, addr)
		if e != nil {
			return nil, e
		}
		r.conns.Add(1)
		return &loadConn{countedConn: &countedConn{conn, &r.in, &r.out}, gauge: &r.conns}, nil
	}
	cl.Transport = &guardedTransport{RoundTripper: t, run: r, bases: bases, statuses: map[string]int{}, nodes: map[string]int{}}
	return cl, t
}

// probe 在模型请求之前对每个入口做无业务内容的签名挑战，失败即退出。
func (r *run) probe() error {
	var bases []string
	for _, p := range r.nodes {
		bases = append(bases, p.base)
	}
	if r.cfg.Target != "" {
		bases = append(bases, r.cfg.Target)
	}
	for _, base := range bases {
		cl, t := r.clientFor([]string{base})
		q, _ := http.NewRequestWithContext(r.ctx, "GET", localOrigin+"/_probe", nil)
		resp, e := cl.Do(q)
		if e != nil {
			return errors.New("隔离入口签名挑战失败，未发送模型请求")
		}
		resp.Body.Close()
		t.CloseIdleConnections()
		if resp.StatusCode != 204 {
			return errors.New("隔离入口未就绪")
		}
	}
	r.s.Evidence = append(r.s.Evidence, fmt.Sprintf("%d 个入口通过本次随机签名挑战。仅向封装路径发压，节点内部恢复真实 Relay 路由。", len(bases)))
	return nil
}

// histogram 使用十分之一毫秒桶统计百分位，常驻内存与时长及请求数量解耦。
type histogram map[int]int

// quantiles 按最近秩定义计算三个百分位。
func (h histogram) quantiles(n int) (float64, float64, float64) {
	keys := make([]int, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var q [3]float64
	cum := 0
	for _, k := range keys {
		cum += h[k]
		for i, p := range []int{50, 95, 99} {
			if q[i] == 0 && cum*100 >= n*p {
				q[i] = float64(k) / 10
			}
		}
	}
	return q[0], q[1], q[2]
}

// aggregate 累加业务请求和流式指标，下载与轮询归属于最初的业务请求。
type aggregate struct {
	Stage
	node1OK, node2OK                 bool
	lat                              histogram
	first, stream, extra, video      time.Duration
	busy                             time.Duration
	ttftCount, extraCount, generated int
}

// add 核验预期故障后再计成功数，HTTP 状态码保持原样。
func (a *aggregate) add(x Result) {
	a.Total++
	a.busy += x.Duration
	a.Kinds[x.Kind]++

	if x.Node != "" {
		a.Nodes[x.Node]++
	}
	a.Polls += x.Polls
	a.Bytes += x.Bytes
	a.lat[max(1, int(x.Duration/(100*time.Microsecond)))]++
	if x.Timeout {
		a.Timeouts++
	}
	if strings.HasSuffix(x.Kind, "sse") {
		a.Streams++
		if x.Interrupted {
			a.Interrupted++
		}
		if x.FirstToken > 0 {
			a.first += x.FirstToken
			a.ttftCount++
		}
		if x.Tokens > 1 && x.StreamDuration > 0 {
			a.stream += x.StreamDuration
			a.generated += x.Tokens - 1
		}
	}
	if strings.HasSuffix(x.Kind, "video") {
		a.Videos++
		if x.Error == "" {
			a.VideoSuccess++
			a.video += x.Duration
		}
	}
	if x.Error != "" {
		a.Errors++
		if a.Reason == "" {
			a.Reason = x.Kind + " " + x.Error
		}
		return
	}
	a.Success++
	a.node1OK = a.node1OK || x.Node == "node1"
	a.node2OK = a.node2OK || x.Node == "node2"
	if x.Upstream > 0 && x.Duration >= x.Upstream {
		a.extra += x.Duration - x.Upstream
		a.extraCount++
	}
}

// stage 在固定并发或固定到达率下发起有界负载，停止后等待已发请求结算。
func (r *run) stage(topology, name string, n int, duration time.Duration, bases []string) (Stage, error) {
	client, t := r.clientFor(bases)
	defer t.CloseIdleConnections()
	a := aggregate{Stage: Stage{Name: name, Topology: topology, Concurrency: n, Nodes: map[string]int{}, Kinds: map[string]int{}}, lat: histogram{}}
	smoke := []string{"auth", "smoke-text", "retry", "refund", "smoke-sse", "smoke-image", "smoke-audio", "smoke-video", "smoke-videofail"}
	if name == "step" || name == "stability" {
		a.Rate = r.cfg.Rate
	}
	sharedHost := name != "smoke" && r.s.SharedHost && !(r.opt.Capacity && r.s.Search.DrainVerified)
	if sharedHost {
		a.Rate = min(a.Rate, 10*n)
	}
	var mix []string
	for _, k := range []string{"text", "sse", "image", "audio", "video"} {
		for i := 0; i < r.cfg.Mix[k]; i++ {
			mix = append(mix, k)
		}
	}
	firstSample := len(r.s.Samples)
	if r.opt.Capacity {
		if err := r.checkDrained(); err != nil {
			return Stage{}, err
		}
		if name != "smoke" {
			fmt.Printf("开始 %s · 目标并发 %d · 计划 %s\n", name, n, duration)
		}
	}
	start := time.Now()
	before, retries := r.requests.Load(), r.s.Mock.Retries
	var peak, seq, drops atomic.Int64
	var draining atomic.Bool
	results := make(chan Result, max(64, n*2))
	ctx, cancel := context.WithCancel(r.ctx)
	defer cancel()
	// 步骤1、每个 worker 同时最多处理一个请求。开放模型错过的到达事件不补发。
	var wg sync.WaitGroup
	var arrivals chan struct{}
	if a.Rate > 0 {
		arrivals = make(chan struct{}, 1)
		arrivals <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer close(arrivals)
			timer := time.NewTicker(time.Second / time.Duration(a.Rate))
			defer timer.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-timer.C:
				}
				if time.Since(start) >= duration {
					return
				}
				select {
				case arrivals <- struct{}{}:
				default:
					drops.Add(1)
				}
			}
		}()
	}
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil && !draining.Load() {
				if arrivals != nil {
					if _, ok := <-arrivals; !ok {
						return
					}
				}
				if name != "smoke" && time.Since(start) >= duration {
					return
				}
				j := int(seq.Add(1) - 1)
				k := mix[(j*37)%100]
				user := j % len(r.tokens)
				if name == "smoke" {
					if j == len(smoke) {
						return
					}
					k = smoke[j]
					user = 0
				}
				if name == "single-user" {
					user = 0
					k = "text"
				}
				if name == "burst" {
					k = "text"
				}
				cur := r.active.Add(1)
				for old := peak.Load(); cur > old && !peak.CompareAndSwap(old, cur); old = peak.Load() {
				}
				begin := time.Now()
				task, done := context.WithTimeout(ctx, r.cfg.Timeout)
				x := doScenario(task, client, localOrigin, r.tokens[user], k, r.cfg.Mock)
				done()
				x.Duration = time.Since(begin)
				r.active.Add(-1)
				if name == "smoke" {
					switch k {
					case "auth":
						if x.Status == 401 || x.Status == 403 {
							x.Error = ""
						} else {
							x.Error = "无效令牌未按预期拒绝"
						}
					case "refund":
						if x.Status == 400 {
							x.Error = ""
						} else {
							x.Error = "应返回 400"
						}
					case "smoke-videofail":
						if x.Status == 200 && x.Error == "异步任务失败" {
							x.Error = ""
						} else {
							x.Error = "未取得失败终态"
						}
					}
					fmt.Printf("  %-16s HTTP %d %s\n", k, x.Status, x.Error)
				}
				results <- x
				if sharedHost && a.Rate == 0 {
					// 快 Mock 也要留出真实业务的处理余量。每名虚拟用户每秒最多发起 10 次操作。
					if wait := 100*time.Millisecond - time.Since(begin); wait > 0 {
						select {
						case <-ctx.Done():
							return
						case <-time.After(wait):
						}
					}
				}
				if name == "smoke" && x.Error != "" {
					return
				}
			}
		}()
	}
	go func() { wg.Wait(); close(results) }()
	// 步骤2、采样不阻塞 worker 的 HTTP 闭环。任一关键监控失败则取消在途请求。
	label := fmt.Sprintf("%s/%s/%d", topology, name, n)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	var err error
	var seen, bad, strikes, pressure int
	nextProgress := 15 * time.Second
loop:
	for {
		select {
		case x, ok := <-results:
			if !ok {
				break loop
			}
			a.add(x)
		case <-ticker.C:
			if err != nil {
				continue
			}
			if err = r.sample(label); err != nil {
				cancel()
				continue
			}
			if r.opt.Capacity && name != "smoke" {
				m := r.s.Samples[len(r.s.Samples)-1]
				if elapsed := time.Since(start); elapsed >= nextProgress {
					fmt.Printf("  已用 %.0f 秒 · 在途 %d · %.2f QPS · 错误 %d · CPU %.1f%% · 内存 %.1f%% · 连接池 %.1f%%\n",
						elapsed.Seconds(), m.Active, float64(a.Success)/elapsed.Seconds(), a.Errors, max(m.CPU, m.PeerCPU), max(m.Memory, m.PeerMemory), m.PeakPool)
					nextProgress += 15 * time.Second
				}
				if max(m.CPU, m.PeerCPU) >= r.cfg.Limits.CPU*0.95 || m.PeakPool >= r.cfg.Limits.Pool*0.95 {
					pressure++
				} else {
					pressure = 0
				}
				if (pressure >= 2 || m.PeakPool >= r.cfg.Limits.Pool) && !draining.Swap(true) {
					// 接近硬保护时先停止新请求，让已预扣的操作有机会完成。
					a.Reason = fmt.Sprintf("接近资源保护线，CPU %.1f%%，连接池 %.1f%%", max(m.CPU, m.PeerCPU), m.PeakPool)
				}
			}
			if a.Total > seen {
				if float64(a.Errors-bad)*100/float64(a.Total-seen) >= r.cfg.Limits.Errors {
					strikes++
				} else {
					strikes = 0
				}
				seen, bad = a.Total, a.Errors
				var breached string
				if strikes >= 2 {
					breached = "连续两次错误率达到阈值"
				}
				if a.Total >= 10 {
					_, p95, _ := a.lat.quantiles(a.Total)
					if p95 >= r.cfg.Limits.P95MS {
						breached = fmt.Sprintf("P95 %.1f ms 达到保护阈值", p95)
					}
				}
				if breached != "" {
					if r.opt.Capacity && name != "smoke" {
						a.Reason = breached
						draining.Store(true)
					} else {
						err = errors.New(breached)
						cancel()
					}
				}
			}
		}
	}
	// 步骤3、把最后一批的排空时间计入吞吐量，防止慢业务虚高。
	a.Seconds = time.Since(start).Seconds()
	if err == nil {
		// 定时器和阶段终点接近时，避免用毫秒级 CPU 差值错误触发保护。
		if wait := 250*time.Millisecond - time.Since(r.ioTime); wait > 0 {
			time.Sleep(wait)
		}
		err = r.sample(label)
	}
	if r.ctx.Err() != nil {
		err = context.Cause(r.ctx)
	}
	wire := client.Transport.(*guardedTransport)
	a.Statuses, a.HTTPNodes = wire.statuses, wire.nodes
	a.Peak = int(peak.Load())
	a.MeanActive = a.busy.Seconds() / a.Seconds
	var httpBusy time.Duration
	for _, m := range r.s.Samples[firstSample:] {
		a.HTTPPeak = max(a.HTTPPeak, m.HTTPPeak)
		httpBusy += time.Duration(m.HTTPBusyNS)
	}
	a.MeanHTTP = httpBusy.Seconds() / a.Seconds
	a.Retries = r.s.Mock.Retries - retries
	a.QPS = float64(a.Success) / a.Seconds
	a.RPS = float64(r.requests.Load()-before) / a.Seconds
	a.RPM = a.RPS * 60
	a.P50, a.P95, a.P99 = a.lat.quantiles(a.Total)
	a.ErrorPct = 100 * float64(a.Errors) / float64(max(1, a.Total))
	if a.ttftCount > 0 {
		a.TTFT = float64(a.first) / float64(a.ttftCount) / 1e6
	}
	if a.stream > 0 {
		a.TokensPerSec = float64(a.generated) / a.stream.Seconds()
	}
	if a.extraCount > 0 {
		a.Overhead = float64(a.extra) / float64(a.extraCount) / 1e6
	}
	if a.VideoSuccess > 0 {
		a.VideoMS = float64(a.video) / float64(a.VideoSuccess) / 1e6
	}
	if err == nil {
		switch {
		case (topology == "cluster" && a.Total >= 2 || topology == "recovery") && (!a.node1OK || !a.node2OK):
			err = errors.New("未取得两个隔离节点的成功业务回执，停止集群加压")
		case topology == "failover" && (!a.node1OK || a.HTTPNodes["node2"] > 0):
			err = errors.New("摘除后未确认由 node1 独立处理业务")
		case a.Total == 0:
			err = errors.New("未产生样本")
		case name == "smoke" && (a.Errors > 0 || a.Total != len(smoke) || r.s.Mock.ChannelSwitches == 0 || r.s.Mock.Uploads == 0 || r.s.Mock.Downloads == 0):
			err = errors.New("冒烟未通过 " + a.Reason)
		case a.ErrorPct >= r.cfg.Limits.Errors || a.P95 >= r.cfg.Limits.P95MS:
			reason := fmt.Sprintf("阶段未达标，错误率 %.2f%%，P95 %.1f ms %s", a.ErrorPct, a.P95, a.Reason)
			if r.opt.Capacity && name != "smoke" {
				a.Reason = reason
				draining.Store(true)
			} else {
				err = errors.New(reason)
			}
		case a.Rate > 0 && float64(a.Total) < math.Ceil(duration.Seconds()*float64(a.Rate)*0.95):
			err = fmt.Errorf("固定到达率未达标，缺失 %d 次调度", drops.Load())
		}
	}
	a.Stable = err == nil && !draining.Load()
	if err != nil {
		a.Reason = err.Error()
	}
	fmt.Printf("%-24s %d/%d · %.2f QPS · P95 %.1f ms · %s\n", label, a.Success, a.Total, a.QPS, a.P95, a.Reason)
	r.s.Stages = append(r.s.Stages, a.Stage)
	return a.Stage, err
}

// schedule 从单连接起步，分离单用户、突发、阶梯、双节点、故障及恢复样本。
func (r *run) schedule() error {
	one := []string{r.nodes[0].base}
	both := slices.Clone(one)
	if len(r.nodes) > 1 {
		both = append(both, r.nodes[1].base)
	}
	if r.cfg.Target != "" {
		both = []string{r.cfg.Target}
		if len(r.nodes) == 1 {
			one = both
		}
	}
	if _, e := r.stage("single", "smoke", 1, 0, one); e != nil {
		return e
	}
	if e := r.audit(); e != nil {
		return e
	}
	if len(r.nodes) == 2 {
		r.s.Limits = append(r.s.Limits, "多节点 HTTP 并发取各节点积分之和计算均值。峰值列只取最忙节点峰值，不累加异步采样的瞬时值。")
	}
	if r.opt.Capacity {
		// 步骤1、同一轮、同一工作负载分别搜索单机和双机的可持续并发。
		if err := r.capacitySweep("single", one, r.s.Search); err != nil || len(r.nodes) == 1 {
			return err
		}
		single, ok := r.s.confirmed()
		if !ok || !r.nodes[1].remote || r.mysql == nil || r.redis == nil {
			return errors.New("双机容量测试缺少单机复测、远端节点或共享隔离存储证据")
		}
		r.s.Search.Cluster = &CapacitySearch{DrainVerified: true}
		if err := r.capacitySweep("cluster", both, r.s.Search.Cluster); err != nil {
			return err
		}
		cluster, ok := r.s.confirmedTopology("cluster")
		if !ok {
			return errors.New("缺少有效双机复测")
		}
		// 步骤2、故障时只用已复测单机的安全负载，恢复后回到双机已验证的目标档位。
		safe := max(1, int(math.Floor(float64(single.Concurrency)*r.cfg.Safety)))
		return r.exerciseFailover(one, both, safe, cluster, r.cfg.Duration)
	}
	steps := []int{1, 2, 5, 10}
	if r.opt.Quick {
		steps = []int{1, 2, 3}
	}
	if r.opt.Full {
		steps = append([]int{1}, r.cfg.Steps...)
		steps = slices.Compact(steps)
	}
	steps = slices.DeleteFunc(steps, func(n int) bool { return n > r.cap })
	if steps[len(steps)-1] < r.cap && r.cap < 10 && (!r.opt.Full || r.cfg.Steps[len(r.cfg.Steps)-1] > r.cap) {
		steps = append(steps, r.cap)
	}
	d := r.cfg.Duration
	if r.opt.Quick {
		d = time.Second
	}
	if _, e := r.stage("single", "single-user", min(2, steps[len(steps)-1]), time.Second, one); e != nil {
		return e
	}
	topologies := []string{"single"}
	if len(r.nodes) > 1 {
		topologies = append(topologies, "cluster")
	}
	safeN := steps[len(steps)-1]
	for _, topology := range topologies {
		bases := one
		if topology == "cluster" {
			bases = both
		}
		var prev Stage
		for _, n := range steps {
			st, e := r.stage(topology, "step", n, d, bases)
			if e != nil {
				return e
			}
			if prev.QPS > 0 && st.Rate == 0 && st.Peak > prev.Peak && st.QPS <= prev.QPS*1.05 && st.P95 >= prev.P95*1.5 {
				safeN = min(safeN, prev.Concurrency)
				r.s.Evidence = append(r.s.Evidence, fmt.Sprintf("%s 在 %d 并发出现吞吐停滞与 P95 上升，停止该拓扑加压。", topology, n))
				break
			}
			prev = st
		}
		if topology == "single" {
			if r.opt.Full && prev.Concurrency > 2 {
				if _, e := r.stage(topology, "single-user", prev.Concurrency, d, bases); e != nil {
					return e
				}
			}
			if _, e := r.stage(topology, "burst", max(1, prev.Concurrency), 500*time.Millisecond, bases); e != nil {
				return e
			}
		}
		if r.opt.Stability {
			st, e := r.stage(topology, "stability", max(1, prev.Concurrency), r.cfg.Stability, bases)
			if e != nil {
				return e
			}
			prev = st
		}
		if topology == "cluster" {
			return r.exerciseFailover(one, both, safeN, prev, d)
		}
	}
	return nil
}

// exerciseFailover 只改变本轮 node2 的接入开关，用独立探针验证拒绝和恢复，最后再验证两端实际业务。
func (r *run) exerciseFailover(one, both []string, safe int, baseline Stage, duration time.Duration) error {
	r.s.Limits = append(r.s.Limits, "故障通过隔离 node2 主动返回 503 模拟。故障阶段直连 node1，恢复后重新走双节点入口。不修改 ALB，未测试 ALB 自动摘除时间。")
	client, transport := r.clientFor([]string{r.nodes[1].base})
	defer transport.CloseIdleConnections()
	for _, action := range []string{"/_withdraw", "/_restore"} {
		status := http.StatusServiceUnavailable
		if action == "/_restore" {
			status = http.StatusNoContent
		}
		for _, path := range []string{action, "/_probe"} {
			req, _ := http.NewRequestWithContext(r.ctx, http.MethodPost, localOrigin+path, nil)
			resp, err := client.Do(req)
			if err != nil {
				return errors.New("隔离节点故障或恢复控制请求失败")
			}
			resp.Body.Close()
			if resp.StatusCode != status || resp.Header.Get("X-Loadtest-Node") != "node2" {
				return errors.New("隔离节点故障或恢复状态不符合预期")
			}
		}
		if action == "/_withdraw" {
			st, err := r.stage("failover", "step", safe, duration, one)
			if err != nil {
				return err
			}
			if !st.Stable {
				return errors.New("摘除后的单机业务未达标")
			}
			r.s.Evidence = append(r.s.Evidence, fmt.Sprintf("node2 拒绝接入，签名探针返回 503。node1 独立完成 %d 笔业务。", st.Success))
		}
	}
	st, err := r.stage("recovery", "step", baseline.Concurrency, duration, both)
	if err != nil {
		return err
	}
	if !st.Stable || baseline.QPS <= 0 {
		return errors.New("恢复后的双机业务未达标")
	}
	r.s.Evidence = append(r.s.Evidence, fmt.Sprintf("node2 恢复后探针返回 204。两端均成功处理业务，同档吞吐恢复至故障前的 %.1f%%（%.2f → %.2f QPS）。", 100*st.QPS/baseline.QPS, baseline.QPS, st.QPS))
	if r.opt.Capacity && st.QPS < 0.9*baseline.QPS {
		last := &r.s.Stages[len(r.s.Stages)-1]
		last.Stable, last.Reason = false, "恢复吞吐不足双机复测值的 90%"
		return errors.New(last.Reason)
	}
	return nil
}
