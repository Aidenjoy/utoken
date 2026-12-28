package common

import (
	"fmt"
	"sync"
	"time"
)

// AuthRateLimitConfig 定义一组登录接口的阈值，组内每个接口按 IP 独立计数。
type AuthRateLimitConfig struct {
	Enabled  bool
	Requests int
	Duration int64 // 秒
}

var (
	WebAuthRateLimit     AuthRateLimitConfig
	DesktopAuthRateLimit AuthRateLimitConfig
)

// loadAuthRateLimit 按环境变量前缀读取登录限流，未指定的项沿用部署原有的敏感接口配置。
func loadAuthRateLimit(prefix string) AuthRateLimitConfig {
	cfg := AuthRateLimitConfig{
		Enabled:  GetEnvOrDefaultBool(prefix+"_ENABLE", CriticalRateLimitEnable),
		Requests: GetEnvOrDefault(prefix, CriticalRateLimitNum),
		Duration: int64(GetEnvOrDefault(prefix+"_DURATION", int(CriticalRateLimitDuration))),
	}
	if cfg.Requests <= 0 {
		SysError(fmt.Sprintf("invalid %s=%d, using 20", prefix, cfg.Requests))
		cfg.Requests = 20
	}
	// 超过计数键的保留时间会使 Redis 和内存计数在窗口结束前被清理。
	maxDuration := int64(RateLimitKeyExpirationDuration / time.Second)
	if cfg.Duration <= 0 || cfg.Duration > maxDuration {
		SysError(fmt.Sprintf("invalid %s_DURATION=%d, using %d", prefix, cfg.Duration, maxDuration))
		cfg.Duration = maxDuration
	}
	SysLog(fmt.Sprintf("auth rate limit config rule=%s enabled=%t limit=%d window_seconds=%d", prefix, cfg.Enabled, cfg.Requests, cfg.Duration))
	return cfg
}

type InMemoryRateLimiter struct {
	store              map[string]*[]int64
	mutex              sync.Mutex
	expirationDuration time.Duration
}

func (l *InMemoryRateLimiter) Init(expirationDuration time.Duration) {
	if l.store == nil {
		l.mutex.Lock()
		if l.store == nil {
			l.store = make(map[string]*[]int64)
			l.expirationDuration = expirationDuration
			if expirationDuration > 0 {
				go l.clearExpiredItems()
			}
		}
		l.mutex.Unlock()
	}
}

func (l *InMemoryRateLimiter) clearExpiredItems() {
	for {
		time.Sleep(l.expirationDuration)
		l.mutex.Lock()
		now := time.Now().Unix()
		for key := range l.store {
			queue := l.store[key]
			size := len(*queue)
			if size == 0 || now-(*queue)[size-1] > int64(l.expirationDuration.Seconds()) {
				delete(l.store, key)
			}
		}
		l.mutex.Unlock()
	}
}

// Request parameter duration's unit is seconds
func (l *InMemoryRateLimiter) Request(key string, maxRequestNum int, duration int64) bool {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	// [old <-- new]
	queue, ok := l.store[key]
	now := time.Now().Unix()
	if ok {
		if len(*queue) < maxRequestNum {
			*queue = append(*queue, now)
			return true
		} else {
			if now-(*queue)[0] >= duration {
				*queue = (*queue)[1:]
				*queue = append(*queue, now)
				return true
			} else {
				return false
			}
		}
	} else {
		s := make([]int64, 0, maxRequestNum)
		l.store[key] = &s
		*(l.store[key]) = append(*(l.store[key]), now)
	}
	return true
}
