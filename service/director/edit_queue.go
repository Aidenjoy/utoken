package director

import (
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var (
	editRenderWake        = make(chan struct{}, 1)
	editRenderConcurrency = 1
	editRenderThreads     = 2
	editRenderTimeout     = 15 * time.Minute
)

// ConfigureEditRendering reads process settings after environment initialization and before workers start.
func ConfigureEditRendering() {
	editRenderConcurrency = min(32, max(1, common.GetEnvOrDefault("CREATIVE_RENDER_CONCURRENCY", 1)))
	editRenderThreads = min(64, max(1, common.GetEnvOrDefault("CREATIVE_FFMPEG_THREADS", 2)))
	editRenderTimeout = time.Duration(min(86400, max(1, common.GetEnvOrDefault("CREATIVE_RENDER_TIMEOUT_SECONDS", 900)))) * time.Second
	renderSem = make(chan struct{}, editRenderConcurrency)
}

// StartEditRenderWorkers 恢复创作执行器的队列，调用方必须先取得创作执行器租约。
func StartEditRenderWorkers() error {
	recovered, err := model.RequeueInterruptedEditRenders()
	if err != nil {
		return err
	}
	common.SysLog(fmt.Sprintf("剪辑渲染队列启动: recovered=%d, concurrency=%d, threads=%d, timeout=%s",
		recovered, editRenderConcurrency, editRenderThreads, editRenderTimeout))
	for i := 0; i < editRenderConcurrency; i++ {
		go func() {
			s := &EditService{}
			for {
				project, err := model.ClaimQueuedEditRender()
				if err != nil {
					common.SysError("认领剪辑渲染失败: " + err.Error())
					time.Sleep(time.Second)
					continue
				}
				if project == nil {
					select {
					case <-editRenderWake:
					case <-time.After(time.Second):
					}
					continue
				}
				s.runEditRender(project.ID)
				for {
					if err := model.RequeueEditRenderClaim(project.ID); err == nil {
						break
					} else {
						common.SysError(fmt.Sprintf("确认剪辑渲染状态失败: projectId=%d, err=%v", project.ID, err))
					}
					time.Sleep(time.Second)
				}
			}
		}()
	}
	return nil
}
