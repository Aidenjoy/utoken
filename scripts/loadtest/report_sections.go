package main

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// page 组织管理层问题、测量证据与假设推算。所有容量说明限定于本次独立环境。
func (d reportData) page() reportPage {
	s, c := d.Summary, d.Capacity
	p := reportPage{s.Started, s.Finished, s.Mode, s.Topology, s.Stop, nil, nil}
	// 步骤1、优先解释结果适用范围，只有实测两端均处理请求才展示双实例结果。
	overview := reportSection{ID: "capacity", Title: "隔离环境的容量下限", Charts: s.stageCharts()}
	observations := reportTable{Title: "达标阶梯与安全折算", Headers: strings.Fields("拓扑 峰值并发 成功QPS 对应并发 安全并发 安全QPS 安全日量 安全月量")}
	overview.Notes = append(overview.Notes, "本次只评估隔离实例，线上两台服务器的容量和最大稳定 QPS 未验证。")
	if !s.Isolated || !s.Audit.Passed {
		overview.Notes = append(overview.Notes, "隔离或计费核对未通过，已停止容量折算、扩容预测和历史对照。")
	} else if len(s.Stages) > 0 {
		overview.Notes = append(overview.Notes, "隔离与模拟额度核对均通过。实际出站次数、预扣和净额见隔离与对账。")
	}
	for _, o := range []observed{c.Single, c.Cluster, c.Failover} {
		if o.QPS <= 0 {
			continue
		}
		observations.Rows = append(observations.Rows, []string{topologyName(o.Topology), strconv.Itoa(o.Peak), metric(o.QPS), strconv.Itoa(o.PeakAtQPS), strconv.Itoa(o.SafeConcurrency), metric(o.SafeQPS), fmt.Sprintf("%.0f", o.SafeQPS*86400), fmt.Sprintf("%.0f", o.SafeQPS*86400*30)})
		if o.Knee != "" {
			overview.Notes = append(overview.Notes, topologyName(o.Topology)+"出现性能拐点信号。"+o.Knee+"。安全容量采用拐点之前的达标阶段。")
		}
	}
	if len(observations.Rows) == 0 && s.Isolated && s.Audit.Passed {
		overview.Notes = append(overview.Notes, "未取得达标的阶梯或稳定性样本，无法折算安全容量。")
	}
	if len(observations.Rows) > 0 && c.Single.Knee == "" && c.Cluster.Knee == "" {
		overview.Notes = append(overview.Notes, "未确认性能拐点。只统计达标阶梯的实际峰值并发和最高成功 QPS，两者可来自不同阶段。")
	}
	if len(observations.Rows) > 0 {
		overview.Notes = append(overview.Notes, fmt.Sprintf("安全值按 %.1f%% 折算，并发向下取整。日量和月量假设持续 24 小时和 30 天满载。曲线含未达标阶段，表格排除未达标阶段。", 100*s.Safety))
	}
	overview.Tables = []reportTable{observations}
	// 步骤2、管理简报独立列出决策依据和不可得信息，避免把压测上限当成线上承诺。
	brief := reportSection{Title: "决策摘要", Tables: overview.Tables}
	dual := "未取得双实例达标样本。"
	if c.Cluster.QPS > 0 {
		dual = fmt.Sprintf("隔离双实例达标阶段峰值并发为 %d，成功吞吐下限 %.2f QPS。", c.Cluster.Peak, c.Cluster.QPS)
	}
	warning := "缺少双实例基线，不能设置双实例业务预警线。"
	if c.Cluster.QPS > 0 {
		warning = fmt.Sprintf("本次双实例的演算预警线为 %.2f QPS。线上需先验证等效环境。", c.Cluster.SafeQPS)
	}
	increment := "未取得预测基线。"
	if len(c.Forecast) > 0 {
		f := c.Forecast[0]
		increment = fmt.Sprintf("扩至 %d 台时预计增量 %+.2f QPS。其余增量见预测表。", f.Servers, f.Increment)
	}
	bottleneck := "缺少持续饱和或对照证据，主瓶颈未确认。"
	if len(c.Evidence) > 1 {
		bottleneck = c.Evidence[1]
	}
	brief.Notes = []string{
		"线上两台服务器的实际并发未验证。" + dual,
		"最大稳定 QPS 未确认。阶梯结果仅代表本轮达标下限。",
		warning + "建议连续 5 分钟超过经验证的安全线时评估扩容，同时核对尾延迟、错误率和共享资源。",
		increment, bottleneck,
		"不同规模的收入、支出和利润见双节点预算表。价格和请求量全部是假设。",
		fmt.Sprintf("并发和成功 QPS 来自达标样本。安全容量按 %.1f%% 折算，新增节点容量与收益均为预测。", s.Safety*100),
	}
	if s.Search != nil {
		overview.Title = "单机容量测试结果"
		overview.Notes = []string{s.capacityVerdict()}
		if !s.Isolated || !s.Audit.Passed {
			overview.Notes = append(overview.Notes, "隔离或模拟计费证据不足，本轮数据不能用于容量决策。")
		}
		if st, ok := s.confirmed(); ok {
			overview.Title = fmt.Sprintf("单机复测达标 · %d 并发 · %.2f QPS", st.Concurrency, st.QPS)
			if s.Search.FirstRejected > st.Concurrency {
				overview.Notes = append(overview.Notes, fmt.Sprintf("升至 %d 并发时触发停止条件。结果只适用于本次负载与保护阈值。", s.Search.FirstRejected))
			} else {
				overview.Notes = append(overview.Notes, "未测到更高档位失效，已通过的并发只代表本轮承载下限。")
			}
			overview.Notes = append(overview.Notes, fmt.Sprintf("按 %.0f%% 折算，规划参考值为 %d 业务并发、%.2f QPS。两项分别折算，未经线上验证。", 100*s.Safety, c.Single.SafeConcurrency, c.Single.SafeQPS))
		}
		var best, highest Stage
		for _, st := range s.Stages {
			if st.Name == "step" && st.Stable && st.QPS > best.QPS {
				best = st
			}
			if st.Name == "step" && st.Total > 0 && st.Peak > highest.Peak {
				highest = st
			}
		}
		if best.QPS > 0 && s.Isolated && s.Audit.Passed {
			overview.Notes = append(overview.Notes, fmt.Sprintf("最高尝试 %d 业务并发。短时达标阶梯中，%d 并发时吞吐最高，%.2f QPS，持续 %.1f 秒，P95 %.1f ms。", highest.Peak, best.Peak, best.QPS, best.Seconds, best.P95))
		}
		if len(s.Environment) > 0 {
			overview.Notes = append(overview.Notes, s.Environment[0])
		}
		for _, line := range s.Environment {
			if strings.HasPrefix(line, "SQLite ") || strings.HasPrefix(line, "MySQL ") {
				overview.Notes = append(overview.Notes, fmt.Sprintf("使用独立 %s 和同机模拟上游（%s）。结果不含线上负载均衡、生产数据库或真实模型耗时。", strings.Fields(line)[0], s.MockConfig.Mode))
			}
		}
		observations.Title = "复测结果与安全折算"
		overview.Tables = []reportTable{observations}
		brief = overview
	}
	scale := reportSection{ID: "scaling", Title: "扩容预测与触发条件", Notes: []string{warning, "建议连续 5 分钟超过已验证安全线时评估扩容。若连接池、Redis、网络或任务队列先达到保护阈值，应先处理共享瓶颈再复测。"}}
	scale.Notes = append(scale.Notes, c.Assumptions...)
	forward := reportTable{Title: "假设同规格扩容", Headers: strings.Fields("节点数 预测QPS 每增一台ΔQPS 安全QPS 安全日量 安全月量")}
	for _, f := range c.Forecast {
		forward.Rows = append(forward.Rows, []string{strconv.Itoa(f.Servers), metric(f.QPS), fmt.Sprintf("%+.2f", f.Increment), metric(f.SafeQPS), fmt.Sprintf("%.0f", f.SafeDaily), fmt.Sprintf("%.0f", f.SafeMonthly)})
	}
	scale.Tables = []reportTable{forward}
	cost := d.costSection()
	p.Brief = []reportSection{brief, {Title: "两台服务器的月度预算假设", Tables: cost.Tables[:1]}, scale}
	// 步骤3、单独展示计费、环境、限制和故障证据。无数据时不给通过结论。
	status := func(ok bool) string {
		if ok {
			return "通过"
		}
		return "未通过或证据不足"
	}
	a, m := s.Audit, s.Mock
	audit := reportSection{ID: "audit", Title: "上游隔离与额度核对", Notes: []string{
		fmt.Sprintf("隔离检查%s，测试资源清理%s，模拟额度核对%s。", status(s.Isolated), status(s.Cleaned), status(a.Passed)),
	}}
	if m.Requests > 0 || m.Rejected > 0 {
		audit.Notes = append(audit.Notes, fmt.Sprintf("Mock 收到 %d 次请求，错误 %d 次，拒绝 %d 次，重试 %d 次，切换渠道 %d 次，上传 %d 次，下载 %d 次。", m.Requests, m.Errors, m.Rejected, m.Retries, m.ChannelSwitches, m.Uploads, m.Downloads))
		if s.Isolated {
			audit.Notes = append(audit.Notes, "本次受监控的 Relay 出站全部由专用 Mock 接收，真实上游调用为 0。")
		}
	} else {
		audit.Notes = append(audit.Notes, "未取得有效 Mock 调用样本。")
	}
	if a.Users > 0 || a.Successful > 0 {
		audit.Notes = append(audit.Notes,
			fmt.Sprintf("核对 %d 个用户，成功请求 %d 笔，消费记录 %d 笔，逐笔异常 %d 笔。重试核对 %d 次，失败退款核对 %d 次，任务退款 %d 次。", a.Users, a.Successful, a.Consumed, a.Incorrect, a.RetryChecks, a.RefundChecks, a.TaskRefunds),
			fmt.Sprintf("唯一上游任务 %d 个，逐笔核对成功 %d 个。", a.UniqueUpstreamTasks, a.MatchedTasks),
			fmt.Sprintf("模拟额度的预期变化为 %d，钱包净扣 %d，令牌净扣 %d，日志净额 %d。", a.Expected, a.Charged, a.Tokens, a.Logged))
	}
	audit.Notes = append(audit.Notes, a.Issues...)
	audit.Notes = append(audit.Notes, s.Evidence...)
	env := reportSection{ID: "environment", Title: "环境、假设与未验证项", Notes: []string{
		fmt.Sprintf("运行 ID %s，Git 分支 %s。", s.RunID, s.Branch),
		fmt.Sprintf("Git 提交 %s", s.Commit),
		fmt.Sprintf("模拟模式 %s，输入 %d、输出 %d Token，文件 %d 字节，故障类型 %s，注入比例 %.2f%%。", s.MockConfig.Mode, s.MockConfig.InputTokens, s.MockConfig.OutputTokens, s.MockConfig.FileBytes, s.MockConfig.Fault, s.MockConfig.ErrorPct),
		fmt.Sprintf("业务权重为文本 %d%%、流式 %d%%、图片 %d%%、视频 %d%%、音频 %d%%。", s.Mix["text"], s.Mix["sse"], s.Mix["image"], s.Mix["video"], s.Mix["audio"]),
		"客户端与 Mock 共用主机时会争用 CPU、内存和网络，结果包含这一影响。容量决策前应在相同数据库与负载均衡拓扑下复测。",
	}}
	env.Notes = append(env.Notes, s.Environment...)
	env.Notes = append(env.Notes, s.Limits...)
	requests := s.requestsSection()
	p.Sections = []reportSection{overview, requests, d.resourceSection(), audit, scale, cost, s.history(), env}
	if s.Search != nil {
		brief.Notes = append(slices.Clone(brief.Notes),
			fmt.Sprintf("测试负载为文本 %d%%、流式 %d%%、图片 %d%%、视频 %d%%、音频 %d%%。", s.Mix["text"], s.Mix["sse"], s.Mix["image"], s.Mix["video"], s.Mix["audio"]),
			fmt.Sprintf("错误率需低于 %.2f%%，P95 低于 %.0f ms。复测的平均在途业务数和成功吞吐量需分别达到目标并发和同档短测吞吐的 90%%。", s.Thresholds.Errors, s.Thresholds.P95MS),
			audit.Notes[0])
		if len(c.Evidence) > 0 {
			brief.Notes = append(brief.Notes, c.Evidence[0])
		}
		p.Brief = []reportSection{brief, {Title: "加压过程", Tables: requests.Tables[:2]}}
	}
	return p
}

