package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/router"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

// NodeStats 的 HTTP 峰值与累计处理时间只覆盖本节点上一个采样窗口，任务状态来自共享测试库。
type NodeStats struct {
	HTTPPeak                                                  int
	HTTPBusyNS                                                int64
	DBOpen, DBInUse, DBMax, Pending, Tasks, Completed, Failed int
	DBWait, Outbound, Blocked                                 int64
	Audit                                                     Audit
}

const (
	initialQuota = 2_000_000_000
	nodeModels   = "gpt-4o-mini,dall-e-3,tts-1,sora-2"
)

var videoRoute = regexp.MustCompile(`^/v1/videos/[A-Za-z0-9_-]+(/content)?$`)

// dialMock 将身份探测和所有上游请求固定到本次 Mock，远端只经已核验的 SSH 私有套接字。
func (c ChildConfig) dialMock(ctx context.Context, _ string, addr string) (net.Conn, error) {
	if c.MockURL != "http://"+addr {
		return nil, errors.New("拒绝非本次 Mock 的连接")
	}
	dialer := net.Dialer{Timeout: time.Second}
	if c.Remote {
		return dialer.DialContext(ctx, "unix", peerSocket(c.RunID, "mock"))
	}
	return dialer.DialContext(ctx, "tcp4", addr)
}

// scenarioRoute 在网关入口及上游出口双向约束协议，避免开放管理、代理及其他供应商路径。
func scenarioRoute(req *http.Request) bool {
	if req.URL.RawQuery != "" || req.URL.RawPath != "" || req.URL.Opaque != "" {
		return false
	}
	switch req.URL.Path {
	case "/v1/chat/completions", "/v1/images/generations", "/v1/audio/speech", "/v1/videos":
		return req.Method == http.MethodPost
	}
	return req.Method == http.MethodGet && videoRoute.MatchString(req.URL.Path)
}

// mockOnly 将所有允许使用的 HTTP 客户端收束到本次父进程持有的回环地址。
type mockOnly struct {
	transport         *http.Transport
	host, auth        string
	outbound, blocked atomic.Int64
	probes            sync.Map // 仅串行冒烟时持有 RequestID -> *billingProbe
}

// RoundTrip 每次重试均重新验证路径、授权和 Host。一旦发生越界，后续调用全部熔断。
func (m *mockOnly) RoundTrip(req *http.Request) (*http.Response, error) {
	// VideoProxy 在构造空请求后赋值 URL，此时空 Host 按 net/http 语义回退到 URL.Host。
	if m.blocked.Load() != 0 || req.URL.Scheme != "http" || req.URL.Host != m.host || (req.Host != "" && req.Host != m.host) ||
		req.URL.User != nil || req.Header.Get("Authorization") != m.auth || !scenarioRoute(req) {
		m.blocked.Add(1)
		return nil, errors.New("出站目标未通过本次 Mock 白名单")
	}
	if v, ok := m.probes.Load(req.Header.Get("X-Loadtest-Request")); ok {
		v.(*billingProbe).recordPrecharge(req.Header.Get("X-Loadtest-Channel"))
	}
	m.outbound.Add(1)
	resp, err := m.transport.RoundTrip(req)
	if errors.Is(err, syscall.ECONNREFUSED) || resp != nil && (resp.StatusCode >= 300 && resp.StatusCode < 400 || resp.StatusCode == 401 || resp.StatusCode == 403) {
		m.blocked.Add(1)
	}
	return resp, err
}

