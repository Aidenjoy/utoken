package controller

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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

// 受管任务按用户权益在入账时限流。单独限制进程资源，避免旧通道的四个名额截断会员权益。
var canvasImageSlots = make(chan struct{}, 30)

// modelResponseStatus 只检查模型响应中的错误标记，兼容对象和字符串，不限制其他成功字段。
type modelResponseStatus struct {
	Error   *json.RawMessage `json:"error"`
	Success *bool            `json:"success"`
}

// readModelResponseStatus 兼容单图渠道将错误放在 data[0] 的情况，不用单图失败覆盖批次中的成功结果。
func readModelResponseStatus(body []byte, channelImage bool) (modelResponseStatus, error) {
	var status modelResponseStatus
	if err := common.Unmarshal(body, &status); err != nil {
		return status, err
	}
	if channelImage && status.Error == nil && bytes.Contains(body, []byte(`"error"`)) {
		var image struct {
			Data []struct {
				Error  *json.RawMessage `json:"error"`
				URL    string           `json:"url"`
				Base64 string           `json:"b64_json"`
			}
		}
		if common.Unmarshal(body, &image) == nil && len(image.Data) == 1 && image.Data[0].URL == "" && image.Data[0].Base64 == "" {
			status.Error = image.Data[0].Error
		}
	}
	return status, nil
}

// hasError 统一识别响应中的错误标记，不据此变更任务结算状态。
func (s modelResponseStatus) hasError() bool {
	return s.Error != nil || s.Success != nil && !*s.Success
}

// failure 优先从 error 字段分类，只有 success=false 的协议从外层 code 和 message 分类。
func (s modelResponseStatus) failure(body []byte) modelclient.ChannelError {
	if s.Error != nil {
		body = *s.Error
	}
	return modelclient.DescribeChannelError(body, http.StatusOK)
}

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

// compatOwned 优先按当前用户与令牌查询，只对已迁移的桌面任务复核原令牌归属。
func compatOwned(c *gin.Context) (model.CompatRequest, bool) {
	id := taskNumber(c.Param("id"))
	token := c.GetInt("token_id")
	row, err := model.ReadCompatRequest(c.Request.Context(), c.GetInt("id"), token, id)
	if err != nil && id > 0 {
		if prior, found, e := middleware.CompatDesktopHistory(c, id, "", ""); e == nil && found {
			row, err = prior, nil
		}
	}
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
		cfg, err = model.CompatCatalogConfig(c.Request.Context(), c.GetInt("id"), selected.ServiceID, p.Kind, p.Name)
	} else {
		cfg, err = model.ResolveCreativeModelSnapshot(c.GetInt("id"), selected.ServiceID, selected.CredentialVer, p.Name)
	}
	if err != nil || cfg.ServiceID != selected.ServiceID || cfg.CredentialVersion != selected.CredentialVer || !modelclient.CompatEndpoint(cfg.BaseURL) {
		protocolError(c, 409, "credential_removed", "模型凭证不可用")
		return cfg, false
	}
	return cfg, true
}