// requestsSection 分开呈现业务操作、HTTP 请求和流式、异步分项，避免将轮询计入成功 QPS。
func (s Summary) requestsSection() reportSection {
	r := reportSection{ID: "requests", Title: "请求详情", Notes: []string{"成功 QPS 按完整业务操作计算。视频包括提交、轮询和下载。HTTP 的 RPS、RPM 单独计数。延迟单位为毫秒。", "冒烟阶段的预期失败按断言结果计入成功，保留实际 HTTP 状态。首 Token 和视频耗时取均值。中转开销按总时长减去可用的 Mock 耗时估计，包含客户端和网络。"}}
	if s.Rate > 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("配置目标为每秒 %d 次。实际调度目标见各阶段到达率列，0 表示固定并发。", s.Rate))
	}
	main := reportTable{Title: "阶段吞吐与延迟", Headers: strings.Fields("阶段 并发上限 峰值 到达率 秒 成功/总计 成功率 QPS RPS RPM P50 P95 P99 结果")}
	inflight := reportTable{Title: "单机实际并发", Headers: strings.Fields("阶段 目标业务并发 平均在途业务 峰值在途业务 平均处理HTTP 峰值处理HTTP")}
	stream := reportTable{Title: "流式与异步", Headers: strings.Fields("阶段 并发 流式数 首Token Token/s 断流率 轮询次数 视频成功/总数 视频成功率 视频均时 中转开销估计")}
	errs := reportTable{Title: "传输与重试", Headers: strings.Fields("阶段 并发 HTTP状态分布 错误率 超时率 重试数 传输MiB 场景分布")}
	balance := reportTable{Title: "双实例首个请求的处理分布", Headers: strings.Fields("阶段 并发 节点1 节点2 节点1占比 判断")}
	for _, st := range s.Stages {
		label := map[string]string{"smoke": "冒烟", "single-user": "单用户", "burst": "突发", "step": "阶梯", "stability": "长稳", "confirm": "复测"}[st.Name]
		if label == "" {
			label = st.Name
		}
		label = topologyName(st.Topology) + " · " + label
		n := strconv.Itoa(st.Concurrency)
		state := "未达标"
		if st.Stable {
			state = "达标"
		}
		if st.Reason != "" {
			r.Notes = append(r.Notes, fmt.Sprintf("%s，并发 %s。%s", label, n, st.Reason))
		}
		if s.Search != nil && st.HTTPPeak > 0 && st.Name != "smoke" {
			inflight.Rows = append(inflight.Rows, []string{label, n, metric(st.MeanActive), strconv.Itoa(st.Peak), metric(st.MeanHTTP), strconv.Itoa(st.HTTPPeak)})
		}
		main.Rows = append(main.Rows, []string{label, n, strconv.Itoa(st.Peak), strconv.Itoa(st.Rate), metric(st.Seconds), fmt.Sprintf("%d/%d", st.Success, st.Total), percentage(st.Success, st.Total), metric(st.QPS), metric(st.RPS), metric(st.RPM), metric(st.P50), metric(st.P95), metric(st.P99), state})
		stream.Rows = append(stream.Rows, []string{label, n, strconv.Itoa(st.Streams), positive(st.TTFT), positive(st.TokensPerSec), percentage(st.Interrupted, st.Streams), strconv.Itoa(st.Polls), fmt.Sprintf("%d/%d", st.VideoSuccess, st.Videos), percentage(st.VideoSuccess, st.Videos), positive(st.VideoMS), positive(st.Overhead)})
		var codes, kinds []string
		for _, k := range slices.Sorted(maps.Keys(st.Statuses)) {
			codes = append(codes, fmt.Sprintf("%s×%d", k, st.Statuses[k]))
		}
		for _, k := range slices.Sorted(maps.Keys(st.Kinds)) {
			kinds = append(kinds, fmt.Sprintf("%s×%d", k, st.Kinds[k]))
		}
		errs.Rows = append(errs.Rows, []string{label, n, strings.Join(codes, "  "), percentage(st.Errors, st.Total), percentage(st.Timeouts, st.Total), fmt.Sprint(st.Retries), metric(float64(st.Bytes) / (1 << 20)), strings.Join(kinds, "  ")})
		if st.Topology == "cluster" {
			a, b := st.Nodes["node1"], st.Nodes["node2"]
			result := "样本不足"
			if a+b >= 20 {
				result = "占比在 40% 至 60% 之间"
				if 5*a < 2*(a+b) || 5*b < 2*(a+b) {
					result = "分配偏斜，检查权重和连接复用"
				}
			}
			balance.Rows = append(balance.Rows, []string{label, n, strconv.Itoa(a), strconv.Itoa(b), percentage(a, a+b), result})
		}
	}
	if len(s.Stages) == 0 {
		r.Notes = append(r.Notes, "本轮未完成任何请求阶段，请先检查结束原因。")
	}
	r.Tables = []reportTable{main, inflight, stream, errs, balance}
	return r
}

