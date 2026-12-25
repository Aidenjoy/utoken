package service

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// ChannelVideoPath 供导演和兼容接口共用，查询只能在该路径后附加已保存的上游任务号。
const ChannelVideoPath = "/api/v3/contents/generations/tasks"

const maxChannelVideoContent = 16

// ChannelVideoRequest 是单渠道支持的文生、首尾帧和多模态参考视频参数。
type ChannelVideoRequest struct {
	canvasLimits                                                        bool
	Model, Prompt, FirstFrameURL, LastFrameURL, AspectRatio, Resolution string
	Duration                                                            int
	ReferenceImages, ReferenceVideos, ReferenceAudio                    []string
	GenerateAudio, Watermark                                            *bool
}

// NormalizeSpec 在登记视频任务和提交请求时统一设置默认规格并拒绝不支持的时长、分辨率。
func (r *ChannelVideoRequest) NormalizeSpec() error {
	if r.Duration == 0 || r.canvasLimits && r.Duration == -1 {
		r.Duration = 5
	}
	if r.Resolution == "" {
		r.Resolution = "720p"
	}
	if !r.canvasLimits && (r.Duration < 4 || r.Duration > 15 || r.Resolution == "4k" || r.Resolution == "4k-hdr") {
		return errProtocol
	}
	if r.Duration < 1 || r.Duration > compatMaxDuration ||
		r.Resolution != "480p" && r.Resolution != "720p" && r.Resolution != "1080p" && r.Resolution != "4k" && r.Resolution != "4k-hdr" {
		return errProtocol
	}
	return nil
}

// Payload 将创作请求转换为方舟原生协议。asset:// 引用在出站前仍需由调用方按用户和凭证解析。
func (r ChannelVideoRequest) Payload() (map[string]any, error) {
	// 步骤1：统一空值和规格。首尾帧跟随原图比例，参考模式按输入顺序编号。
	if r.Model == "" || r.NormalizeSpec() != nil {
		return nil, errProtocol
	}
	if r.LastFrameURL != "" && (r.FirstFrameURL == "" || len(r.ReferenceImages) != 0) {
		return nil, errProtocol
	}
	if r.FirstFrameURL != "" && r.LastFrameURL == "" && len(r.ReferenceImages)+len(r.ReferenceVideos)+len(r.ReferenceAudio) > 0 {
		r.ReferenceImages = append([]string{r.FirstFrameURL}, r.ReferenceImages...)
		r.FirstFrameURL = ""
	}
	if r.FirstFrameURL != "" {
		r.AspectRatio = "adaptive"
	}
	switch r.AspectRatio {
	case "", "adaptive", "16:9", "9:16", "1:1", "4:3", "3:4", "21:9":
	default:
		return nil, errProtocol
	}
	if len(r.ReferenceImages) > 9 || len(r.ReferenceVideos) > 3 || len(r.ReferenceAudio) > 3 ||
		r.FirstFrameURL == "" && len(r.ReferenceImages)+len(r.ReferenceVideos) == 0 && (len(r.ReferenceAudio) != 0 || strings.TrimSpace(r.Prompt) == "") {
		return nil, errProtocol
	}
	// 步骤2：只接受完整媒体引用，不允许把他人任务编号、回调地址或额外字段带入共享账号。
	content := make([]map[string]any, 0, 4)
	if strings.TrimSpace(r.Prompt) != "" {
		content = append(content, map[string]any{"type": "text", "text": r.Prompt})
	}
	for _, group := range []struct {
		kind, role string
		values     []string
	}{
		{"image_url", "first_frame", []string{r.FirstFrameURL}},
		{"image_url", "last_frame", []string{r.LastFrameURL}},
		{"image_url", "reference_image", r.ReferenceImages},
		{"video_url", "reference_video", r.ReferenceVideos},
		{"audio_url", "reference_audio", r.ReferenceAudio},
	} {
		for _, value := range group.values {
			if value == "" && (group.role == "first_frame" || group.role == "last_frame") {
				continue
			}
			if !channelMediaURL(value, strings.TrimSuffix(group.kind, "_url"), true) {
				return nil, errProtocol
			}
			content = append(content, map[string]any{"type": group.kind, "role": group.role, group.kind: map[string]string{"url": value}})
		}
	}
	body := map[string]any{"model": r.Model, "content": content, "duration": r.Duration, "resolution": r.Resolution}
	if r.AspectRatio != "" {
		body["ratio"] = r.AspectRatio
	}
	if r.Watermark != nil {
		body["watermark"] = *r.Watermark
	}
	if r.GenerateAudio != nil {
		body["generate_audio"] = *r.GenerateAudio
	}
	return body, nil
}

