package controller

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"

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
	if (r.State != "accepted" && !(content && r.State == "terminal")) || r.TaskID == "" {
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
	resp, err := modelclient.DoProtocol(ctx, cfg, http.MethodGet, target, nil, "", "", headers)
	if err != nil {
		protocolError(c, upstreamStatus(err), "task_query_failed", "上游任务查询失败")
		return
	}
	defer resp.Body.Close()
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
	if e != nil || len(b) > 4<<20 || bytes.Contains(b, []byte(cfg.APIKey)) {
		protocolError(c, 502, "bad_result", "任务结果无效")
		return
	}
	out, _, e := service.RewriteVideoID(b, r.PublicID(), r.TaskID)
	if e != nil {
		protocolError(c, 502, "task_mismatch", "任务结果不匹配")
		return
	}
	if service.TerminalVideoResult(out) {
		out, e = r.CompleteVideo(ctx, out)
		if e != nil {
			protocolError(c, 503, "task_pending", "任务终态暂未保存，请重新查询")
			return
		}
	}
	c.Data(resp.StatusCode, "application/json", out)
}
