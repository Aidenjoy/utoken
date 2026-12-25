// Package main 仅在 scripts/loadtest 下运行独立网关与 Mock，不加载生产应用的启动流程。
package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/go-redis/redis/v8"
	"github.com/shirou/gopsutil/disk"
	"github.com/shirou/gopsutil/mem"
)

const reportsRoot = "scripts/loadtest/reports"

// run 将全部临时状态绑定到本次执行，summary 以外的字段均不序列化。
type run struct {
	ctx                                  context.Context
	cancel                               context.CancelCauseFunc
	cfg                                  Config
	opt                                  Options
	id, secret, temp                     string
	start, ioTime, mysqlTime, lastHealth time.Time
	observed                             []*processMeter
	netBytes, diskBytes, mysqlQ, mysqlT  int64
	port, busy, cap                      int
	active, conns, requests, in, out     atomic.Int64
	control                              *http.Client
	drain                                drainGuard
	children, nodes                      []*child
	mock                                 *child
	redis                                *redis.Client
	mysql                                *sql.DB
	tokens                               []string
	s                                    Summary
}

// main 分离用户入口和继承文件描述符的内部进程。
func main() {
	var err error
	if os.Getenv("UTOKEN_LOADTEST_CHILD") == "1" {
		err = serveChild(false)
	} else {
		var o Options
		o, err = parseOptions()
		if err == nil {
			switch {
			case o.Peer:
				err = serveChild(true)
			case o.ReportOnly:
				err = replay(o.Report)
			default:
				err = execute(o)
			}
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "压测结束 ·", err)
		os.Exit(1)
	}
}

// git 读取本地版本信息，服务器部署包没有 Git 时明确标记。
func git(args ...string) string {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// replay 仅回放本地记录，不从 JSON 接受输出目录或外部目标。
func replay(name string) error {
	entries, e := os.ReadDir(reportsRoot)
	if e != nil {
		return e
	}
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		if !entry.IsDir() || name != "" && name != entry.Name() || !regexp.MustCompile(`^[0-9]{8}-[0-9]{6}(-[a-f0-9]{6})?$`).MatchString(entry.Name()) {
			continue
		}
		dir, _ := filepath.Abs(filepath.Join(reportsRoot, entry.Name()))
		b, e := os.ReadFile(filepath.Join(dir, "summary.json"))
		if e != nil {
			continue
		}
		var s Summary
		if common.Unmarshal(b, &s) != nil || s.RunID == "" {
			return errors.New("报告输入不完整")
		}
		if s.Costs.CurrentServers == 0 && len(s.Planning.Daily) == 0 {
			// 旧快照不携带真实基线和报价，禁止将其中的示例成本当作当前采购价。
			s.Costs, s.Planning = defaultCosts(), defaultPlanning()
			s.Limits = append(s.Limits, "旧快照仅保留隔离观测，接单测算采用当前基础设施默认价。")
		}
		if s.Costs.validate() != nil || s.Planning.validate() != nil || !(s.Safety > 0 && s.Safety <= 1) {
			return errors.New("报告输入不完整")
		}
		s.Directory = dir
		if e = writeReports(s); e != nil {
			return e
		}
		fmt.Println("已离线重建", filepath.Join(dir, "report.html"))
		return nil
	}
	return errors.New("未发现可回放报告")
}

