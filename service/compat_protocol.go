package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// 兼容协议解析时限制各类用量，避免非法请求进入计费。
const (
	compatMaxImageN   = 128
	compatMaxDuration = 3600
	compatMaxTokens   = math.MaxInt32 / 2
)

// ProtocolInput 保留客户端模型、请求摘要和已解析的媒体。仅在选中单渠道后重写出站负载。
type ProtocolInput struct {
	CanvasLimits                                bool
	Path, Kind, Name, Spec, ContentType, Digest string
	Body                                        []byte
	Fields                                      map[string]any
	Files                                       map[string]string
	Images                                      []string
	Stream                                      bool
}

var errProtocol = errors.New("模型或请求参数无效")
var safeNativeID = regexp.MustCompile("^[a-zA-Z0-9_-][a-zA-Z0-9_.:-]{0,179}$")

// parseForm 按原文件摘要保证幂等。渠道转换时保留图片顺序，积分模式仍只接受单文件字段。
func (p *ProtocolInput) parseForm(boundary string, points, channel bool) error {
	reader := multipart.NewReader(bytes.NewReader(p.Body), boundary)
	p.Files = map[string]string{}
	hashes := []string{}
	for i := 0; ; i++ {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || i >= 96 {
			return errProtocol
		}
		key := part.FormName()
		if key == "" {
			return errProtocol
		}
		if part.FileName() != "" {
			if key != "file" && key != "image" && key != "image[]" && key != "mask" && key != "input_reference" {
				return errProtocol
			}
			b, e := io.ReadAll(part)
			if e != nil || len(b) == 0 {
				return errProtocol
			}
			hashes = append(hashes, fmt.Sprintf("%s:%x", key, sha256.Sum256(b)))
			if points || channel {
				typ := http.DetectContentType(b)
				if typ == "audio/wave" {
					typ = "audio/wav"
				}
				data := "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(b)
				if channel && p.Kind == "image" && (key == "image" || key == "image[]") {
					p.Images = append(p.Images, data)
					continue
				}
				if p.Files[key] != "" {
					return errProtocol
				}
				p.Files[key] = data
			}
			continue
		}
		if _, dup := p.Fields[key]; dup {
			return errProtocol
		}
		b, e := io.ReadAll(io.LimitReader(part, (1<<20)+1))
		if e != nil || len(b) > 1<<20 {
			return errProtocol
		}
		p.Fields[key] = string(b)
	}
	raw, _ := common.Marshal([]any{p.Fields, hashes})
	p.Digest = fmt.Sprintf("%x", sha256.Sum256(raw))
	return nil
}

// 校验显式数量及厂商嵌套规格，保持计数为整数，避免经 float64 舍入后再发往供应商。
func (p *ProtocolInput) validate(values map[string]any, depth int) error {
	if depth > 5 {
		return errProtocol
	}
	for key, v := range values {
		lower := strings.ToLower(key)
		limit := 0
		switch lower {
		case "model":
			if key != lower || depth != 0 {
				return errProtocol
			}
		case "n", "batch_size", "num_images":
			limit = compatMaxImageN
		case "seconds", "duration", "duration_seconds":
			if p.Kind == "video" {
				limit = compatMaxDuration
			}
		case "max_tokens", "max_output_tokens", "max_completion_tokens":
			limit = compatMaxTokens
		case "resolution", "size":
			if p.Kind == "video" || p.Kind == "image" {
				s, ok := v.(string)
				if !ok || len(s) > 64 || p.Spec != "" && p.Spec != s {
					return errProtocol
				}
				p.Spec = s
			}
		case "metadata", "parameters", "extra_body":
			if m, ok := v.(map[string]any); ok {
				if p.validate(m, depth+1) != nil {
					return errProtocol
				}
			} else if s, ok := v.(string); ok && strings.HasPrefix(strings.TrimSpace(s), "{") {
				var m map[string]any
				if common.UnmarshalUseNumber([]byte(s), &m) != nil || p.validate(m, depth+1) != nil {
					return errProtocol
				}
			} else if v != nil {
				return errProtocol
			}
		}
		if limit != 0 {
			n, e := strconv.ParseInt(fmt.Sprint(v), 10, 64)
			if e == nil && p.CanvasLimits && p.Kind == "video" && (lower == "seconds" || lower == "duration") && (n == 0 || n == -1) {
				continue
			}
			if e != nil || n < 1 || n > int64(limit) {
				return errProtocol
			}
		}
	}
	return nil
}

