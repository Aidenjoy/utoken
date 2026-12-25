package main

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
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
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shirou/gopsutil/disk"
	sysnet "github.com/shirou/gopsutil/net"
)

// snapshot 通过受保护的回环接口返回本次子进程的运行证据。
type snapshot struct {
	RunID, Name string
	HostProof   string
	Budget      int
	NetBytes    int64
	Process     Process
	CPU, Memory float64
	Node        NodeStats
	Mock        MockStats
}

// child 只保存当前父进程创建的句柄，禁止按进程名或已有 PID 清理。
type child struct {
	remote     bool
	name, base string
	hostProof  string
	netBytes   int64
	netTime    time.Time
	cmd        *exec.Cmd
	pipe       io.WriteCloser
	done       chan struct{}
}

// peerReady 只识别本次远端监听器就绪的签名，丢弃 SSH 输出，不把日志或凭据带入报告。
type peerReady struct {
	proof, tail string
	done        chan struct{}
}

// Write 保留不到一个签名长度的尾部，兼容 SSH 把回执拆成多次写入。
func (p *peerReady) Write(data []byte) (int, error) {
	if p.proof != "" {
		chunk := p.tail + string(data)
		if strings.Contains(chunk, p.proof) {
			p.proof, p.tail = "", ""
			close(p.done)
		} else {
			p.tail = chunk[max(0, len(chunk)-len(p.proof)+1):]
		}
	}
	return len(data), nil
}

