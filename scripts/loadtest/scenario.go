package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
)

// doScenario 只通过受保护的客户端访问仓库实际路由，将完整的一次业务操作归入同一结果。
func doScenario(ctx context.Context, client *http.Client, base, token, kind string, cfg MockConfig) Result {
	result := Result{Kind: kind}
	// 步骤1：冒烟与正常流量共用真实协议，只有冒烟给出确定的故障标记。
	name, smoke := strings.CutPrefix(kind, "smoke-")
	directive := "normal"
	if smoke {
		directive = "smoke"
	}
	id := randomID(16)
	var data []byte
	var err error
	path, contentType := "/v1/chat/completions", "application/json"
	switch name {
	case "text", "sse", "retry", "refund", "auth":
		req := dto.GeneralOpenAIRequest{Model: "gpt-4o-mini", Messages: []dto.Message{{Role: "user", Content: strings.Repeat(" x", cfg.InputTokens)}}}
		switch name {
		case "sse":
			req.Stream = new(true)
			req.StreamOptions = &dto.StreamOptions{IncludeUsage: true}
		case "auth":
			token = "invalid"
		case "retry", "refund":
			directive = name
		}
		data, err = common.Marshal(req)
	case "image":
		path = "/v1/images/generations"
		data, err = common.Marshal(dto.ImageRequest{Model: "dall-e-3", Prompt: "Load test sample", N: new(uint(1)), Size: "1024x1024", ResponseFormat: "b64_json"})
	case "audio":
		path = "/v1/audio/speech"
		data, err = common.Marshal(dto.AudioRequest{Model: "tts-1", Input: "Load test sample", Voice: "alloy", ResponseFormat: "pcm"})
	case "video", "videofail":
		path = "/v1/videos"
		if name == "videofail" {
			directive = name
		}
		data, contentType, err = videoUpload(cfg.FileBytes, cfg.VideoSeconds, directive+"|"+id)
	default:
		result.Error = "未定义场景"
		return result
	}
	if err != nil {
		result.Error = "模拟请求编码失败"
		return result
	}

	// 步骤2：发起请求，包含视频提交、查询与下载在内的全部步骤都受同一截止时间限制。
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(data))
	if err != nil {
		result.Error = "测试入口无效"
		return result
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer sk-"+token)
	req.Header.Set("X-Loadtest-Request", id)
	req.Header.Set("X-Loadtest-Fault", directive)
	result.Bytes = int64(len(data))
	resp, err := client.Do(req)
	if err != nil {
		result.transferError(err)
		return result
	}
	result.Node = resp.Header.Get("X-Loadtest-Node")
	result.Status = resp.StatusCode
	if name == "sse" && result.Status == http.StatusOK {
		result.readStream(resp.Body, start, cfg)
		return result
	}
	body := result.responseBody(resp)
	if result.Error != "" {
		return result
	}

	// 步骤3：非流式逐项检查有效内容和用量，防止仅凭 HTTP 200 判成功。
	switch name {
	case "text", "retry", "refund", "auth":
		var text mockText
		if common.Unmarshal(body, &text) != nil || len(text.Choices) != 1 || text.Choices[0].FinishReason != "stop" ||
			text.PromptTokens != cfg.InputTokens || text.CompletionTokens != cfg.OutputTokens || text.Elapsed <= 0 {
			result.Error = "文本或 usage 不完整"
		}
		result.Upstream = text.Elapsed
	case "image":
		var image mockImage
		if common.Unmarshal(body, &image) != nil || len(image.Data) != 1 {
			result.Error = "图片响应不完整"
			break
		}
		payload, err := base64.StdEncoding.DecodeString(image.Data[0].B64Json)
		if err != nil || len(payload) != cfg.FileBytes || !bytes.HasPrefix(payload, []byte("\x89PNG\r\n\x1a\n")) {
			result.Error = "模拟图片损坏"
		}
		result.Upstream = image.Elapsed
	case "audio":
		if len(body) != cfg.FileBytes || !strings.HasPrefix(resp.Header.Get("Content-Type"), "audio/") {
			result.Error = "模拟音频长度或类型错误"
		}
	case "video", "videofail":
		var task mockVideo
		if common.Unmarshal(body, &task) != nil || !strings.HasPrefix(task.ID, "task_") || !videoRoute.MatchString(path+"/"+task.ID) {
			result.Error = "视频任务号无效"
			break
		}
		result.pollVideo(ctx, client, base+path+"/"+task.ID, token, task.ID, cfg)
	}
	return result
}

// transferError 只保留失败分类，避免泄露地址、认证头和请求内容。
func (r *Result) transferError(err error) {
	r.Timeout = errors.Is(err, context.DeadlineExceeded)
	switch {
	case r.Timeout:
		r.Error = "请求超时"
	case errors.Is(err, context.Canceled):
		r.Error = "请求已取消"
	default:
		r.Error = "传输异常"
	}
}