// percentage 在缺少分母时返回缺测标识。
func percentage(n, total int) string {
	if total == 0 {
		return "—"
	}
	return fmt.Sprintf("%.2f%%", 100*float64(n)/float64(total))
}

// costSection 用日均请求量的半量、配置值与两倍演示收入弹性。
func (d reportData) costSection() reportSection {
	c := d.Costs
	s := reportSection{ID: "costs", Title: "离线成本与收益假设", Notes: []string{
		"全部金额以元计，月按 30 天计算。单价来自配置或示例假设。预算按需求量测算，超过折算容量的需求未必能实现。",
		fmt.Sprintf("新增一台每月固定支出 %.2f 元。图片每张、视频每秒、音频每秒的理论采购成本依次为 %.6f、%.6f、%.6f 元。", c.Server, c.Image.Cost, c.Video.Cost, c.Audio.Cost),
		"月支出含基础设施、理论模型成本、支付手续费与其他支出。增量日单为抵扣新增一台月费所需的日均请求增量。缺少正边际贡献时无有限回本点。"}}
	for _, p := range c.TextModels {
		s.Notes = append(s.Notes, fmt.Sprintf("%s 占文本 %.0f%%，每个输入 Token 成本 %.9f 元，输出 %.9f 元。", p.Name, float64(p.Weight), p.Input.Cost/1e6, p.Output.Cost/1e6))
	}
	volumes := reportTable{Title: "两台服务器的需求情景（元）", Headers: strings.Fields("日均单量 日收入 月收入 月模型成本 月支出 月贡献利润 利润率 安全日量校验")}
	nodes := reportTable{Title: fmt.Sprintf("日均 %d 单的扩容成本（元）", c.DailyRequests), Headers: strings.Fields("节点数 月基础设施 每万单基础设施 月支出 月贡献利润 回本日单 增量日单")}
	for _, b := range d.Budgets {
		if b.Servers == 2 {
			margin, check := "—", "未验证"
			if b.Margin != nil {
				margin = fmt.Sprintf("%.2f%%", *b.Margin)
			}
			if q := d.Capacity.Cluster.SafeQPS; q > 0 {
				check = "未超过"
				if float64(b.Daily) > q*86400 {
					check = "超过折算容量"
				}
			}
			volumes.Rows = append(volumes.Rows, []string{strconv.Itoa(b.Daily), fmt.Sprintf("%.2f", b.DailyRevenue), fmt.Sprintf("%.2f", b.Revenue), fmt.Sprintf("%.2f", b.Upstream), fmt.Sprintf("%.2f", b.Expenses), fmt.Sprintf("%.2f", b.Profit), margin, check})
		}
		if b.Daily == c.DailyRequests {
			even, extra := "—", "—"
			if b.BreakEvenDaily != nil {
				even = fmt.Sprintf("%.0f", *b.BreakEvenDaily)
				extra = fmt.Sprintf("%.0f", *b.ExtraDaily)
			}
			nodes.Rows = append(nodes.Rows, []string{strconv.Itoa(b.Servers), fmt.Sprintf("%.2f", b.Infrastructure), fmt.Sprintf("%.2f", b.Per10K), fmt.Sprintf("%.2f", b.Expenses), fmt.Sprintf("%.2f", b.Profit), even, extra})
		}
	}
	s.Tables = []reportTable{volumes, nodes}
	return s
}

