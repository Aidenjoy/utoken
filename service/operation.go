package service

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var operationsReady atomic.Bool

// StartOperations 依赖检查失败时保持创作服务可用。定时器只负责唤醒，待办保存在数据库。
func StartOperations() {
	if err := model.InitOperations(); err != nil {
		common.SysError("operations unavailable: " + err.Error())
		return
	}
	operationsReady.Store(true)
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			if err := model.RunGrowth(ctx); err != nil {
				common.SysError("growth batch failed")
			}
			if err := model.RunActivityBatch(ctx); err != nil {
				common.SysError("operation batch: " + err.Error())
			}
			if err := model.CaptureDirectorResults(ctx); err != nil {
				common.SysError("operation director events: " + err.Error())
			}
			if err := model.CaptureCanvasResults(ctx); err != nil {
				common.SysError("operation canvas events: " + err.Error())
			}
			cancel()
		}
	}()
}

// 限制故障期间的补写并发，避免挤占登录连接池。
var loginRetries = make(chan struct{}, 4)

// RecordLogin 在成功保存会话后限时落库，运营错误不改变登录响应。
func RecordLogin(user *model.User) {
	if !operationsReady.Load() {
		return
	}
	now := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err := model.EnqueueLogin(ctx, user, now)
	if err != nil {
		// 只重放原始事实，避免持有用户凭证或在后台重新推断登录时间。
		fact := model.User{Id: user.Id, Role: user.Role, LastLoginAt: user.LastLoginAt}
		common.SysError(fmt.Sprintf("login event unavailable user=%d at=%d previous=%d: %v", fact.Id, now.UnixNano(), fact.LastLoginAt, err))
		select {
		case loginRetries <- struct{}{}:
			go func() {
				defer func() { <-loginRetries }()
				for _, delay := range []time.Duration{time.Second, 3 * time.Second, 10 * time.Second} {
					time.Sleep(delay)
					retry, stop := context.WithTimeout(context.Background(), time.Second)
					err := model.EnqueueLogin(retry, &fact, now)
					stop()
					if err == nil {
						return
					}
				}
				common.SysError(fmt.Sprintf("login event retries exhausted user=%d at=%d", fact.Id, now.UnixNano()))
			}()
		default:
			common.SysError(fmt.Sprintf("login retry capacity exhausted user=%d", fact.Id))
		}
	}
}
