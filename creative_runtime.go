package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/router"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/director"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// One active creative executor owns both request-launched goroutines and recovery.
// A replacement waits for expiry after a crash. Losing Redis ownership stops the process.
func startCreativeWorkers() error {
	ctx := context.Background()
	key := "creative:executor:v1"
	owner := uuid.NewString()
	ok, err := common.RDB.SetNX(ctx, key, owner, time.Minute).Result()
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("another creative executor holds the Redis lease")
	}
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			n, err := common.RDB.Eval(ctx, `if redis.call('get',KEYS[1])==ARGV[1] then return redis.call('expire',KEYS[1],60) end return 0`, []string{key}, owner).Int()
			if err != nil || n != 1 {
				common.FatalLog("creative executor lost Redis lease")
			}
		}
	}()
	dir, err := os.MkdirTemp("", "creative-")
	if err != nil {
		return err
	}
	socket := filepath.Join(dir, "relay.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	engine := gin.New()
	engine.Use(gin.Recovery(), middleware.RequestId(), middleware.I18n())
	router.SetCreativeRelay(engine)
	director.UsePrivateRelay(socket)
	go func() {
		if err := http.Serve(listener, engine); err != nil {
			common.FatalLog(err)
		}
	}()
	if err := director.StartEditRenderWorkers(); err != nil {
		return fmt.Errorf("recover edit render queue: %w", err)
	}
	service.RecoverCreativeVideoSubmissions()
	// Take the recovery snapshot before accepting new submissions on the public port.
	(&director.VideoGenerationService{}).ResumeDirectorPolling()
	director.ResumeCanvasPolling()
	go func() {
		for {
			service.ReplayCreativeRefunds(ctx)
			if model.HasUnfinishedSyncTasks() {
				service.RunTaskPollingOnce(ctx, nil)
			}
			time.Sleep(10 * time.Second)
		}
	}()
	return nil
}
