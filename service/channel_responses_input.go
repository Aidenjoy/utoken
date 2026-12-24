package service

import (
	"encoding/json"
	"strings"
)

// useChannelResponsesInput 将画布无状态 Responses 输入转换为单次 Chat 请求，保留原请求摘要和模型名。
func (p *ProtocolInput) useChannelResponsesInput() error {
	// 步骤1。只转换能用 Chat 表达的参数，禁止工具、后台任务和其他有状态操作。
	chat := make(map[string]any)
	var messages []map[string]any
	for key, value := range p.Fields {
		switch key {
		case "model", "input":
		case "instructions":
			text, ok := value.(string)
			if !ok {
				return errProtocol
			}
			if strings.TrimSpace(text) != "" {
				messages = append(messages, map[string]any{"role": "system", "content": text})
			}
		case "store":
			if value != false {
				return errProtocol
			}
			chat[key] = false
		case "stream":
			stream, ok := value.(bool)
			if !ok {
				return errProtocol
			}
			chat[key] = stream
			if stream {
				chat["stream_options"] = map[string]any{"include_usage": true}
			}
		case "max_output_tokens":
			// ReadProtocol 已用 compatMaxTokens 校验正整数上界，计费时再按渠道限额检查。
			if _, ok := value.(json.Number); !ok {
				return errProtocol
			}
			chat["max_tokens"] = value
		case "temperature", "top_p":
			n, _ := value.(json.Number)
			v, err := n.Float64()
			if err != nil || v < 0 || v > 2 || key == "top_p" && v > 1 {
				return errProtocol
			}
			chat[key] = value
		case "reasoning":
			reasoning, _ := value.(map[string]any)
			effort, _ := reasoning["effort"].(string)
			if strings.TrimSpace(effort) == "" || len(reasoning) > 2 || len(reasoning) == 2 && reasoning["summary"] != "auto" {
				return errProtocol
			}
			chat["reasoning_effort"] = effort
		default:
			return errProtocol
		}
	}

	// 步骤2。单条提示词作为用户消息，多轮输入保留原角色和素材顺序。
	switch input := p.Fields["input"].(type) {
	case string:
		if strings.TrimSpace(input) == "" {
			return errProtocol
		}
		messages = append(messages, map[string]any{"role": "user", "content": input})
	case []any:
		if len(input) == 0 {
			return errProtocol
		}
		for _, item := range input {
			message, _ := item.(map[string]any)
			if len(message) > 3 || len(message) == 3 && message["type"] != "message" {
				return errProtocol
			}
			switch message["role"] {
			case "user", "system", "assistant", "developer":
			default:
				return errProtocol
			}
			content, err := channelResponseContent(message["content"])
			if err != nil {
				return err
			}
			messages = append(messages, map[string]any{"role": message["role"], "content": content})
		}
	default:
		return errProtocol
	}
	chat["messages"] = messages
	p.Fields = chat
	return nil
}

// channelResponseContent 将单条 Responses 消息转换为 Chat 字符串或有序多模态内容，不允许引用共享账号的素材。
func channelResponseContent(value any) (any, error) {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return text, nil
	}
	parts, _ := value.([]any)
	if len(parts) == 0 {
		return nil, errProtocol
	}
	content := make([]map[string]any, 0, len(parts))
	for _, raw := range parts {
		part, _ := raw.(map[string]any)
		if len(part) != 2 {
			return nil, errProtocol
		}
		kind, _ := part["type"].(string)
		switch kind {
		case "input_text", "output_text":
			text, ok := part["text"].(string)
			if !ok {
				return nil, errProtocol
			}
			if strings.TrimSpace(text) != "" {
				content = append(content, map[string]any{"type": "text", "text": text})
			}
		case "input_image", "input_video":
			media := strings.TrimPrefix(kind, "input_")
			key := media + "_url"
			ref, _ := part[key].(string)
			if !channelMediaURL(ref, media, false) {
				return nil, errProtocol
			}
			content = append(content, map[string]any{"type": key, key: map[string]string{"url": ref}})
		default:
			return nil, errProtocol
		}
	}
	if len(content) == 0 {
		return nil, errProtocol
	}
	return content, nil
}
