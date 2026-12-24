package service

import (
	"bytes"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// ChannelResponses 把同一次 Chat 调用的正文和推理摘要还原为画布 Responses 协议。
// 只暴露本地任务号和模型名，计费仍由调用方读取转换前的 Chat 用量。
type ChannelResponses struct {
	TaskID, Model string
	Created       int64
	output        []*responseOutput
	usage         map[string]any
	incomplete    string
	sequence      int
	size          int
	done          bool
}

// responseOutput 按首个增量出现的顺序保留输出项，确保所有事件与最终 JSON 使用同一索引。
type responseOutput struct {
	id, kind string
	text     strings.Builder
}

// channelChatText 仅接收渠道的单条文本回复，不回传上游附带的任务标识、链接或其他字段。
type channelChatText struct {
	Content          string `json:"content"`
	ReasoningContent string `json:"reasoning_content"`
	Reasoning        string `json:"reasoning"`
}

// readChat 从完整回复或一帧 Chat 数据取出正文，保留独立用量帧和截断原因。
func (r *ChannelResponses) readChat(raw []byte, stream bool) (channelChatText, error) {
	var packet struct {
		Error   any `json:"error"`
		Choices []struct {
			Message      *channelChatText `json:"message"`
			Delta        *channelChatText `json:"delta"`
			FinishReason string           `json:"finish_reason"`
		} `json:"choices"`
		Usage *struct {
			canvasTokens
			Details *struct {
				Reasoning int64 `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
		} `json:"usage"`
	}
	if common.Unmarshal(raw, &packet) != nil || packet.Error != nil || len(packet.Choices) > 1 {
		return channelChatText{}, errProtocol
	}
	if u := packet.Usage; u != nil {
		input, output, details := u.Prompt, u.Completion, u.PromptDetails
		if input == nil && output == nil {
			input, output, details = u.Input, u.Output, u.InputDetails
		}
		r.usage = map[string]any{"input_tokens": input, "output_tokens": output, "total_tokens": u.Total}
		if details != nil {
			r.usage["input_tokens_details"] = map[string]any{"cached_tokens": details.Read}
		}
		if u.Details != nil {
			r.usage["output_tokens_details"] = map[string]any{"reasoning_tokens": u.Details.Reasoning}
		}
	}
	if len(packet.Choices) == 0 {
		if stream && packet.Usage != nil {
			return channelChatText{}, nil
		}
		return channelChatText{}, errProtocol
	}
	choice := packet.Choices[0]
	switch choice.FinishReason {
	case "", "stop":
	case "length":
		r.incomplete = "max_output_tokens"
	case "content_filter":
		r.incomplete = "content_filter"
	default:
		return channelChatText{}, errProtocol
	}
	text := choice.Message
	if stream {
		text = choice.Delta
		if text == nil && choice.FinishReason != "" {
			return channelChatText{}, nil
		}
	}
	if text == nil {
		return channelChatText{}, errProtocol
	}
	if text.ReasoningContent == "" {
		text.ReasoningContent = text.Reasoning
	}
	return *text, nil
}

// item 返回同一输出项的开始或终态结构。摘要和助手正文分开，避免画布重复拼接。
func (o *responseOutput) item(status string) map[string]any {
	item := map[string]any{"id": o.id, "type": o.kind, "status": status}
	parts := []map[string]any{}
	if o.kind == "message" {
		if status != "in_progress" {
			parts = append(parts, map[string]any{"type": "output_text", "text": o.text.String(), "annotations": []string{}})
		}
		item["role"], item["content"] = "assistant", parts
	} else {
		if status != "in_progress" {
			parts = append(parts, map[string]any{"type": "summary_text", "text": o.text.String()})
		}
		item["summary"] = parts
	}
	return item
}

// response 生成普通结果或 SSE 的响应快照，截断时保留已生成的文本和原始终止语义。
func (r *ChannelResponses) response(status string) map[string]any {
	output := make([]map[string]any, 0, len(r.output))
	for _, item := range r.output {
		output = append(output, item.item(status))
	}
	body := map[string]any{"id": "resp_" + r.TaskID, "object": "response", "created_at": r.Created,
		"model": r.Model, "status": status, "output": output}
	if status == "incomplete" {
		body["incomplete_details"] = map[string]string{"reason": r.incomplete}
	}
	if status != "in_progress" && r.usage != nil {
		body["usage"] = r.usage
	}
	return body
}

// Convert 处理一条原始 Chat SSE 行或完整 JSON。流式终态待上游正常关闭后单独交付。
func (r *ChannelResponses) Convert(raw []byte, stream bool) ([]byte, error) {
	// 步骤1。忽略心跳和 SSE 分隔行，避免将上游协议字段写入正文。
	if stream {
		data, ok := bytes.CutPrefix(raw, []byte("data:"))
		if !ok {
			return nil, nil
		}
		raw = bytes.TrimSpace(data)
	}
	if r.done {
		return nil, errProtocol
	}
	if stream && bytes.Equal(raw, []byte("[DONE]")) {
		r.done = true
		return nil, nil
	}
	var events []map[string]any
	text, err := r.readChat(raw, stream)
	if err != nil {
		return nil, err
	}
	if stream && r.sequence == 0 {
		events = append(events, map[string]any{"type": "response.created", "response": r.response("in_progress")})
	}
	// 步骤2。每类文本只建一个输出项。限制累计大小，防止无限增量占满内存。
	r.size += len(text.Content) + len(text.ReasoningContent)
	if r.size > 32<<20 {
		return nil, errProtocol
	}
	for _, part := range []struct{ kind, prefix, delta, event, index string }{
		{"reasoning", "rs_", text.ReasoningContent, "response.reasoning_summary_text.delta", "summary_index"},
		{"message", "msg_", text.Content, "response.output_text.delta", "content_index"},
	} {
		if part.delta == "" {
			continue
		}
		i := 0
		for i < len(r.output) && r.output[i].kind != part.kind {
			i++
		}
		if i == len(r.output) {
			item := &responseOutput{id: part.prefix + r.TaskID, kind: part.kind}
			r.output = append(r.output, item)
			if stream {
				events = append(events, map[string]any{"type": "response.output_item.added", "output_index": i, "item": item.item("in_progress")}, item.partEvent(i, "added"))
			}
		}
		r.output[i].text.WriteString(part.delta)
		if stream {
			events = append(events, map[string]any{"type": part.event, "output_index": i, "item_id": r.output[i].id, part.index: 0, "delta": part.delta})
		}
	}
	if stream {
		return r.encodeEvents(events)
	}
	return r.finalResult(false)
}

// partEvent 在增量前创建对应的内容项，结束时填入完整正文或摘要。
func (o *responseOutput) partEvent(index int, phase string) map[string]any {
	text := ""
	if phase == "done" {
		text = o.text.String()
	}
	event := map[string]any{"output_index": index, "item_id": o.id}
	if o.kind == "message" {
		event["type"], event["content_index"] = "response.content_part."+phase, 0
		event["part"] = map[string]any{"type": "output_text", "text": text, "annotations": []string{}}
	} else {
		event["type"], event["summary_index"] = "response.reasoning_summary_part."+phase, 0
		event["part"] = map[string]any{"type": "summary_text", "text": text}
	}
	return event
}

// FinishStream 只在上游正常结束且已收到 [DONE] 时生成终态，禁止把断流或重复终态当成成功。
func (r *ChannelResponses) FinishStream() ([]byte, error) {
	if !r.done {
		return nil, errProtocol
	}
	return r.finalResult(true)
}

// finalResult 普通结果和流式完成事件复用同一响应结构，保留最后一帧用量。
func (r *ChannelResponses) finalResult(stream bool) ([]byte, error) {
	status := "completed"
	if r.incomplete != "" {
		status = "incomplete"
	} else if len(r.output) == 0 {
		return nil, errProtocol
	}
	body := r.response(status)
	if !stream {
		return common.Marshal(body)
	}
	var events []map[string]any
	for i, item := range r.output {
		event := map[string]any{"output_index": i, "item_id": item.id, "text": item.text.String()}
		if item.kind == "message" {
			event["type"], event["content_index"] = "response.output_text.done", 0
		} else {
			event["type"], event["summary_index"] = "response.reasoning_summary_text.done", 0
		}
		events = append(events, event, item.partEvent(i, "done"), map[string]any{"type": "response.output_item.done", "output_index": i, "item": item.item(status)})
	}
	events = append(events, map[string]any{"type": "response." + status, "response": body})
	return r.encodeEvents(events)
}

// encodeEvents 将一批事件按顺序写为 SSE，每个增量可立即转发给客户端。
func (r *ChannelResponses) encodeEvents(events []map[string]any) ([]byte, error) {
	var buf bytes.Buffer
	for _, event := range events {
		event["sequence_number"] = r.sequence
		r.sequence++
		data, err := common.Marshal(event)
		if err != nil {
			return nil, err
		}
		buf.WriteString("event: " + event["type"].(string) + "\ndata: ")
		buf.Write(data)
		buf.WriteString("\n\n")
	}
	return buf.Bytes(), nil
}
