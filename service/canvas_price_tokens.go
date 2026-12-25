package service

import (
	"bytes"
	"fmt"
	"github.com/tiktoken-go/tokenizer"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// canvasTextMeter 限定受管聊天的输出总量，只允许一个回答，并要求流式响应包含最终用量。
func (p *ProtocolInput) canvasTextMeter() (*model.CanvasUsage, error) {
	if p.Path != "/v1/chat/completions" {
		return nil, model.ErrPointInput
	}
	limit := int64(compatMaxTokens)
	if common.GetEnvOrDefaultString("CANVAS_TEXT_MAX_OUTPUT_TOKENS", "") != "" {
		n, err := model.CanvasTokenLimit("text", "OUTPUT")
		if err != nil {
			return nil, err
		}
		limit = n
	}
	var err error
	// 步骤1。服务端在送出前规范上限。留空时使用服务器上限，显式更小的上限按原请求。
	field := ""
	for key, value := range p.Fields {
		switch strings.ToLower(key) {
		case "max_tokens", "max_completion_tokens":
			n, err := strconv.ParseInt(fmt.Sprint(value), 10, 64)
			if key != strings.ToLower(key) || field != "" || err != nil || n <= 0 || n > limit {
				return nil, model.ErrPointInput
			}
			field, limit = key, n
		case "max_output_tokens", "parameters", "extra_body", "best_of", "batch_size", "num_images":
			return nil, model.ErrPointInput
		case "n":
			if key != "n" || fmt.Sprint(value) != "1" {
				return nil, model.ErrPointInput
			}
		case "stream":
			if _, ok := value.(bool); !ok || key != "stream" {
				return nil, model.ErrPointInput
			}
		case "stream_options":
			if _, ok := value.(map[string]any); !ok || !p.Stream || key != "stream_options" {
				return nil, model.ErrPointInput
			}
		}
	}
	if field == "" {
		if common.GetEnvOrDefaultString("CANVAS_TEXT_MAX_OUTPUT_TOKENS", "") != "" {
			p.Fields["max_tokens"] = limit
		}
		limit = 0
	}
	if field != "" {
		p.Fields[field] = limit
	}
	// 步骤2。摘要仍采用原始请求。同键重试不会因当前上限变化而重新派单。
	if p.Stream {
		options, _ := p.Fields["stream_options"].(map[string]any)
		if options == nil {
			options = make(map[string]any)
		}
		options["include_usage"] = true
		p.Fields["stream_options"] = options
	}
	p.Body, err = common.Marshal(p.Fields)
	if err != nil {
		return nil, model.ErrPointInput
	}
	// 仅预扣使用本地编码器估计输入，最终按上游各计量列结算。
	raw, err := common.Marshal([]any{p.Fields["messages"], p.Fields["tools"]})
	if err != nil {
		return nil, err
	}
	n, err := CanvasInputTokens(p.Name, string(raw))
	if err != nil {
		return nil, err
	}
	return &model.CanvasUsage{Input: n, Output: limit}, nil
}

// CanvasInputTokens 使用内嵌词表计量本次文本输入。未知模型只使用通用编码预估，结算以渠道实耗为准。
func CanvasInputTokens(name, content string) (int64, error) {
	enc, err := tokenizer.ForModel(tokenizer.Model(name))
	if err != nil {
		enc, err = tokenizer.Get(tokenizer.O200kBase)
	}
	if err != nil {
		return 0, model.ErrCanvasPending
	}
	n, err := enc.Count(content)
	if err != nil || n > compatMaxTokens {
		return 0, model.ErrPointInput
	}
	return int64(n), nil
}

// canvasInputDetails 只接受位于输入总量内的缓存分量。未标明口径的缓存不能按普通输入结算。
type canvasInputDetails struct {
	Image int64  `json:"image_tokens"`
	Audio int64  `json:"audio_tokens"`
	Read  *int64 `json:"cached_tokens"`
	Write *int64 `json:"cache_write_tokens"`
}

// canvasTokens 同时兼容聊天和图片协议。只读取上游响应，禁止从请求体或预览获得用量。
type canvasTokens struct {
	OutputDetails     *canvasInputDetails `json:"output_tokens_details"`
	CompletionDetails *canvasInputDetails `json:"completion_tokens_details"`
	Prompt            *int64              `json:"prompt_tokens"`
	Completion        *int64              `json:"completion_tokens"`
	PromptDetails     *canvasInputDetails `json:"prompt_tokens_details"`
	Input             *int64              `json:"input_tokens"`
	Output            *int64              `json:"output_tokens"`
	InputDetails      *canvasInputDetails `json:"input_tokens_details"`
	Total             *int64              `json:"total_tokens"`
	Read              *int64              `json:"cache_read_input_tokens"`
	Write             *int64              `json:"cache_creation_input_tokens"`
}

// actual 还原互斥分量。顶层独立缓存量需要有总数证明是否已包含在输入中。
func (u canvasTokens) actual() *model.CanvasUsage {
	input, output, detail := u.Prompt, u.Completion, u.PromptDetails
	if input == nil && output == nil && detail == nil {
		input, output, detail = u.Input, u.Output, u.InputDetails
	} else if u.Input != nil || u.Output != nil || u.InputDetails != nil {
		return nil
	}
	if input == nil || output == nil || *input < 0 || *input > compatMaxTokens || *output < 0 || *output > compatMaxTokens {
		return nil
	}
	n := &model.CanvasUsage{Input: *input, Output: *output}
	if detail == nil {
		detail = &canvasInputDetails{}
	}
	if detail.Read != nil && u.Read != nil || detail.Write != nil && u.Write != nil {
		return nil
	}
	if detail.Read != nil {
		n.CacheRead = *detail.Read
	}
	if detail.Write != nil {
		n.CacheWrite = *detail.Write
	}
	if n.CacheRead < 0 || n.CacheRead > n.Input || n.CacheWrite < 0 || n.CacheWrite > n.Input-n.CacheRead {
		return nil
	}
	n.Input -= n.CacheRead + n.CacheWrite
	if u.Read != nil || u.Write != nil {
		if u.Total == nil {
			return nil
		}
		var external int64
		if u.Read != nil {
			if *u.Read < 0 || *u.Read > compatMaxTokens {
				return nil
			}
			n.CacheRead = *u.Read
			external += n.CacheRead
		}
		if u.Write != nil {
			if *u.Write < 0 || *u.Write > compatMaxTokens {
				return nil
			}
			n.CacheWrite = *u.Write
			external += n.CacheWrite
		}
		if *u.Total == *input+*output {
			n.Input -= external
		}
	}
	if n.Input < 0 || u.Total != nil && *u.Total != n.Input+n.Output+n.CacheRead+n.CacheWrite {
		return nil
	}
	if detail.Image < 0 || detail.Audio < 0 || detail.Image > n.Input || detail.Audio > n.Input-detail.Image || u.OutputDetails != nil && u.CompletionDetails != nil {
		return nil
	}
	n.ImageInput, n.AudioInput = detail.Image, detail.Audio
	n.Input -= n.ImageInput + n.AudioInput
	outputDetails := u.CompletionDetails
	if outputDetails == nil {
		outputDetails = u.OutputDetails
	}
	if outputDetails != nil {
		if outputDetails.Audio < 0 || outputDetails.Audio > n.Output {
			return nil
		}
		n.AudioOutput = outputDetails.Audio
		n.Output -= n.AudioOutput
	}
	return n
}

// CanvasTokenUsage 将成功的非流式结果转换成计费分量。缺少回答或用量仍须核对。
func CanvasTokenUsage(raw []byte, kind string) *model.CanvasUsage {
	var data struct {
		Choices []struct{ Message *struct{} } `json:"choices"`
		Usage   *canvasTokens                 `json:"usage"`
	}
	if common.Unmarshal(raw, &data) != nil || data.Usage == nil ||
		kind == "text" && (len(data.Choices) != 1 || data.Choices[0].Message == nil) {
		return nil
	}
	return data.Usage.actual()
}

// CanvasStreamUsage 只采纳同一连接的唯一末尾用量块。不累计多个增量或已中断的流。
type CanvasStreamUsage struct {
	actual                  *model.CanvasUsage
	done, invalid, answered bool
}

// Observe 接收已校验的 SSE 记录，忽略心跳。终态冲突保留冻结而非猜测实收。
func (s *CanvasStreamUsage) Observe(line []byte) {
	raw, ok := bytes.CutPrefix(line, []byte("data:"))
	if !ok || s.invalid {
		return
	}
	raw = bytes.TrimSpace(raw)
	if s.done {
		s.invalid = true
		return
	}
	if bytes.Equal(raw, []byte("[DONE]")) {
		s.done = true
		return
	}
	var part struct {
		Error   any           `json:"error"`
		Choices []struct{}    `json:"choices"`
		Usage   *canvasTokens `json:"usage"`
	}
	if s.actual != nil || common.Unmarshal(raw, &part) != nil || part.Error != nil || len(part.Choices) > 1 {
		s.invalid = true
		return
	}
	if len(part.Choices) == 1 {
		s.answered = true
	}
	if part.Usage != nil {
		s.actual = part.Usage.actual()
		s.invalid = s.actual == nil
	}
}

// Actual 仅在流完整结束、确有回复且用量唯一时允许结算。
func (s CanvasStreamUsage) Actual() *model.CanvasUsage {
	if s.invalid || !s.done || !s.answered {
		return nil
	}
	return s.actual
}
