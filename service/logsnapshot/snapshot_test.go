package logsnapshot

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// setSnapshotSetting 在测试内显式初始化截断配置，结束后恢复。
func setSnapshotSetting(t *testing.T, maxBytes, head, tail int) {
	t.Helper()
	s := operation_setting.GetLogSnapshotSetting()
	old := *s
	t.Cleanup(func() { *s = old })
	s.MaxBytes = maxBytes
	s.HeadMessages = head
	s.TailMessages = tail
}

func TestPrepareSmallJSONUnchanged(t *testing.T) {
	setSnapshotSetting(t, 1<<20, 2, 4)
	raw := []byte(`{"model":"gpt-test","messages":[{"role":"user","content":"hello"}],"temperature":0.7}`)
	assert.Equal(t, string(raw), string(Prepare(raw)))
	assert.Nil(t, Prepare(nil))
}

func TestPrepareStripsBinaryWithoutContent(t *testing.T) {
	setSnapshotSetting(t, 1<<20, 2, 4)
	payload := strings.Repeat("QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVowMTIzNDU2Nzg5", 40)
	raw := []byte(`{"image":"data:image/png;base64,` + payload + `","source":{"data":"` + payload + `"},"url":"https://example.com/a.png"}`)
	original := strings.Clone(string(raw))

	out := Prepare(raw)

	var obj map[string]any
	require.NoError(t, common.Unmarshal(out, &obj), "剥离二进制后必须仍是合法 JSON")
	assert.Contains(t, string(out), "data:image/png;base64,[binary omitted: ~1440 bytes]")
	assert.Contains(t, string(out), "[base64 omitted: ~1440 bytes]")
	assert.Contains(t, string(out), "https://example.com/a.png")
	assert.NotContains(t, string(out), payload)
	assert.Equal(t, original, string(raw), "入参（实际转发内容）不得被修改")
}

// TestPrepareOversizedMessagesKeepsSystemAndHeadTail 锁定核心截断契约：超限请求
// 保留系统提示词 + 首尾消息，中间省略段有占位说明，顶层带截断元信息（原始字节数、
// 省略条数），输出合法 JSON 且不超上限。
func TestPrepareOversizedMessagesKeepsSystemAndHeadTail(t *testing.T) {
	setSnapshotSetting(t, 1<<20, 2, 4)

	msgs := []string{`{"role":"system","content":"SYSTEM-MARKER"}`}
	for i := 0; i < 300; i++ {
		marker := fmt.Sprintf("MSG-%03d", i)
		msgs = append(msgs, fmt.Sprintf(`{"role":"user","content":"%s %s"}`, marker, strings.Repeat("x", 8192)))
	}
	raw := []byte(`{"model":"gpt-test","messages":[` + strings.Join(msgs, ",") + `]}`)
	require.Greater(t, len(raw), 1<<20)
	original := strings.Clone(string(raw))

	out := Prepare(raw)

	require.LessOrEqual(t, len(out), 1<<20)
	var obj map[string]json.RawMessage
	require.NoError(t, common.Unmarshal(out, &obj), "结构化截断输出必须是合法 JSON")
	assert.Contains(t, string(out), "SYSTEM-MARKER")
	assert.Contains(t, string(out), "MSG-000")
	assert.Contains(t, string(out), "MSG-001")
	assert.Contains(t, string(out), "MSG-299")
	assert.Contains(t, string(out), "MSG-298")
	assert.Contains(t, string(out), "MSG-297")
	assert.Contains(t, string(out), "MSG-296")
	assert.NotContains(t, string(out), "MSG-100")
	assert.Contains(t, string(out), `"_omitted_messages":294`)

	var meta truncMeta
	require.NoError(t, common.Unmarshal(obj[metaKey], &meta))
	assert.Equal(t, len(raw), meta.OriginalBytes)
	assert.Equal(t, 294, meta.OmittedMessages)
	assert.Equal(t, original, string(raw), "入参（实际转发内容）不得被修改")
}

// TestPrepareRespectsConfiguredKeepCounts 首尾保留条数来自配置而非硬编码。
func TestPrepareRespectsConfiguredKeepCounts(t *testing.T) {
	setSnapshotSetting(t, 4<<10, 1, 1)

	msgs := []string{`{"role":"system","content":"S"}`}
	for i := 0; i < 20; i++ {
		msgs = append(msgs, fmt.Sprintf(`{"role":"user","content":"M-%02d %s"}`, i, strings.Repeat("y", 512)))
	}
	raw := []byte(`{"messages":[` + strings.Join(msgs, ",") + `]}`)
	require.Greater(t, len(raw), 4<<10)

	out := Prepare(raw)

	require.LessOrEqual(t, len(out), 4<<10)
	assert.Contains(t, string(out), "M-00")
	assert.Contains(t, string(out), "M-19")
	assert.NotContains(t, string(out), "M-05")
	assert.Contains(t, string(out), `"_omitted_messages":18`)
}