// channelMediaURL 校验媒体地址。仅在后续会校验归属时接收完整素材编号。
func channelMediaURL(value, kind string, allowAsset bool) bool {
	if id, ok := strings.CutPrefix(value, "asset://"); ok {
		return allowAsset && len(id) <= 191 && upstreamAssetID.MatchString(id)
	}
	if strings.HasPrefix(value, "data:"+kind+"/") {
		_, data, ok := strings.Cut(value, ";base64,")
		return ok && data != ""
	}
	u, err := url.Parse(value)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil
}

// channelReferences 兼容单条 URL 和有序列表。拒绝空值、嵌套对象及不合法的媒体类型。
func channelReferences(value any, kind string, allowAsset bool) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		items = []any{value}
	}
	if len(items) == 0 {
		return nil, errProtocol
	}
	refs := make([]string, 0, len(items))
	for _, item := range items {
		ref, ok := item.(string)
		if !ok || !channelMediaURL(ref, kind, allowAsset) {
			return nil, errProtocol
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

// ResolveChannelImages 只在参考图字段解析本人的源素材，渠道图片接口不接收共享账号下的素材编号。
func ResolveChannelImages(userID int, input any) ([]string, error) {
	refs, err := channelReferences(input, "image", true)
	if err != nil {
		return nil, err
	}
	for i, ref := range refs {
		id, local := strings.CutPrefix(ref, "asset://")
		if !local {
			continue
		}
		if !IsCreativeSourceRef(id) {
			return nil, errProtocol
		}
		source, err := LoadCreativeSourceRef(id, userID)
		if err != nil || !channelMediaURL(source.SourceURL, "image", false) {
			return nil, errProtocol
		}
		refs[i] = source.SourceURL
	}
	return refs, nil
}

// UseChannel 把通过令牌校验的请求转换为渠道出站协议。保留本地模型名、摘要及任务归属。
func (p *ProtocolInput) UseChannel(model string) error {
	var err error
	if p.Kind != "video" && channelAccountReference(p.Fields) {
		return errProtocol
	}
	switch p.Path {
	case "/v1/responses":
		// 渠道目录只保证 Chat 能力，派发前完成协议转换，避免先发 Responses 再重试。
		if err := p.useChannelResponsesInput(); err != nil {
			return err
		}
		p.Path = "/v1/chat/completions"
	case "/v1/chat/completions":
		messages, _ := p.Fields["messages"].([]any)
		if len(messages) == 0 || p.Fields["store"] != nil && p.Fields["store"] != false {
			return errProtocol
		}
	case "/v1/images/generations", "/v1/images/edits":
		if len(p.Files) != 0 || p.Fields["mask"] != nil {
			return errProtocol
		}
		images := p.Images
		for _, ref := range images {
			if !channelMediaURL(ref, "image", false) {
				return errProtocol
			}
		}
		for _, key := range []string{"image", "images", "image[]"} {
			if value, exists := p.Fields[key]; exists {
				if len(images) != 0 {
					return errProtocol
				}
				images, err = channelReferences(value, "image", false)
				if err != nil {
					return err
				}
				delete(p.Fields, key)
			}
		}
		if len(images) == 0 && p.Path == "/v1/images/edits" {
			return errProtocol
		}
		if len(images) == 1 {
			p.Fields["image"] = images[0]
		} else if len(images) > 1 {
			p.Fields["image"] = images
		}
		if n, ok := p.Fields["n"].(string); ok {
			count, err := strconv.Atoi(n)
			if err != nil || count < 1 || count > compatMaxImageN {
				return errProtocol
			}
			p.Fields["n"] = count
		}
		p.Path = "/v1/images/generations"
	case ChannelVideoPath, "/v1/videos", "/v1/video/generations":
		p.Fields, err = p.channelVideo(model)
		if err != nil {
			return err
		}
		p.Path = ChannelVideoPath
		p.Spec, _ = p.Fields["resolution"].(string)
	default:
		return errProtocol
	}
	p.Fields["model"] = model
	p.ContentType = "application/json"
	p.Body, err = common.Marshal(p.Fields)
	return err
}

// channelAccountReference 阻止语言和图片请求借共享账号读取服务端文件、先前响应或其他任务。
func channelAccountReference(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			switch strings.ToLower(key) {
			case "file_id", "asset_id", "task_id", "previous_response_id", "thread_id", "conversation", "callback_url",
				"authorization", "api_key", "base_url":
				return true
			}
			if channelAccountReference(item) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if channelAccountReference(item) {
				return true
			}
		}
	case string:
		v = strings.TrimSpace(v)
		return len(v) >= len("asset://") && strings.EqualFold(v[:len("asset://")], "asset://")
	}
	return false
}

