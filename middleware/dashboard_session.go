package middleware

import (
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
)

// DashboardSessionCookieName 是浏览器/桌面客户端携带的签名会话 Cookie 名。
// Electron 主进程按名字读取该 Set-Cookie（见 electron/desktop-auth.js
// createDashboardSession），并把它连同 New-Api-User 头一起用于面板接口，
// 所以名称与 Cookie 属性都是对外契约，不能随内部会话体系重构而改变。
const DashboardSessionCookieName = "session"

// Cookie 内键名沿用历史面板会话，保证合并前签发的 Cookie 仍可被识别；
// dashboardSessionSIDKey 是新增的绑定键，缺失即代表这是一枚旧版裸会话 Cookie。
const (
	dashboardSessionUserIDKey = "id"
	dashboardSessionSIDKey    = "sid"
)

// DashboardSessionStore 挂载面板浏览器 Cookie 的签名存储。
//
// main 把控制台登录改成了 Access Token + HttpOnly Refresh Cookie，但桌面端链路仍
// 需要一枚浏览器会话 Cookie：系统浏览器里的 /api/desktop-auth/authorize 授权页要据此
// 判断“当前已登录的账号”，Electron 也据此在内置窗口里调用面板接口。存储本身不会写
// Set-Cookie（gin-contrib/sessions 只在显式 Save 时下发），因此挂载它对纯 Bearer 的
// 控制台请求没有副作用。
//
// secret 复用 common.SessionSecret（与 Refresh/Access Token 的签名密钥同源），Cookie
// 有效期与 service.LoginSessionTTL 一致，语义上就是同一份登录会话的浏览器形态。
func DashboardSessionStore() gin.HandlerFunc {
	store := cookie.NewStore([]byte(common.SessionSecret))
	store.Options(dashboardSessionOptions())
	return sessions.Sessions(DashboardSessionCookieName, store)
}

// dashboardSessionOptions 描述面板会话 Cookie 的属性。签发时除了 store 默认值还会再
// 写一次：electron 直接从 Set-Cookie 推导 HttpOnly/Secure/SameSite 并用 Max-Age 计算
// 过期时间，而独立挂载 store 的入口（测试自建 engine、单独 router.Group）未必配置
// 默认选项，不能把对外契约交给挂载点。
func dashboardSessionOptions() sessions.Options {
	return sessions.Options{
		Path:     "/",
		MaxAge:   int(service.LoginSessionTTL / time.Second),
		HttpOnly: true,
		Secure:   common.SessionCookieSecure,
		SameSite: http.SameSiteStrictMode,
	}
}

// sessionStore 返回当前请求的会话对象；未挂载存储（独立 router.Group、测试自建
// engine、纯 API 入口）时返回 false，避免 sessions.Default 直接 panic。
func sessionStore(c *gin.Context) (sessions.Session, bool) {
	value, mounted := c.Get(sessions.DefaultKey)
	if !mounted {
		return nil, false
	}
	session, ok := value.(sessions.Session)
	return session, ok && session != nil
}

// IssueDashboardSession 在签发登录会话的同一次响应里写入浏览器 Cookie。
//
// sid 是服务端 user_sessions 的主键：绑定后每次请求都会经
// service.ValidateSessionReference 复核（吊销、过期、AuthVersion/SessionVersion
// 递进都会立刻失效），因此这枚 Cookie 不构成绕过 main 会话体系的第二登录通道。
// 退出登录、删除会话与吊销都必须走 ClearDashboardSession/同一套校验。
func IssueDashboardSession(c *gin.Context, user *model.User, sid string) error {
	session, mounted := sessionStore(c)
	if !mounted || user == nil {
		return nil
	}
	session.Set(dashboardSessionUserIDKey, user.Id)
	session.Set(dashboardSessionSIDKey, strings.TrimSpace(sid))
	session.Options(dashboardSessionOptions())
	return session.Save()
}

// ClearDashboardSession 立即过期浏览器 Cookie，返回 Save 的错误供调用方决定是否
// 失败可见（例如切换账号必须确认登出已生效）。未挂载存储时是空操作，保证 main 的
// 纯 Bearer 登出测试（不挂 store 的 engine）响应里不会多出 Set-Cookie。
func ClearDashboardSession(c *gin.Context) error {
	session, mounted := sessionStore(c)
	if !mounted {
		return nil
	}
	session.Clear()
	// 覆盖同名 Cookie 必须沿用同样的 Path/SameSite 属性，否则浏览器不会删除它。
	options := dashboardSessionOptions()
	options.MaxAge = -1
	session.Options(options)
	if err := session.Save(); err != nil {
		common.SysLog(common.LogText("dashboard session cookie clear failed: %s", err.Error()))
		return err
	}
	return nil
}

// DashboardBrowserUserID 返回浏览器 Cookie 代表的账号 ID，供无法携带 New-Api-User 头
// 的浏览器导航使用（系统浏览器里的桌面授权页、设备确认页）。
//
// 带 sid 的 Cookie 必须仍对应一个存活的登录会话：会话被吊销、过期、账号被禁用或
// AuthVersion 递进（改密码/强制下线）后，旧 Cookie 不再代表登录态，不能继续据此
// 授权桌面登录或设备绑定。合并前签发的裸 Cookie 没有可校验的服务端会话，保持历史
// 行为（仅返回账号 ID，由调用方校验账号状态），它也无法通过面板接口的 step-up 判定。
// 任何后端故障一律按未登录处理，避免把故障当成有效登录态放行高权限授予。
func DashboardBrowserUserID(c *gin.Context) int {
	userID, sid, ok := DashboardSessionCredential(c)
	if !ok {
		return 0
	}
	if sid != "" {
		if _, err := service.ValidateSessionReference(userID, sid); err != nil {
			if !isInactiveDashboardSession(err) {
				common.SysLog(common.LogText("dashboard session cookie validation failed (user_id=%d): %v", userID, err))
			}
			return 0
		}
	}
	return userID
}

// DashboardSessionCredential 读取 Cookie 里的用户与绑定的登录会话 ID。
// 返回的 sid 为空串表示这是一枚合并前签发的旧版 Cookie（只带 id，不带会话绑定），
// 调用方据此把它降级为“不可 step-up”的凭证，而不是直接拒绝——已登录的桌面客户端
// 升级后仍能继续使用，直到 Cookie 自然过期或用户重新登录换取绑定 Cookie。
func DashboardSessionCredential(c *gin.Context) (userID int, sid string, ok bool) {
	session, mounted := sessionStore(c)
	if !mounted {
		return 0, "", false
	}
	userID, ok = session.Get(dashboardSessionUserIDKey).(int)
	if !ok || userID <= 0 {
		return 0, "", false
	}
	sid, _ = session.Get(dashboardSessionSIDKey).(string)
	return userID, strings.TrimSpace(sid), true
}