// randomID 返回不可预测的十六进制 ID，用于本次回环身份和模拟凭据。
func randomID(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// sign 将本次凭证与请求或节点回执绑定。入口代理只看到一次性签名。
func sign(secret string, parts ...string) string {
	m := hmac.New(sha256.New, []byte(secret))
	for _, s := range parts {
		io.WriteString(m, s)
		m.Write([]byte{0})
	}
	return hex.EncodeToString(m.Sum(nil))
}

// localClient 关闭系统代理和重定向，避免回环流量离开当前机器。
func localClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, Transport: &http.Transport{MaxIdleConns: 64, MaxIdleConnsPerHost: 32, IdleConnTimeout: 10 * time.Second, DisableCompression: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// guardedTransport 只接受预登记目标，外部入口使用独立路径封装，禁止直接投递 /v1。
type guardedTransport struct {
	mu              sync.Mutex
	statuses, nodes map[string]int
	http.RoundTripper
	run         *run
	bases       []string
	next, reads atomic.Uint64
}

// RoundTrip 将已知场景转交给本次实例，验签失败时中断所有流量。
func (t *guardedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r := t.run
	control := req.URL.Path == "/_probe" || req.URL.Path == "/_withdraw" || req.URL.Path == "/_restore"
	if req.URL.Scheme != "http" || req.URL.Host != "loadtest.invalid" || !control && !scenarioRoute(req) || req.URL.RawQuery != "" {
		r.cancel(errors.New("请求目的地未通过隔离检查"))
		return nil, errors.New("隔离拒绝")
	}
	// 提交和轮询分别轮转，纯视频场景不能因为轮询次数的奇偶性把所有任务都提交给同一端。
	cursor := &t.next
	if req.Method == http.MethodGet {
		cursor = &t.reads
	}
	base := t.bases[(cursor.Add(1)-1)%uint64(len(t.bases))]
	q := req.Clone(req.Context())
	scheme, host, _ := strings.Cut(base, "://")
	q.URL.Scheme, q.URL.Host, q.Host = scheme, host, host
	nonce := randomID(16)
	path := q.URL.Path
	q.URL.Path = "/_utoken_loadtest/" + r.id
	q.URL.RawPath = ""
	q.Header.Set("X-Loadtest-Path", path)
	q.Header.Set("X-Loadtest-Auth", q.Header.Get("Authorization"))
	q.Header.Del("Authorization")
	q.Header.Set("X-Loadtest-Nonce", nonce)
	q.Header.Set("X-Loadtest-Sign", sign(r.secret, nonce, q.Method, path, q.Header.Get("X-Loadtest-Auth")))
	r.requests.Add(1)
	resp, err := t.RoundTripper.RoundTrip(q)
	if err != nil {
		t.mu.Lock()
		t.statuses["无响应"]++
		t.mu.Unlock()
		return nil, err
	}
	name := resp.Header.Get("X-Loadtest-Node")
	valid := false
	for _, p := range r.nodes {
		if p.name == name && (base == p.base || base == r.cfg.Target) {
			valid = true
		}
	}
	if !valid || resp.StatusCode/100 == 3 || !hmac.Equal([]byte(resp.Header.Get("X-Loadtest-Proof")), []byte(sign(r.secret, nonce, name))) {
		resp.Body.Close()
		r.cancel(errors.New("入口未返回本次隔离节点签名"))
		return nil, errors.New("非本次隔离节点")
	}
	t.mu.Lock()
	t.statuses[strconv.Itoa(resp.StatusCode)]++
	t.nodes[name]++
	t.mu.Unlock()
	return resp, nil
}

// serveChild 从父进程私有管道取得配置，管道断开、信号或父进程退出时终止。
func serveChild(peer bool) (err error) {
	input := bufio.NewReaderSize(io.LimitReader(os.Stdin, 128<<10), 64<<10)
	line, err := input.ReadBytes('\n')
	var c ChildConfig
	if err != nil || common.Unmarshal(line, &c) != nil || len(c.Secret) != 48 || !regexp.MustCompile(`^[0-9a-f]{24}$`).MatchString(c.RunID) {
		return errors.New("缺少隔离凭据")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	go func() { io.Copy(io.Discard, input); cancel() }()
	var ln net.Listener
	var remoteHost *run
	if peer {
		// 远端只能使用本次新建的 MySQL。SSH 转发的 Unix 套接字使用随机文件名。
		if !c.Remote || (c.Name != "node1" && c.Name != "node2") || c.MySQLSocket != peerSocket(c.RunID, "mysql") || c.RedisSocket != "" && c.RedisSocket != peerSocket(c.RunID, "redis") || c.Port < 1024 {
			return errors.New("远端版本或隔离条件不符")
		}
		for _, p := range []string{c.RedisSocket, c.MySQLSocket, peerSocket(c.RunID, "mock")} {
			if p == "" {
				continue
			}
			info, e := os.Lstat(p)
			if e != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm()&0077 != 0 {
				return errors.New("远端套接字不是私有转发")
			}
			defer func() {
				if e := os.Remove(p); e != nil && !os.IsNotExist(e) {
					err = errors.Join(err, errors.New("SSH 转发套接字清理失败"))
				}
			}()
		}
		if c.Commit == "" || git("rev-parse", "HEAD") != c.Commit {
			return errors.New("远端版本不符")
		}
		// 远端同样要求全程摘流，使用远端自己的资源预算约束控制端升压。
		remoteHost = &run{ctx: ctx, cfg: Config{Limits: c.Limits, Mock: c.Mock}, opt: Options{Capacity: c.Capacity}, control: localClient(3 * time.Second)}
		if c.Capacity {
			remoteHost.s.Search = &CapacitySearch{}
		}
		if e := remoteHost.preflight(); e != nil {
			return e
		}
		dir, e := os.MkdirTemp("", "utoken-"+c.RunID+"-")
		if e != nil {
			return e
		}
		defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
		if e = os.Chdir(dir); e != nil {
			return e
		}
		os.Clearenv()
		runtime.GOMAXPROCS(2)
		for _, item := range childEnv(c, dir) {
			k, v, _ := strings.Cut(item, "=")
			os.Setenv(k, v)
		}
		ln, err = net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", c.Port))
	} else {
		f := os.NewFile(3, "loadtest-listener")
		ln, err = net.FileListener(f)
		f.Close()
	}
	if err != nil {
		return err
	}
	defer ln.Close()
	var handler http.Handler
	var node func(bool) (NodeStats, error)
	var mock func() MockStats
	if c.Name == "mock" {
		handler, mock = mockHandler(c)
	} else {
		if !regexp.MustCompile(`^http://127\.0\.0\.1:[1-9][0-9]{0,4}$`).MatchString(c.MockURL) {
			return errors.New("非法 Mock")
		}
		// 在向回环地址发送任何业务数据或认证信息前证明对端是本次 Mock。
		check := run{id: c.RunID, secret: c.Secret, control: localClient(3 * time.Second)}
		check.control.Transport.(*http.Transport).DialContext = c.dialMock
		_, err = check.stats(&child{name: "mock", base: c.MockURL}, false)
		check.control.CloseIdleConnections()
		if err != nil {
			return errors.New("Mock 身份验证失败")
		}
		handler, node, err = nodeHandler(c)
		if err != nil {
			return err
		}
	}
	var withdrawn atomic.Bool
	var nextHealth atomic.Int64
	// 同一轮内比较 Linux 内核启动标识的签名，不记录原始标识，也不能跨轮次追踪机器。
	var hostProof string
	if id, e := os.ReadFile("/proc/sys/kernel/random/boot_id"); e == nil && len(id) > 0 {
		hostProof = sign(c.Secret, "kernel", string(id))
	}
	usage := newProcess(c.Name, os.Getpid())
	meter := &countingListener{Listener: ln}
	mux := http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/_metrics" || q.URL.Path == "/_audit" {
			if !hmac.Equal([]byte(q.Header.Get("X-Loadtest-Run")), []byte(sign(c.Secret, q.URL.Path, q.Header.Get("X-Loadtest-Nonce")))) {
				http.NotFound(w, q)
				return
			}
			w.Header().Set("X-Loadtest-Proof", sign(c.Secret, q.Header.Get("X-Loadtest-Nonce"), c.Name))
			s := snapshot{RunID: c.RunID, Name: c.Name, Process: usage.read(), HostProof: hostProof, NetBytes: -1}
			s.Process.InBytes = meter.in.Load()
			s.Process.OutBytes = meter.out.Load()
			s.CPU, s.Memory = utilization()
			if remoteHost != nil {
				s.Budget = remoteHost.cap
				if c.Capacity && remoteHost.checkDrained() != nil {
					http.Error(w, "remote drain check failed", 503)
					return
				}
				if xs, e := sysnet.IOCounters(false); e == nil && len(xs) > 0 {
					s.NetBytes = int64(xs[0].BytesRecv + xs[0].BytesSent)
				}
				if now := time.Now().Unix(); now >= nextHealth.Load() {
					nextHealth.Store(now + 5)
					usage, e := disk.Usage(".")
					if e != nil || usage.Free>>20 < uint64(c.Limits.DiskFreeMB) || remoteHost.health() != nil {
						http.Error(w, "remote health check failed", 503)
						return
					}
				}
			}
			if mock != nil {
				s.Mock = mock()
			} else {
				n, e := node(q.URL.Path == "/_audit")
				if e != nil {
					http.Error(w, "audit unavailable", 503)
					return
				}
				s.Node = n
			}
			data, e := common.Marshal(s)
			if e != nil {
				http.Error(w, "metrics unavailable", 503)
				return
			}
			w.Write(data)
			return
		}
		if mock == nil {
			path, nonce, auth := q.Header.Get("X-Loadtest-Path"), q.Header.Get("X-Loadtest-Nonce"), q.Header.Get("X-Loadtest-Auth")
			if q.URL.Path != "/_utoken_loadtest/"+c.RunID || !hmac.Equal([]byte(q.Header.Get("X-Loadtest-Sign")), []byte(sign(c.Secret, nonce, q.Method, path, auth))) {
				http.NotFound(w, q)
				return
			}
			w.Header().Set("X-Loadtest-Node", c.Name)
			w.Header().Set("X-Loadtest-Proof", sign(c.Secret, nonce, c.Name))
			if path == "/_withdraw" && c.Name == "node2" {
				withdrawn.Store(true)
			}
			if path == "/_restore" && c.Name == "node2" {
				withdrawn.Store(false)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if withdrawn.Load() {
				w.WriteHeader(503)
				return
			}
			if path == "/_probe" {
				w.WriteHeader(204)
				return
			}
			q.URL.Path = path
			q.URL.RawPath = ""
			q.RequestURI = path
			q.Header.Set("Authorization", auth)
			for _, key := range []string{"Sign", "Nonce", "Path", "Auth"} {
				q.Header.Del("X-Loadtest-" + key)
			}
		}
		handler.ServeHTTP(w, q)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32768}
	go func() { <-ctx.Done(); srv.Close() }()
	if peer {
		fmt.Println(sign(c.Secret, "ready", c.RunID, c.Name))
	}
	err = srv.Serve(meter)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// childEnv 使用允许列表构造环境，所有文件位置均在本次临时目录内。
func childEnv(c ChildConfig, dir string) []string {
	env := []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir, "GIN_MODE=release", "GOMAXPROCS=2", "NODE_NAME=" + c.Name + "-" + c.RunID, "SQL_MAX_OPEN_CONNS=16", "SQL_MAX_IDLE_CONNS=8"}
	if c.MySQLSocket != "" {
		env = append(env, "SQL_DSN=root@unix("+c.MySQLSocket+")/loadtest?parseTime=true&timeout=3s&readTimeout=10s&writeTimeout=10s")
	}
	return env
}

// startChild 先占用随机回环监听器再交接文件描述符，杜绝端口抢占及错连。
func (r *run) startChild(c ChildConfig, remote bool) (*child, error) {
	var cmd *exec.Cmd
	var base string
	var ready *peerReady
	if remote {
		c.Remote = true
		c.Capacity = r.opt.Capacity
		var err error
		cmd, base, err = r.sshCommand(&c)
		if err != nil {
			return nil, err
		}
		ready = &peerReady{proof: sign(c.Secret, "ready", c.RunID, c.Name), done: make(chan struct{})}
		cmd.Stdout = ready
	} else {
		ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: c.Port})
		if err != nil {
			return nil, err
		}
		base = "http://" + ln.Addr().String()
		f, err := ln.File()
		ln.Close()
		if err != nil {
			return nil, err
		}
		defer f.Close()
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cmd = exec.Command(exe, "--loadtest-child="+c.Name)
		cmd.Dir = r.temp
		cmd.Env = append(childEnv(c, r.temp), "UTOKEN_LOADTEST_CHILD=1")
		cmd.ExtraFiles = []*os.File{f}
	}
	p, err := r.spawn(cmd, c.Name)
	if err != nil {
		return nil, err
	}
	p.base = base
	p.remote = remote
	data, err := common.Marshal(c)
	if err != nil {
		return nil, err
	}
	if _, err = p.pipe.Write(append(data, '\n')); err != nil {
		return nil, err
	}
	limit := time.Now().Add(40 * time.Second)
	if remote {
		limit = time.Now().Add(5 * time.Minute)
		// SSH 转发可早于远端进程就绪。先证明本次节点已占用端口，不能向原端口上的其他服务探测。
		select {
		case <-ready.done:
		case <-p.done:
			return nil, fmt.Errorf("%s 未确认就绪，请检查 SSH 转发、端口、版本及隔离环境", c.Name)
		case <-r.ctx.Done():
			return nil, context.Cause(r.ctx)
		case <-time.After(time.Until(limit)):
			return nil, fmt.Errorf("%s 等待 SSH 启动签名超时", c.Name)
		}
	}
	for time.Now().Before(limit) {
		select {
		case <-p.done:
			return nil, fmt.Errorf("%s 启动失败，请检查依赖、版本及隔离环境", c.Name)
		case <-r.ctx.Done():
			return nil, context.Cause(r.ctx)
		case <-time.After(100 * time.Millisecond):
			if s, e := r.stats(p, false); e == nil {
				p.hostProof = s.HostProof
				if remote {
					if s.Budget < 1 {
						return nil, errors.New("远端资源预算无法核验")
					}
					p.netBytes, p.netTime = s.NetBytes, time.Now()
					r.cap = min(r.cap, s.Budget)
				}
				if c.Name == "node2" && (remote || r.nodes[0].remote) {
					if p.hostProof == "" || r.nodes[0].hostProof == "" || p.hostProof == r.nodes[0].hostProof {
						return nil, errors.New("两台 SSH 测试节点无法证明运行于不同 Linux 内核，拒绝作为双机发压")
					}
					r.s.Evidence = append(r.s.Evidence, fmt.Sprintf("已核验两个隔离实例位于不同 Linux 内核，合并各机保护预算后并发上限 %d。", r.cap))
				}
				return p, nil
			}
		}
	}
	return nil, fmt.Errorf("%s 就绪超时", c.Name)
}