// channelVideo 兼容统一视频 metadata 和 OpenAI 视频表单。只转换能在方舟表达的字段。
func (p ProtocolInput) channelVideo(model string) (map[string]any, error) {
	// 步骤1：合并规格时拒绝重名字段，防止多层参数覆盖已校验的模型、分辨率或素材。
	fields := p.Fields
	if metadata, exists := fields["metadata"]; exists {
		if p.Path == ChannelVideoPath {
			return nil, errProtocol
		}
		extra, _ := metadata.(map[string]any)
		if raw, ok := metadata.(string); ok {
			if !common.ValidJSON([]byte(raw)) || common.UnmarshalUseNumber([]byte(raw), &extra) != nil {
				return nil, errProtocol
			}
		}
		if extra == nil {
			return nil, errProtocol
		}
		for key, value := range extra {
			if _, exists := fields[key]; exists {
				return nil, errProtocol
			}
			fields[key] = value
		}
		delete(fields, "metadata")
	}
	for key, value := range p.Files {
		if key != "input_reference" || fields[key] != nil {
			return nil, errProtocol
		}
		fields[key] = value
	}
	// 步骤2：只保留一条请求的一组数量和媒体。禁止共享账号下的草稿 ID 或回调地址。
	req := ChannelVideoRequest{Model: model, canvasLimits: p.CanvasLimits}
	var durationSet bool
	var images []string
	var mode string
	for key, value := range fields {
		s, isText := value.(string)
		var err error
		switch key {
		case "model", "content":
		case "prompt", "ratio", "mode", "resolution", "size":
			if !isText || s == "" {
				return nil, errProtocol
			}
			switch key {
			case "prompt":
				req.Prompt = s
			case "ratio":
				req.AspectRatio = s
			case "mode":
				mode = s
			default:
				if p.CanvasLimits && req.Resolution != "" {
					return nil, errProtocol
				}
				req.Resolution = s
			}
		case "n":
			if fmt.Sprint(value) != "1" {
				return nil, errProtocol
			}
		case "duration", "seconds":
			// 画布允许显式传 0 表示使用默认时长，不能用字段值判重。
			if durationSet {
				return nil, errProtocol
			}
			durationSet = true
			req.Duration, err = strconv.Atoi(fmt.Sprint(value))
			if req.Duration < -1 || !p.CanvasLimits && req.Duration < 1 {
				return nil, errProtocol
			}
		case "generate_audio", "watermark":
			flag, e := strconv.ParseBool(fmt.Sprint(value))
			if e != nil {
				return nil, errProtocol
			}
			if key == "watermark" {
				req.Watermark = &flag
			} else {
				req.GenerateAudio = &flag
			}
		case "images", "image", "input_reference":
			if images != nil {
				return nil, errProtocol
			}
			images, err = channelReferences(value, "image", true)
		case "video_urls":
			req.ReferenceVideos, err = channelReferences(value, "video", true)
		case "audio_urls":
			req.ReferenceAudio, err = channelReferences(value, "audio", true)
		default:
			return nil, errProtocol
		}
		if err != nil {
			return nil, err
		}
	}
	// 步骤3：OpenAI 用宽高表达分辨率与方向，只转换对应的标准档位。
	if p.Path == "/v1/videos" && strings.Contains(req.Resolution, "x") {
		var ratio string
		switch req.Resolution {
		case "1280x720":
			req.Resolution, ratio = "720p", "16:9"
		case "720x1280":
			req.Resolution, ratio = "720p", "9:16"
		case "1920x1080":
			req.Resolution, ratio = "1080p", "16:9"
		case "1080x1920":
			req.Resolution, ratio = "1080p", "9:16"
		default:
			return nil, errProtocol
		}
		if req.AspectRatio != "" && req.AspectRatio != ratio {
			return nil, errProtocol
		}
		req.AspectRatio = ratio
	}
	// 步骤4：原生请求按角色核验，统一视频根据明确的模式区分首帧、首尾帧和参考图。
	if content, exists := fields["content"]; exists || p.Path == ChannelVideoPath {
		if mode != "" || req.Prompt != "" || len(images)+len(req.ReferenceVideos)+len(req.ReferenceAudio) != 0 {
			return nil, errProtocol
		}
		if err := req.readContent(content); err != nil {
			return nil, err
		}
	} else {
		refs := len(req.ReferenceVideos)+len(req.ReferenceAudio) > 0
		switch {
		case mode == "first_last_frame" && len(images) == 2:
			req.FirstFrameURL, req.LastFrameURL = images[0], images[1]
		case (mode == "" || mode == "first_frame") && len(images) == 1 && !refs:
			req.FirstFrameURL = images[0]
		case (mode == "reference" || mode == "") && (refs || len(images) > 0):
			req.ReferenceImages = images
		case (mode == "text_to_video" || mode == "") && len(images) == 0 && !refs:
		default:
			return nil, errProtocol
		}
	}
	return req.Payload()
}

