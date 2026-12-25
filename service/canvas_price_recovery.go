package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
)

// ChannelVideoResult 校验方舟任务号并按原入口返回本地任务号、公开状态和结果链接。
// 上游原始任务号仅供内部轮询，无需向客户端暴露共享账号、错误正文或渠道信息。
func ChannelVideoResult(r model.CompatRequest, raw []byte) ([]byte, string, bool, error) {
	var task struct {
		ID, Status string
		Error      json.RawMessage `json:"error"`
		Content    struct {
			URL string `json:"video_url"`
		}
	}
	if common.Unmarshal(raw, &task) != nil || task.ID == "" {
		return nil, "", false, model.ErrOperation
	}
	if _, id, err := RewriteVideoID(raw, r.PublicID(), r.TaskID); err != nil || task.ID != id {
		return nil, "", false, model.ErrOperation
	}
	out := map[string]any{"id": r.PublicID()}
	terminal := false
	if r.TaskID == "" {
		task.Status = "queued"
	} else {
		switch task.Status {
		case "succeeded":
			u, err := url.Parse(task.Content.URL)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
				return nil, "", false, model.ErrOperation
			}
			terminal = true
			out["content"] = map[string]any{"video_url": task.Content.URL}
		case "failed", "cancelled", "canceled", "expired":
			if task.Content.URL != "" {
				return nil, "", false, model.ErrOperation
			}
			// 轮询和后台补查共用此处。只把脱敏结果写入终态，供之后的同键请求直接回放。
			detail := modelclient.DescribeChannelError(task.Error, http.StatusOK)
			switch task.Status {
			case "cancelled", "canceled":
				detail.Code, detail.Message = "task_cancelled", "视频任务已取消"
			case "expired":
				detail.Code, detail.Message = "task_expired", "视频任务已过期"
			case "failed":
				if detail.Code == "request_failed" {
					detail.Code, detail.Message = "video_failed", "视频生成失败，未获得可展示的具体原因"
				}
			}
			out["error"] = detail
			common.SysLog(fmt.Sprintf("视频任务终止 task=%s status=%s source_code=%s code=%s reason=%s",
				r.PublicID(), task.Status, detail.SourceCode, detail.Code, detail.Message))
			terminal = true
		case "queued", "running":
		default:
			return nil, "", false, model.ErrOperation
		}
		out["model"], out["status"] = r.Model, task.Status
	}
	switch r.Path {
	case "/v1/videos":
		out["object"], out["model"] = "video", r.Model
		switch task.Status {
		case "succeeded":
			out["status"] = "completed"
			out["metadata"] = map[string]any{"url": task.Content.URL}
		case "running":
			out["status"] = "in_progress"
		case "failed", "cancelled", "canceled", "expired":
			out["status"] = "failed"
		default:
			out["status"] = "queued"
		}
	case "/v1/video/generations":
		out["task_id"] = r.PublicID()
	}
	body, err := common.Marshal(out)
	return body, task.ID, terminal, err
}

// RecoverCanvasVideos 在启动后和定时补偿时恢复已受理的冻结视频。只发 GET，不重提生成。
func RecoverCanvasVideos(ctx context.Context) error {
	// 关闭新提交计费后，已经冻结的任务仍须按受理快照回查并完成结算。
	if !model.CanvasMembershipReady() {
		return nil
	}
	rows, err := model.PendingCanvasVideos(ctx)
	if err != nil {
		return err
	}
	var failures error
	for _, row := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		check, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = recoverCanvasVideo(check, row)
		cancel()
		if err != nil {
			failures = errors.Join(failures, fmt.Errorf("canvas video review %s", row.PublicID()))
		}
	}
	return failures
}

// recoverCanvasVideo 先竞争回查时隙，再复核授权。无确证的网络失败留待后续核对。
func recoverCanvasVideo(ctx context.Context, row model.CompatRequest) error {
	claimed, err := row.ClaimCanvasPoll(ctx, time.Minute)
	if err != nil || !claimed {
		return err
	}
	if !safeNativeID.MatchString(row.TaskID) {
		return model.ErrOperation
	}
	cfg, err := row.CanvasVideoConfig(ctx)
	if err != nil {
		return err
	}
	resp, err := modelclient.Do(ctx, cfg, http.MethodGet, ChannelVideoPath+"/"+row.TaskID, nil, "", "")
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if common.GetEnvOrDefaultBool("CANVAS_CHANNEL_PAID_HEADER", false) {
		row.ChannelPaid = resp.Header.Get("X-Canvas-Channel-Paid")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if err != nil || len(body) > 4<<20 || modelclient.ContainsAPIKey(body, cfg.APIKey) {
		return model.ErrOperation
	}
	output, _, terminal, err := ChannelVideoResult(row, body)
	if err != nil || !terminal {
		return err
	}
	_, err = row.CompleteVideo(ctx, output, CanvasVideoUsage(row, body))
	return err
}
