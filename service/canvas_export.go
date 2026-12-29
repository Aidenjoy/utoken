package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

const canvasExportDir = "data/canvas-exports"

var canvasExportWake = make(chan struct{}, 1)

// WakeCanvasExports 合并并发通知。任务持久化在数据库中，启动或定时唤醒也会取回。
func WakeCanvasExports() {
	select {
	case canvasExportWake <- struct{}{}:
	default:
	}
}

// canvasExportPath 仅用服务端生成的任务主键定位文件，目录与可公开访问的上传资源隔离。
func canvasExportPath(id int64) string {
	return filepath.Join(canvasExportDir, strconv.FormatInt(id, 10)+".csv")
}

// OpenCanvasExport 二次校验下载时限和文件完整性。失败和过期时不向调用方暴露文件系统信息。
func OpenCanvasExport(ctx context.Context, task model.CanvasExportTask) (*os.File, error) {
	if task.View().Status != "completed" {
		return nil, model.ErrCanvasNotFound
	}
	file, err := os.Open(canvasExportPath(task.ID))
	if err == nil {
		info, statErr := file.Stat()
		if statErr == nil && info.Mode().IsRegular() && info.Size() == task.FileSize {
			return file, nil
		}
		file.Close()
		if statErr != nil {
			return nil, statErr
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	// 文件确实缺失或大小不符时，停止显示可下载。普通 I/O 故障保留重试机会。
	if err := task.Transition(ctx, "failed"); err != nil {
		common.SysError(fmt.Sprintf("canvas export unavailable id=%d error=%T", task.ID, err))
	}
	return nil, model.ErrCanvasNotFound
}

// DeleteCanvasExport 先提交逻辑删除和待清理时间，再移除磁盘文件。失败的清理交给执行器重试。
func DeleteCanvasExport(ctx context.Context, task model.CanvasExportTask) error {
	if err := task.Transition(ctx, "deleted"); err != nil {
		return err
	}
	purgeCanvasExport(ctx, task)
	return nil
}

// purgeCanvasExport 按服务端任务号幂等移除文件，确认成功前保留数据库清理标记。
func purgeCanvasExport(ctx context.Context, task model.CanvasExportTask) {
	if err := os.Remove(canvasExportPath(task.ID)); err != nil && !os.IsNotExist(err) {
		common.SysError(fmt.Sprintf("canvas export cleanup id=%d error=%T", task.ID, err))
		return
	}
	if err := task.ConfirmPurge(ctx); err != nil {
		common.SysError(fmt.Sprintf("canvas export cleanup record id=%d error=%T", task.ID, err))
	}
}

// RunCanvasExports 持租约期间串行写文件。关闭时保留运行中任务，由接管的执行器从头生成。
func RunCanvasExports(worker context.Context) {
	if !model.CanvasExportsReady() {
		return
	}
	var cleanupAt time.Time
	for worker.Err() == nil {
		// 步骤1：到期立即停止下载，定时清除文件。清理失败保留原状态供下一轮重试。
		if !time.Now().Before(cleanupAt) {
			ctx, cancel := context.WithTimeout(worker, 30*time.Second)
			expired, err := model.CanvasExportsToPurge(ctx)
			if err != nil {
				common.SysError(fmt.Sprintf("canvas export cleanup query error=%T", err))
			}
			for _, task := range expired {
				if ctx.Err() != nil {
					break
				}
				purgeCanvasExport(ctx, task)
			}
			cancel()
			cleanupAt = time.Now().Add(time.Minute)
		}

		// 步骤2：不依赖创建请求的上下文；执行器重启后也会重新生成中断的文件。
		ctx, cancel := context.WithTimeout(worker, 10*time.Second)
		task, err := model.NextCanvasExport(ctx)
		cancel()
		if err == nil && task.ID != 0 {
			failure := writeCanvasExport(worker, &task)
			if worker.Err() != nil {
				return
			}
			status := "completed"
			if failure != nil {
				status = "failed"
				common.SysError(fmt.Sprintf("canvas export id=%d operator=%d kind=%s error=%T", task.ID, task.OperatorID, task.Kind, failure))
			}
			ctx, cancel := context.WithTimeout(worker, 10*time.Second)
			err = task.Transition(ctx, status)
			cancel()
			if err == nil {
				common.SysLog(fmt.Sprintf("canvas export id=%d operator=%d kind=%s status=%s rows=%d bytes=%d", task.ID, task.OperatorID, task.Kind, status, task.RowCount, task.FileSize))
				continue
			}
		}
		if err != nil && worker.Err() == nil {
			common.SysError(fmt.Sprintf("canvas export queue id=%d error=%T", task.ID, err))
		}
		select {
		case <-worker.Done():
			return
		case <-canvasExportWake:
		case <-time.After(time.Minute):
		}
	}
}

// writeCanvasExport 执行前重新校验发起人的状态和授权，完成写入并关闭文件后才允许下载。
func writeCanvasExport(worker context.Context, task *model.CanvasExportTask) (err error) {
	path := canvasExportPath(task.ID)
	defer func() {
		if recover() != nil {
			err = model.ErrDatabase
		}
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	ctx, cancel := context.WithTimeout(worker, 10*time.Minute)
	defer cancel()
	if err := task.CheckOperator(ctx); err != nil {
		return err
	}
	if err := task.LoadFilters(ctx); err != nil {
		return err
	}
	if err := os.MkdirAll(canvasExportDir, 0o700); err != nil {
		return err
	}
	// 仅 running 状态可能残留上次中断的部分文件。独占创建防止复用未知权限的旧文件。
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if e := file.Close(); err == nil {
			err = e
		}
	}()
	count, err := writeCanvasCSV(ctx, file, task)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return err
	}
	task.RowCount, task.FileSize = count, info.Size()
	// 生成大文件期间账号也可能被停用或撤权，不发布失去访问权的结果。
	return task.CheckOperator(ctx)
}