// CompatRelay 校验本地令牌和生成请求，复用已受理任务，仅为新任务预扣并派发。
func CompatRelay(c *gin.Context) {
	for _, h := range []string{"Idempotency-Key", "X-Billing-Mode", "X-Model-Service-Id", "X-Price-Code", "X-Points-Quote", "Content-Type"} {
		if len(c.Request.Header.Values(h)) > 1 {
			protocolError(c, 400, "duplicate_header", "请求包含重复的控制参数")
			return
		}
	}
	// 步骤1。本站受管渠道统一扣画布积分，客户端不能指定计费模式或报价。
	channel, err := model.ReadChannel(c.Request.Context())
	if err != nil {
		protocolError(c, 503, "channel_unavailable", "渠道配置暂不可用")
		return
	}
	managed := channel.Managed()
	mode := c.GetHeader("X-Billing-Mode")
	if managed && (mode != "" || c.GetHeader("X-Price-Code") != "" || c.GetHeader("X-Points-Quote") != "") {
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
		common.SysLog(fmt.Sprintf("模型请求幂等键无效 request=%s path=%s bytes=%d", c.GetString(common.RequestIdKey), c.FullPath(), len(key)))
		protocolError(c, 400, "invalid_key", "请求幂等键无效")
		return
	}
	limit := int64(32 << 20)
	if points {
		limit = 12 << 20
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	p, err := service.ReadProtocol(c.Request, c.FullPath(), points, managed)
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
	authorized, desktop := middleware.CompatCanvasAccess(c)
	// 仅兼容已同意扣分的旧画布未发送请求头的情况。显式空键仍按原协议拒绝。
	legacyResponses := managed && authorized && desktop && p.Path == "/v1/responses" && len(c.Request.Header.Values("Idempotency-Key")) == 0
	if managed && authorized && key == "" && !legacyResponses {
		common.SysLog(fmt.Sprintf("受管模型请求缺少幂等键 request=%s path=%s desktop=%t", c.GetString(common.RequestIdKey), p.Path, desktop))
		protocolError(c, 400, "invalid_key", "请求幂等键无效")
		return
	}
	// 步骤2：使用客户端原始协议和本地模型名判定重试，轮换密钥不改变已受理请求的身份。
	async := p.Kind == "image" && strings.Contains(strings.ToLower(c.GetHeader("Prefer")), "respond-async")
	cacheResult := key != "" || legacyResponses || async || p.Kind == "video"
	uid, token := c.GetInt("id"), c.GetInt("token_id")
	baseDigest := model.CompatDigest(strings.Join([]string{p.Path, c.Param("id"), p.Digest, c.GetHeader("X-Model-Service-Id"), c.GetHeader("Anthropic-Version"), c.GetHeader("Anthropic-Beta"), c.GetHeader("OpenAI-Beta")}, "\x00"))
	digest := baseDigest
	// 项目名只作本人流水的展示快照，不参与定价、授权或上游请求。未传时沿用旧幂等摘要。
	var project string
	projectHeader := c.Request.Header.Values("X-Canvas-Project")
	if authorized && len(projectHeader) != 0 {
		project, err = url.PathUnescape(projectHeader[0])
		if len(projectHeader) != 1 || err != nil || len(project) > 256 || !utf8.ValidString(project) ||
			strings.TrimSpace(project) == "" || strings.IndexFunc(project, unicode.IsControl) >= 0 {
			protocolError(c, 400, "invalid_project", "画布项目名称无效")
			return
		}
		digest = model.CompatDigest(baseDigest + "\x00" + project)
	}
	var prior model.CompatRequest
	var hash string
	var found bool
	if legacyResponses {
		// 兼容请求与显式键请求使用不同摘要，避免相同参数误命中另一轮主动生成。
		digest = model.CompatDigest("legacy-responses\x00" + digest)
		prior, hash, err = model.ResolveLegacyCanvasResponse(c.Request.Context(), uid, token, digest)
		found = prior.ID != 0
	} else {
		if key == "" {
			key = rand.Text()
		}
		hash = model.CompatRequestHash(uid, token, key)
		prior, found, err = model.LookupCompatRequest(c.Request.Context(), uid, token, hash)
	}
	if err == nil && !found && desktop && c.GetHeader("Idempotency-Key") != "" {
		prior, found, err = middleware.CompatDesktopHistory(c, 0, p.Kind, key)
		// 旧凭证没有扣分权限时不记录项目名。换钥重试只复用原始参数完全一致的旧任务。
		if found && prior.CanvasTerms == nil && prior.Digest == baseDigest {
			digest = baseDigest
		}
	}
	if err != nil {
		common.SysError(fmt.Sprintf("模型请求查重失败 request=%s path=%s legacy=%t", c.GetString(common.RequestIdKey), p.Path, legacyResponses))
		protocolError(c, 503, "request_lookup", "暂时无法查询请求")
		return
	}
	if found {
		if prior.Digest != digest {
			protocolError(c, 409, "request_conflict", "同一幂等键的参数不同")
			return
		}
		if !allowedProtocolTask(c, prior) {
			protocolError(c, 403, "model_forbidden", "无权调用模型")
			return
		}
		if legacyResponses {
			common.SysLog(fmt.Sprintf("旧画布文本复用任务 request=%s task=%s state=%s", c.GetString(common.RequestIdKey), prior.PublicID(), prior.State))
		}
		sendProtocolResult(c, prior, false)
		return
	}
	// 只拦截旧授权的新派发。已受理任务仍允许用原凭证重查，防止切换权限时丢失在途结果。
	if managed && desktop && !authorized {
		protocolError(c, 403, "points_consent_required", "画布积分计费已开启，请重新授权桌面应用")
		return
	}
	if managed && !authorized {
		protocolError(c, 403, "points_forbidden", "此令牌未授权画布积分消费")
		return
	}
	cfg, ok := protocolConfig(c, &p, managed)
	if !ok {
		return
	}
	if p.Kind == "video" && !middleware.CompatVideoAllowed(c, p.Name, p.Spec) {
		protocolError(c, 403, "video_forbidden", "视频规格不在授权范围")
		return
	}
	// 步骤3：保存原入口以便按调用方协议查询，只改出站模型和路径。
	clientPath := p.Path
	unspecified := p.Kind == "video" && p.Spec == ""
	if managed && p.UseChannel(cfg.Model) != nil {
		common.SysLog(fmt.Sprintf("渠道请求未派发 request=%s path=%s kind=%s", c.GetString(common.RequestIdKey), clientPath, p.Kind))
		protocolError(c, 400, "unsupported_channel_request", "当前渠道不支持此接口、媒体组合或请求规格")
		return
	}
	// 步骤4：所有受管请求按实际出站参数计量，计量或预扣失败均不派发。
	request := model.CompatRequest{UserID: uid, TokenID: token, RequestHash: hash, Digest: digest, Kind: p.Kind, Model: p.Name, Spec: p.Spec, Path: clientPath, ServiceID: cfg.ServiceID, CredentialVersion: cfg.CredentialVersion}
	if managed {
		if unspecified {
			request.Spec = ""
		}
		request.Async = async
		request.MeterModel = cfg.Model
		request.MeterProject = project
		request.Meter, err = p.CanvasMeter()
		if err == nil && p.Kind == "image" {
			prompt, _ := p.Fields["prompt"].(string)
			request.PromptTokens, err = service.CanvasInputTokens(p.Name, prompt)
		}
		if err != nil {
			canvasProtocolError(c, err)
			return
		}
	}
	row, created, err := model.BeginCompatRequest(c.Request.Context(), request)
	if legacyResponses && err == nil {
		common.SysLog(fmt.Sprintf("旧画布文本请求受理 request=%s task=%s created=%t", c.GetString(common.RequestIdKey), row.PublicID(), created))
	}
	if !created {
		if errors.Is(err, model.ErrPointConflict) {
			protocolError(c, 409, "request_conflict", "同一幂等键的参数不同")
			return
		}
		if err != nil {
			canvasProtocolError(c, err)
			return
		}
		sendProtocolResult(c, row, false)
		return
	}
	dispatchProtocol(c, row, p, cfg, async, cacheResult)
}

// dispatchProtocol 只处理成功占用幂等键的新任务，避免同键回放时再次入队。
func dispatchProtocol(c *gin.Context, row model.CompatRequest, p service.ProtocolInput, cfg modelclient.Config, async, cacheResult bool) {
	slots := imageSlots
	if row.CanvasTerms != nil {
		slots = canvasImageSlots
	}
	if async {
		select {
		case slots <- struct{}{}:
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
				<-slots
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

// sendProtocolResult 为首次发送、同键重试和本地任务查询返回一致的结果，只回放本站生成的失败提示。
func sendProtocolResult(c *gin.Context, r model.CompatRequest, poll bool) {
	c.Header("X-Task-Id", r.PublicID())
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	switch r.State {
	case "review":
		protocolError(c, 503, "task_pending", "任务计量待核对，请稍后查询原任务")
	case "success", "accepted", "terminal":
		if len(r.Result) == 0 {
			protocolError(c, 410, "result_unavailable", "任务已处理，未保留响应正文")
			return
		}
		if poll && r.Kind == "image" {
			c.JSON(200, gin.H{"id": r.PublicID(), "status": "succeeded", "result": protocolJSON(r.Result)})
			return
		}
		if r.State == "success" && r.Kind == "image" && c.FullPath() == "/pg/workbench/:module/generations" && r.CanvasTerms != nil {
			archiveWorkbenchResult(c, r.UserID, c.Param("module"), r.PublicID(), r.Model, r.Result)
		}
		c.Data(r.StatusCode, r.ContentType, r.Result)
	case "failed":
		message := "模型请求被拒绝"
		if r.ServiceID == model.ChannelServiceID && r.ContentType == "text/plain" && len(r.Result) > 0 {
			message = string(r.Result)
		}
		protocolError(c, r.StatusCode, "request_failed", message)
	case "streamed":
		protocolError(c, 409, "already_streamed", "原流已处理，不能重复执行")
	default:
		state := r.State
		if state == "running" && time.Since(r.CreateTime) > modelclient.Timeout()+time.Minute {
			state = "unknown"
		}
		c.Header("Retry-After", "3")
		waiting := gin.H{"id": r.PublicID(), "status": state, "status_url": "/v1/tasks/" + r.PublicID()}
		if state == "unknown" && r.ServiceID == model.ChannelServiceID && r.ContentType == "text/plain" && len(r.Result) > 0 {
			waiting["message"] = string(r.Result)
		}
		c.JSON(202, waiting)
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

// channelRequestFailure 只读取受管渠道的安全分类，网络故障按状态码给出提示。
func channelRequestFailure(err error, status int) modelclient.ChannelError {
	var upstream *modelclient.UpstreamError
	if errors.As(err, &upstream) && upstream.Channel != nil {
		return *upstream.Channel
	}
	return modelclient.DescribeChannelError(nil, status)
}

// channelTaskMessage 根据既有受理结论选择提示，状态未知时不能建议另起任务重试。
func channelTaskMessage(row model.CompatRequest, state string, detail modelclient.ChannelError) []byte {
	common.SysLog(fmt.Sprintf("模型任务异常 task=%s state=%s source_code=%s code=%s reason=%s",
		row.PublicID(), state, detail.SourceCode, detail.Code, detail.Reason))
	if state == "unknown" {
		return []byte(detail.Reason + "。受理状态未知，请勿重复提交")
	}
	return []byte(detail.Message)
}

// executeProtocol 按已确定的渠道和模型发送一次请求，只保存可回放的脱敏结果。
// 图片可在前置连接超时后继续完成。其余协议响应由请求上下文控制，未知受理绝不自动重发。
func executeProtocol(c *gin.Context, row model.CompatRequest, p service.ProtocolInput, cfg modelclient.Config, h http.Header, cacheResult bool) {
	parent := context.Background()
	if c != nil && p.Kind != "image" && row.CanvasTerms == nil {
		parent = c.Request.Context()
	}
	ctx, cancel := context.WithTimeout(parent, modelclient.Timeout())
	defer cancel()
	var actual *model.CanvasUsage
	finish := func(state string, status int, typ, id string, result []byte) {
		stored := result
		if !cacheResult {
			stored = nil
		}
		if e := row.Finish(state, status, typ, id, stored, actual); e != nil {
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
				message := "受理状态未知，请勿重复提交"
				if row.ServiceID == model.ChannelServiceID && typ == "text/plain" {
					message = string(result)
				}
				protocolError(c, status, "acceptance_unknown", message)
				return
			}
			sendProtocolResult(c, row, false)
		}
	}
	// 步骤1。受管 Seedance 即使只有文字或 URL 也按实际型号和最终分辨率预查。旧协议仍只解析显式引用。
	seedance := p.Kind == "video" && cfg.ServiceID == model.ChannelServiceID && modelclient.IsSeedanceModel(cfg.Model)
	if seedance || bytes.Contains(p.Body, []byte("asset://")) {
		if p.Kind != "video" {
			finish("failed", 400, "", "", nil)
			return
		}
		body, err := service.ResolveCreativeVideoAssets(ctx, row.UserID, cfg, p.Fields)
		if err != nil {
			// 尚未派发视频。明确失败与解冻同事务保存，重试只回放脱敏提示，不重新送审或扣分。
			status := http.StatusConflict
			switch {
			case errors.Is(err, modelclient.ErrVideoChannelRateLimited):
				status = http.StatusTooManyRequests
			case errors.Is(err, modelclient.ErrVideoChannelUnavailable):
				status = http.StatusServiceUnavailable
			case errors.Is(err, modelclient.ErrVideoChannelPreflight):
				status = http.StatusBadGateway
			}
			common.SysLog(fmt.Sprintf("视频派发前校验失败 task=%s service=%d status=%d error_type=%T", row.PublicID(), cfg.ServiceID, status, err))
			if message := service.AssetReviewMessage(err); seedance && message != "" {
				finish("failed", status, "text/plain", "", []byte(message))
			} else {
				finish("failed", status, "", "", nil)
			}
			return
		}
		p.Body = body
	}
	// 原生个人服务仍透传 Responses。只对本次已转换为 Chat 的调用还原客户端协议。
	var responses *service.ChannelResponses
	if row.Path == "/v1/responses" && p.Path == "/v1/chat/completions" {
		responses = &service.ChannelResponses{TaskID: row.PublicID(), Model: row.Model, Created: row.CreateTime.Unix()}
		common.SysLog(fmt.Sprintf("画布文本协议转换 task=%s path=%s upstream=%s stream=%t", row.PublicID(), row.Path, p.Path, p.Stream))
	}
	upstreamKey := row.RequestHash
	if row.CanvasTerms != nil {
		// 本站请求 ID 同时写入上游幂等头、使用日志与积分流水。客户端的原始键仅用于本地幂等匹配。
		upstreamKey = row.PublicID()
	}
	resp, err := modelclient.DoProtocol(ctx, cfg, http.MethodPost, p.Path, p.Body, p.ContentType, upstreamKey, h)
	if err != nil {
		status := upstreamStatus(err)
		state := "unknown"
		if status < 500 && status != 408 && status != 409 {
			state = "failed"
		}
		if cfg.ServiceID == model.ChannelServiceID {
			detail := channelRequestFailure(err, status)
			finish(state, status, "text/plain", "", channelTaskMessage(row, state, detail))
			return
		}
		finish(state, status, "", "", nil)
		return
	}
	defer resp.Body.Close()
	if row.CanvasTerms != nil && common.GetEnvOrDefaultBool("CANVAS_CHANNEL_PAID_HEADER", false) {
		row.ChannelPaid = resp.Header.Get("X-Canvas-Channel-Paid")
	}
	// 步骤2：流式逐行、普通响应整体验证凭证回显，再向客户端交付。
	typ, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if typ == "text/event-stream" && p.Kind == "text" && c != nil {
		var complete bool
		var failure []byte
		actual, complete, failure = relayTextStream(c, row, cfg, resp, responses)
		switch {
		case complete:
			finish("streamed", 200, "", "", nil)
		case failure != nil:
			finish("unknown", 502, "text/plain", "", failure)
		default:
			finish("unknown", 502, "", "", nil)
		}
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
	// 多图计费必须逐张核对。仅返回第一张的错误不能据此退回整单，顶层明确失败仍按整单处理。
	singleImage := cfg.ServiceID == model.ChannelServiceID && p.Kind == "image" && (row.CanvasTerms == nil || row.Meter.Output == 1)
	envelope, err := readModelResponseStatus(result, singleImage)
	if err != nil || bytes.Equal(bytes.TrimSpace(result), []byte("null")) {
		finish("unknown", 502, "", "", nil)
		return
	}
	if envelope.hasError() {
		// 保持原有判定。仅计费任务的显式 success=false 触发失败解冻。
		state := "unknown"
		if row.CanvasTerms != nil && (envelope.Error != nil || envelope.Success != nil && !*envelope.Success) {
			state = "failed"
		}
		if cfg.ServiceID == model.ChannelServiceID {
			detail := envelope.failure(result)
			finish(state, 502, "text/plain", "", channelTaskMessage(row, state, detail))
			return
		}
		finish(state, 502, "", "", nil)
		return
	}
	if p.Kind == "image" && row.CanvasTerms == nil {
		var image struct {
			Data []struct{} `json:"data"`
		}
		if common.Unmarshal(result, &image) != nil || len(image.Data) == 0 {
			finish("unknown", 502, "", "", nil)
			return
		}
	} else if p.Kind == "image" {
		n, e := service.CanvasImageCount(result, row.Meter.Output)
		if e != nil {
			finish("unknown", 502, "", "", nil)
			return
		}
		if n == 0 {
			finish("failed", 502, "", "", nil)
			return
		}
		actual = &model.CanvasUsage{Input: row.Meter.Input, Output: n}
	}
	if p.Kind == "video" {
		// 步骤3：对外只使用本地任务号，实际任务号用于后续归属和身份校验。
		var body []byte
		var task string
		if row.ServiceID == model.ChannelServiceID {
			body, task, _, err = service.ChannelVideoResult(row, result)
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
	if row.CanvasTerms != nil && row.CanvasTerms.Data.Price.Unit == "million_tokens" {
		actual = service.CanvasTokenUsage(result, p.Kind)
	}
	// 普通结果按客户端协议入库，同键重放不再转换或派发。
	if responses != nil {
		result, err = responses.Convert(result, false)
		if err != nil || len(result) > maxResult || modelclient.ContainsAPIKey(result, cfg.APIKey) {
			common.SysError("画布文本响应转换失败 task=" + row.PublicID())
			finish("unknown", 502, "", "", nil)
			return
		}
	}
	finish("success", resp.StatusCode, "application/json", "", result)
}

// relayTextStream 独立读取原始帧并返回计量结果。客户端断连后受管任务仍须读至上游终态。
func relayTextStream(c *gin.Context, row model.CompatRequest, cfg modelclient.Config, resp *http.Response, responses *service.ChannelResponses) (*model.CanvasUsage, bool, []byte) {
	var err error
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("X-Accel-Buffering", "no")
	c.Header("X-Task-Id", row.PublicID())
	scan := bufio.NewScanner(resp.Body)
	scan.Buffer(make([]byte, 4096), 4<<20)
	var stream service.CanvasStreamUsage
	var streamFailure []byte
	disconnected := false
	invalid := false
	for scan.Scan() {
		if modelclient.ContainsAPIKey(scan.Bytes(), cfg.APIKey) {
			invalid = true
			break
		}
		// 结算只观察上游原帧，不能从客户端的 Responses 事件反推用量。
		if row.CanvasTerms != nil {
			stream.Observe(scan.Bytes())
		}
		if disconnected {
			continue
		}
		// 只替换受管渠道的错误帧，计量仍观察原帧，个人服务和正常增量保持原协议。
		line := scan.Bytes()
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok && cfg.ServiceID == model.ChannelServiceID {
			var packet modelResponseStatus
			if common.Unmarshal(data, &packet) == nil && packet.Error != nil {
				detail := packet.failure(data)
				if responses != nil {
					streamFailure, invalid = channelTaskMessage(row, "unknown", detail), true
					break
				}
				common.SysLog(fmt.Sprintf("模型流式响应错误 task=%s source_code=%s code=%s", row.PublicID(), detail.SourceCode, detail.Code))
				safe, _ := common.Marshal(gin.H{"error": detail})
				line = append([]byte("data: "), safe...)
			}
		}
		if responses != nil {
			frame, convertErr := responses.Convert(scan.Bytes(), true)
			if convertErr != nil || modelclient.ContainsAPIKey(frame, cfg.APIKey) {
				invalid = true
				break
			}
			if len(frame) == 0 {
				continue
			}
			_, err = c.Writer.Write(frame)
		} else {
			_, err = fmt.Fprintln(c.Writer, string(line))
		}
		if err != nil {
			// 已受理的计费任务仍读完上游终态，避免客户端断开造成漏结算。
			if row.CanvasTerms != nil {
				disconnected = true
				continue
			}
			return nil, false, nil
		}
		c.Writer.Flush()
	}
	// 收齐原始流后才发送 Responses 终态，避免异常收尾时先报完成再报失败。
	if responses != nil && !disconnected && !invalid && scan.Err() == nil {
		frame, convertErr := responses.FinishStream()
		if convertErr != nil || modelclient.ContainsAPIKey(frame, cfg.APIKey) {
			invalid = true
		} else if _, err = c.Writer.Write(frame); err != nil && row.CanvasTerms == nil {
			return nil, false, nil
		}
	}
	if invalid || scan.Err() != nil {
		if responses != nil {
			common.SysError("画布文本响应流不完整 task=" + row.PublicID())
			message := "回复不完整，请勿重复提交"
			if streamFailure != nil {
				message = string(streamFailure)
			}
			if !c.Writer.Written() {
				c.Header("Content-Type", "")
			} else if !disconnected {
				data, _ := common.Marshal(gin.H{"type": "error", "error": gin.H{"code": "acceptance_unknown", "message": message}})
				_, _ = fmt.Fprintf(c.Writer, "event: error\ndata: %s\n\n", data)
			}
			if streamFailure != nil {
				return nil, false, streamFailure
			}
		}
		return nil, false, nil
	}
	return stream.Actual(), true, nil
}
