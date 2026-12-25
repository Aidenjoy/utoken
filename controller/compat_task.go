package controller

import (
	"context"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// CompatTask 通过本地号恢复凭证版本及厂商查询协议，不接受调用方提供的上游 URL 和原始任务号。
func CompatTask(c *gin.Context) {
	r, ok := compatOwned(c)
	if !ok {
		return
	}
	path := c.FullPath()
	generic := path == "/v1/tasks/:id"
	content := path == "/v1/videos/:id/content"
	channel := r.ServiceID == model.ChannelServiceID
	if channel && content {
		protocolError(c, 400, "unsupported_content", "请使用任务查询返回的视频地址下载")
		return
	}
	if !generic && (r.Kind != "video" || (r.Path == arkJobs) != (path == arkJobs+"/:id") || (r.Path == wanJobs) != (path == "/api/v1/tasks/:id")) {
		protocolError(c, 404, "task_not_found", "任务不存在")
		return
	}
	if r.State == "points" {
		if content {
			protocolError(c, 400, "unsupported_content", "请查询积分任务的结果地址")
			return
		}
		sendPointTask(c, r)
		return
	}
	if (r.State != "accepted" && r.State != "review" && !(content && r.State == "terminal")) || r.TaskID == "" {
		sendProtocolResult(c, r, true)
		return
	}
	cfg, err := r.Config()
	if err != nil {
		protocolError(c, 409, "credential_removed", "原模型服务不可用")
		return
	}
	target := "/v1/videos/"
	switch r.Path {
	case wanJobs:
		target = "/api/v1/tasks/"
	case generationJobs:
		target = generationJobs + "/"
	case arkJobs:
		target = arkJobs + "/"
	}
	if channel {
		target = service.ChannelVideoPath + "/"
	}
	target += r.TaskID
	headers := http.Header{}
	if content {
		target = "/v1/videos/" + r.TaskID + "/content"
		if v := c.GetHeader("Range"); v != "" {
			headers.Set("Range", v)
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
	defer cancel()
	if r.CanvasTerms != nil {
		if _, err := r.ClaimCanvasPoll(ctx, 30*time.Second); err != nil {
			common.SysError("画布任务回查时间未保存 " + r.PublicID())
		}
	}
	resp, err := modelclient.DoProtocol(ctx, cfg, http.MethodGet, target, nil, "", "", headers)
	if err != nil {
		status := upstreamStatus(err)
		message := "上游任务查询失败"
		if channel {
			message = "任务查询失败，" + channelRequestFailure(err, status).Reason + "。请稍后查询原任务"
		}
		protocolError(c, status, "task_query_failed", message)
		return
	}
	defer resp.Body.Close()
	if r.CanvasTerms != nil && common.GetEnvOrDefaultBool("CANVAS_CHANNEL_PAID_HEADER", false) {
		r.ChannelPaid = resp.Header.Get("X-Canvas-Channel-Paid")
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	if content {
		typ := resp.Header.Get("Content-Type")
		if !strings.HasPrefix(typ, "video/") && typ != "application/octet-stream" {
			protocolError(c, 502, "bad_content", "视频内容类型无效")
			return
		}
		for _, k := range []string{"Content-Range", "Accept-Ranges", "Content-Length"} {
			if v := resp.Header.Get(k); v != "" {
				c.Header(k, v)
			}
		}
		c.Header("Content-Type", typ)
		c.Status(resp.StatusCode)
		_, _ = io.Copy(c.Writer, resp.Body)
		return
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, (4<<20)+1))
	if e != nil || len(b) > 4<<20 || modelclient.ContainsAPIKey(b, cfg.APIKey) {
		protocolError(c, 502, "bad_result", "任务结果无效")
		return
	}
	var out []byte
	var terminal bool
	if channel {
		out, _, terminal, e = service.ChannelVideoResult(r, b)
	} else {
		out, _, e = service.RewriteVideoID(b, r.PublicID(), r.TaskID)
		terminal = service.TerminalVideoResult(out)
	}
	if e != nil {
		protocolError(c, 502, "task_mismatch", "任务结果不匹配")
		return
	}
	if terminal {
		out, e = r.CompleteVideo(ctx, out, service.CanvasVideoUsage(r, b))
		if e != nil {
			protocolError(c, 503, "task_pending", "任务终态暂未保存，请重新查询")
			return
		}
	}
	c.Data(resp.StatusCode, "application/json", out)
}