// resourceSection 按进程汇总峰值和累计流量，未采到的值保留为缺失，避免误报为零。
func (d reportData) resourceSection() reportSection {
	r := reportSection{ID: "resources", Title: "资源监控与瓶颈证据", Notes: slices.Clone(d.Capacity.Evidence), Charts: d.resourceCharts()}
	r.Notes = append(r.Notes, "进程 CPU 按单核 100% 计，流量是累计读写量。短时峰值受采样间隔影响。长曲线每列保留峰值，缺测用横线或空图表示，CSV 保留负值标识。")
	if len(d.Samples) == 0 {
		return r
	}
	peaks := map[string]Process{}
	for _, m := range d.Samples {
		for _, p := range m.Processes {
			v, ok := peaks[p.Name]
			if !ok {
				v = p
			}
			v.CPU = max(v.CPU, p.CPU)
			v.RSS = max(v.RSS, p.RSS)
			v.Heap = max(v.Heap, p.Heap)
			v.FD = max(v.FD, p.FD)
			v.Goroutines = max(v.Goroutines, p.Goroutines)
			v.GC = max(v.GC, p.GC)
			v.InBytes = max(v.InBytes, p.InBytes)
			v.OutBytes = max(v.OutBytes, p.OutBytes)
			peaks[p.Name] = v
		}
	}
	procs := reportTable{Title: "进程峰值与累计量", Headers: strings.Fields("进程 CPU(%) RSS(MiB) 堆(MiB) FD 协程 GC 入站(MiB) 出站(MiB)")}
	for _, name := range slices.Sorted(maps.Keys(peaks)) {
		p := peaks[name]
		procs.Rows = append(procs.Rows, []string{name, metric(p.CPU), metric(p.RSS), metric(p.Heap), metric(float64(p.FD)), metric(float64(p.Goroutines)), metric(float64(p.GC)), metric(float64(p.InBytes) / (1 << 20)), metric(float64(p.OutBytes) / (1 << 20))})
	}
	first, last := d.Samples[0], d.Samples[len(d.Samples)-1]
	seconds := last.Seconds - first.Seconds
	if seconds > 0 && last.Tasks >= first.Tasks && last.Completed >= first.Completed {
		r.Notes = append(r.Notes, fmt.Sprintf("采样窗口 %.1f 秒内平均提交 %.2f 个任务/秒，成功完成 %.2f 个/秒。末次采样共 %d 个任务，成功 %d，失败 %d，积压 %d。", seconds, float64(last.Tasks-first.Tasks)/seconds, float64(last.Completed-first.Completed)/seconds, last.Tasks, last.Completed, last.Failed, last.Pending))
	}
	r.Notes = append(r.Notes, fmt.Sprintf("末次采样数据库连接池已开 %d，使用 %d，上限 %d，累计等待 %d 次。Redis OPS %s，内存 %s MiB，连接 %s，命中率 %s%%，阻塞 %s。", last.DBOpen, last.DBInUse, last.DBMax, last.DBWait, metric(last.RedisOPS), metric(float64(last.RedisMB)), metric(float64(last.RedisClients)), metric(last.RedisHit), metric(float64(last.RedisBlocked))))
	if last.MySQLConnections >= 0 {
		r.Notes = append(r.Notes, fmt.Sprintf("末次采样 MySQL QPS %s，TPS %s，连接 %d，长事务 %d，锁等待 %d，累计慢查询 %d，死锁 %d。", metric(last.MySQLQPS), metric(last.MySQLTPS), last.MySQLConnections, last.MySQLLong, last.MySQLLockWait, last.MySQLSlow, last.MySQLDeadlocks))
	} else {
		r.Notes = append(r.Notes, "MySQL 请求、事务、连接、慢查询、长事务、锁等待与死锁未取得有效数据。")
	}
	r.Tables = []reportTable{procs}
	return r
}
