package common

import (
	"crypto/tls"
	//"os"
	//"strconv"

	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

var StartTime = time.Now().Unix() // unit: second
var Version = "v0.0.0"            // this hard coding will be replaced automatically when building, no need to manually change
var SystemName = "yunb-creative"
var Footer = ""
var Logo = ""

var themeValue atomic.Value // stores string; safe for concurrent read/write

func init() {
	themeValue.Store("default")
}

// SetTheme updates the frontend theme atomically.
// Only "default" is accepted; any other value (including legacy theme
// names stored in old databases) is ignored.
func SetTheme(t string) {
	if t == "default" {
		themeValue.Store(t)
	}
}

// Any options with "Secret", "Token" in its key won't be return by GetOptions

var SessionSecret = uuid.New().String()
var CryptoSecret = uuid.New().String()
var SessionCookieSecure = false
var SessionCookieTrustedURLs []string

var OptionMap map[string]string
var OptionMapRWMutex sync.RWMutex

var PasswordLoginEnabled = true
var PasswordRegisterEnabled = true
var TurnstileCheckEnabled = false
var RegisterEnabled = true

var DebugEnabled bool

// LogQueryApiCallEnabled 门控查询类 API 调用审计日志（素材库查询/视频任务查询等
// 客户端高频轮询接口）；写类接口调用始终记录，不受本开关影响。
var LogQueryApiCallEnabled = true

var TLSInsecureSkipVerify bool
var InsecureTLSConfig = &tls.Config{InsecureSkipVerify: true}

var TurnstileSiteKey = ""
var TurnstileSecretKey = ""

//var RootUserEmail = ""

var IsMasterNode bool

const (
	NodeNameSourceManual   = "manual"
	NodeNameSourceHostname = "hostname"
)

// NodeName 节点名称，优先从 NODE_NAME 环境变量读取，未配置时回退主机名。
// 用于审计日志和后台任务中标识节点身份；多实例部署时建议显式配置稳定 NODE_NAME。
var NodeName = ""

// NodeNameSource records how NodeName was chosen so future instance-management
// reporting can distinguish operator-configured names from automatic fallback.
var NodeNameSource = NodeNameSourceHostname

var NodeNameManuallyConfigured bool

var SyncFrequency int // unit is second

var RelayTimeout int // unit is second

var RelayIdleConnTimeout int // unit is second
var RelayMaxIdleConns int
var RelayMaxIdleConnsPerHost int

const (
	RequestIdKey = "X-Creative-Request-Id"
)

const (
	RoleCommonUser = 1
	RoleOperator   = 5
	RoleAdminUser  = 10
	RoleRootUser   = 100
)

// All duration's unit is seconds
// Shouldn't larger then RateLimitKeyExpirationDuration
var (
	GlobalApiRateLimitEnable   bool
	GlobalApiRateLimitNum      int
	GlobalApiRateLimitDuration int64

	GlobalWebRateLimitEnable   bool
	GlobalWebRateLimitNum      int
	GlobalWebRateLimitDuration int64

	CriticalRateLimitEnable   bool
	CriticalRateLimitNum            = 20
	CriticalRateLimitDuration int64 = 20 * 60
)

var RateLimitKeyExpirationDuration = 20 * time.Minute

const (
	UserStatusEnabled = 1 // don't use 0, 0 is the default value!
)
