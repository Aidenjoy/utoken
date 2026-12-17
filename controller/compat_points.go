package controller

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// 单节点转换仅覆盖现有画布能无损执行的规格。禁止悄悄丢弃参数或转用个人凭证。
func protocolNode(p service.ProtocolInput) (model.CanvasTask, bool) {
	n := model.CanvasTask{Quantity: 1}
	allowed := " model "
	text := func(k string) string { v, _ := p.Fields[k].(string); return v }
	number := func(k string) int64 { v, _ := strconv.ParseInt(fmt.Sprint(p.Fields[k]), 10, 64); return v }
	n.Prompt = text("prompt")
	switch p.Path {
	case "/v1/images/generations", "/v1/images/edits":
		allowed += "prompt n size response_format "
		if p.Fields["n"] != nil {
			n.Quantity = number("n")
		}
		if p.Fields["response_format"] != nil && text("response_format") != "url" {
			return n, false
		}
		if p.Path == "/v1/images/edits" {
			n.Image, n.Mask = p.Files["image"], p.Files["mask"]
			if n.Image == "" {
				return n, false
			}
			n.CanvasMode = "img2img"
			if n.Mask != "" {
				n.CanvasMode = "edit"
			}
			if len(p.Files) > 1 && n.Mask == "" || len(p.Files) > 2 {
				return n, false
			}
		} else if len(p.Files) != 0 {
			return n, false
		}
	case "/v1/videos", generationJobs:
		allowed += "prompt seconds duration resolution "
		if p.Fields["duration"] != nil && p.Fields["seconds"] != nil {
			return n, false
		}
		n.Quantity = number("duration")
		if p.Fields["seconds"] != nil {
			n.Quantity = number("seconds")
		}
		if len(p.Files) > 0 {
			n.Image = p.Files["input_reference"]
			if n.Image == "" || len(p.Files) != 1 {
				return n, false
			}
			n.CanvasMode = "i2v"
		}
	case "/v1/chat/completions":
		allowed += "messages max_tokens "
		messages, _ := p.Fields["messages"].([]any)
		if len(messages) != 1 {
			return n, false
		}
		m, _ := messages[0].(map[string]any)
		if len(m) != 2 || m["role"] != "user" {
			return n, false
		}
		n.Prompt, _ = m["content"].(string)
		n.Quantity = number("max_tokens")
	case "/v1/audio/speech":
		allowed += "voice input response_format "
		if text("voice") == "" || p.Fields["response_format"] != nil && text("response_format") != "mp3" {
			return n, false
		}
		n.Prompt = text("input")
	case "/v1/audio/transcriptions":
		n.Audio = p.Files["file"]
		if n.Audio == "" || len(p.Files) != 1 {
			return n, false
		}
	default:
		return n, false
	}
	for k := range p.Fields {
		if strings.ContainsAny(k, " \t\r\n") || !strings.Contains(allowed, " "+k+" ") {
			return n, false
		}
	}
	return n, n.Quantity > 0
}

func compatPointRequest(c *gin.Context, p service.ProtocolInput, key string, submit bool) {
	n, ok := protocolNode(p)
	n.Code = c.GetHeader("X-Price-Code")
	n.Quote = c.GetHeader("X-Points-Quote")
	if !ok || n.Code == "" || c.GetHeader("X-Model-Service-Id") != "" || submit != (n.Quote != "") {
		protocolError(c, 400, "invalid_spec", "积分请求须匹配画布规格、报价和请求号")
		return
	}
	if !middleware.CompatKindAllowed(c, p.Kind) || !middleware.CompatModelAllowed(c, p.Name) || p.Kind == "video" && !middleware.CompatVideoAllowed(c, p.Name, p.Spec) {
		protocolError(c, 403, "model_forbidden", "此令牌无权使用模型或指定规格")
		return
	}
	if p.Kind == "audio" {
		p.Spec, _ = p.Fields["voice"].(string)
	}
	uid, token := c.GetInt("id"), c.GetInt("token_id")
	hash := model.CompatDigest(fmt.Sprintf("%d/%d/%s", uid, token, key))
	r := model.CompatRequest{UserID: uid, TokenID: token, RequestHash: hash, Digest: model.CompatDigest("points/" + p.Path + "/" + p.Digest + "/" + n.Code + "/" + n.Quote), Kind: p.Kind, Model: p.Name, Spec: p.Spec, Path: p.Path}
	n.Key = "r_" + model.CompatDigest(p.Path + p.Digest)[:48]
	input := model.CanvasRequest{RequestID: "rp_" + hash[:56], Mode: "points", Nodes: []model.CanvasTask{n}}
	quote, err := model.ReserveProtocolCanvas(c.Request.Context(), input, &r, p.Spec, submit)
	if err != nil {
		status := 400
		if errors.Is(err, model.ErrPointConflict) || errors.Is(err, model.ErrQuote) {
			status = 409
		}
		if errors.Is(err, model.ErrPointBalance) {
			status = 402
		}
		protocolError(c, status, "points_rejected", "积分不足、价格或规格无效，或请求号冲突")
		return
	}
	if !submit {
		c.JSON(200, gin.H{"success": true, "data": quote, "quote": quote.Offers[0].Quote, "points": quote.Total})
		return
	}
	sendPointTask(c, r)
}

func sendPointTask(c *gin.Context, r model.CompatRequest) {
	if !middleware.CompatPointsAllowed(c) {
		protocolError(c, 403, "points_forbidden", "无权查询积分任务")
		return
	}
	history, err := model.CanvasHistory(c.Request.Context(), r.UserID, 0, 0, "rp_"+r.RequestHash[:56])
	if err != nil || len(history) != 1 || len(history[0].Nodes) != 1 {
		protocolError(c, 503, "task_unavailable", "任务暂不可用")
		return
	}
	n := history[0].Nodes[0]
	result := gin.H{"id": r.PublicID(), "task_id": r.PublicID(), "status": n.Status, "model": r.Model, "frozen": n.Frozen, "settled": n.Settled, "returned": n.Returned, "status_url": "/v1/tasks/" + r.PublicID()}
	c.Header("Cache-Control", "private, no-store")
	if n.Status == "settled" {
		result["status"] = "succeeded"
		switch r.Kind {
		case "audio":
			b, err := model.CanvasAudio(c.Request.Context(), r.UserID, n.ID)
			if err != nil {
				protocolError(c, 503, "task_unavailable", "音频暂不可用")
				return
			}
			c.Data(200, "audio/mpeg", b)
			return
		case "image":
			data := []gin.H{}
			for _, link := range n.Results {
				data = append(data, gin.H{"url": link})
			}
			result["data"] = data
		case "video":
			if len(n.Results) > 0 {
				result["content"] = gin.H{"video_url": n.Results[0]}
			}
		case "asr", "text":
			if len(n.Results) > 0 {
				result["text"] = n.Results[0]
				if r.Kind == "text" {
					result["choices"] = []gin.H{{"index": 0, "message": gin.H{"role": "assistant", "content": n.Results[0]}}}
				}
			}
		}
	} else if n.Status == "refunded" {
		result["status"] = "failed"
	}
	status := 200
	if c.Request.Method == "POST" && n.Status != "settled" && n.Status != "refunded" {
		status = 202
	}
	c.JSON(status, result)
}
