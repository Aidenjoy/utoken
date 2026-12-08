package logger

import (
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const base64Payload = "abcdefghijklmnopqrstuvwxyz0123" // 30 chars
const longBase64 = base64Payload + "MOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMOREMORE"

func TestRedactBinaryKeepsJSONStructureAndDropsPayload(t *testing.T) {
	input := []byte(`{"image":["data:image/png;base64,` + longBase64 + `"],"model":"doubao-seedream-5-0","n":1,"temperature":0.7}`)

	out := RedactBinary(input)

	var parsed map[string]any
	require.NoError(t, common.Unmarshal(out, &parsed), "redacted output must stay valid JSON")
	assert.Equal(t, "doubao-seedream-5-0", parsed["model"])
	placeholder := fmt.Sprintf("data:image/png;base64,[binary omitted: ~%d bytes]", len(longBase64)*3/4)
	assert.JSONEq(t, `{"image":["`+placeholder+`"],"model":"doubao-seedream-5-0","n":1,"temperature":0.7}`, string(out))
	assert.NotContains(t, string(out), base64Payload, "no payload content may survive redaction")
}

func TestRedactBinaryOnlyTouchesBase64Values(t *testing.T) {
	longURL := "https://example.com/img/" + strings.Repeat("a", 400) + ".png"
	rawPlaceholder := fmt.Sprintf("[base64 omitted: ~%d bytes]", len(longBase64)*3/4)
	uriPlaceholder := fmt.Sprintf("data:image/jpeg;base64,[binary omitted: ~%d bytes]", len(longBase64)*3/4)
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "http url untouched",
			input: `{"url":"` + longURL + `"}`,
			want:  `{"url":"` + longURL + `"}`,
		},
		{
			name:  "plain text untouched",
			input: `{"prompt":"` + strings.Repeat("a cat ", 60) + `"}`,
			want:  `{"prompt":"` + strings.Repeat("a cat ", 60) + `"}`,
		},
		{
			name:  "object key untouched",
			input: `{"` + strings.Repeat("A", 300) + `":"value","pad":"` + strings.Repeat("y ", 60) + `"}`,
			want:  `{"` + strings.Repeat("A", 300) + `":"value","pad":"` + strings.Repeat("y ", 60) + `"}`,
		},
		{
			name:  "raw base64 value replaced with size placeholder",
			input: `{"source":{"type":"base64","media_type":"image/png","data":"` + longBase64 + `"},"pad":"` + strings.Repeat("z ", 20) + `"}`,
			want:  `{"source":{"type":"base64","media_type":"image/png","data":"` + rawPlaceholder + `"},"pad":"` + strings.Repeat("z ", 20) + `"}`,
		},
		{
			name:  "escaped quotes preserved",
			input: `{"prompt":"he said \"hi\" to me ` + strings.Repeat("word ", 60) + `","image":"data:image/jpeg;base64,` + longBase64 + `"}`,
			want:  `{"prompt":"he said \"hi\" to me ` + strings.Repeat("word ", 60) + `","image":"` + uriPlaceholder + `"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, string(RedactBinary([]byte(tc.input))))
		})
	}
}

func TestRedactBinaryLeavesSmallAndNonJSONInputAlone(t *testing.T) {
	small := []byte(`{"image":"data:image/png;base64,AAAA"}`)
	assert.Equal(t, string(small), string(RedactBinary(small)), "inputs below the raw-base64 threshold are returned unchanged")

	// 非 JSON（如 SSE 文本）且引号未闭合时，剩余内容必须原样输出。
	plain := []byte("data: " + strings.Repeat("chunk ", 60) + `{"error":"unterminated`)
	assert.Equal(t, string(plain), string(RedactBinary(plain)))
}

func TestRedactBinaryDoesNotMutateInput(t *testing.T) {
	input := []byte(`{"image":"data:image/png;base64,` + longBase64 + `"}`)
	original := strings.Clone(string(input))

	_ = RedactBinary(input)

	assert.Equal(t, original, string(input), "the request body sent upstream must stay intact")
}