// spawn 登记本次直接创建的进程及其私有控制管道。
func (r *run) spawn(cmd *exec.Cmd, name string) (*child, error) {
	// 让父进程统一处理 Ctrl+C，待在途结算后再通过私有管道通知子进程。
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, e := cmd.StdinPipe()
	if e != nil {
		return nil, e
	}
	p := &child{name: name, cmd: cmd, pipe: in, done: make(chan struct{})}
	if e = cmd.Start(); e != nil {
		in.Close()
		return nil, e
	}
	r.children = append(r.children, p)
	go func() { cmd.Wait(); close(p.done) }()
	return p, nil
}

// stop 只终止当前句柄；数据库先接收正常关闭信号。
func (p *child) stop() error {
	p.pipe.Close()
	if p.base == "" {
		p.cmd.Process.Signal(syscall.SIGTERM)
	}
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
		p.cmd.Process.Kill()
		<-p.done
	}
	if p.remote && (p.cmd.ProcessState == nil || !p.cmd.ProcessState.Success()) {
		return errors.New("SSH 子进程未正常确认退出，远端套接字清理未验证")
	}
	return nil
}

// peerSocket 构造本次 SSH 专用反向隧道的远端路径。
func peerSocket(id, service string) string {
	return filepath.Join("/tmp", "utoken-"+id+"-"+service+".sock")
}