// execute 在统一退出路径收回本次进程、删除私有目录，并保留失败现场的脱敏报告。
func execute(o Options) (err error) {
	cfg, err := readConfig(o)
	if err != nil {
		return err
	}
	lock, e := os.OpenFile("scripts/loadtest/.cache/session.lock", os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("同一目录已有运行中的压测或无法加锁")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	r := &run{cfg: cfg, opt: o, start: time.Now(), id: randomID(12), secret: randomID(24), control: localClient(3 * time.Second)}
	r.ctx, r.cancel = context.WithCancelCause(ctx)
	defer r.cancel(nil)
	dir, _ := filepath.Abs(filepath.Join(reportsRoot, r.start.Format("20060102-150405")))
	if e := os.MkdirAll(reportsRoot, 0700); e != nil {
		return e
	}
	if e := os.Mkdir(dir, 0700); e != nil {
		if !os.IsExist(e) {
			return e
		}
		dir += "-" + r.id[:6]
		if e = os.Mkdir(dir, 0700); e != nil {
			return e
		}
	}
	if e := os.Mkdir(filepath.Join(dir, "raw"), 0700); e != nil {
		return e
	}
	r.s = Summary{Pricing: cfg.Pricing, Planning: cfg.Planning, MixSource: cfg.MixSource, DualHost: cfg.Peer != "" && !o.Single, Thresholds: cfg.Limits, RunID: r.id, Started: r.start.Format(time.RFC3339), Branch: git("branch", "--show-current"), Commit: git("rev-parse", "HEAD"), Mode: "安全", Topology: "本地单实例", Directory: dir, Safety: cfg.Safety, Mix: cfg.Mix, Costs: cfg.Costs, MockConfig: cfg.Mock, Rate: cfg.Rate}
	if o.Capacity {
		r.s.Mode = "单机容量"
		if o.Cluster {
			r.s.Mode = "双机容量"
		}
		r.s.Search = &CapacitySearch{}
	} else if o.Quick {
		r.s.Mode = "快速"
	} else if o.Full {
		r.s.Mode = "完整"
	} else if o.Stability {
		r.s.Mode = "稳定性"
	}
	if o.Cluster || !o.Single && cfg.Peer != "" {
		r.s.Topology = "本地双实例（同机）"
		if cfg.Peer != "" {
			r.s.Topology = "SSH 双机隔离实例"
		}
	}
	if cfg.Primary != "" {
		if cfg.Peer == "" || o.Single {
			r.s.Topology = "SSH 单机隔离实例"
		}
		r.s.Topology += " · 独立客户端与 Mock"
	}
	if cfg.Target != "" {
		r.s.Topology += " · 已登记 HTTPS 入口"
	}
	if o.Plan {
		r.s.Mode, r.s.Topology, r.s.DualHost = "离线测算", "未发压", false
		r.s.Finished, r.s.Stop = time.Now().Format(time.RFC3339), "仅计算需求与预算，未连接网关、存储或模型"
		if err := writeReports(r.s); err != nil {
			return err
		}
		fmt.Println("报告", filepath.Join(dir, "report.html"))
		return nil
	}
	fmt.Printf("UToken · %s · %s · %s · %s\n", r.id, r.s.Mode, r.s.Topology, dir)
	// 步骤1、报告必须等清理结束才写入，避免提前宣称成功。
	defer func() {
		if r.mysql != nil {
			r.mysql.Close()
		}
		if r.redis != nil {
			r.redis.Close()
		}
		r.control.CloseIdleConnections()
		var cleanup error
		for i := len(r.children) - 1; i >= 0; i-- {
			cleanup = errors.Join(cleanup, r.children[i].stop())
		}
		if r.temp != "" {
			cleanup = errors.Join(cleanup, os.RemoveAll(r.temp))
		}
		r.s.Cleaned = cleanup == nil
		r.s.Completed = err == nil && cleanup == nil
		err = errors.Join(err, cleanup)
		r.s.Finished = time.Now().Format(time.RFC3339)
		r.s.Stop = "计划完成，未继续加压"
		if o.Capacity {
			search, topology := r.s.Search, "single"
			if search.Cluster != nil {
				search, topology = search.Cluster, "cluster"
			}
			if search.Reason != "" {
				r.s.Stop = search.Reason
			}
			if st, ok := r.s.confirmedTopology(topology); ok {
				r.s.Stop = fmt.Sprintf("%s %d 并发复测通过。%s", topologyName(topology), st.Concurrency, r.s.Stop)
			}
		}
		if err != nil {
			r.s.Stop = err.Error()
		}
		if e := writeReports(r.s); e != nil {
			err = errors.Join(err, e)
			return
		}
		if o.Capacity {
			fmt.Println(r.s.capacityVerdict())
		}
		fmt.Println("报告", filepath.Join(dir, "report.html"))
	}()
	// 步骤2、在启动模拟服务和任何业务请求前核验主机余量。
	if o.Capacity && o.Cluster && runtime.GOOS != "linux" {
		return errors.New("双机容量模式仅支持 Linux 专用主机")
	}
	if err = r.preflight(); err != nil {
		return err
	}
	r.temp, err = os.MkdirTemp("/tmp", "utoken-"+r.id+"-")
	if err != nil {
		return err
	}
	c := ChildConfig{Limits: cfg.Limits, RunID: r.id, Secret: r.secret, Mock: cfg.Mock, Commit: r.s.Commit, Name: "mock"}
	r.mock, err = r.startChild(c, false)
	if err != nil {
		return err
	}
	c.MockURL = r.mock.base
	if err = r.storage(&c); err != nil {
		return err
	}
	for i := 0; i < cfg.Users; i++ {
		r.tokens = append(r.tokens, randomID(24))
	}
	c.Tokens = r.tokens
	count := 1
	if o.Cluster || !o.Single && cfg.Peer != "" {
		count = 2
	}
	for i := 1; i <= count; i++ {
		c.Name = fmt.Sprintf("node%d", i)
		c.Port = cfg.NodePort
		remote := i == 2 && cfg.Peer != "" || i == 1 && cfg.Primary != ""
		if i == 2 && !remote {
			c.Port = 0
		}
		p, e := r.startChild(c, remote)
		if e != nil {
			return e
		}
		r.nodes = append(r.nodes, p)
	}
	if err = r.sample("preflight"); err != nil {
		return err
	}
	// 步骤3、核验直接入口和配置入口，冒烟通过后才能继续阶梯。
	if err = r.probe(); err != nil {
		return err
	}
	for _, p := range r.children {
		go func() {
			select {
			case <-p.done:
				r.cancel(fmt.Errorf("%s 进程意外退出，已停止发压", p.name))
			case <-r.ctx.Done():
			}
		}()
	}
	err = r.schedule()
	// 步骤4、等待尾部日志和异步退款，逐节点核对请求、Mock 和共享账本。
	if r.ctx.Err() != nil {
		err = context.Cause(r.ctx)
		if errors.Is(err, context.Canceled) {
			err = errors.New("收到中断信号，已停止发压")
		}
	}
	auditErr := r.audit()
	return errors.Join(err, auditErr)
}

// preflight 只读必要部署标志，不输出配置值或解析生产连接串。
func (r *run) preflight() error {
	utilization()
	v, e := mem.VirtualMemory()
	if e != nil {
		return errors.New("内存采集不可用")
	}
	d, e := disk.Usage("/tmp")
	if e != nil || d.Free>>20 < uint64(r.cfg.Limits.DiskFreeMB) {
		return errors.New("临时磁盘空间不足")
	}
	client := newProcess("client", os.Getpid())
	client.read()
	r.observed = append(r.observed, client)
	declared := map[string]bool{"SQL_DSN": false, "REDIS_CONN_STRING": false, "NODE_NAME": false, "NODE_TYPE": false}
	if f, e := os.Open(".env"); e == nil {
		scan := bufio.NewScanner(f)
		for scan.Scan() {
			k, val, _ := strings.Cut(strings.TrimSpace(scan.Text()), "=")
			val = strings.Trim(strings.TrimSpace(val), "'\"")
			switch k {
			case "PORT":
				r.port, _ = strconv.Atoi(val)
			case "SQL_DSN", "REDIS_CONN_STRING", "NODE_NAME", "NODE_TYPE":
				declared[k] = val != ""
			}
		}
		f.Close()
		if scan.Err() != nil {
			return errors.New("部署标志读取不完整，取消压测")
		}
	} else if !os.IsNotExist(e) {
		return errors.New("部署标志不可读，取消压测")
	}
	if x := os.Getenv("PORT"); x != "" {
		r.port, _ = strconv.Atoi(x)
	}
	if r.port == 0 {
		r.port = 3000
	}
	if r.port < 1 || r.port > 65535 {
		return errors.New("现有应用端口声明无效")
	}
	r.s.Environment = append(r.s.Environment, fmt.Sprintf("%s/%s · %d 逻辑核 · 内存 %.1f GiB · 临时磁盘空闲 %.1f GiB · %s", runtime.GOOS, runtime.GOARCH, runtime.NumCPU(), float64(v.Total)/(1<<30), float64(d.Free)/(1<<30), runtime.Version()),
		fmt.Sprintf("应用端口 %d，配置声明 SQL=%t、Redis=%t、节点名=%t、节点角色=%t。未载入生产连接信息。", r.port, declared["SQL_DSN"], declared["REDIS_CONN_STRING"], declared["NODE_NAME"], declared["NODE_TYPE"]),
		"混合比例来源 · "+r.cfg.MixSource)
	if git("status", "--porcelain", "--untracked-files=normal") != "" {
		r.s.Environment = append(r.s.Environment, "工作区有未提交改动，Commit 只标记基线。")
	}
	if r.s.Commit == "" {
		r.s.Limits = append(r.s.Limits, "部署目录无法读取 Git 版本。")
	}
	addr := fmt.Sprintf("127.0.0.1:%d", r.port)
	var conn net.Conn
	if r.opt.Capacity && runtime.GOOS == "linux" {
		r.drain.port = r.port
		conn, e = r.drain.dialProbe(r.ctx, "tcp4", addr)
	} else {
		conn, e = net.DialTimeout("tcp4", addr, 300*time.Millisecond)
	}
	if e == nil {
		conn.Close()
		if e = r.health(); e != nil {
			return e
		}
		r.lastHealth = time.Now()
		r.s.Environment = append(r.s.Environment, "本机现有业务 /healthz 可用，每 5 秒只读抽查。")
	} else {
		if !errors.Is(e, syscall.ECONNREFUSED) {
			return errors.New("现有服务监听状态无法确认，取消压测")
		}
		r.port = 0
		r.s.Limits = append(r.s.Limits, "声明端口未发现本机业务监听，仅监测主机和独立实例。")
	}
	r.s.SharedHost = r.port != 0 || !r.opt.Capacity && (r.cfg.Primary != "" || r.cfg.Peer != "")
	for key, present := range declared {
		if present || os.Getenv(key) != "" {
			r.s.SharedHost = true
		}
	}
	if b, e := os.ReadFile("new-api.pid"); e == nil {
		r.s.SharedHost = true
		if pid, e := strconv.Atoi(strings.TrimSpace(string(b))); e == nil && pid > 1 {
			m := newProcess("existing-app", pid)
			if name, e := m.proc.Name(); e == nil && name == "new-api" {
				if r.port == 0 {
					return errors.New("业务进程存在但健康监控不可用")
				}
				m.read()
				r.observed = append(r.observed, m)
			}
		}
	}
	if r.port != 0 && len(r.observed) == 1 {
		r.s.Limits = append(r.s.Limits, "未发现可核验的 new-api.pid，现有业务进程资源不可单独归因。")
	}
	r.s.Limits = append(r.s.Limits, "未读取生产账本、请求明细、集群心跳或经营指标。公开健康检查不能覆盖业务错误率。客户端与 Mock 同机消耗资源，数据只代表本次隔离拓扑。")
	if r.cfg.Target == "" {
		r.s.Limits = append(r.s.Limits, "未登记隔离负载均衡入口。双实例按 HTTP 请求轮询，未经线上 Nginx / ALB。")
	}
	if r.cfg.Peer == "" || r.opt.Single {
		r.s.Limits = append(r.s.Limits, "没有授权的第二台物理机监控，不能推断线上双机容量。")
	}
	if runtime.GOOS != "linux" {
		r.s.Limits = append(r.s.Limits, "非 Linux 平台的 TCP、磁盘 I/O、文件描述符等缺测项标为 -1。")
	}
	time.Sleep(250 * time.Millisecond)
	cpu, used := utilization()
	if cpu < 0 || used < 0 || cpu >= r.cfg.Limits.CPU || used >= r.cfg.Limits.Memory || v.Available < 512<<20 {
		return fmt.Errorf("主机预检未通过，CPU %.1f%%，内存 %.1f%%", cpu, used)
	}
	// 按当前余量、文件描述符、单请求文件内存与并发上限取小值。
	r.cap = r.cfg.Limits.Max
	if r.opt.Capacity {
		if err := r.verifyDrain(); err != nil {
			return err
		}
	} else if !r.opt.Full || r.port != 0 {
		r.cap = min(r.cap, 10)
	}
	if r.opt.Quick {
		r.cap = min(r.cap, 3)
	}
	if r.s.SharedHost && !r.opt.Capacity {
		r.cap = min(r.cap, 4)
		r.s.Limits = append(r.s.Limits, "共享主机保护生效，最大并发 4，每名虚拟用户每秒最多发起 10 次业务。该限速下的吞吐量不能用于推断服务极限。")
	}
	if cpu >= r.cfg.Limits.CPU*0.7 || used >= r.cfg.Limits.Memory*0.94 {
		r.cap = min(r.cap, 2)
	}
	var fd syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &fd) == nil {
		r.cap = min(r.cap, int(min(fd.Cur/8, 10000)))
	}
	r.cap = min(r.cap, int(v.Available/8)/((1<<20)+r.cfg.Mock.FileBytes*12), int(r.cfg.Limits.ToolRSS*(1<<19))/(r.cfg.Mock.FileBytes*8))
	if r.cap < 1 {
		return errors.New("资源预算不足以运行一个隔离请求")
	}
	if r.opt.Capacity {
		r.s.Search.Budget = r.cap
	}
	r.s.Environment = append(r.s.Environment, fmt.Sprintf("基线 CPU %.1f%%、内存 %.1f%%，本次并发上限 %d，单请求截止 %s。", cpu, used, r.cap, r.cfg.Timeout))
	fmt.Println(r.s.Environment[len(r.s.Environment)-1])
	return nil
}