// readContent 从原生 content 提取受支持的媒体角色，拒绝混淆首帧和参考图的请求。
func (r *ChannelVideoRequest) readContent(content any) error {
	items, ok := content.([]any)
	if !ok || len(items) == 0 || len(items) > maxChannelVideoContent {
		return errProtocol
	}
	for _, item := range items {
		part, _ := item.(map[string]any)
		kind, _ := part["type"].(string)
		if kind == "text" {
			text, _ := part["text"].(string)
			if len(part) != 2 || r.Prompt != "" || strings.TrimSpace(text) == "" {
				return errProtocol
			}
			r.Prompt = text
			continue
		}
		media, _ := part[kind].(map[string]any)
		ref, _ := media["url"].(string)
		role, explicit := part["role"].(string)
		if len(media) != 1 || ref == "" || len(part) != 3 && explicit || len(part) != 2 && !explicit {
			return errProtocol
		}
		switch {
		case kind == "image_url" && (role == "first_frame" || !explicit) && r.FirstFrameURL == "":
			r.FirstFrameURL = ref
		case kind == "image_url" && role == "last_frame" && r.LastFrameURL == "":
			r.LastFrameURL = ref
		case kind == "image_url" && role == "reference_image":
			r.ReferenceImages = append(r.ReferenceImages, ref)
		case kind == "video_url" && role == "reference_video":
			r.ReferenceVideos = append(r.ReferenceVideos, ref)
		case kind == "audio_url" && role == "reference_audio":
			r.ReferenceAudio = append(r.ReferenceAudio, ref)
		default:
			return errProtocol
		}
	}
	if r.FirstFrameURL != "" && (len(r.ReferenceImages) > 0 || r.LastFrameURL == "" && len(r.ReferenceVideos)+len(r.ReferenceAudio) > 0) {
		return errProtocol
	}
	return nil
}