// TestPrepareTruncatesSingleHugeField 单条超长文本（如巨型系统提示词）按字段上限
// 截断并带字段级标记，不会让整条快照超限或整条丢弃。
func TestPrepareTruncatesSingleHugeField(t *testing.T) {
	setSnapshotSetting(t, 64<<10, 2, 4)
	huge := strings.Repeat("long prompt text ", 120000) // 含空格，不会被误判为 base64
	raw := []byte(`{"messages":[{"role":"system","content":"` + huge + `"}]}`)

	out := Prepare(raw)

	require.LessOrEqual(t, len(out), 64<<10)
	var obj map[string]json.RawMessage
	require.NoError(t, common.Unmarshal(out, &obj))
	assert.Contains(t, string(out), fmt.Sprintf("[field truncated: original_bytes=%d]", len(huge)))
	assert.Contains(t, string(out), metaKey)
}

// TestPrepareOversizedSSEKeepsHeadAndTail 非 JSON（SSE 流）超限走字节兜底：
// 首尾都保留（结尾通常带 usage/终止事件），标记含原始字节数。
func TestPrepareOversizedSSEKeepsHeadAndTail(t *testing.T) {
	setSnapshotSetting(t, 16<<10, 2, 4)
	var sb strings.Builder
	sb.WriteString("data: {\"choices\":[{\"delta\":{\"content\":\"HEAD-MARKER\"}}]}\n\n")
	for i := 0; i < 2000; i++ {
		sb.WriteString("data: {\"choices\":[{\"delta\":{\"content\":\"middle chunk\"}}]}\n\n")
	}
	sb.WriteString("data: {\"usage\":{\"total_tokens\":123}}\n\ndata: [DONE]\n\n")
	raw := []byte(sb.String())
	require.Greater(t, len(raw), 16<<10)

	out := Prepare(raw)

	require.LessOrEqual(t, len(out), 16<<10)
	assert.Contains(t, string(out), "HEAD-MARKER")
	assert.Contains(t, string(out), "data: [DONE]")
	assert.Contains(t, string(out), fmt.Sprintf("[snapshot truncated: original_bytes=%d", len(raw)))
}

// TestPrepareJSONAlwaysValidJSON tasks.request_data 是 JSON 列：任何输入
// （含非 JSON、超限）的输出都必须是合法 JSON 且不超上限。
func TestPrepareJSONAlwaysValidJSON(t *testing.T) {
	setSnapshotSetting(t, 1<<20, 2, 4)

	small := []byte(`{"prompt":"a cat","model":"seedance"}`)
	assert.Equal(t, string(small), string(PrepareJSON(small, 256<<10)))
	assert.Nil(t, PrepareJSON(nil, 256<<10))

	cases := []struct {
		name  string
		raw   []byte
		limit int
	}{
		{"oversized non-json", []byte(strings.Repeat("not json ", 30000)), 4 << 10},
		{"invalid json", []byte(`{"prompt":`), 4 << 10},
		{"oversized flat object", []byte(`{"prompt":"` + strings.Repeat("prompt text ", 180000) + `"}`), 4 << 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := PrepareJSON(tc.raw, tc.limit)
			require.NotNil(t, out)
			require.LessOrEqual(t, len(out), tc.limit)
			var probe json.RawMessage
			require.NoError(t, common.Unmarshal(out, &probe), "输出必须是合法 JSON")
			assert.Contains(t, string(out), metaKey)
			assert.Contains(t, string(out), fmt.Sprintf(`"original_bytes":%d`, len(tc.raw)))
		})
	}

	// 超限消息数组：结构化截断，保留系统提示词。
	msgs := []string{`{"role":"system","content":"SYS"}`}
	for i := 0; i < 100; i++ {
		msgs = append(msgs, fmt.Sprintf(`{"role":"user","content":"%s"}`, strings.Repeat("q ", 2048)))
	}
	raw := []byte(`{"messages":[` + strings.Join(msgs, ",") + `]}`)
	out := PrepareJSON(raw, 256<<10)
	require.LessOrEqual(t, len(out), 256<<10)
	var probe json.RawMessage
	require.NoError(t, common.Unmarshal(out, &probe))
	assert.Contains(t, string(out), "SYS")
}

func TestSettingClamps(t *testing.T) {
	s := operation_setting.GetLogSnapshotSetting()
	old := *s
	t.Cleanup(func() { *s = old })

	s.MaxBytes = 0
	assert.Equal(t, operation_setting.LogSnapshotMaxBytesDefault, operation_setting.GetLogSnapshotMaxBytes())
	s.MaxBytes = 1
	assert.Equal(t, operation_setting.LogSnapshotMaxBytesMin, operation_setting.GetLogSnapshotMaxBytes())
	s.MaxBytes = 64 << 20
	assert.Equal(t, operation_setting.LogSnapshotMaxBytesMax, operation_setting.GetLogSnapshotMaxBytes())

	s.HeadMessages = -1
	assert.Equal(t, operation_setting.LogSnapshotHeadMessagesDefault, operation_setting.GetLogSnapshotHeadMessages())
	s.TailMessages = 1000
	assert.Equal(t, operation_setting.LogSnapshotMessagesMax, operation_setting.GetLogSnapshotTailMessages())
	s.HeadMessages = 0
	assert.Equal(t, 0, operation_setting.GetLogSnapshotHeadMessages())
}