// nodeHandler 在独立子进程初始化真实路由、缓存与模拟额度，仅主节点执行迁移和任务轮询。
func nodeHandler(c ChildConfig) (http.Handler, func(bool) (NodeStats, error), error) {
	// 步骤1：拒绝继承部署环境的连接信息，按本次分配的文件或私有套接字打开数据库。
	if (c.Name != "node1" && c.Name != "node2") || len(c.Tokens) < 2 || os.Getenv("LOG_SQL_DSN") != "" || os.Getenv("REDIS_CONN_STRING") != "" {
		return nil, nil, errors.New("节点隔离条件不成立")
	}
	os.Args = os.Args[:1]
	*common.LogDir = ""
	common.InitEnv()
	common.IsMasterNode = c.Name == "node1"
	dir, err := os.Getwd()
	if err != nil || !strings.HasPrefix(filepath.Base(dir), "utoken-"+c.RunID) {
		return nil, nil, errors.New("节点必须运行于本次私有目录")
	}
	for serviceName, socket := range map[string]string{"mysql": c.MySQLSocket, "redis": c.RedisSocket} {
		if socket == "" {
			continue
		}
		fi, statErr := os.Lstat(socket)
		base, baseErr := filepath.EvalSymlinks(filepath.Dir(socket))
		if statErr != nil || fi.Mode()&os.ModeSocket == 0 || baseErr != nil ||
			(c.Remote && socket != peerSocket(c.RunID, serviceName)) || (!c.Remote && base != dir) {
			return nil, nil, errors.New("存储不在本次隔离范围内")
		}
	}
	if c.MySQLSocket == "" {
		base, baseErr := filepath.EvalSymlinks(filepath.Dir(c.DBPath))
		if c.Remote || baseErr != nil || base != dir || os.Getenv("SQL_DSN") != "" {
			return nil, nil, errors.New("SQLite 必须位于本次临时目录")
		}
		if common.IsMasterNode {
			f, err := os.OpenFile(c.DBPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
			if err != nil {
				return nil, nil, err
			}
			f.Close()
		}
		if info, err := os.Lstat(c.DBPath); err != nil || !info.Mode().IsRegular() {
			return nil, nil, errors.New("隔离数据库不存在")
		}
		dbURL := url.URL{Scheme: "file", Path: c.DBPath}
		common.SQLitePath = dbURL.String() + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_txlock=immediate"
	} else if err := verifyNodeMySQL(c); err != nil {
		return nil, nil, err
	}

	// 步骤2：先安装出站限制，禁用环境代理和重定向，二次校验实际拨号地址。
	u, err := url.Parse(c.MockURL)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || c.MockURL != "http://"+u.Host {
		return nil, nil, errors.New("Mock 地址不合规")
	}
	m := &mockOnly{host: u.Host, auth: "Bearer " + c.Secret}
	// 慢速模式按基础延迟的 12 倍返回，避免把配置允许的正常延迟算作注入超时。
	headerTimeout := max(3*time.Second, 12*time.Millisecond*time.Duration(max(c.Mock.DelayMS, c.Mock.FirstTokenMS))+time.Second)
	m.transport = &http.Transport{
		MaxIdleConns: 128, MaxIdleConnsPerHost: 128, IdleConnTimeout: 30 * time.Second, ResponseHeaderTimeout: headerTimeout,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if addr != m.host {
				m.blocked.Add(1)
				return nil, errors.New("拒绝非 Mock 连接")
			}
			return c.dialMock(ctx, network, addr)
		},
	}
	http.DefaultTransport = m
	service.InitHttpClient()
	for _, cl := range []*http.Client{http.DefaultClient, service.GetHttpClient(), service.GetSSRFProtectedHTTPClient()} {
		cl.Transport = m
		cl.Timeout = 10 * time.Minute
		cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	fetch := system_setting.GetFetchSetting()
	fetch.AllowPrivateIp, fetch.IpFilterMode, fetch.DomainFilterMode = true, true, true
	fetch.IpList = []string{"127.0.0.1"}
	fetch.AllowedPorts = []string{u.Port()}

	// 步骤3：连接独立存储，保留真实扣费、重试、查询和退款路径，禁用生产后台作业。
	gin.SetMode(gin.ReleaseMode)
	gin.DefaultWriter = io.Discard
	common.RedisEnabled = false
	common.DataExportEnabled = false
	common.RetryTimes = 1
	// 测试钱包余额不高于信任阈值 10 × QuotaPerUnit，确保冒烟和每次并发请求都走预扣。
	common.QuotaPerUnit = initialQuota / 10
	ratio_setting.InitRatioSettings()
	if err := ratio_setting.UpdateModelPriceByJSONString(`{"sora-2":0.0000005,"dall-e-3":0.0000005}`); err != nil {
		return nil, nil, err
	}
	if err := model.InitDB(); err != nil {
		return nil, nil, err
	}
	if err := model.InitLogDB(); err != nil {
		return nil, nil, err
	}
	if common.IsMasterNode {
		if err := seedNode(c); err != nil {
			return nil, nil, err
		}
	}
	if c.RedisSocket != "" {
		common.RDB = redis.NewClient(&redis.Options{Network: "unix", Addr: c.RedisSocket, DB: loadtestRedisDB, PoolSize: 10, DialTimeout: time.Second, ReadTimeout: time.Second, WriteTimeout: time.Second})
		if err := common.RDB.Ping(context.Background()).Err(); err != nil {
			return nil, nil, err
		}
		// 即使 SSH 转发配置错误，也不能向非本次 Redis 发布缓存失效消息。
		cfg, err := common.RDB.ConfigGet(context.Background(), "dir").Result()
		if err != nil || len(cfg) != 2 || !strings.HasPrefix(filepath.Base(fmt.Sprint(cfg[1])), "utoken-"+c.RunID+"-") {
			return nil, nil, errors.New("Redis 目录不属于本次运行")
		}
		common.RedisEnabled = true
	}
	// 在只读校验之后封存渠道缓存。压测期间不加载生产选项，也不运行渠道同步。
	ledger := &nodeLedger{mock: m, config: c}
	if err := ledger.checkChannels(); err != nil {
		return nil, nil, err
	}
	common.MemoryCacheEnabled = true
	model.InitChannelCache()
	service.InitTokenEncoders()
	if err := i18n.Init(); err != nil {
		return nil, nil, err
	}
	i18n.SetUserLangLoader(model.GetUserLanguage)
	service.GetTaskAdaptorFunc = func(platform constant.TaskPlatform) service.TaskPollingAdaptor { return relay.GetTaskAdaptor(platform) }
	if err := model.LOG_DB.Callback().Create().After("gorm:commit_or_rollback_transaction").Register("loadtest:receipt", ledger.onLog); err != nil {
		return nil, nil, err
	}
	model.StartApiCallLogFlusher()
	if common.IsMasterNode {
		go func() {
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			for range ticker.C {
				if m.blocked.Load() != 0 {
					return
				}
				service.RunTaskPollingOnce(context.Background(), nil)
			}
		}()
	}

	// 步骤4：复用仓库路由注册与鉴权、调度、限流中间件，只允许测试协议进入。
	engine := gin.New()
	engine.Use(gin.Recovery(), middleware.RequestId(), middleware.I18n(), sessions.Sessions("session", cookie.NewStore([]byte(c.Secret))), ledger.observe)
	router.SetRelayRouter(engine)
	router.SetVideoRouter(engine)
	meter := &gatewayMeter{handler: engine, ledger: ledger}
	return meter, meter.snapshot, nil
}

// verifyNodeMySQL 在 InitDB 自动迁移之前只读核验 MySQL 的实际目录、监听状态和库归属。
func verifyNodeMySQL(c ChildConfig) error {
	dsn := os.Getenv("SQL_DSN")
	if !strings.HasPrefix(dsn, "root@unix("+c.MySQLSocket+")/loadtest?parseTime=true&") {
		return errors.New("只允许本次私有 MySQL 套接字")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	var dataDir, schema string
	var skipNetwork, tables int
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = db.QueryRowContext(ctx, `SELECT DATABASE(), @@global.datadir, @@global.skip_networking,
		(SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA = DATABASE())`).Scan(&schema, &dataDir, &skipNetwork, &tables)
	dir := filepath.Dir(filepath.Clean(dataDir))
	if err != nil || schema != "loadtest" || skipNetwork != 1 || !strings.HasPrefix(filepath.Base(dir), "utoken-"+c.RunID+"-") ||
		(c.Name == "node1" && tables != 0) || (c.Name == "node2" && tables == 0) {
		return errors.New("MySQL 数据目录、监听状态或表数量不符合本次隔离要求")
	}
	return nil
}

// seedNode 仅向新建数据库写入模拟钱包、有限额令牌及两条不同优先级的 Mock 渠道。
func seedNode(c ChildConfig) error {
	for i, key := range c.Tokens {
		if len(key) != 48 {
			return errors.New("模拟令牌无效")
		}
		tag := fmt.Sprintf("%s-%d", c.RunID, i+1)
		user := model.User{Username: fmt.Sprintf("lt%s-%d", c.RunID[:12], i+1), AffCode: tag, Remark: tag,
			Status: common.UserStatusEnabled, Group: "default", Role: common.RoleCommonUser, Quota: initialQuota, TestQuota: initialQuota}
		if err := model.DB.Create(&user).Error; err != nil {
			return err
		}
		token := model.Token{UserId: user.Id, Key: key, Status: common.TokenStatusEnabled, Name: tag, ExpiredTime: -1,
			RemainQuota: initialQuota, CreatedTime: time.Now().Unix(), ModelLimitsEnabled: true, ModelLimits: nodeModels}
		if err := token.Insert(); err != nil {
			return err
		}
	}
	for i := 1; i <= 2; i++ {
		priority := int64(3 - i)
		disable := 0
		overrides := `{"X-Loadtest-Fault":"{client_header:X-Loadtest-Fault}","X-Loadtest-Request":"{client_header:X-Loadtest-Request}","X-Loadtest-Channel":"` + strconv.Itoa(i) + `"}`
		ch := model.Channel{Name: fmt.Sprintf("%s-mock-%d", c.RunID, i), Key: c.Secret, Type: constant.ChannelTypeOpenAI,
			Status: common.ChannelStatusEnabled, Models: nodeModels, Group: "default", BaseURL: &c.MockURL, HeaderOverride: &overrides,
			AutoBan: &disable, Priority: &priority, CreatedTime: time.Now().Unix()}
		ch.SetOtherSettings(dto.ChannelOtherSettings{DisableTaskPollingSleep: true})
		if err := ch.Insert(); err != nil {
			return err
		}
	}
	return nil
}

// gatewayMeter 只统计签名校验后交给网关的业务 HTTP 请求，探针与控制请求由外层直接处理。
type gatewayMeter struct {
	handler      http.Handler
	ledger       *nodeLedger
	mu           sync.Mutex
	last         time.Time
	active, peak int
	busy         time.Duration
}

// ServeHTTP 记录完整处理区间，包括流式输出、视频轮询和下载，保留原始响应接口。
func (m *gatewayMeter) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	m.changeActive(1)
	defer m.changeActive(-1)
	m.handler.ServeHTTP(w, req)
}

// changeActive 在请求进入或退出时，先按变化前的并发数结算耗时，再更新峰值。
func (m *gatewayMeter) changeActive(delta int) {
	m.mu.Lock()
	m.accrueLocked()
	m.active += delta
	m.peak = max(m.peak, m.active)
	m.mu.Unlock()
}

// accrueLocked 在锁内按单调时钟积分，跨采样窗口的请求只计入本窗口的时间。
func (m *gatewayMeter) accrueLocked() {
	now := time.Now()
	if m.active > 0 {
		m.busy += time.Duration(m.active) * now.Sub(m.last)
	}
	m.last = now
}

// snapshot 在节点采样成功后切分窗口，仍在处理的请求构成下一窗口的初始峰值。
func (m *gatewayMeter) snapshot(final bool) (NodeStats, error) {
	s, err := m.ledger.snapshot(final)
	if err != nil {
		return s, err
	}
	m.mu.Lock()
	m.accrueLocked()
	s.HTTPPeak, s.HTTPBusyNS = m.peak, m.busy.Nanoseconds()
	m.peak, m.busy = m.active, 0
	m.mu.Unlock()
	return s, nil
}
