package logger

import (
	"bytes"
	"fmt"
)

// 请求/返回体快照里的 base64 图片/媒体数据动辄数百 KB，整段落库既浪费空间又有
// 泄露风险。这里在快照落库前把 JSON 中的 base64 数据整体替换为「类型 + 大小」
// 占位说明，不保留任何载荷内容：逐个字符串字面量处理，键名、URL、数字与其余
// 字段原样输出，因此 JSON 结构与字段顺序都不会被破坏。

const (
	// rawBase64MinChars 是判定裸 base64 数据的最小长度，短于此长度按普通字段保留，
	// 避免误伤 id、hash 等短字符串。
	rawBase64MinChars = 256
)

var (
	dataURIPrefix = []byte("data:")
	base64Marker  = []byte(";base64,")
)

// RedactBinary 返回 data 的副本，其中所有 base64 媒体数据（data URI，以及长度达到
// rawBase64MinChars 的纯 base64 字符串）被替换为只含类型与估算字节数的占位说明，
// 不保留任何载荷内容。入参不会被修改。
func RedactBinary(data []byte) []byte {
	if len(data) < rawBase64MinChars {
		return data
	}

	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); {
		if data[i] != '"' {
			out = append(out, data[i])
			i++
			continue
		}

		closing, ok := closingQuote(data, i)
		if !ok {
			// 引号未闭合（不是 JSON），剩余内容原样输出
			out = append(out, data[i:]...)
			break
		}

		literal := data[i+1 : closing]
		// 键名（闭合引号后紧跟 ':'）原样输出，不做替换
		if !isObjectKey(data, closing) {
			if redacted, keep := redactLiteral(literal); keep {
				out = append(out, '"')
				out = append(out, redacted...)
				out = append(out, '"')
				i = closing + 1
				continue
			}
		}

		out = append(out, data[i:closing+1]...)
		i = closing + 1
	}
	return out
}

// closingQuote 返回 open 处引号的闭合引号下标；引号未闭合时 ok 为 false。
func closingQuote(data []byte, open int) (int, bool) {
	for i := open + 1; i < len(data); i++ {
		switch data[i] {
		case '\\':
			i++ // 跳过被转义的字符
		case '"':
			return i, true
		}
	}
	return 0, false
}

// isObjectKey 判断 closing 处的字符串是否为对象键名（后面紧跟 ':'）。
func isObjectKey(data []byte, closing int) bool {
	for i := closing + 1; i < len(data); i++ {
		switch data[i] {
		case ' ', '\t', '\n', '\r':
			continue
		case ':':
			return true
		default:
			return false
		}
	}
	return false
}

func redactLiteral(literal []byte) ([]byte, bool) {
	if redacted, ok := redactDataURI(literal); ok {
		return redacted, true
	}
	if len(literal) >= rawBase64MinChars && isBase64Charset(literal) {
		return []byte(fmt.Sprintf("[base64 omitted: ~%d bytes]", decodedBase64Bytes(literal))), true
	}
	return nil, false
}

// redactDataURI 保留 data:<mime>;base64, 前缀（媒体类型可识别），载荷整体替换为
// 估算字节数占位说明，不保留任何内容字符。
func redactDataURI(literal []byte) ([]byte, bool) {
	if !bytes.HasPrefix(literal, dataURIPrefix) {
		return nil, false
	}
	marker := bytes.Index(literal, base64Marker)
	if marker < 0 {
		return nil, false
	}
	headEnd := marker + len(base64Marker)
	payload := literal[headEnd:]
	kept := make([]byte, 0, headEnd+40)
	kept = append(kept, literal[:headEnd]...)
	kept = append(kept, fmt.Sprintf("[binary omitted: ~%d bytes]", decodedBase64Bytes(payload))...)
	return kept, true
}

// decodedBase64Bytes 估算 base64 载荷解码后的字节数（4 字符 ≈ 3 字节，扣除填充）。
func decodedBase64Bytes(payload []byte) int {
	padding := 0
	for len(payload) > 0 && payload[len(payload)-1] == '=' {
		padding++
		payload = payload[:len(payload)-1]
	}
	return len(payload)*3/4 - padding
}

// isBase64Charset 判断字符串是否只由 base64（含 URL 安全变体）字符组成，
// 且 '=' 只作为末尾不超过 2 个的填充出现。
func isBase64Charset(s []byte) bool {
	padding := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9',
			c == '+', c == '/', c == '-', c == '_':
			if padding > 0 {
				return false
			}
		case c == '=':
			padding++
			if padding > 2 {
				return false
			}
		default:
			return false
		}
	}
	return true
}
