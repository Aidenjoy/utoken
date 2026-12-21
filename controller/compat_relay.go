package controller

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const (
	arkJobs        = service.ChannelVideoPath
	wanJobs        = "/api/v1/services/aigc/video-generation/video-synthesis"
	generationJobs = "/v1/video/generations"
)

var imageSlots = make(chan struct{}, 4)

func taskNumber(raw string) int64 {
	s, ok := strings.CutPrefix(raw, "yh_")
	if !ok {
		return 0
	}
	n, e := strconv.ParseInt(s, 10, 64)
	if e != nil || n <= 0 || strconv.FormatInt(n, 10) != s {
		return 0
	}
	return n
}

func allowedProtocolTask(c *gin.Context, row model.CompatRequest) bool {
	if c.GetInt("token_id") == 0 {
		return c.FullPath() == "/v1/videos/:id/content" && row.Kind == "video"
	}
	if scope := middleware.CompatServiceID(c); scope != "" && scope != strconv.Itoa(row.ServiceID) {
		return false
	}
	if row.Kind == "video" {
		return middleware.CompatVideoAllowed(c, row.Model, row.Spec)
	}
	return middleware.CompatKindAllowed(c, row.Kind) && middleware.CompatModelAllowed(c, row.Model)
}

func compatOwned(c *gin.Context) (model.CompatRequest, bool) {
	id := taskNumber(c.Param("id"))
	token := c.GetInt("token_id")
	row, err := model.ReadCompatRequest(c.Request.Context(), c.GetInt("id"), token, id)
	if id == 0 || err != nil || !allowedProtocolTask(c, row) {
		protocolError(c, 404, "task_not_found", "任务不存在")
		return row, false
	}
	return row, true
}

// protocolConfig 按令牌可见目录选择服务。新渠道请求必须与当前版本一致，历史查询另用受理快照。
func protocolConfig(c *gin.Context, p *service.ProtocolInput, channel bool) (modelclient.Config, bool) {
	var cfg modelclient.Config
	if strings.HasSuffix(p.Path, "/remix") {
		if channel {
			protocolError(c, 400, "unsupported_remix", "当前渠道不支持视频重混")
			return cfg, false
		}
		row, ok := compatOwned(c)
		if !ok {
			return cfg, false
		}
		if !strings.HasPrefix(row.Path, "/v1/videos") || row.TaskID == "" || p.Name != "" && p.Name != row.Model {
			protocolError(c, 400, "invalid_parent", "原视频任务不可用")
			return cfg, false
		}
		p.Name = row.Model
		p.Path = "/v1/videos/" + row.TaskID + "/remix"
		cfg, err := row.Config()
		if err != nil {
			protocolError(c, 409, "credential_removed", "原服务已不可用")
			return cfg, false
		}
		return cfg, true
	}
	if !middleware.CompatModelAllowed(c, p.Name) || !middleware.CompatKindAllowed(c, p.Kind) {
		protocolError(c, 403, "model_forbidden", "无权调用模型")
		return cfg, false
	}
	models, ok := compatCatalog(c)
	if !ok {
		return cfg, false
	}
	var selected *model.CreativeAvailableModel
	for i, m := range models {
		if m.Model != p.Name || m.Category != p.Kind && !(p.Kind == "asr" && m.Category == "audio") {
			continue
		}
		if selected != nil && selected.ServiceID != m.ServiceID {
			protocolError(c, 409, "ambiguous_model", "同名模型请用 X-Model-Service-Id 指定服务")
			return cfg, false
		}
		selected = &models[i]
	}
	if selected == nil {
		protocolError(c, 400, "model_unavailable", "模型不可用或与接口能力不符")
		return cfg, false
	}
	if channel != (selected.ServiceID == model.ChannelServiceID) {
		protocolError(c, 409, "channel_changed", "模型服务已变更，请重新获取目录")
		return cfg, false
	}
	var err error
	if channel {
		cfg, err = model.ResolveCreativeModelForCall(c.GetInt("id"), selected.ServiceID, p.Name, p.Kind)
	} else {
		cfg, err = model.ResolveCreativeModelSnapshot(c.GetInt("id"), selected.ServiceID, selected.CredentialVer, p.Name)
	}
	if err != nil || cfg.ServiceID != selected.ServiceID || cfg.CredentialVersion != selected.CredentialVer || !modelclient.CompatEndpoint(cfg.BaseURL) {
		protocolError(c, 409, "credential_removed", "模型凭证不可用")
		return cfg, false
	}
	return cfg, true
}