// ReadProtocol 解析受限路由及原始参数，按调用模式决定是否需要为协议转换读取表单文件。
func ReadProtocol(r *http.Request, path string, points, channel bool) (ProtocolInput, error) {
	p := ProtocolInput{CanvasLimits: channel, Path: path, ContentType: r.Header.Get("Content-Type"), Fields: map[string]any{}}
	switch {
	case strings.HasPrefix(path, "/v1/images/"):
		p.Kind = "image"
	case path == "/v1/audio/speech":
		p.Kind = "audio"
	case strings.HasPrefix(path, "/v1/audio/"):
		p.Kind = "asr"
	case path == "/v1/messages" || path == "/v1/chat/completions" || path == "/v1/responses":
		p.Kind = "text"
	default:
		p.Kind = "video"
	}
	var err error
	p.Body, err = io.ReadAll(r.Body)
	if err != nil {
		return p, err
	}
	typ, params, _ := mime.ParseMediaType(p.ContentType)
	switch typ {
	case "multipart/form-data":
		if p.Kind == "text" || p.Kind == "audio" || params["boundary"] == "" || p.parseForm(params["boundary"], points, channel) != nil {
			return p, errProtocol
		}
		// 受管视频会把表单转换为可逐项校验的方舟 JSON。原样转发的表单仍禁止携带素材引用。
		if (!channel || p.Kind != "video") && bytes.Contains(p.Body, []byte("asset://")) {
			return p, errProtocol
		}
	case "application/json", "":
		p.ContentType = "application/json"
		if !common.ValidJSON(p.Body) || common.UnmarshalUseNumber(p.Body, &p.Fields) != nil {
			return p, errProtocol
		}
		p.Body, err = common.Marshal(p.Fields)
		if err != nil {
			return p, errProtocol
		}
		p.Digest = fmt.Sprintf("%x", sha256.Sum256(p.Body))
	default:
		return p, errProtocol
	}
	p.Name, _ = p.Fields["model"].(string)
	p.Stream, _ = p.Fields["stream"].(bool)
	if strings.TrimSpace(p.Name) != p.Name || len(p.Name) > 255 || p.Name == "" && !strings.HasSuffix(path, "/remix") || p.validate(p.Fields, 0) != nil {
		return p, errProtocol
	}
	if p.Stream && p.Kind != "text" {
		return p, errProtocol
	}
	return p, nil
}

// RewriteVideoID 使用不可跨用户查询的本地任务号。上游 ID 仅用于调用已绑定的固定路径。
func RewriteVideoID(raw []byte, public, expected string) ([]byte, string, error) {
	var data map[string]any
	if !common.ValidJSON(raw) || common.UnmarshalUseNumber(raw, &data) != nil || data == nil {
		return nil, "", errProtocol
	}
	id := ""
	for _, key := range []string{"", "data", "output"} {
		m := data
		if key != "" {
			m, _ = data[key].(map[string]any)
		}
		for _, field := range []string{"task_id", "id"} {
			if m[field] == nil {
				continue
			}
			v := fmt.Sprint(m[field])
			if !safeNativeID.MatchString(v) || id != "" && v != id || expected != "" && v != expected {
				return nil, "", errProtocol
			}
			id = v
			m[field] = public
		}
	}
	if id == "" {
		return nil, "", errProtocol
	}
	out, e := common.Marshal(data)
	return out, id, e
}

// TerminalVideoResult 仅在上游返回匹配的任务号和明确终态后保存结果，排队、超时与未知值继续查询。
func TerminalVideoResult(body []byte) bool {
	var v struct {
		Status string
		Data   struct{ Status string }
		Output struct {
			Status string `json:"task_status"`
		}
	}
	if common.Unmarshal(body, &v) != nil {
		return false
	}
	status := v.Output.Status
	if status == "" {
		status = v.Data.Status
	}
	if status == "" {
		status = v.Status
	}
	switch strings.ToLower(status) {
	case "completed", "succeeded", "success", "failed", "cancelled", "canceled":
		return true
	}
	return false
}