// responseBody 读取有上限的模拟响应，统计实际字节和失败状态，禁止跳转到响应中给出的 URL。
func (r *Result) responseBody(resp *http.Response) []byte {
	defer resp.Body.Close()
	r.Status = resp.StatusCode
	body, err := io.ReadAll(io.LimitReader(resp.Body, (6<<20)+1))
	r.Bytes += int64(len(body))
	switch {
	case err != nil:
		r.transferError(err)
	case len(body) > 6<<20:
		r.Error = "响应超出模拟上限"
	case r.Status != http.StatusOK:
		r.Error = fmt.Sprintf("HTTP %d", r.Status)
		r.Timeout = r.Status == http.StatusRequestTimeout || r.Status == http.StatusGatewayTimeout
	}
	return body
}

// readStream 仅将首个非空内容计作首 Token，并核对终止标记、输出数量和真实 usage 帧。
func (r *Result) readStream(body io.ReadCloser, start time.Time, cfg MockConfig) {
	defer body.Close()
	scanner := bufio.NewScanner(io.LimitReader(body, 16<<20))
	var done, finished, usage bool
	for scanner.Scan() {
		line := scanner.Bytes()
		r.Bytes += int64(len(line) + 1)
		event, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			continue
		}
		event = bytes.TrimSpace(event)
		if bytes.Equal(event, []byte("[DONE]")) {
			done = true
			continue
		}
		var chunk mockStream
		if common.Unmarshal(event, &chunk) != nil {
			r.Error = "流数据格式错误"
			break
		}
		if chunk.Usage != nil && chunk.Elapsed > 0 {
			r.Upstream = chunk.Elapsed
			usage = chunk.Usage.PromptTokens == cfg.InputTokens && chunk.Usage.CompletionTokens == cfg.OutputTokens
		}
		for _, choice := range chunk.Choices {
			if choice.Delta.GetContentString() != "" {
				if r.Tokens == 0 {
					r.FirstToken = time.Since(start)
				}
				r.Tokens++
			}
			if choice.FinishReason != nil && *choice.FinishReason == "stop" {
				finished = true
			}
		}
	}
	if r.Tokens > 0 {
		r.StreamDuration = time.Since(start) - r.FirstToken
	}
	r.Interrupted = !done || !finished || !usage || r.Tokens != cfg.OutputTokens
	if scanner.Err() != nil {
		r.transferError(scanner.Err())
	} else if r.Interrupted && r.Error == "" {
		// 网关在上游提前结束时仍可能生成 DONE，不能单凭最后一行判定。
		r.Error = "SSE 内容或终止帧缺失"
	}
}

// videoUpload 按 Sora 适配器的 multipart 协议放入模拟参考图，避免请求未实现的 /v1/files 或真实对象存储。
func videoUpload(size, seconds int, prompt string) ([]byte, string, error) {
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	for _, field := range [][2]string{{"model", "sora-2"}, {"prompt", prompt}, {"seconds", strconv.Itoa(seconds)}, {"size", "720x1280"}} {
		if err := form.WriteField(field[0], field[1]); err != nil {
			return nil, "", err
		}
	}
	part, err := form.CreateFormFile("input_reference", "mock.png")
	if err != nil {
		return nil, "", err
	}
	if _, err = part.Write(mockReference(size)); err != nil {
		return nil, "", err
	}
	if err = form.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), form.FormDataContentType(), nil
}

// pollVideo 使用本站分配的公开任务号轮询本地状态，成功后固定走同一入口下载，不跟随上游地址。
func (r *Result) pollVideo(ctx context.Context, client *http.Client, endpoint, token, id string, cfg MockConfig) {
	download := false
	for {
		if !download {
			if !mockWait(ctx, 100*time.Millisecond) {
				r.transferError(ctx.Err())
				return
			}
			r.Polls++
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			r.Error = "任务地址错误"
			return
		}
		req.Header.Set("Authorization", "Bearer sk-"+token)
		resp, err := client.Do(req)
		if err != nil {
			r.transferError(err)
			return
		}
		body := r.responseBody(resp)
		if r.Error != "" {
			return
		}
		if download {
			if len(body) != cfg.FileBytes || !bytes.HasPrefix(body, []byte("\x00\x00\x00\x18ftypmp42")) {
				r.Error = "模拟视频损坏"
			}
			return
		}
		var task mockVideo
		if common.Unmarshal(body, &task) != nil || task.ID != id {
			r.Error = "任务查询返回无效"
			return
		}
		switch task.Status {
		case "queued", "pending", "in_progress", "processing", "unknown":
		case "completed":
			download = true
			endpoint += "/content"
		case "failed", "cancelled":
			r.Error = "异步任务失败"
			return
		default:
			r.Error = "未知任务状态"
			return
		}
	}
}
