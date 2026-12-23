package service

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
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
				if fmt.Sprint(value) != "1" {
					return nil, model.ErrCanvasPending
				}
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
		if !ok || duration < 4 || duration > 15 {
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
	if r.CanvasTerms == nil || r.CanvasTerms.Data.Price.Unit != "million_tokens" {
		return nil
	}
	var result struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		Usage  struct {
			Completion int64  `json:"completion_tokens"`
			Total      *int64 `json:"total_tokens"`
		} `json:"usage"`
	}
	if common.Unmarshal(raw, &result) != nil || r.TaskID == "" || result.ID != r.TaskID || result.Status != "succeeded" {
		return nil
	}
	// 方舟视频输入不单列 token。返回两个计量字段时应一致，不一致按缺失处理。
	n := result.Usage.Completion
	if n <= 0 || result.Usage.Total != nil && *result.Usage.Total != n {
		return nil
	}
	if r.CanvasTerms.Data.Estimate.Usage.VideoWithInput > 0 {
		return &model.CanvasUsage{VideoWithInput: n}
	}
	return &model.CanvasUsage{VideoWithoutInput: n}
}