// sshCommand 仅使用已授权的 OpenSSH 主机和密钥，不配置免密或持久监听端口。
func (r *run) sshCommand(c *ChildConfig) (*exec.Cmd, string, error) {
	local, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return nil, "", e
	}
	addr := local.Addr().String()
	local.Close()
	mock := strings.TrimPrefix(c.MockURL, "http://")
	// 只在远端反向监听本轮私有 Unix 套接字，避免 GatewayPorts 配置将 Mock 暴露到公网。
	args := []string{"-T", "-a", "-x", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes", "-o", "ExitOnForwardFailure=yes",
		"-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "ConnectTimeout=5", "-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=2",
		"-L", addr + ":127.0.0.1:" + strconv.Itoa(c.Port), "-R", peerSocket(c.RunID, "mock") + ":" + mock}
	for service, path := range map[string]*string{"mysql": &c.MySQLSocket, "redis": &c.RedisSocket} {
		if *path == "" {
			continue
		}
		tmp := peerSocket(c.RunID, service)
		args = append(args, "-R", tmp+":"+*path)
		*path = tmp
	}
	c.DBPath = ""
	host := r.cfg.Peer
	if c.Name == "node1" {
		host = r.cfg.Primary
	}
	args = append(args, host, "cd "+r.cfg.Project+" && exec bash scripts/loadtest/run.sh --peer")
	return exec.Command("ssh", args...), "http://" + addr, nil
}
