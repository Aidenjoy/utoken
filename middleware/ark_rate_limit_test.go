package middleware

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestArkAssetRateLimit 锁定素材库对外入口的限流契约：上传（CreateAsset）按令牌独立计数，
// 超限以官方错误信封 429 Throttling 响应；非上传 Action 不占用上传额度；不同令牌互不影响。
func TestArkAssetRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)

	origRedis := common.RedisEnabled
	origEnable, origNum, origDuration := common.ArkAssetRateLimitEnable, common.ArkAssetRateLimitNum, common.ArkAssetRateLimitDuration
	origUpNum, origUpDuration := common.ArkAssetUploadRateLimitNum, common.ArkAssetUploadRateLimitDuration
	t.Cleanup(func() {
		common.RedisEnabled = origRedis
		common.ArkAssetRateLimitEnable, common.ArkAssetRateLimitNum, common.ArkAssetRateLimitDuration = origEnable, origNum, origDuration
		common.ArkAssetUploadRateLimitNum, common.ArkAssetUploadRateLimitDuration = origUpNum, origUpDuration
	})
	common.RedisEnabled = false
	common.ArkAssetRateLimitEnable = true
	common.ArkAssetRateLimitNum, common.ArkAssetRateLimitDuration = 100, 60
	common.ArkAssetUploadRateLimitNum, common.ArkAssetUploadRateLimitDuration = 2, 60

	router := gin.New()
	router.POST("/",
		func(c *gin.Context) {
			tokenId, err := strconv.Atoi(c.GetHeader("X-Test-Token"))
			require.NoError(t, err)
			c.Set("token_id", tokenId)
			c.Set(ArkRegionKey, common.ArkAssetSignRegion)
			c.Next()
		},
		ArkAssetRateLimit(),
		func(c *gin.Context) { c.Status(http.StatusOK) })

	do := func(action, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/?Action="+action+"&Version=2024-01-01", nil)
		req.Header.Set("X-Test-Token", token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	assert.Equal(t, http.StatusOK, do("CreateAsset", "900001").Code)
	assert.Equal(t, http.StatusOK, do("CreateAsset", "900001").Code)

	throttled := do("CreateAsset", "900001")
	require.Equal(t, http.StatusTooManyRequests, throttled.Code)
	assert.Contains(t, throttled.Body.String(), "Throttling")

	// 非上传 Action 不占用上传额度。
	assert.Equal(t, http.StatusOK, do("ListAssets", "900001").Code)
	// 另一个令牌不受影响。
	assert.Equal(t, http.StatusOK, do("CreateAsset", "900002").Code)
}

// TestArkVideoRateLimit 锁定 /api/v3 视频路由的按令牌限流：超限 429，且不同令牌互不影响。
func TestArkVideoRateLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)

	origRedis := common.RedisEnabled
	origEnable, origNum, origDuration := common.ArkVideoRateLimitEnable, common.ArkVideoRateLimitNum, common.ArkVideoRateLimitDuration
	t.Cleanup(func() {
		common.RedisEnabled = origRedis
		common.ArkVideoRateLimitEnable, common.ArkVideoRateLimitNum, common.ArkVideoRateLimitDuration = origEnable, origNum, origDuration
	})
	common.RedisEnabled = false
	common.ArkVideoRateLimitEnable = true
	common.ArkVideoRateLimitNum, common.ArkVideoRateLimitDuration = 2, 60

	router := gin.New()
	router.GET("/api/v3/contents/generations/tasks/:task_id",
		func(c *gin.Context) {
			tokenId, err := strconv.Atoi(c.GetHeader("X-Test-Token"))
			require.NoError(t, err)
			c.Set("token_id", tokenId)
			c.Next()
		},
		ArkVideoRateLimit(),
		func(c *gin.Context) { c.Status(http.StatusOK) })

	do := func(token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v3/contents/generations/tasks/t1", nil)
		req.Header.Set("X-Test-Token", token)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	assert.Equal(t, http.StatusOK, do("900011").Code)
	assert.Equal(t, http.StatusOK, do("900011").Code)
	assert.Equal(t, http.StatusTooManyRequests, do("900011").Code)
	assert.Equal(t, http.StatusOK, do("900012").Code)
}
