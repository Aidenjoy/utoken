package main

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/director"
	"github.com/google/uuid"
)

const (
	creativeLeaseKey = "creative:executor:v1"
	creativeLeaseTTL = time.Minute
	// creativeLeaseWait 替代实例等待陈旧租约自然过期的上限。
	// 崩溃实例的租约最长存活 creativeLeaseTTL，因此上限取 TTL + 30s 余量。
	creativeLeaseWait = creativeLeaseTTL + 30*time.Second
	// creativeLeasePoll 等待期间的轮询间隔。
	creativeLeasePoll = 2 * time.Second
)

var (
	creativeLeaseOwner string
	creativeLeaseMu    sync.Mutex
)

// acquireCreativeLease 取得执行器租约。
// 崩溃实例遗留的租约会随 TTL 自然过期；替代实例在此期间轮询等待，过期后立即接管，
// 从而让渲染队列与异步任务轮询能够恢复，而不是直接退出。
func acquireCreativeLease(ctx context.Context) (string, error) {
	owner := uuid.NewString()
	deadline := time.Now().Add(creativeLeaseWait)
	waited := false
	for {
		ok, err := common.RDB.SetNX(ctx, creativeLeaseKey, owner, creativeLeaseTTL).Result()
		if err != nil {
			return "", err
		}
		if ok {
			if waited {
				common.SysLog("creative executor lease acquired after waiting for the stale lease to expire")
			}
			return owner, nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("another creative executor still holds the Redis lease after waiting %s", creativeLeaseWait)
		}
		if !waited {
			waited = true
			ttl, ttlErr := common.RDB.TTL(ctx, creativeLeaseKey).Result()
			if ttlErr != nil {
				ttl = -1
			}
			common.SysLog(fmt.Sprintf("creative executor lease is held by another instance (ttl=%s); waiting for it to expire", ttl))
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(creativeLeasePoll):
		}
	}
}

// renewCreativeLease 仅在仍持有租约时续期；失去租约则终止进程，避免双执行器。
func renewCreativeLease(ctx context.Context, owner string) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		n, err := common.RDB.Eval(ctx, `if redis.call('get',KEYS[1])==ARGV[1] then return redis.call('expire',KEYS[1],ARGV[2]) end return 0`,
			[]string{creativeLeaseKey}, owner, int(creativeLeaseTTL.Seconds())).Int()
		if err != nil || n != 1 {
			common.FatalLog("creative executor lost Redis lease")
		}
	}
}

// ReleaseCreativeLease 在优雅关闭时主动释放租约，让替代实例无需等待 TTL。
func ReleaseCreativeLease() {
	creativeLeaseMu.Lock()
	owner := creativeLeaseOwner
	creativeLeaseOwner = ""
	creativeLeaseMu.Unlock()
	if owner == "" || !common.RedisEnabled {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if n, err := common.RDB.Eval(ctx, `if redis.call('get',KEYS[1])==ARGV[1] then return redis.call('del',KEYS[1]) end return 0`,
		[]string{creativeLeaseKey}, owner).Int(); err != nil {
		common.SysError(fmt.Sprintf("release creative executor lease failed: %v", err))
	} else if n == 1 {
		common.SysLog("creative executor lease released")
	}
}

// One active creative executor owns both request-launched goroutines and recovery.
// A replacement waits for the stale lease to expire after a crash. Losing Redis ownership stops the process.
// Without Redis the process is the only executor, so it starts workers directly.
func startCreativeWorkers() error {
	if common.RedisEnabled {
		ctx := context.Background()
		owner, err := acquireCreativeLease(ctx)
		if err != nil {
			return err
		}
		creativeLeaseMu.Lock()
		creativeLeaseOwner = owner
		creativeLeaseMu.Unlock()
		go renewCreativeLease(ctx, owner)
	} else {
		common.SysLog("Redis is not enabled; this process is the only creative executor")
	}
	if err := director.StartEditRenderWorkers(); err != nil {
		return fmt.Errorf("recover edit render queue: %w", err)
	}
	// Take the recovery snapshot before accepting new submissions on the public port.
	// 未拿到外部任务 ID 的提交记录在此标记为待核查，绝不自动重提。
	(&director.VideoGenerationService{}).ResumeDirectorPolling()
	go service.PollCreativeAssetStatuses()
	go service.RecoverCanvasTransactions()
	return nil
}
