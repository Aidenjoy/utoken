package service

import (
	"encoding/base64"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
)

// CanvasMeter 只从 UseChannel 处理后的出站负载取量。客户端预览、嵌套数量及原始计费头不能用于扣款。
func (p *ProtocolInput) CanvasMeter() (*model.CanvasUsage, error) {
	usage := &model.CanvasUsage{}
	switch p.Kind {
	case "text":
		return p.canvasTextMeter()
	case "image":
		// 步骤1：单独提交每个镜头并使用独立请求键，避免把多个镜头的舍入误差算到单次退回。
		usage.Output = 1
		for name, value := range p.Fields {
			switch name {
			case "model", "prompt", "size", "quality", "response_format", "style", "output_format", "background":
				if _, ok := value.(string); !ok {
					return nil, model.ErrPointInput
				}
			case "watermark":
				if _, ok := value.(bool); !ok {
					return nil, model.ErrPointInput
				}
			case "image":
				switch refs := value.(type) {
				case string:
					usage.Input = 1
				case []string:
					usage.Input = int64(len(refs))
				default:
					return nil, model.ErrPointInput
				}
			case "n":
				n, err := strconv.ParseInt(fmt.Sprint(value), 10, 64)
				if err != nil || n < 1 || n > dto.MaxImageN {
					return nil, model.ErrPointInput
				}
				usage.Output = n
			default:
				return nil, model.ErrPointInput
			}
		}
		if size, ok := p.Fields["size"].(string); ok && (size == "" || strings.TrimSpace(size) != size) {
			return nil, model.ErrPointInput
		}
		if prompt, _ := p.Fields["prompt"].(string); strings.TrimSpace(prompt) == "" && usage.Input == 0 {
			return nil, model.ErrPointInput
		}
	case "video":
		// 步骤2：输出秒数来自已校验的请求。视频引用只标识定价列，冻结上限由服务端决定。
		duration, ok := p.Fields["duration"].(int)
		if !ok || duration < 1 || duration > dto.MaxTaskDurationSeconds {
			return nil, model.ErrPointInput
		}
		content, ok := p.Fields["content"].([]map[string]any)
		if !ok || len(content) == 0 {
			return nil, model.ErrPointInput
		}
		for _, part := range content {
			if part["type"] == "video_url" {
				usage.VideoWithInput = 1
				break
			}
		}
		usage.Output = int64(duration)
	default:
		return nil, model.ErrCanvasPending
	}
	return usage, nil
}

// CanvasVideoUsage 仅从已核对上游任务号的终态提取用量。不得用估算时长或用户提供的用量替代。
func CanvasVideoUsage(r model.CompatRequest, raw []byte) *model.CanvasUsage {
	if r.CanvasTerms == nil {
		return nil
	}
	var result struct {
		Resolution    string `json:"resolution"`
		Duration      *int64 `json:"duration"`
		InputDuration *int64 `json:"input_duration"`
		ID            string `json:"id"`
		Status        string `json:"status"`
		Usage         struct {
			InputSeconds  *int64 `json:"input_seconds"`
			OutputSeconds *int64 `json:"output_seconds"`
			Completion    int64  `json:"completion_tokens"`
			Total         *int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if common.Unmarshal(raw, &result) != nil || r.TaskID == "" || result.ID != r.TaskID || result.Status != "succeeded" {
		return nil
	}
	if r.CanvasTerms.Data.Price.Unit == "second" {
		// 同一计量的两个来源不一致时不能任选其一扣费，等待渠道回查补齐一致的终态。
		if result.Duration != nil && result.Usage.OutputSeconds != nil && *result.Duration != *result.Usage.OutputSeconds ||
			result.InputDuration != nil && result.Usage.InputSeconds != nil && *result.InputDuration != *result.Usage.InputSeconds {
			return nil
		}
		if result.Duration == nil {
			result.Duration = result.Usage.OutputSeconds
		}
		if result.InputDuration == nil {
			result.InputDuration = result.Usage.InputSeconds
		}
		if result.Duration == nil || *result.Duration <= 0 || result.Resolution == "" {
			return nil
		}
		usage := &model.CanvasUsage{Output: *result.Duration, Spec: result.Resolution}
		// 输入秒数只对应提交时的参考视频。缺失或凭空增加的输入均不能作为收费凭据。
		if result.InputDuration != nil {
			usage.Input = *result.InputDuration
		}
		terms := &r.CanvasTerms.Data
		separateInput := terms.Price.Input != nil || terms.Price.Mode == "second_io"
		if separateInput && (usage.Input < 0 || !terms.ReferenceVideo && usage.Input != 0 || terms.ReferenceVideo && result.InputDuration == nil) {
			return nil
		}
		return usage
	}
	// 方舟视频输入不单列 token。返回两个计量字段时应一致，不一致按缺失处理。
	n := result.Usage.Completion
	if n <= 0 || result.Usage.Total != nil && *result.Usage.Total != n {
		return nil
	}
	if r.CanvasTerms.Data.Estimate.Usage.VideoWithInput > 0 {
		return &model.CanvasUsage{VideoWithInput: n, Spec: result.Resolution}
	}
	return &model.CanvasUsage{VideoWithoutInput: n, Spec: result.Resolution}
}

// CanvasImageCount 明确失败的镜头不计费。只有所有镜头均有可信终态才结算，避免把缺失字段当作失败。
func CanvasImageCount(raw []byte, requested int64) (int64, error) {
	var reply struct {
		Data []struct {
			URL    string `json:"url"`
			Base64 string `json:"b64_json"`
			Error  any    `json:"error"`
		} `json:"data"`
	}
	if common.Unmarshal(raw, &reply) != nil || requested < 1 || requested > dto.MaxImageN || int64(len(reply.Data)) != requested {
		return 0, model.ErrCanvasPending
	}
	var succeeded int64
	for _, item := range reply.Data {
		link, encoded := strings.TrimSpace(item.URL), strings.TrimSpace(item.Base64)
		result := link != "" || encoded != ""
		if result == (item.Error != nil) {
			return 0, model.ErrCanvasPending
		}
		if !result {
			continue
		}
		// 只校验返回格式，不请求图片地址。流式校验内嵌数据，避免额外分配整张图片。
		if channelMediaURL(link, "image", false) {
			if !strings.HasPrefix(link, "data:") {
				succeeded++
				continue
			}
			_, encoded, _ = strings.Cut(link, ";base64,")
		}
		encoding := base64.StdEncoding
		if !strings.HasSuffix(encoded, "=") {
			encoding = base64.RawStdEncoding
		}
		decoder := base64.NewDecoder(encoding, strings.NewReader(encoded))
		if n, err := io.Copy(io.Discard, decoder); err != nil || n == 0 {
			return 0, model.ErrCanvasPending
		}
		succeeded++
	}
	return succeeded, nil
}
