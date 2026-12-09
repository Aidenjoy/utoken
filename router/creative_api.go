package router

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/google/uuid"
)

const ticketName = "creative_session"
const ticketPrefix = "creative:session:"

// CreativeSession accepts only the creative site's opaque ticket. The corresponding
// origin-signed session remains in Redis and is decoded by the usual session store.
func CreativeSession() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		crossSiteMutation := c.GetHeader("Sec-Fetch-Site") == "cross-site" && (c.Request.Method != "GET" || c.Request.URL.Path == "/api/user/logout")
		if (origin != "" && origin != common.CreativeOrigin) || crossSiteMutation {
			c.AbortWithStatus(403)
			return
		}
		ticket, _ := c.Cookie(ticketName)
		c.Request.Header.Del("Cookie")
		if _, err := uuid.Parse(ticket); err != nil {
			return
		}
		value, err := common.RDB.Get(c.Request.Context(), ticketPrefix+ticket).Result()
		if err == redis.Nil {
			return
		}
		if err != nil {
			c.AbortWithStatus(503)
			return
		}
		c.Set(ticketName, ticket)
		c.Request.AddCookie(&http.Cookie{Name: "session", Value: value})
	}
}

var accountClient = &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// proxyAccount forwards an exact, registered method/path pair. Neither request
// headers nor redirect responses can change the selected origin.
func proxyAccount(c *gin.Context) {
	ctx := c.Request.Context()
	c.Header("Cache-Control", "no-store")
	route := c.FullPath()
	req, err := http.NewRequestWithContext(ctx, c.Request.Method, common.UTokenOrigin+route, c.Request.Body)
	if err != nil {
		c.AbortWithStatus(502)
		return
	}
	req.URL.RawQuery = c.Request.URL.RawQuery
	for _, h := range []string{"Cookie", "New-Api-User", "Content-Type", "Accept-Language", "User-Agent"} {
		if v := c.GetHeader(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	logout := route == "/api/user/logout"
	old := c.GetString(ticketName)
	setTicket := func(value string, age int) {
		http.SetCookie(c.Writer, &http.Cookie{Name: ticketName, Value: value, Path: "/", HttpOnly: true, Secure: strings.HasPrefix(common.CreativeOrigin, "https:"), SameSite: http.SameSiteLaxMode, MaxAge: age})
	}
	if logout {
		if old != "" && common.RDB.Del(ctx, ticketPrefix+old).Err() != nil {
			c.AbortWithStatus(503)
			return
		}
		setTicket("", -1)
	}
	resp, err := accountClient.Do(req)
	if err != nil {
		c.AbortWithStatus(502)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		c.AbortWithStatus(502)
		return
	}
	if !logout {
		for _, cookie := range resp.Cookies() {
			if cookie.Name != "session" {
				continue
			}
			id := uuid.NewString()
			age := cookie.MaxAge
			if age == 0 || age > 2592000 {
				age = 2592000
			}
			_, err = common.RDB.TxPipelined(ctx, func(p redis.Pipeliner) error {
				if old != "" {
					p.Del(ctx, ticketPrefix+old)
				}
				if age > 0 {
					p.Set(ctx, ticketPrefix+id, cookie.Value, time.Duration(age)*time.Second)
				}
				return nil
			})
			if err != nil {
				c.AbortWithStatus(503)
				return
			}
			setTicket(id, age)
			break
		}
	}
	c.Header("Content-Type", resp.Header.Get("Content-Type"))
	c.Status(resp.StatusCode)
	_, _ = io.Copy(c.Writer, resp.Body)
}

func setCreativeRouter(r *gin.Engine) {
	api := r.Group("/api", middleware.RouteTag("api"), middleware.BodyStorageCleanup(), middleware.GlobalAPIRateLimit())
	api.GET("/status", controller.GetStatus)
	for _, p := range []string{"/notice", "/user-agreement", "/privacy-policy", "/verification", "/phone_verification", "/reset_password", "/user/logout", "/user/self", "/user/self/wallet_summary", "/user/self/groups", "/user/models", "/token/", "/org/summary", "/subscription/self"} {
		api.GET(p, proxyAccount)
	}
	for _, p := range []string{"/user/login", "/user/login/2fa", "/user/register", "/user/reset"} {
		api.POST(p, middleware.AnonymousRequestBodyLimit(), proxyAccount)
	}
	// Re-read current role, group and status for local business operations.
	// Media tags cannot attach New-Api-User, so their handlers use the signed ID.
	validateSession := func(c *gin.Context) {
		session := sessions.Default(c)
		id, ok := session.Get("id").(int)
		if !ok || id <= 0 {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		user, err := model.GetUserById(id, false)
		if err != nil || user.Status != common.UserStatusEnabled {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		session.Set("username", user.Username)
		session.Set("role", user.Role)
		session.Set("group", user.Group)
		session.Set("status", user.Status)
	}
	api.Use(validateSession)
	registerCanvasRoutes(api)
	registerDirectorRoutes(api)
	for _, p := range []string{"wallet", "profile", "keys"} {
		target := common.UTokenOrigin + "/" + p
		r.GET("/account/"+p, func(c *gin.Context) { c.Redirect(http.StatusFound, target) })
	}
	r.GET("/v1/videos/:task_id/content", validateSession, middleware.TokenOrUserAuth(), controller.VideoProxy)
	r.Use(middleware.BodyStorageCleanup())
	r.POST("/pg/images/generations", middleware.RouteTag("relay"), validateSession,
		middleware.SystemPerformanceCheck(), middleware.UserAuth(), middleware.Distribute(), controller.PlaygroundImage)
}

// SetCreativeRelay is mounted exclusively on the private Unix listener.
func SetCreativeRelay(engine *gin.Engine) {
	// The renderer supplies the authenticated project's owner over the private socket.
	// VideoProxy still checks task ownership and terminal status before reading media.
	engine.GET("/v1/videos/:task_id/content", func(c *gin.Context) {
		userID, _ := strconv.Atoi(c.GetHeader("X-Creative-Media-Owner"))
		if userID <= 0 {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		c.Set("id", userID)
		controller.VideoProxy(c)
	})
	v1 := engine.Group("/v1", middleware.RouteTag("relay"), middleware.DecompressRequestMiddleware(), middleware.BodyStorageCleanup(), middleware.SystemPerformanceCheck(), middleware.TokenAuth(), middleware.ModelRequestRateLimit(), middleware.Distribute())
	v1.POST("/chat/completions", func(c *gin.Context) { controller.Relay(c, types.RelayFormatOpenAI) })
	v1.POST("/images/generations", func(c *gin.Context) { controller.Relay(c, types.RelayFormatOpenAIImage) })
	v1.POST("/audio/speech", func(c *gin.Context) { controller.Relay(c, types.RelayFormatOpenAIAudio) })
	v1.POST("/video/generations", controller.RelayTask)
}
