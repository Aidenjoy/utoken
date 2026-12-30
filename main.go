package main

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/router"
	"github.com/QuantumNous/new-api/service"
	directorService "github.com/QuantumNous/new-api/service/director"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

//go:embed web/default/dist
var buildFS embed.FS

//go:embed web/default/dist/index.html
var indexPage []byte

func main() {
	startTime := time.Now()

	err := InitResources()
	if err != nil {
		common.FatalLog("failed to initialize resources: " + err.Error())
		return
	}

	common.SysLog("yunb-creative started")
	if os.Getenv("GIN_MODE") != "debug" {
		gin.SetMode(gin.ReleaseMode)
	}
	if common.DebugEnabled {
		common.SysLog("running in debug mode")
	}

	defer func() {
		if err := model.CloseDB(); err != nil {
			common.FatalLog("failed to close database: " + err.Error())
		}
	}()

	// 热更新配置
	go model.SyncOptions(common.SyncFrequency)
	// 恢复视频任务前完成本地凭据迁移，首次上游目录同步仍在后台执行。
	model.SyncInitialChannel()

	if err := startCreativeWorkers(); err != nil {
		common.FatalLog(err)
	}
	// 取得执行器租约后再接管遗留任务，退出时须先停止写入私有文件。
	exportCtx, stopExports := context.WithCancel(context.Background())
	go model.RunChannelSync(exportCtx)
	exportsDone := make(chan struct{})
	go func() {
		defer close(exportsDone)
		service.RunCanvasExports(exportCtx)
	}()

	// Initialize HTTP server
	server := gin.New()
	server.Use(gin.CustomRecovery(func(c *gin.Context, err any) {
		common.SysLog(fmt.Sprintf("panic detected: %v", err))
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message": fmt.Sprintf("Panic detected, error: %v", err),
				"type":    "creative_panic",
			},
		})
	}))
	server.Use(middleware.RequestId())
	server.Use(middleware.Version())
	server.Use(middleware.I18n())
	middleware.SetUpLogger(server)
	// Initialize session store
	store := cookie.NewStore([]byte(common.SessionSecret))
	store.Options(sessions.Options{
		Path:     "/",
		MaxAge:   2592000, // 30 days
		HttpOnly: true,
		Secure:   common.SessionCookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
	server.Use(sessions.Sessions("session", store))

	InjectUmamiAnalytics()
	InjectGoogleAnalytics()

	// 设置路由
	router.SetRouter(server, router.WebAssets{
		BuildFS:   buildFS,
		IndexPage: indexPage,
	})
	var port = os.Getenv("PORT")
	if port == "" {
		port = strconv.Itoa(*common.Port)
	}

	srv := &http.Server{
		Addr:    net.JoinHostPort(os.Getenv("LISTEN_HOST"), port),
		Handler: server,
	}

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			common.FatalLog("failed to start HTTP server: " + err.Error())
		}
	}()

	time.Sleep(100 * time.Millisecond)

	common.LogStartupSuccess(startTime, port)

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	common.SysLog(fmt.Sprintf("received signal: %v, shutting down...", sig))

	// SSE streams may run for minutes; give them time to finish before forced exit
	shutdownTimeout := time.Duration(common.GetEnvOrDefault("SHUTDOWN_TIMEOUT_SECONDS", 120)) * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	stopExports()
	if err := srv.Shutdown(ctx); err != nil {
		common.SysError(fmt.Sprintf("server forced to shutdown: %v", err))
	}
	// 旧进程仍在写文件时不能提前交接。若超时退出，替代实例按原有机制等待租约到期。
	select {
	case <-exportsDone:
		ReleaseCreativeLease()
	case <-ctx.Done():
		common.SysError("shutdown deadline reached before executor lease handoff")
	}
	common.SysLog("server exited")
}

func InjectUmamiAnalytics() {
	analyticsInjectBuilder := &strings.Builder{}
	if os.Getenv("UMAMI_WEBSITE_ID") != "" {
		umamiScriptURL := os.Getenv("UMAMI_SCRIPT_URL")
		if umamiScriptURL == "" {
			umamiScriptURL = "https://analytics.umami.is/script.js"
		}
		analyticsInjectBuilder.WriteString("<script defer src=\"")
		analyticsInjectBuilder.WriteString(umamiScriptURL)
		analyticsInjectBuilder.WriteString("\" data-website-id=\"")
		analyticsInjectBuilder.WriteString(os.Getenv("UMAMI_WEBSITE_ID"))
		analyticsInjectBuilder.WriteString("\"></script>")
	}
	analyticsInjectBuilder.WriteString("<!--Umami QuantumNous-->\n")
	analyticsInject := []byte(analyticsInjectBuilder.String())
	placeholder := []byte("<!--umami-->\n")
	indexPage = bytes.ReplaceAll(indexPage, placeholder, analyticsInject)
}

