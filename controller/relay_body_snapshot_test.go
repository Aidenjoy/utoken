package controller

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newTestBodyWriter 构造小容量捕获器，精确验证头尾边界（不依赖 1MB 默认配置）。
func newTestBodyWriter(c *gin.Context, headCap, tailCap int) *relayBodyWriter {
	return &relayBodyWriter{
		ResponseWriter: c.Writer,
		body:           bytes.NewBuffer(nil),
		ring:           make([]byte, tailCap),
		headCap:        headCap,
	}
}

// TestRelayBodyWriterPassthroughAndHeadTailCapture 锁定 capped-tee 的核心安全边界：
// 写给客户端的响应字节全部透传（客户端拿到完整响应），旁路快照只保留头部 headCap
// 字节 + 尾部环形缓冲最近 tailCap 字节，超限拼装时带原始字节数标记——大响应
// （长上下文/大文件）不会撑爆内存，尾部（SSE usage/终止事件）也不丢失。
func TestRelayBodyWriterPassthroughAndHeadTailCapture(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	bw := newTestBodyWriter(c, 10, 10)

	n, err := bw.Write([]byte("0123456789")) // 恰好填满头部
	require.NoError(t, err)
	require.Equal(t, 10, n)
	n, err = bw.Write([]byte("ABCDEFGHIJ")) // 填满尾部环
	require.NoError(t, err)
	require.Equal(t, 10, n)
	n, err = bw.Write([]byte("klmnop")) // 环形滚动，只留最近 10 字节
	require.NoError(t, err)
	require.Equal(t, 6, n)

	// 客户端收到全部 26 字节（透传未被裁剪）
	assert.Equal(t, "0123456789ABCDEFGHIJklmnop", w.Body.String())
	assert.Equal(t, 26, bw.total)

	snap := string(bw.snapshot())
	assert.True(t, strings.HasPrefix(snap, "0123456789"), "头部保留: %s", snap)
	assert.True(t, strings.HasSuffix(snap, "GHIJklmnop"), "尾部保留最近字节: %s", snap)
	assert.Contains(t, snap, "[snapshot truncated: original_bytes=26, omitted_bytes=6]")
	assert.LessOrEqual(t, len(snap), 10+10+128)
}

// TestRelayBodyWriterSnapshotNoMarkerWhenNothingOmitted 总量超过头部但未超过
// 头+尾容量时，头尾拼接即完整响应：不插入截断标记、不重复保留字节。
func TestRelayBodyWriterSnapshotNoMarkerWhenNothingOmitted(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	bw := newTestBodyWriter(c, 10, 10)

	_, err := bw.WriteString("0123456789abcde") // 15 bytes：头部 10 + 尾部 5
	require.NoError(t, err)
	assert.Equal(t, "0123456789abcde", string(bw.snapshot()))
	assert.Equal(t, "0123456789abcde", w.Body.String())
}

// TestRelayBodyWriterSmallResponseUnchanged 未超头部容量时快照即完整响应，
// 且 WriteString 与 Write 走同一 capture 路径。
func TestRelayBodyWriterSmallResponseUnchanged(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	bw := newTestBodyWriter(c, 10, 10)

	n, err := bw.WriteString("short")
	require.NoError(t, err)
	require.Equal(t, 5, n)
	assert.Equal(t, "short", string(bw.snapshot()))
	assert.Equal(t, "short", w.Body.String())
}

// TestNewRelayBodyWriterWrapsContextWriter 锁定入口包装：newRelayBodyWriter 把
// c.Writer 换成捕获器后，任何经由 c.Writer 写给客户端的字节都会被旁路捕获，
// 且快照总长不超过配置的落库上限。
func TestNewRelayBodyWriterWrapsContextWriter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	bw := newRelayBodyWriter(c)

	n, err := c.Writer.Write([]byte("via-context"))
	require.NoError(t, err)
	require.Equal(t, len("via-context"), n)
	assert.Equal(t, "via-context", string(bw.snapshot()))
	assert.Equal(t, "via-context", w.Body.String())

	// 超配置上限的大响应：快照仍受限，客户端透传全量。
	big := bytes.Repeat([]byte("z"), operation_setting.GetLogSnapshotMaxBytes()+4096)
	_, err = c.Writer.Write(big)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(bw.snapshot()), operation_setting.GetLogSnapshotMaxBytes())
	assert.Equal(t, len("via-context")+len(big), w.Body.Len())
}

