//go:build canvasqa

// 只在验收程序中启动真实 Gin 路由。排除生产引导、外部定时作业及 .env 文件加载。
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/router"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// must 任何基础设施错误均中止验收，避免降级连接旧站点。
func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// isolate 仅允许显式指定的回环模拟上游，阻止凭据和请求泄漏。
func isolate() {
	root, err := os.Getwd()
	must(err)
	marker, err := os.ReadFile(".isolated")
	must(err)
	if !strings.HasPrefix(filepath.Base(root), "canvas-qa-") || len(marker) < 32 || string(marker) != os.Getenv("QA_SECRET") {
		log.Fatal("not an isolated QA directory")
	}
	common.RedisEnabled = false
	common.CryptoSecret = string(marker)
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != os.Getenv("QA_UPSTREAM") || !strings.HasPrefix(address, "127.0.0.1:") {
			return nil, errors.New("external network disabled during QA")
		}
		return (&net.Dialer{Timeout: time.Second}).DialContext(ctx, network, address)
	}
	http.DefaultTransport = t
	// modelclient 有专用传输层，仅允许固定 IP 直连，不向主机发出外部 DNS 查询。
	net.DefaultResolver = &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("DNS disabled during QA")
	}}
}

// prepareDB 在本次临时目录中执行真实迁移与恢复，第二实例和重启进程共享同一份数据。
func prepareDB(ctx context.Context) {
	db, err := gorm.Open(sqlite.Open("acceptance.db?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)"), &gorm.Config{Logger: logger.Discard})
	must(err)
	if delta, _ := strconv.Atoi(os.Getenv("QA_CLOCK")); delta != 0 {
		db.NowFunc = func() time.Time { return time.Now().Add(time.Duration(delta) * time.Second) }
	}
	model.DB = db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	model.InitCol()
	for _, fn := range []func() error{model.MigrateCreativeTables, model.InitPoints, model.InitCanvasMembership, model.InitOperations, model.InitBilling, model.InitCanvas, i18n.Init} {
		must(fn())
	}
	constant.Setup, common.PasswordLoginEnabled, common.RegisterEnabled, common.PasswordRegisterEnabled, common.TurnstileCheckEnabled = true, true, true, true, false
	model.InitOptionMap()
	for _, name := range []string{"qa_admin", "qa_member"} {
		var count int64
		must(db.Model(&model.User{}).Where("username=?", name).Count(&count).Error)
		if count != 0 {
			continue
		}
		u, err := service.RegisterLocal(ctx, name, "QA-pass-1234")
		must(err)
		if name == "qa_admin" {
			must(db.Model(u).Update("role", common.RoleRootUser).Error)
		}
	}
	if host := os.Getenv("QA_UPSTREAM"); host != "" {
		if !strings.HasPrefix(host, "127.0.0.1:") {
			log.Fatal("only local mock host allowed")
		}
		seedChannel(ctx, "http://"+host)
	}
	must(model.RecoverCanvasPayments(ctx))
	must(model.RecoverCanvasMemberships(ctx))
}

// seedChannel 使用正式导入、保存、同步流程，绑定测试账户和本机服务。第二台实例不得修改已锁定的渠道版本。
func seedChannel(ctx context.Context, base string) {
	current, err := model.ReadChannel(ctx)
	must(err)
	if current.Revision > 0 {
		if current.BaseURL != base {
			log.Fatal("unexpected mock endpoint")
		}
		return
	}
	admin, err := model.GetUserByUsername("qa_admin")
	must(err)
	user, err := model.GetUserByUsername("qa_member")
	must(err)
	token := 7001
	must(model.ImportCompatCredential(model.CompatCredential{Kind: "api", Digest: model.CompatDigest("qa-model"), UserID: user.Id, TokenID: &token, ExpiresAt: time.Now().Unix() + 3600, AllowPoints: true}))
	change := model.ChannelChange{ChannelFields: model.ChannelFields{Name: "qa", Enabled: true, BaseURL: base}, Key: "isolated-test-model", Reason: "qa", Confirm: true, RequestID: "qa_bootstrap"}
	channel, err := model.ChangeChannel(ctx, admin, "save", change)
	must(err)
	for _, kind := range []string{"image", "video", "text"} {
		channel, err = model.ChangeChannel(ctx, admin, "sync", model.ChannelChange{Category: kind, Confirm: true, Reason: "qa", RequestID: "qa_" + kind, Revision: channel.Revision})
		must(err)
	}
}

// main 只监听本机随机端口。静态资源来自本次构建，页面、认证、管理和回调使用项目真实处理器。
func main() {
	isolate()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	must(err)
	must(os.Setenv("CANVAS_PUBLIC_URL", "http://"+listener.Addr().String()))
	prepareDB(context.Background())
	dir := os.Getenv("QA_DIST")
	index, err := os.ReadFile(filepath.Join(dir, "index.html"))
	must(err)
	files := http.FileServer(http.Dir(dir))
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	store := cookie.NewStore([]byte(common.CryptoSecret))
	store.Options(sessions.Options{Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	r.Use(gin.Recovery(), middleware.RequestId(), middleware.I18n(), sessions.Sessions("session", store))
	r.Use(func(c *gin.Context) {
		path := c.Request.URL.Path
		c.Header("Content-Security-Policy", "default-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self' 'unsafe-inline'; form-action 'self'; connect-src 'self'; frame-ancestors 'none'")
		if os.Getenv("QA_UPSTREAM") != "" && (path == "/v1/images/generations" || path == "/v1/video/generations" || path == "/v1/chat/completions" || strings.HasPrefix(path, "/v1/tasks/")) {
			return
		}
		if strings.HasPrefix(path, "/api/") {
			switch {
			case c.Request.Method == "GET" && (path == "/api/status" || path == "/api/setup" || path == "/api/director/settings" || path == "/api/canvas/permissions" || path == "/api/creative/models"):
				return
			case path == "/api/user/login" || path == "/api/user/logout" || path == "/api/user/register" || path == "/api/user/self" || path == "/api/user/verification" || path == "/api/user/reset" || path == "/api/user/epay/notify":
				return
			case strings.HasPrefix(path, "/api/canvas/points"), strings.HasPrefix(path, "/api/canvas/orders"), strings.HasPrefix(path, "/api/canvas/shop"), strings.HasPrefix(path, "/api/canvas/membership"), strings.HasPrefix(path, "/api/operation/canvas/"):
				return
			case c.Request.Method == "GET" && strings.HasPrefix(path, "/api/operation/") && !strings.Contains(path, "channel") && !strings.Contains(path, "epay"):
				return
			default:
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
		}
		if c.Request.Method != "GET" && c.Request.Method != "HEAD" || strings.HasPrefix(path, "/pg/") || strings.HasPrefix(path, "/v1/") {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		if filepath.Ext(path) != "" && path != "/index.html" {
			files.ServeHTTP(c.Writer, c.Request)
			c.Abort()
		}
	})
	router.SetRouter(r, router.WebAssets{IndexPage: index})
	fmt.Println("QA_READY http://" + listener.Addr().String())
	server := &http.Server{Handler: r, ReadHeaderTimeout: 5 * time.Second}
	must(server.Serve(listener))
}
