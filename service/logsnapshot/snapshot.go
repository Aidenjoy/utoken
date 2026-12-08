// Package logsnapshot 生成使用日志的请求/返回体落库快照：只处理副本，绝不修改
// 实际转发/计费所用的原始字节。策略分三层：
//  1. 二进制剥离：base64 媒体整体替换为「类型 + 估算字节数」占位说明，不保留内容；
//  2. 结构化截断：仍超限时保留系统提示词与消息数组首尾若干条（条数可配置），
//     超长文本字段按字段上限截断，并写入 _snapshot_truncated 元信息（原始字节数、
//     省略条数），后台据此展示「已截断」标记；
//  3. 字节兜底：非 JSON（如 SSE 流）或结构化截断后仍超限时，按首尾字节保留并追加
//     文本截断标记。PrepareJSON 面向 JSON 列（tasks.request_data），兜底也保证
//     输出合法 JSON。
package logsnapshot

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const (
	// maxFieldBytes 单个字符串字段的保留上限：超长 prompt/输出文本只留开头，
	// 避免单条消息就把快照撑超限。
	maxFieldBytes = 16 << 10
	// metaKey 结构化截断写入顶层对象的元信息键，前端据此展示「已截断」徽标。
	metaKey = "_snapshot_truncated"
	// maxTrimDepth 递归修剪的深度保护，防止病态嵌套耗尽栈。
	maxTrimDepth = 32
)

// messageArrayKeys 各协议的消息数组字段：OpenAI/Claude messages、Gemini contents、
// Responses API input。系统提示词（system/developer 角色或 system_instruction
// 字段）不在裁剪范围内，始终保留。
var messageArrayKeys = []string{"messages", "contents", "input"}

// truncMeta 落库快照的截断元信息。
type truncMeta struct {
	OriginalBytes   int    `json:"original_bytes"`
	OmittedMessages int    `json:"omitted_messages,omitempty"`
	Strategy        string `json:"strategy"`
}

// Prepare 返回 raw 的落库快照副本（log_bodies 大文本列用）：二进制剥离 + 超限
// 结构化截断 + 字节兜底。输出可能不是合法 JSON（SSE 流、字节兜底），仅供查错展示。
// 入参不会被修改。
func Prepare(raw []byte) []byte {
	if len(raw) == 0 {
		return raw
	}
	limit := operation_setting.GetLogSnapshotMaxBytes()
	redacted := logger.RedactBinary(raw)
	if len(redacted) <= limit {
		return redacted
	}
	if shrunk, ok := shrinkJSON(redacted, len(raw), limit); ok {
		return shrunk
	}
	return truncateBytes(redacted, len(raw), limit)
}

// PrepareJSON 返回 raw 的落库快照副本，保证输出是合法 JSON（tasks.request_data
// 等 JSON 列用）：无法结构化截断时退化为「元信息 + 原文开头预览」对象。
// limit <= 0 时使用全局快照上限。入参不会被修改。
func PrepareJSON(raw []byte, limit int) []byte {
	if len(raw) == 0 {
		return nil
	}
	if limit <= 0 {
		limit = operation_setting.GetLogSnapshotMaxBytes()
	}
	redacted := logger.RedactBinary(raw)
	var probe json.RawMessage
	if len(redacted) <= limit && common.Unmarshal(redacted, &probe) == nil {
		return redacted
	}
	if shrunk, ok := shrinkJSON(redacted, len(raw), limit); ok {
		return shrunk
	}
	previewBytes := limit / 2
	if previewBytes > len(redacted) {
		previewBytes = len(redacted)
	}
	out, err := common.Marshal(map[string]any{
		metaKey:   truncMeta{OriginalBytes: len(raw), Strategy: "preview"},
		"preview": string(redacted[:previewBytes]),
	})
	if err != nil {
		return nil
	}
	return out
}

// shrinkJSON 对 JSON 对象做结构化截断：消息数组保留系统提示词 + 首尾条数、
// 超长字符串字段截断，并写入截断元信息。结果仍超限或解析失败时 ok 为 false。
func shrinkJSON(redacted []byte, originalBytes, limit int) ([]byte, bool) {
	var obj map[string]json.RawMessage
	if err := common.Unmarshal(redacted, &obj); err != nil || obj == nil {
		return nil, false
	}
	head := operation_setting.GetLogSnapshotHeadMessages()
	tail := operation_setting.GetLogSnapshotTailMessages()
	omitted := 0
	for _, key := range messageArrayKeys {
		rawArr, ok := obj[key]
		if !ok {
			continue
		}
		var elems []json.RawMessage
		if err := common.Unmarshal(rawArr, &elems); err != nil {
			continue
		}
		trimmed, n := trimMessageArray(elems, head, tail)
		if n == 0 {
			continue
		}
		omitted += n
		b, err := common.Marshal(trimmed)
		if err != nil {
			continue
		}
		obj[key] = b
	}
	for k, v := range obj {
		obj[k] = trimFieldStrings(v, maxFieldBytes, 0)
	}
	metaRaw, err := common.Marshal(truncMeta{
		OriginalBytes:   originalBytes,
		OmittedMessages: omitted,
		Strategy:        "head_tail_messages",
	})
	if err != nil {
		return nil, false
	}
	obj[metaKey] = metaRaw
	out, err := common.Marshal(obj)
	if err != nil || len(out) > limit {
		return nil, false
	}
	return out, true
}