// TestSnapshotRelayRequestBodySkipsNonJSON 锁定「传入参数」抓取只认 application/json：
// 非 JSON（如 multipart 直传二进制）返回 nil，不入库。
func TestSnapshotRelayRequestBodySkipsNonJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("non-json content type is skipped", func(t *testing.T) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest("POST", "/v1/images/generations", strings.NewReader("binary-bytes"))
		req.Header.Set("Content-Type", "multipart/form-data; boundary=xyz")
		c.Request = req
		assert.Nil(t, snapshotRelayRequestBody(c))
	})
}

// TestSaveBodySnapshotDataTruncatesOversizedRequest 端到端锁定「超 1MB 请求截断
// 保留」：不再整条丢弃，落库快照保留系统提示词与首尾消息、带截断元信息
// （原始字节数），且不超过配置上限；原始请求字节不被修改（转发/计费不受影响）。
func TestSaveBodySnapshotDataTruncatesOversizedRequest(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.LogBody{}, &model.LogBodyArchive{}))

	var msgs []string
	msgs = append(msgs, `{"role":"system","content":"SYSTEM-PROMPT-MARKER"}`)
	for i := 0; i < 400; i++ {
		msgs = append(msgs, fmt.Sprintf(`{"role":"user","content":"%s"}`, strings.Repeat("x ", 2048)))
	}
	msgs = append(msgs, `{"role":"user","content":"LAST-MESSAGE-MARKER"}`)
	request := []byte(`{"model":"gpt-test","messages":[` + strings.Join(msgs, ",") + `]}`)
	require.Greater(t, len(request), operation_setting.GetLogSnapshotMaxBytes())
	original := strings.Clone(string(request))

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(string(request)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(common.KeyRequestBody, request)

	saveRelayBodySnapshotData(c, "req-oversized-truncated", nil)

	require.Eventually(t, func() bool {
		_, ok, err := model.GetLogBodyByRequestId("req-oversized-truncated")
		return err == nil && ok
	}, time.Second, 10*time.Millisecond)
	body, ok, err := model.GetLogBodyByRequestId("req-oversized-truncated")
	require.NoError(t, err)
	require.True(t, ok)

	assert.LessOrEqual(t, len(body.RequestData), operation_setting.GetLogSnapshotMaxBytes())
	assert.Contains(t, body.RequestData, "SYSTEM-PROMPT-MARKER")
	assert.Contains(t, body.RequestData, "LAST-MESSAGE-MARKER")
	assert.Contains(t, body.RequestData, "_snapshot_truncated")
	assert.Contains(t, body.RequestData, fmt.Sprintf(`"original_bytes":%d`, len(request)))
	assert.Contains(t, body.RequestData, "_omitted_messages")
	assert.Equal(t, original, string(request), "落库截断只处理副本，原始请求字节必须原样")
}

// TestSaveBodySnapshotDataStripsImagePayload 端到端锁定「图片不落盘」：base64
// 媒体只留类型与大小占位说明，任何载荷内容都不进 log_bodies。
func TestSaveBodySnapshotDataStripsImagePayload(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.LogBody{}, &model.LogBodyArchive{}))

	payload := strings.Repeat("QUJDREVGR0hJSktMTU5PUFFSU1RVVldYWVowMTIzNDU2Nzg5", 40) // 1920 chars
	request := []byte(`{"model":"gpt-test","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,` + payload + `"}}]}]}`)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(string(request)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(common.KeyRequestBody, request)

	saveRelayBodySnapshotData(c, "req-image-redacted", []byte(`{"data":[{"b64_json":"`+payload+`"}]}`))

	require.Eventually(t, func() bool {
		_, ok, err := model.GetLogBodyByRequestId("req-image-redacted")
		return err == nil && ok
	}, time.Second, 10*time.Millisecond)
	body, ok, err := model.GetLogBodyByRequestId("req-image-redacted")
	require.NoError(t, err)
	require.True(t, ok)

	assert.Contains(t, body.RequestData, "data:image/png;base64,[binary omitted:")
	assert.Contains(t, body.ResponseData, "[base64 omitted:")
	assert.NotContains(t, body.RequestData, payload)
	assert.NotContains(t, body.ResponseData, payload)
}