// audit 只在所有隔离进程仍存活时读账，绝不把不可用的观测当成零调用。
func (r *run) audit() error {
	r.s.Isolated = false
	r.s.Audit = Audit{}
	var total, blocked int64
	var a Audit
	for deadline := time.Now().Add(3 * time.Second); ; {
		time.Sleep(150 * time.Millisecond)
		a = Audit{}
		total = 0
		blocked = 0
		for i, p := range r.nodes {
			x, e := r.stats(p, true)
			if e != nil {
				return e
			}
			total += x.Node.Outbound
			blocked += x.Node.Blocked
			b := x.Node.Audit
			if i == 0 {
				a = b
				continue
			}
			a.Issues = append(a.Issues, b.Issues...)
			a.Successful += b.Successful
			a.Incorrect += b.Incorrect
			a.RetryChecks += b.RetryChecks
			a.RefundChecks += b.RefundChecks
		}
		if len(a.Issues) == 0 && a.Successful == a.Consumed || time.Now().After(deadline) || r.ctx.Err() != nil {
			break
		}
	}
	if a.Successful != a.Consumed || a.RetryChecks != 1 || a.RefundChecks != 1 || a.TaskRefunds < 1 {
		a.Issues = append(a.Issues, "请求数与消费日志不符，或缺少重试、失败预扣返还、任务退款证据。")
	}
	a.Passed = len(a.Issues) == 0
	r.s.Audit = a
	x, e := r.stats(r.mock, false)
	if e != nil {
		return e
	}
	r.s.Mock = x.Mock
	r.s.Isolated = total > 0 && blocked == 0 && total == x.Mock.Requests && x.Mock.Rejected == 0
	scope := "结束时累计"
	if len(r.s.Stages) == 1 {
		scope = "冒烟后"
	}
	r.s.Evidence = append(r.s.Evidence, fmt.Sprintf("%s Relay 出站 %d，Mock 收到 %d，白名单阻断 %d，Mock 拒绝 %d。独立库仅含本次两条回环渠道，禁代理及重定向。", scope, total, x.Mock.Requests, blocked, x.Mock.Rejected))
	fmt.Printf("出站 %d / Mock %d · 消费 %d 笔 · 钱包 %d / 日志 %d / 理论 %d · 对账 %t\n", total, x.Mock.Requests, a.Consumed, a.Charged, a.Logged, a.Expected, a.Passed)
	if !r.s.Isolated {
		return errors.New("隔离证据不完整，禁止采信容量")
	}
	if !a.Passed {
		return fmt.Errorf("对账未通过，%s", strings.Join(a.Issues, "，"))
	}
	return nil
}
