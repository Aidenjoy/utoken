package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shirou/gopsutil/cpu"
	"github.com/shirou/gopsutil/disk"
	"github.com/shirou/gopsutil/load"
	"github.com/shirou/gopsutil/mem"
	sysnet "github.com/shirou/gopsutil/net"
	"github.com/shirou/gopsutil/process"
)

// countingListener 统计进程 HTTP 连接实际读写量，不记录凭据或请求正文。
type countingListener struct {
	net.Listener
	in, out atomic.Int64
}

// countedConn 只转记字节数，保留长连接、流式传输与连接中断语义。
type countedConn struct {
	net.Conn
	in, out *atomic.Int64
}

// Accept 给每条监听连接挂上字节计数器。
func (l *countingListener) Accept() (net.Conn, error) {
	c, e := l.Listener.Accept()
	if e != nil {
		return nil, e
	}
	return &countedConn{c, &l.in, &l.out}, nil
}

// Read 累计入站字节。
func (c *countedConn) Read(b []byte) (int, error) {
	n, e := c.Conn.Read(b)
	c.in.Add(int64(n))
	return n, e
}

// Write 累计出站字节。
func (c *countedConn) Write(b []byte) (int, error) {
	n, e := c.Conn.Write(b)
	c.out.Add(int64(n))
	return n, e
}

// processMeter 以相邻观测的处理器时间差计算 CPU 占用率。
type processMeter struct {
	mu   sync.Mutex
	name string
	proc *process.Process
	when time.Time
	used float64
}

// newProcess 绑定明确的 PID，避免把系统内同名进程算入工具消耗。
func newProcess(name string, pid int) *processMeter {
	return &processMeter{name: name, proc: &process.Process{Pid: int32(pid)}}
}

// read 采集进程指标，仅本进程可直接读取 Go 运行时。
func (m *processMeter) read() Process {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := Process{Name: m.name, CPU: -1, RSS: -1, Heap: -1, FD: -1, Goroutines: -1, GC: -1, InBytes: -1, OutBytes: -1}
	used := -1.0
	if int(m.proc.Pid) == os.Getpid() {
		var u syscall.Rusage
		if syscall.Getrusage(syscall.RUSAGE_SELF, &u) == nil {
			used = float64(u.Utime.Nano()+u.Stime.Nano()) / 1e9
		}
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		p.Heap = float64(ms.HeapAlloc) / (1 << 20)
		p.Goroutines = runtime.NumGoroutine()
		p.GC = int(ms.NumGC)
	} else if t, e := m.proc.Times(); e == nil {
		used = t.User + t.System
	}
	now := time.Now()
	if used >= 0 {
		if !m.when.IsZero() {
			p.CPU = 100 * max(0, used-m.used) / now.Sub(m.when).Seconds()
		}
		m.used, m.when = used, now
	}
	if info, e := m.proc.MemoryInfo(); e == nil {
		p.RSS = float64(info.RSS) / (1 << 20)
	}
	if n, e := m.proc.NumFDs(); e == nil {
		p.FD = int(n)
	}
	return p
}

// utilization 对系统 CPU 和内存采样，失败返回缺测值，由保护逻辑停止加压。
func utilization() (float64, float64) {
	c, m := -1.0, -1.0
	if x, e := cpu.Percent(0, false); e == nil && len(x) > 0 {
		c = x[0]
	}
	if v, e := mem.VirtualMemory(); e == nil {
		m = v.UsedPercent
	}
	return c, m
}

// stats 验证临时实例身份并读取有界的指标，拒绝使用失效或错连的数据。
func (r *run) stats(p *child, final bool) (snapshot, error) {
	path := "/_metrics"
	if final {
		path = "/_audit"
	}
	q, _ := http.NewRequest("GET", p.base+path, nil)
	nonce := randomID(16)
	q.Header.Set("X-Loadtest-Nonce", nonce)
	q.Header.Set("X-Loadtest-Run", sign(r.secret, path, nonce))
	client := *r.control
	if final && r.ctx.Err() == nil {
		client.Timeout = 90 * time.Second
	}
	resp, e := client.Do(q)
	var s snapshot
	if e != nil {
		return s, fmt.Errorf("%s 监控中断", p.name)
	}
	defer resp.Body.Close()
	if resp.Header.Get("X-Loadtest-Proof") != sign(r.secret, nonce, p.name) || resp.StatusCode != 200 || common.DecodeJson(io.LimitReader(resp.Body, 1<<20), &s) != nil || s.RunID != r.id || s.Name != p.name {
		return s, fmt.Errorf("%s 监控无效", p.name)
	}
	return s, nil
}

