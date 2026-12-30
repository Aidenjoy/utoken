package middleware

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestArkAssetV4AuthBodyLimit 锁定对外入口的请求体上限：超过 512 KiB 直接 413，不再验签也不进
// 业务逻辑；恰好 512 KiB 仍走验签流程（此处无签名，回 403），证明上限是边界而不是一刀切。
func TestArkAssetV4AuthBodyLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)

	router := gin.New()
	router.POST("/", ArkAssetV4Auth(), func(c *gin.Context) { c.Status(http.StatusOK) })

	do := func(size int) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/?Action=ListAssetGroups&Version=2024-01-01",
			bytes.NewReader(bytes.Repeat([]byte("A"), size)))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	oversized := do(arkAssetMaxBodyBytes + 1)
	require.Equal(t, http.StatusRequestEntityTooLarge, oversized.Code)
	assert.Contains(t, oversized.Body.String(), "request body exceeds 512 KiB")

	atLimit := do(arkAssetMaxBodyBytes)
	require.Equal(t, http.StatusForbidden, atLimit.Code, "恰好 512 KiB 应进入验签流程")
}
