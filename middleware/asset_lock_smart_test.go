package middleware

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// stubSmartAssetAdapter 素材协议测试替身（middleware 包内），Upload 返回固定上游 ID。
type stubSmartAssetAdapter struct {
	uploadAssetID string
	uploadErr     error
	uploadCalls   int
}

func (s *stubSmartAssetAdapter) Upload(url string, assetType string, name string) (string, string, string, error) {
	s.uploadCalls++
	if s.uploadErr != nil {
		return "", "", "", s.uploadErr
	}
	return s.uploadAssetID, "grp-1", "proj-1", nil
}

func (s *stubSmartAssetAdapter) Query(assetID string) (string, string, string, error) {
	return model.AssetStatusActive, "", "", nil
}

// setupSmartAssetMiddlewareTest TestMain 只迁移了 assets 表，智能素材链路
// 还需要 source_assets/channels/abilities；同时注入 stub 协议工厂并登记清理。
func setupSmartAssetMiddlewareTest(t *testing.T, stub *stubSmartAssetAdapter) {
	t.Helper()
	previous := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB = db
	require.NoError(t, db.AutoMigrate(&model.Asset{}, &model.SourceAsset{}, &model.Channel{}, &model.Ability{}))
	orig := service.AssetProtocolFactoryFunc
	service.AssetProtocolFactoryFunc = func(channel *model.Channel) (service.AssetProtocolAdapter, error) { return stub, nil }
	t.Cleanup(func() { service.AssetProtocolFactoryFunc = orig; model.DB = previous; _ = sqlDB.Close() })
}

func newAssetBodyContext(t *testing.T, body string) *gin.Context {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/pg/video/generations", strings.NewReader(body))
	c.Request.ContentLength = int64(len(body))
	t.Cleanup(func() { common.CleanupBodyStorage(c) })
	return c
}

func currentBodyBytes(t *testing.T, c *gin.Context) []byte {
	t.Helper()
	storage, err := common.GetBodyStorage(c)
	require.NoError(t, err)
	data, err := storage.Bytes()
	require.NoError(t, err)
	return data
}

func TestRewriteAssetRefs(t *testing.T) {
	body := []byte(`{"a":"asset://yun-1","b":"asset://yun-12","c":"asset://keep-9"}`)

	t.Run("empty mapping keeps body", func(t *testing.T) {
		assert.Equal(t, body, rewriteAssetRefs(body, nil))
	})

	t.Run("exact ref replaced without prefix collision", func(t *testing.T) {
		got := rewriteAssetRefs(body, map[string]string{"yun-1": "up-100"})
		assert.Equal(t, `{"a":"asset://up-100","b":"asset://yun-12","c":"asset://keep-9"}`, string(got),
			"yun-12 不能被 yun-1 的映射误伤，非智能引用原样保留")
	})

	t.Run("all mapped refs replaced", func(t *testing.T) {
		got := rewriteAssetRefs(body, map[string]string{"yun-1": "up-100", "yun-12": "up-101"})
		assert.Equal(t, `{"a":"asset://up-100","b":"asset://up-101","c":"asset://keep-9"}`, string(got))
	})
}

// TestResolveAssetLockedChannelIdSmartRef yun 引用端到端：解析→锁定渠道→
// body 改写为真实上游 ID→ContentLength 更新→preflight 看到 pending 副本。
func TestResolveAssetLockedChannelIdSmartRef(t *testing.T) {
	stub := &stubSmartAssetAdapter{uploadAssetID: "up-700"}
	setupSmartAssetMiddlewareTest(t, stub)
	require.NoError(t, (&model.SourceAsset{
		ID: 700, UserID: 9, Name: "smart", AssetType: model.AssetTypeVideo,
		SourceURL: "http://tos/smart.mp4", Status: model.AssetStatusActive,
	}).Insert())
	require.NoError(t, model.DB.Create(&model.Channel{
		Id: 40, Name: "ch", Key: "sk-test", Status: common.ChannelStatusEnabled,
		OtherSettings: `{"asset_upload_protocol":"ark_official"}`,
	}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{
		Group: "default", Model: "seedance-lite", ChannelId: 40, Enabled: true,
	}).Error)

	body := `{"model":"seedance-lite","content":[{"video_url":{"url":"asset://yun-700"}}]}`
	c := newAssetBodyContext(t, body)

	channelId, err := ResolveAssetLockedChannelId(c, 9, "seedance-lite", "default", "", 0)
	require.NoError(t, err)
	assert.Equal(t, 40, channelId)
	assert.Equal(t, 1, stub.uploadCalls, "无副本时应现场同步一次")

	newBody := currentBodyBytes(t, c)
	assert.Equal(t, []string{"up-700"}, ExtractAssetIDs(newBody), "改写后 body 应只剩真实上游 ID")
	assert.Contains(t, string(newBody), `"asset://up-700"`)
	assert.Equal(t, int64(len(newBody)), c.Request.ContentLength, "ContentLength 必须随改写更新")

	// 改写后的 body 走既有 preflight：pending 副本应被「审核中」拦截
	check := service.CheckAssetsByUpstreamIDs(40, ExtractAssetIDs(newBody))
	assert.False(t, check.Passed)
}