// hostIO 读取主机累计 I/O 与 TCP 数量，未支持平台保持缺测。
func hostIO() (int64, int64, int) {
	netBytes, diskBytes, tcp := int64(-1), int64(-1), -1
	if xs, e := sysnet.IOCounters(false); e == nil && len(xs) > 0 {
		netBytes = int64(xs[0].BytesRecv + xs[0].BytesSent)
	}
	if runtime.GOOS == "linux" {
		if xs, e := disk.IOCounters(); e == nil && len(xs) > 0 {
			diskBytes = 0
			for _, x := range xs {
				diskBytes += int64(x.ReadBytes + x.WriteBytes)
			}
		}
		if data, e := os.ReadFile("/proc/net/sockstat"); e == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if x := strings.Fields(line); len(x) > 2 && x[0] == "TCP:" {
					tcp, _ = strconv.Atoi(x[2])
				}
			}
		}
	}
	return netBytes, diskBytes, tcp
}

// health 只访问根路由的进程健康探针，避开 /api 分组内会更新 Redis 的限流中间件。
func (r *run) health() error {
	if r.port == 0 {
		return nil
	}
	start := time.Now()
	client := r.control
	if r.opt.Capacity && runtime.GOOS == "linux" {
		client = localClient(3 * time.Second)
		transport := client.Transport.(*http.Transport)
		transport.DialContext = r.drain.dialProbe
		transport.DisableKeepAlives = true
	}
	resp, e := client.Get(fmt.Sprintf("http://127.0.0.1:%d/healthz", r.port))
	if e != nil {
		return errors.New("本机业务健康检查中断")
	}
	defer resp.Body.Close()
	var status struct {
		Success bool  `json:"success"`
		Start   int64 `json:"start_time"`
	}
	if resp.StatusCode != 200 || common.DecodeJson(io.LimitReader(resp.Body, 4096), &status) != nil || !status.Success || status.Start <= 0 {
		return errors.New("本机业务状态异常或端口身份不明")
	}
	if float64(time.Since(start))/1e6 > r.cfg.Limits.BusinessMS {
		return errors.New("本机业务状态响应超时")
	}
	return nil
}