// trimMessageArray 保留系统提示词（system/developer 角色）与首 head/尾 tail 条
// 普通消息，中间省略段用单个占位对象说明省略条数。返回新数组与省略条数
// （无需裁剪时返回原数组与 0）。
func trimMessageArray(elems []json.RawMessage, head, tail int) ([]json.RawMessage, int) {
	var nonSystem []int
	keep := make([]bool, len(elems))
	for i, e := range elems {
		var m struct {
			Role string `json:"role"`
		}
		_ = common.Unmarshal(e, &m)
		if m.Role == "system" || m.Role == "developer" {
			keep[i] = true
			continue
		}
		nonSystem = append(nonSystem, i)
	}
	if len(nonSystem) <= head+tail {
		return elems, 0
	}
	for j, idx := range nonSystem {
		if j < head || j >= len(nonSystem)-tail {
			keep[idx] = true
		}
	}
	omittedTotal := len(nonSystem) - head - tail
	out := make([]json.RawMessage, 0, len(elems)-omittedTotal+1)
	omitted := 0
	inserted := false
	for i, e := range elems {
		if keep[i] {
			out = append(out, e)
			continue
		}
		omitted++
		if !inserted {
			out = append(out, json.RawMessage(fmt.Sprintf(
				`{"_omitted_messages":%d,"_note":"middle messages omitted by log snapshot truncation"}`, omittedTotal)))
			inserted = true
		}
	}
	return out, omitted
}

// trimFieldStrings 递归修剪超长字符串字段：只保留开头 maxBytes 字节（退到 UTF-8
//
//	rune 边界）并追加字段级截断标记。键名、数字、布尔与短字符串原样保留。
func trimFieldStrings(raw json.RawMessage, maxBytes, depth int) json.RawMessage {
	if depth > maxTrimDepth {
		return raw
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return raw
	}
	switch trimmed[0] {
	case '"':
		var s string
		if err := common.Unmarshal(trimmed, &s); err != nil || len(s) <= maxBytes {
			return raw
		}
		originalLen := len(s)
		cut := maxBytes
		for cut > 0 && s[cut]&0xC0 == 0x80 {
			cut-- // 不切在多字节 rune 中间
		}
		b, err := common.Marshal(s[:cut] + fmt.Sprintf("...[field truncated: original_bytes=%d]", originalLen))
		if err != nil {
			return raw
		}
		return b
	case '{':
		var obj map[string]json.RawMessage
		if err := common.Unmarshal(trimmed, &obj); err != nil {
			return raw
		}
		for k, v := range obj {
			obj[k] = trimFieldStrings(v, maxBytes, depth+1)
		}
		b, err := common.Marshal(obj)
		if err != nil {
			return raw
		}
		return b
	case '[':
		var arr []json.RawMessage
		if err := common.Unmarshal(trimmed, &arr); err != nil {
			return raw
		}
		for i, v := range arr {
			arr[i] = trimFieldStrings(v, maxBytes, depth+1)
		}
		b, err := common.Marshal(arr)
		if err != nil {
			return raw
		}
		return b
	default:
		return raw
	}
}

// truncateBytes 字节兜底：保留开头 3/4 与结尾 1/4（SSE 流的结尾通常带 usage/
// 终止事件，对查错更有价值），中间追加含原始字节数的文本截断标记。
func truncateBytes(redacted []byte, originalBytes, limit int) []byte {
	const markerReserve = 128
	budget := limit - markerReserve
	if budget < 16 {
		budget = 16
	}
	headLen := budget * 3 / 4
	tailLen := budget - headLen
	if headLen+tailLen >= len(redacted) {
		return redacted
	}
	omitted := len(redacted) - headLen - tailLen
	marker := fmt.Sprintf("\n...[snapshot truncated: original_bytes=%d, omitted_bytes=%d]...\n", originalBytes, omitted)
	out := make([]byte, 0, headLen+len(marker)+tailLen)
	out = append(out, redacted[:headLen]...)
	out = append(out, marker...)
	out = append(out, redacted[len(redacted)-tailLen:]...)
	return out
}