func InjectGoogleAnalytics() {
	analyticsInjectBuilder := &strings.Builder{}
	if os.Getenv("GOOGLE_ANALYTICS_ID") != "" {
		gaID := os.Getenv("GOOGLE_ANALYTICS_ID")
		analyticsInjectBuilder.WriteString("<script async src=\"https://www.googletagmanager.com/gtag/js?id=")
		analyticsInjectBuilder.WriteString(gaID)
		analyticsInjectBuilder.WriteString("\"></script>")
		analyticsInjectBuilder.WriteString("<script>")
		analyticsInjectBuilder.WriteString("window.dataLayer = window.dataLayer || [];")
		analyticsInjectBuilder.WriteString("function gtag(){dataLayer.push(arguments);}")
		analyticsInjectBuilder.WriteString("gtag('js', new Date());")
		analyticsInjectBuilder.WriteString("gtag('config', '")
		analyticsInjectBuilder.WriteString(gaID)
		analyticsInjectBuilder.WriteString("');")
		analyticsInjectBuilder.WriteString("</script>")
	}
	analyticsInjectBuilder.WriteString("<!--Google Analytics QuantumNous-->\n")
	analyticsInject := []byte(analyticsInjectBuilder.String())
	placeholder := []byte("<!--google-analytics-->\n")
	indexPage = bytes.ReplaceAll(indexPage, placeholder, analyticsInject)
}

// InitResources 加载部署配置并初始化创作服务。独立渠道文件仅用于本站初始配置。
func InitResources() error {
	if err := godotenv.Load(".env"); err != nil && common.DebugEnabled {
		common.SysLog("No .env file found, using default environment variables.")
	}
	if err := godotenv.Load(".env.channel.local"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法读取本地渠道配置")
	}

	// 启动时明确提示 TOS 上传是否启用，避免“本地 .env 配了、服务器没配”这类隐蔽问题
	var tosMissing []string
	for _, key := range []string{"TOS_ACCESS_KEY", "TOS_SECRET_KEY", "TOS_BUCKET"} {
		if os.Getenv(key) == "" {
			tosMissing = append(tosMissing, key)
		}
	}
	if len(tosMissing) == 0 {
		common.SysLog(fmt.Sprintf("TOS upload enabled (bucket=%s)", os.Getenv("TOS_BUCKET")))
	} else {
		common.SysLog(fmt.Sprintf("TOS upload disabled: missing %s; uploads fall back to local storage", strings.Join(tosMissing, ", ")))
	}

	common.InitEnv()
	directorService.ConfigureEditRendering()
	logger.SetupLogger()
	service.InitHttpClient()

	// 服务启动时自动补齐业务结构，单独打开连接的离线工具不触发补表。
	if err := model.InitDB(); err != nil {
		common.FatalLog("failed to initialize database: " + err.Error())
		return err
	}
	if err := model.MigrateCreativeTables(); err != nil {
		return fmt.Errorf("prepare creative tables: %w", err)
	}
	model.CheckSetup()
	if err := model.InitPoints(); err != nil {
		common.SysError("points unavailable: " + err.Error())
	} else {
		if err := model.InitCanvasMembership(); err != nil {
			common.SysError("canvas membership unavailable: " + err.Error())
		} else if err := model.InitCanvasExports(); err != nil {
			common.SysError("canvas exports unavailable: " + err.Error())
		}
		service.StartOperations()
		service.StartBilling()
	}

	// Initialize options, should after model.InitDB()
	model.InitOptionMap()

	if err := common.InitRedisClient(); err != nil {
		return err
	}

	common.StartSystemMonitor()

	if err := i18n.Init(); err != nil {
		common.SysError("failed to initialize i18n: " + err.Error())
	} else {
		common.SysLog("i18n initialized with languages: " + strings.Join(i18n.SupportedLanguages(), ", "))
	}
	i18n.SetUserLangLoader(model.GetUserLanguage)
	return nil
}