// sample 采集主机、工具、节点及数据库的同一时间窗口，达到保护阈值后不再放量。
func (r *run) sample(label string) error {
	if r.opt.Capacity {
		if err := r.checkDrained(); err != nil {
			return err
		}
	}
	now := time.Now()
	s := Sample{PeerCPU: -1, PeerMemory: -1, PeerNetMB: -1, At: now.Format(time.RFC3339Nano), Stage: label, Seconds: now.Sub(r.start).Seconds(), Active: int(r.active.Load()), Connections: int(r.conns.Load()), DiskMB: -1, NetMB: -1, Load: -1}
	s.CPU, s.Memory = utilization()
	if x, e := load.Avg(); e == nil {
		s.Load = x.Load1
	}
	n, d, tcp := hostIO()
	s.TCP = tcp
	dt := now.Sub(r.ioTime).Seconds()
	if !r.ioTime.IsZero() && dt > 0 {
		if n >= r.netBytes && r.netBytes >= 0 {
			s.NetMB = float64(n-r.netBytes) / dt / (1 << 20)
		}
		if d >= r.diskBytes && r.diskBytes >= 0 {
			s.DiskMB = float64(d-r.diskBytes) / dt / (1 << 20)
		}
	}
	r.ioTime, r.netBytes, r.diskBytes = now, n, d
	for _, m := range r.observed {
		p := m.read()
		if p.Name == "client" {
			p.InBytes = r.in.Load()
			p.OutBytes = r.out.Load()
		}
		s.Processes = append(s.Processes, p)
	}
	// 步骤1、核验所有子进程，只有 node1 的任务数代表整个共享库。
	for _, p := range r.children {
		if p.base == "" {
			continue
		}
		x, e := r.stats(p, false)
		if e != nil {
			return e
		}
		s.Processes = append(s.Processes, x.Process)
		if p == r.mock {
			r.s.Mock = x.Mock
			s.MockRequests = x.Mock.Requests
			if x.Mock.Rejected > 0 {
				return errors.New("Mock 拒绝了非本次请求")
			}
			continue
		}
		if p.remote {
			netMB := -1.0
			stamp := time.Now()
			if x.NetBytes >= p.netBytes && p.netBytes >= 0 && stamp.After(p.netTime) {
				netMB = float64(x.NetBytes-p.netBytes) / stamp.Sub(p.netTime).Seconds() / (1 << 20)
			}
			p.netBytes, p.netTime = x.NetBytes, stamp
			if x.CPU < 0 || x.Memory < 0 || r.opt.Capacity && netMB < 0 {
				return errors.New("远端主机资源监控不可用")
			}
			s.PeerCPU, s.PeerMemory = max(s.PeerCPU, x.CPU), max(s.PeerMemory, x.Memory)
			s.PeerNetMB = max(s.PeerNetMB, netMB)
		}
		a := x.Node
		// 独立时钟下只能叠加累计处理时间。瞬时值取最忙节点峰值作为下限。
		s.HTTPPeak = max(s.HTTPPeak, a.HTTPPeak)
		s.HTTPBusyNS += a.HTTPBusyNS
		if a.DBMax <= 0 {
			return errors.New("节点缺少连接池上限")
		}
		s.PeakPool = max(s.PeakPool, float64(a.DBInUse)*100/float64(a.DBMax))
		s.DBInUse += a.DBInUse
		s.DBOpen += a.DBOpen
		s.DBMax += a.DBMax
		s.DBWait += a.DBWait
		s.Outbound += a.Outbound
		s.Blocked += a.Blocked
		if p.name == "node1" {
			s.Pending, s.Tasks, s.Completed, s.Failed = a.Pending, a.Tasks, a.Completed, a.Failed
		}
	}
	// 步骤2、保存触发保护的样本，避免只留下正常数据。
	e := r.databases(&s)
	r.s.Samples = append(r.s.Samples, s)
	if e != nil {
		return e
	}
	l := r.cfg.Limits
	switch {
	case s.Blocked > 0:
		return errors.New("检测到非白名单上游请求，已阻断")
	case s.CPU < 0 || s.Memory < 0 || s.DBMax <= 0 || r.opt.Capacity && label != "preflight" && s.NetMB < 0:
		return errors.New("关键系统或连接池监控缺失")
	case s.CPU >= l.CPU || s.Memory >= l.Memory:
		return fmt.Errorf("主机保护，CPU %.1f%%、内存 %.1f%%", s.CPU, s.Memory)
	case s.PeerCPU >= l.CPU || s.PeerMemory >= l.Memory:
		return fmt.Errorf("远端保护，CPU %.1f%%、内存 %.1f%%", s.PeerCPU, s.PeerMemory)
	case max(s.NetMB, s.PeerNetMB) >= l.Network:
		return fmt.Errorf("网络流量 %.1f MiB/s 达到阈值", max(s.NetMB, s.PeerNetMB))
	case s.Pending >= l.Pending:
		return fmt.Errorf("积压任务 %d 达到阈值", s.Pending)
	case s.PeakPool >= l.Pool:
		r.busy++
	default:
		r.busy = 0
	}
	if n := len(r.s.Samples); n >= 4 && s.Pending >= max(4, l.Pending/5) {
		window := r.s.Samples[n-4:]
		if window[0].Pending < window[1].Pending && window[1].Pending < window[2].Pending && window[2].Pending < s.Pending {
			return fmt.Errorf("待处理任务连续增长，%d → %d", window[0].Pending, s.Pending)
		}
	}
	if r.busy >= 2 {
		return errors.New("连接池连续两次达到保护阈值")
	}
	for _, p := range s.Processes {
		if p.Name == "client" || p.Name == "mock" {
			if p.CPU < 0 || p.RSS < 0 {
				return fmt.Errorf("%s 资源监控失效", p.Name)
			}
			if p.CPU >= l.ToolCPU || p.RSS >= l.ToolRSS {
				return fmt.Errorf("%s 达到工具保护阈值，CPU %.1f%%，RSS %.1f MiB", p.Name, p.CPU, p.RSS)
			}
		}
	}
	if v, e := disk.Usage(r.temp); e != nil || v.Free>>20 < uint64(l.DiskFreeMB) {
		return errors.New("磁盘监控失败或剩余空间不足")
	}
	if now.Sub(r.lastHealth) >= 5*time.Second {
		r.lastHealth = now
		return r.health()
	}
	return nil
}
