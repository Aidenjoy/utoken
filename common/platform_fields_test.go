package common

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStripPlatformRoutingFields(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		expected string
		raw      bool
	}{
		{
			name:     "removes top-level routing fields and keeps the rest",
			body:     `{"model":"dreamina-seedance-2.5-flash","content":[{"type":"text","text":"hi"}],"generate_audio":true,"duration":4,"resolution":"480p","watermark":false,"group":"default","channel_id":54,"ratio":"16:9"}`,
			expected: `{"model":"dreamina-seedance-2.5-flash","content":[{"type":"text","text":"hi"}],"generate_audio":true,"duration":4,"resolution":"480p","watermark":false,"ratio":"16:9"}`,
		},
		{
			name:     "keeps nested fields with the same names",
			body:     `{"group":"default","metadata":{"group":"keep","channel_id":7}}`,
			expected: `{"metadata":{"group":"keep","channel_id":7}}`,
		},
		{
			name:     "removes null routing fields",
			body:     `{"model":"m","group":null,"channel_id":null}`,
			expected: `{"model":"m"}`,
		},
		{
			name:     "leaves a body without routing fields untouched",
			body:     `{"model":"m","duration":4}`,
			expected: `{"model":"m","duration":4}`,
		},
		{
			name:     "leaves non-object bodies untouched",
			body:     `[{"group":"default"}]`,
			expected: `[{"group":"default"}]`,
		},
		{
			name:     "leaves non-JSON bodies untouched",
			body:     `--boundary\r\nContent-Disposition: form-data; name="group"\r\n\r\ndefault\r\n--boundary--`,
			expected: `--boundary\r\nContent-Disposition: form-data; name="group"\r\n\r\ndefault\r\n--boundary--`,
			raw:      true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stripped, err := StripPlatformRoutingFields([]byte(tc.body))
			require.NoError(t, err)
			if tc.raw {
				assert.Equal(t, tc.expected, string(stripped))
				return
			}
			assert.JSONEq(t, tc.expected, string(stripped))
		})
	}
}

func newPlatformFieldsTestContext(body, contentType string) *gin.Context {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/pg/video/generations", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", contentType)
	c.Request.ContentLength = int64(len(body))
	return c
}

// TestStripPlatformRoutingFieldsFromRequest 覆盖上游实际收到的请求体：命中字段时
// 请求体存储、Body 与 ContentLength 都要换成清洗后的内容。
func TestStripPlatformRoutingFieldsFromRequest(t *testing.T) {
	body := `{"model":"m","duration":4,"group":"default","channel_id":54}`
	c := newPlatformFieldsTestContext(body, "application/json")

	require.NoError(t, StripPlatformRoutingFieldsFromRequest(c))
	defer CleanupBodyStorage(c)

	storage, err := GetBodyStorage(c)
	require.NoError(t, err)
	stored, err := storage.Bytes()
	require.NoError(t, err)
	assert.JSONEq(t, `{"model":"m","duration":4}`, string(stored))

	downstream, err := io.ReadAll(c.Request.Body)
	require.NoError(t, err)
	assert.JSONEq(t, `{"model":"m","duration":4}`, string(downstream))
	assert.Equal(t, int64(len(downstream)), c.Request.ContentLength)
}

// TestStripPlatformRoutingFieldsFromRequestWithoutFields 未命中字段时不得改写请求体，
// 下游直接读 c.Request.Body 仍要拿到完整内容。
func TestStripPlatformRoutingFieldsFromRequestWithoutFields(t *testing.T) {
	body := `{"model":"m","duration":4}`
	c := newPlatformFieldsTestContext(body, "application/json")

	require.NoError(t, StripPlatformRoutingFieldsFromRequest(c))
	defer CleanupBodyStorage(c)

	downstream, err := io.ReadAll(c.Request.Body)
	require.NoError(t, err)
	assert.Equal(t, body, string(downstream))
}

// TestStripPlatformRoutingFieldsFromRequestSkipsNonJSON 非 JSON 请求体（multipart 上传等）
// 不做解析，原样放行。
func TestStripPlatformRoutingFieldsFromRequestSkipsNonJSON(t *testing.T) {
	body := "group=default&channel_id=54"
	c := newPlatformFieldsTestContext(body, "application/x-www-form-urlencoded")

	require.NoError(t, StripPlatformRoutingFieldsFromRequest(c))
	defer CleanupBodyStorage(c)

	downstream, err := io.ReadAll(c.Request.Body)
	require.NoError(t, err)
	assert.Equal(t, body, string(downstream))
}