// CompatRelay 用本地令牌授权和去重，单渠道按实际模型直接请求，不受理报价或积分命令。
func CompatRelay(c *gin.Context) {
	for _, h := range []string{"Idempotency-Key", "X-Billing-Mode", "X-Model-Service-Id", "X-Price-Code", "X-Points-Quote", "Content-Type"} {
		if len(c.Request.Header.Values(h)) > 1 {
			protocolError(c, 400, "duplicate_header", "请求包含重复的控制参数")
			return
		}
	}
	// 步骤1：确认模式再读取大文件，渠道故障不得切换到个人凭证或积分。
	channel, err := model.ReadChannel(c.Request.Context())
	if err != nil {
		protocolError(c, 503, "channel_unavailable", "渠道配置暂不可用")
		return
	}
	mode := c.GetHeader("X-Billing-Mode")
	if channel.Managed() && (mode != "" || c.GetHeader("X-Price-Code") != "" || c.GetHeader("X-Points-Quote") != "") {
		protocolError(c, 400, "unsupported_billing_mode", "当前渠道直接调用，请移除计费和报价请求头")
		return
	}
	points := mode == "points" || mode == "quote"
	if !points && (mode != "" && mode != "personal" || c.GetHeader("X-Price-Code") != "" || c.GetHeader("X-Points-Quote") != "") {
		protocolError(c, 400, "billing_mode", "计费模式或报价参数不匹配")
		return
	}
	if points && !middleware.CompatPointsAllowed(c) {
		protocolError(c, 403, "points_forbidden", "此令牌未授权积分消费")
		return
	}
	key := c.GetHeader("Idempotency-Key")
	if len(key) > 180 || strings.TrimSpace(key) != key || points && key == "" {
		protocolError(c, 400, "invalid_key", "请求幂等键无效")
		return
	}
	limit := int64(32 << 20)
	if points {
		limit = 12 << 20
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	p, err := service.ReadProtocol(c.Request, c.FullPath(), points, channel.Managed())
	if err != nil {
		var size *http.MaxBytesError
		status := 400
		if errors.As(err, &size) {
			status = 413
		}
		protocolError(c, status, "invalid_request", "模型、请求体或数量无效")
		return
	}
	if p.Path == "/v1/tasks" {
		p.Path = generationJobs
	}
	if points {
		compatPointRequest(c, p, key, mode == "points")
		return
	}
	// 步骤2：使用客户端原始协议和本地模型名判定重试，轮换密钥不改变已受理请求的身份。
	async := p.Kind == "image" && strings.Contains(strings.ToLower(c.GetHeader("Prefer")), "respond-async")
	cacheResult := key != "" || async || p.Kind == "video"
	if key == "" {
		key = rand.Text()
	}
	uid, token := c.GetInt("id"), c.GetInt("token_id")
	hash := model.CompatDigest(fmt.Sprintf("%d/%d/%s", uid, token, key))
	digest := model.CompatDigest(strings.Join([]string{p.Path, c.Param("id"), p.Digest, c.GetHeader("X-Model-Service-Id"), c.GetHeader("Anthropic-Version"), c.GetHeader("Anthropic-Beta"), c.GetHeader("OpenAI-Beta")}, "\x00"))
	if prior, found, e := model.LookupCompatRequest(c.Request.Context(), uid, token, hash); e != nil {
		protocolError(c, 503, "request_lookup", "暂时无法查询请求")
		return
	} else if found {
		if prior.Digest != digest {
			protocolError(c, 409, "request_conflict", "同一幂等键的参数不同")
			return
		}
		if !allowedProtocolTask(c, prior) {
			protocolError(c, 403, "model_forbidden", "无权调用模型")
			return
		}
		sendProtocolResult(c, prior, false)
		return
	}
	cfg, ok := protocolConfig(c, &p, channel.Managed())
	if !ok {
		return
	}
	if p.Kind == "video" && !middleware.CompatVideoAllowed(c, p.Name, p.Spec) {
		protocolError(c, 403, "video_forbidden", "视频规格不在授权范围")
		return
	}
	// 步骤3：保存原入口以便按调用方协议查询，只改出站模型和路径。
	clientPath := p.Path
	if channel.Managed() && p.UseChannel(cfg.Model) != nil {
		protocolError(c, 400, "unsupported_channel_request", "当前渠道不支持此接口、媒体组合或请求规格")
		return
	}
	row, created, err := model.BeginCompatRequest(c.Request.Context(), model.CompatRequest{UserID: uid, TokenID: token, RequestHash: hash, Digest: digest, Kind: p.Kind, Model: p.Name, Spec: p.Spec, Path: clientPath, ServiceID: cfg.ServiceID, CredentialVersion: cfg.CredentialVersion})
	if !created {
		if errors.Is(err, model.ErrPointConflict) {
			protocolError(c, 409, "request_conflict", "同一幂等键的参数不同")
			return
		}
		if err != nil {
			protocolError(c, 503, "request_unavailable", "无法保存请求")
			return
		}
		sendProtocolResult(c, row, false)
		return
	}
	if async {
		select {
		case imageSlots <- struct{}{}:
		default:
			if err := row.Finish("failed", 429, "", "", nil); err != nil {
				common.SysError("图片拒绝记录保存失败 " + row.PublicID())
			}
			protocolError(c, 429, "image_busy", "图片任务繁忙，请稍后重试")
			return
		}
	}
	headers := http.Header{}
	for _, h := range []string{"Accept", "Anthropic-Version", "Anthropic-Beta", "OpenAI-Beta"} {
		if v := c.GetHeader(h); v != "" {
			headers.Set(h, v)
		}
	}
	if p.Path == wanJobs {
		headers.Set("X-DashScope-Async", "enable")
	}
	if async {
		go func(job model.CompatRequest) {
			defer func() {
				<-imageSlots
				if recover() != nil {
					common.SysError("异步图片任务异常 " + job.PublicID())
					_ = job.Finish("unknown", 502, "", "", nil)
				}
			}()
			executeProtocol(nil, job, p, cfg, headers, true)
		}(row)
		sendProtocolResult(c, row, true)
		return
	}
	executeProtocol(c, row, p, cfg, headers, cacheResult)
}

func sendProtocolResult(c *gin.Context, r model.CompatRequest, poll bool) {
	c.Header("X-Task-Id", r.PublicID())
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	switch r.State {
	case "success", "accepted", "terminal":
		if len(r.Result) == 0 {
			protocolError(c, 410, "result_unavailable", "任务已处理，未保留响应正文")
			return
		}
		if poll && r.Kind == "image" {
			c.JSON(200, gin.H{"id": r.PublicID(), "status": "succeeded", "result": protocolJSON(r.Result)})
			return
		}
		c.Data(r.StatusCode, r.ContentType, r.Result)
	case "failed":
		protocolError(c, r.StatusCode, "request_failed", "模型请求被拒绝")
	case "streamed":
		protocolError(c, 409, "already_streamed", "原流已处理，不能重复执行")
	default:
		state := r.State
		if state == "running" && time.Since(r.CreateTime) > modelclient.Timeout()+time.Minute {
			state = "unknown"
		}
		c.Header("Retry-After", "3")
		c.JSON(202, gin.H{"id": r.PublicID(), "status": state, "status_url": "/v1/tasks/" + r.PublicID()})
	}
}

func protocolJSON(body []byte) any {
	var data any
	if common.UnmarshalUseNumber(body, &data) != nil {
		return nil
	}
	return data
}

func upstreamStatus(err error) int {
	var e *modelclient.UpstreamError
	if errors.As(err, &e) && e.StatusCode >= 400 && e.StatusCode <= 599 {
		return e.StatusCode
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return 504
	}
	return 502
}

// executeProtocol 按已确定的渠道和模型发送一次请求，只保存可回放的脱敏结果。
// 图片可在前置连接超时后继续完成。其余协议响应由请求上下文控制，未知受理绝不自动重发。
func executeProtocol(c *gin.Context, row model.CompatRequest, p service.ProtocolInput, cfg modelclient.Config, h http.Header, cacheResult bool) {
	parent := context.Background()
	if c != nil && p.Kind != "image" {
		parent = c.Request.Context()
	}
	ctx, cancel := context.WithTimeout(parent, modelclient.Timeout())
	defer cancel()
	finish := func(state string, status int, typ, id string, result []byte) {
		stored := result
		if !cacheResult {
			stored = nil
		}
		if e := row.Finish(state, status, typ, id, stored); e != nil {
			common.SysError("模型结果待核对 " + row.PublicID())
			if c != nil && !c.Writer.Written() {
				c.Header("X-Task-Id", row.PublicID())
				protocolError(c, 503, "pending_review", "任务结果待核对，请勿更换请求号")
			}
			return
		}
		row.Result = result
		if c != nil && !c.Writer.Written() {
			if state == "unknown" {
				c.Header("X-Task-Id", row.PublicID())
				protocolError(c, status, "acceptance_unknown", "受理状态未知，请勿重复提交")
				return
			}
			sendProtocolResult(c, row, false)
		}
	}
	// 步骤1：核对视频素材归属并发往服务端确定的地址，不接受客户端提供的任务号或凭证。
	if bytes.Contains(p.Body, []byte("asset://")) {
		if p.Kind != "video" {
			finish("failed", 400, "", "", nil)
			return
		}
		body, err := service.ResolveCreativeVideoAssets(ctx, row.UserID, cfg, p.Fields)
		if err != nil {
			finish("failed", 409, "", "", nil)
			return
		}
		p.Body = body
	}
	resp, err := modelclient.DoProtocol(ctx, cfg, http.MethodPost, p.Path, p.Body, p.ContentType, row.RequestHash, h)
	if err != nil {
		status := upstreamStatus(err)
		state := "unknown"
		if status < 500 && status != 408 && status != 409 {
			state = "failed"
		}
		finish(state, status, "", "", nil)
		return
	}
	defer resp.Body.Close()
	// 步骤2：流式逐行、普通响应整体验证凭证回显，再向客户端交付。
	typ, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if typ == "text/event-stream" && p.Kind == "text" && c != nil {
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("X-Accel-Buffering", "no")
		c.Header("X-Task-Id", row.PublicID())
		scan := bufio.NewScanner(resp.Body)
		scan.Buffer(make([]byte, 4096), 4<<20)
		for scan.Scan() {
			if modelclient.ContainsAPIKey(scan.Bytes(), cfg.APIKey) {
				finish("unknown", 502, "", "", nil)
				return
			}
			if _, err = fmt.Fprintln(c.Writer, scan.Text()); err != nil {
				finish("unknown", 502, "", "", nil)
				return
			}
			c.Writer.Flush()
		}
		if scan.Err() != nil {
			finish("unknown", 502, "", "", nil)
			return
		}
		finish("streamed", 200, "", "", nil)
		return
	}
	const maxResult = 32 << 20
	result, err := io.ReadAll(io.LimitReader(resp.Body, maxResult+1))
	if err != nil || len(result) == 0 || len(result) > maxResult || modelclient.ContainsAPIKey(result, cfg.APIKey) {
		finish("unknown", 502, "", "", nil)
		return
	}
	if p.Kind == "audio" && (strings.HasPrefix(typ, "audio/") || typ == "application/octet-stream") || p.Kind == "asr" && typ == "text/plain" {
		finish("success", resp.StatusCode, typ, "", result)
		return
	}
	var envelope struct {
		Error   any   `json:"error"`
		Success *bool `json:"success"`
	}
	if common.Unmarshal(result, &envelope) != nil || bytes.Equal(bytes.TrimSpace(result), []byte("null")) || envelope.Error != nil || envelope.Success != nil && !*envelope.Success {
		finish("unknown", 502, "", "", nil)
		return
	}
	if p.Kind == "image" {
		var image struct {
			Data []struct{} `json:"data"`
		}
		if common.Unmarshal(result, &image) != nil || len(image.Data) == 0 {
			finish("unknown", 502, "", "", nil)
			return
		}
	}
	if p.Kind == "video" {
		// 步骤3：对外只使用本地任务号，实际任务号用于后续归属和身份校验。
		var body []byte
		var task string
		if row.ServiceID == model.ChannelServiceID {
			body, task, _, err = channelVideoResult(row, result)
		} else {
			body, task, err = service.RewriteVideoID(result, row.PublicID(), "")
		}
		if err != nil {
			finish("unknown", 502, "", "", nil)
			return
		}
		finish("accepted", resp.StatusCode, "application/json", task, body)
		return
	}
	finish("success", resp.StatusCode, "application/json", "", result)
}
