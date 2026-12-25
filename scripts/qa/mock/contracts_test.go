//go:build canvasqa

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// database 建立每个用例独享的新库。上传文件与 SQLite 都只在测试生命周期内存在。
func database(t *testing.T) (*model.User, *model.User) {
	t.Helper()
	t.Chdir(t.TempDir())
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")+"?_pragma=busy_timeout(10000)"), &gorm.Config{Logger: logger.Discard})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	model.DB = db
	common.RedisEnabled = false
	common.CryptoSecret = "qa-disposable-database"
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	model.InitCol()
	for _, fn := range []func() error{model.MigrateCreativeTables, model.InitPoints, model.InitOperations, model.InitBilling, model.InitCanvas, model.InitCanvasMembership} {
		require.NoError(t, fn())
	}
	admin := &model.User{Username: "qa_root", Role: common.RoleRootUser}
	member := &model.User{Username: "qa_user"}
	require.NoError(t, admin.Insert())
	require.NoError(t, member.Insert())
	return admin, member
}

// TestCanvasStorageAdmission 模拟云端存储对象登记、重复引用与来源重试，保证容量守恒。
func TestCanvasStorageAdmission(t *testing.T) {
	t.Setenv("CANVAS_POINTS_BILLING", "true")
	t.Setenv("TOS_BUCKET", "fixture")
	t.Setenv("TOS_ENDPOINT", "https://qa.invalid")
	t.Setenv("TOS_ACCESS_KEY", "qa-only")
	t.Setenv("TOS_SECRET_KEY", "qa-only")
	_, u := database(t)
	const gb int64 = 1 << 30
	raw := fmt.Sprintf("https://fixture.qa.invalid/date/%d_batch/image.png", u.Id)
	link, err := model.StoreCanvasFile(u.Id, gb, func() (string, error) { return raw, nil })
	require.NoError(t, err)
	require.Equal(t, raw, link)
	require.ErrorIs(t, model.CheckCanvasStorage(u.Id, 2*gb+1), model.ErrCanvasStorageFull)
	for _, key := range []string{"one", "one", "two"} {
		s := model.SourceAsset{UserID: u.Id, Name: "object", SourceURL: link, AssetType: "image"}
		err := model.DB.Transaction(func(tx *gorm.DB) error {
			return model.RegisterSourceAsset(tx, &s, model.AssetOrigin{Key: key, Module: "smart-assets"})
		})
		require.NoError(t, err)
		assert.Equal(t, gb, s.FileSize)
		require.NoError(t, model.CheckCanvasStorage(u.Id, 2*gb))
		require.ErrorIs(t, model.CheckCanvasStorage(u.Id, 2*gb+1), model.ErrCanvasStorageFull)
	}
	// 既有未知大小的托管对象禁止继续扩容；不能根据用户自报信息虚构占用。
	unknown := model.SourceAsset{UserID: u.Id, Name: "legacy", SourceURL: raw + "-old", AssetType: "image"}
	require.NoError(t, model.DB.Create(&unknown).Error)
	require.ErrorIs(t, model.CheckCanvasStorage(u.Id, 1), model.ErrCanvasStorageUnknown)
}

// TestCanvasStorageLocalFile 只从真实本地文件状态恢复缺失的大小，不能授予其他用户访问权。
func TestCanvasStorageLocalFile(t *testing.T) {
	t.Setenv("CANVAS_POINTS_BILLING", "true")
	other, u := database(t)
	payload := []byte("isolated-image-object")
	raw, err := common.SaveUploadLocal(payload, "img.jpg", u.Id)
	require.NoError(t, err)
	s := model.SourceAsset{UserID: u.Id, Name: "own", SourceURL: raw, AssetType: "image"}
	require.NoError(t, model.DB.Create(&s).Error)
	limit := int64(3<<30) - int64(len(payload))
	require.NoError(t, model.CheckCanvasStorage(u.Id, limit))
	require.ErrorIs(t, model.CheckCanvasStorage(u.Id, limit+1), model.ErrCanvasStorageFull)
	bad := model.SourceAsset{UserID: other.Id, SourceURL: raw, AssetType: "image"}
	require.Error(t, model.DB.Transaction(func(tx *gorm.DB) error { return model.RegisterSourceAsset(tx, &bad, model.AssetOrigin{Key: "bad"}) }))
}

// TestCanvasAccountVerification 检查错误验证码回滚、同邮箱防重发、限时重置、密码更新与禁用拦截。
func TestCanvasAccountVerification(t *testing.T) {
	database(t)
	ctx := t.Context()
	email := "user@qa.invalid"
	const password = "temporary-password"
	ok, err := model.IssueCanvasCode(ctx, email, "reset", "unused")
	require.NoError(t, err)
	require.False(t, ok)
	ok, err = model.IssueCanvasCode(ctx, email, "register", "123456")
	require.NoError(t, err)
	require.True(t, ok)
	_, err = model.IssueCanvasCode(ctx, email, "register", "654321")
	require.ErrorIs(t, err, model.ErrPointConflict)
	input := model.CanvasRegistration{Email: email, Code: "654321"}
	_, err = service.RegisterLocal(ctx, "verified", password, input)
	require.Error(t, err)
	input.Code = "123456"
	user, err := service.RegisterLocal(ctx, "verified", password, input)
	require.NoError(t, err)
	_, err = service.RegisterLocal(ctx, "second", password, input)
	require.Error(t, err)
	_, err = service.LoginLocal(ctx, email, password)
	require.NoError(t, err)
	initial := time.Now()
	model.DB.NowFunc = func() time.Time { return initial.Add(61 * time.Second) }
	token := strings.Repeat("t", 28)
	ok, err = model.IssueCanvasCode(ctx, email, "reset", token)
	require.NoError(t, err)
	require.True(t, ok)
	_, err = model.ResetCanvasPassword(ctx, email, token+"x")
	require.Error(t, err)
	next, err := model.ResetCanvasPassword(ctx, email, token)
	require.NoError(t, err)
	_, err = model.ResetCanvasPassword(ctx, email, token)
	require.Error(t, err)
	_, err = service.LoginLocal(ctx, "verified", password)
	require.Error(t, err)
	current, err := service.LoginLocal(ctx, email, next)
	require.NoError(t, err)
	assert.Equal(t, user.Id, current.Id)
	require.NoError(t, model.DB.Model(user).Update("status", 2).Error)
	_, err = service.LoginLocal(ctx, "verified", next)
	require.Error(t, err)
}

// TestCanvasUsageEvidence 验证互斥通道、上游不一致和 SSE 未完结时不能凭估算值入账。
func TestCanvasUsageEvidence(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		expected *model.CanvasUsage
	}{
		{`{"prompt_tokens": 100, "completion_tokens": 20, "prompt_tokens_details": {"cached_tokens": 10, "cache_write_tokens": 5, "image_tokens": 7, "audio_tokens": 3}, "completion_tokens_details": {"audio_tokens": 9}, "total_tokens": 120}`, &model.CanvasUsage{Input: 75, Output: 11, CacheRead: 10, CacheWrite: 5, ImageInput: 7, AudioInput: 3, AudioOutput: 9}},
		{`{"input_tokens": 10, "output_tokens": 20, "cache_read_input_tokens": 4, "cache_creation_input_tokens": 3, "total_tokens": 37}`, &model.CanvasUsage{Input: 10, Output: 20, CacheRead: 4, CacheWrite: 3}},
		{`{"input_tokens": 10, "output_tokens": 20, "cache_read_input_tokens": 4, "total_tokens": 30}`, &model.CanvasUsage{Input: 6, Output: 20, CacheRead: 4}},
		{`{"input_tokens": 10, "output_tokens": 20, "cache_read_input_tokens": 4}`, nil},
		{`{"input_tokens": 10, "output_tokens": 20, "prompt_tokens": 8}`, nil},
		{`{"prompt_tokens": -1, "completion_tokens": 4}`, nil},
		{`{"prompt_tokens": 10, "completion_tokens": 4, "prompt_tokens_details": {"cached_tokens": 10, "cache_write_tokens": 1}}`, nil},
		{`{"input_tokens": 10, "output_tokens": 20, "output_tokens_details": {"audio_tokens": 21}}`, nil},
	} {
		body := []byte(`{"choices":[{"message":{}}],"usage":` + tc.raw + "}")
		assert.Equal(t, tc.expected, service.CanvasTokenUsage(body, "text"), tc.raw)
	}
	const answer = `data: {"choices":[{}]}`
	const usage = `data: {"choices":[],"usage":{"prompt_tokens":20,"completion_tokens":4}}`
	const done = "data: [DONE]"
	for _, lines := range [][]string{{usage, done}, {answer, usage}, {answer, usage, usage, done}, {answer, done, usage}, {answer, "data: {", done}} {
		var stream service.CanvasStreamUsage
		for _, l := range lines {
			stream.Observe([]byte(l))
		}
		assert.Nil(t, stream.Actual())
	}
	var stream service.CanvasStreamUsage
	for _, l := range []string{": ping", answer, usage, done} {
		stream.Observe([]byte(l))
	}
	assert.Equal(t, &model.CanvasUsage{Input: 20, Output: 4}, stream.Actual())
}

// TestCanvasRequestLimits 校验转发上限、流式用量正文和多媒体计量，拒绝绕过数量约束的嵌套字段。
func TestCanvasRequestLimits(t *testing.T) {
	t.Setenv("CANVAS_TEXT_MAX_OUTPUT_TOKENS", "4096")
	p := service.ProtocolInput{Path: "/v1/chat/completions", Kind: "text", Name: "glm-5.4", Stream: true}
	for _, fields := range []map[string]any{
		{"max_tokens": 4097}, {"max_tokens": 1, "max_completion_tokens": 2},
		{"parameters": map[string]any{"n": 2}}, {"n": 2}, {"stream": "1"}, {"stream_options": "bad"},
	} {
		p.Fields = fields
		_, err := p.CanvasMeter()
		require.ErrorIs(t, err, model.ErrPointInput)
	}
	p.Fields = map[string]any{"max_tokens": 32, "n": 1, "stream": true, "messages": []any{map[string]any{"role": "user", "content": "test"}}}
	usage, err := p.CanvasMeter()
	require.NoError(t, err)
	assert.Positive(t, usage.Input)
	assert.EqualValues(t, 32, usage.Output)
	assert.Contains(t, string(p.Body), `"include_usage":true`)
	p.Kind = "image"
	p.Fields = map[string]any{"image": []string{"a", "b"}, "n": 2, "watermark": false}
	usage, err = p.CanvasMeter()
	require.NoError(t, err)
	assert.Equal(t, &model.CanvasUsage{Input: 2, Output: 2}, usage)
	p.Kind = "video"
	p.Fields = map[string]any{"duration": 10, "content": []map[string]any{{"type": "video_url"}}}
	usage, err = p.CanvasMeter()
	require.NoError(t, err)
	assert.Equal(t, &model.CanvasUsage{VideoWithInput: 1, Output: 10}, usage)
}

// TestCanvasLegacyCancellation 历史画布的预览必须回滚；同一订单树重复提交和取消都不能多扣或多退。
func TestCanvasLegacyCancellation(t *testing.T) {
	root, u := database(t)
	ctx := t.Context()
	const key = "fixture-platform-key"
	const base = "http://127.0.0.1:39555"
	t.Setenv("CREATIVE_MODEL_ALLOWED_HOSTS", "127.0.0.1")
	t.Setenv("YH_PLATFORM_BINDINGS", fmt.Sprintf("test|%s|%x", base, sha256.Sum256([]byte(key))))
	var cfg model.BillingConfig
	require.NoError(t, model.DB.First(&cfg).Error)
	in := model.BillingChange{Reason: "qa", Confirm: true, RequestID: "policy", Revision: cfg.Revision,
		Policy: model.BillingPolicy{Enabled: true, Image: true, Canvas: true, UserJobs: 4,
			MaxPoints: 500, UserPoints: 500, DailyPoints: 100000, Users: []int{u.Id}},
	}
	require.NoError(t, model.SaveBilling(ctx, root, "policy", in))
	in.Revision = 0
	in.Key = key
	in.RequestID = "service"
	in.Service = model.PlatformService{Code: "imageqa", Name: "local", Account: "test", BaseURL: base, Status: "on", Jobs: 3}
	in.Service.Models.Data = []string{"modelqa"}
	require.NoError(t, model.SaveBilling(ctx, root, "service", in))
	in.RequestID = "price"
	in.Key = ""
	in.Price = model.ModelPrice{Code: "qaimage", Business: "canvas", Service: "imageqa", Model: "modelqa", Spec: "1024x1024",
		Unit: "image", Capability: "image", Status: "on", Price: 20, Maximum: 1, Jobs: 3,
	}
	require.NoError(t, model.SaveBilling(ctx, root, "price", in))
	_, err := model.ApplyPoints(ctx, u.Id, u.Id, model.PointCommand{Action: "grant", RequestKey: "fund", Amount: 70})
	require.NoError(t, err)
	task := model.CanvasRequest{RequestID: "legacy", Mode: "points", Nodes: []model.CanvasTask{
		{Code: "qaimage", Key: "a", Prompt: "one", Quantity: 1},
		{Code: "qaimage", Key: "b", After: "a", Prompt: "two", Quantity: 1},
		{Code: "qaimage", Key: "c", Prompt: "three", Quantity: 1},
	}}
	previous := common.CreativeChannelOnly
	common.CreativeChannelOnly = false
	t.Cleanup(func() { common.CreativeChannelOnly = previous })
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("id", u.Id) })
	for _, op := range []string{"catalog", "runs"} {
		r.GET("/"+op, controller.CanvasRead(op))
	}
	r.GET("/audio/:id", controller.CanvasRead("audio"))
	for _, op := range []string{"submit", "quote", "cancel"} {
		r.POST("/"+op, controller.CanvasWrite(op))
	}
	endpoint := func(path string, body any, success bool, target any) {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "POST"
		}
		payload, err := common.Marshal(body)
		require.NoError(t, err)
		resp := httptest.NewRecorder()
		r.ServeHTTP(resp, httptest.NewRequest(method, path, bytes.NewReader(payload)))
		if strings.HasPrefix(path, "/audio/") {
			require.Equal(t, 404, resp.Code)
			return
		}
		require.Equal(t, 200, resp.Code)
		result := struct {
			Success bool
			Data    any
		}{Data: target}
		require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &result))
		require.Equal(t, success, result.Success, path)
		if success {
			require.Contains(t, resp.Header().Get("Cache-Control"), "no-store")
		}
	}
	for _, path := range []string{"/audio/0", "/audio/1", "/runs?id=-1", "/runs?before=abc", "/catalog?user_id=1"} {
		endpoint(path, nil, false, nil)
	}
	for _, path := range []string{"/quote", "/cancel"} {
		endpoint(path, "not a valid payload", false, nil)
	}
	var preview model.CanvasQuote
	endpoint("/quote", task, true, &preview)
	require.EqualValues(t, 60, preview.Total)
	var rows []model.CanvasRunView
	endpoint("/runs", nil, true, &rows)
	require.Empty(t, rows)
	for i, offer := range preview.Offers {
		task.Nodes[i].Quote = offer.Quote
	}
	var run model.CanvasQuote
	endpoint("/submit", task, true, &run)
	require.Positive(t, run.ID)
	replay, err := model.ReserveCanvas(ctx, u.Id, task, true)
	require.NoError(t, err)
	assert.Equal(t, run.ID, replay.ID)
	task.Nodes[0].Prompt = "changed"
	_, err = model.ReserveCanvas(ctx, u.Id, task, true)
	require.ErrorIs(t, err, model.ErrPointConflict)
	_, err = model.CanvasHistory(ctx, root.Id, run.ID, 0, "")
	require.ErrorIs(t, err, model.ErrOperation)
	rows, err = model.CanvasHistory(ctx, u.Id, run.ID, 0, "")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Len(t, rows[0].Nodes, 3)
	assert.EqualValues(t, 60, rows[0].Frozen)
	decision := model.OrderDecision{ID: rows[0].Nodes[0].ID, RequestID: "cancel", Confirm: true, Reason: "qa"}
	require.Error(t, model.CancelCanvas(ctx, root.Id, decision))
	common.CreativeChannelOnly = true
	endpoint("/submit", task, false, nil)
	var restricted model.CanvasCatalog
	endpoint("/catalog", nil, true, &restricted)
	assert.Empty(t, restricted.Offers)
	assert.Zero(t, restricted.Balance)
	endpoint("/cancel", decision, true, nil)
	endpoint("/cancel", decision, false, nil)
	common.CreativeChannelOnly = false
	rows, err = model.CanvasHistory(ctx, u.Id, run.ID, 0, "")
	require.NoError(t, err)
	assert.EqualValues(t, 40, rows[0].Returned)
	assert.EqualValues(t, 20, rows[0].Frozen)
	assert.Equal(t, "a", rows[0].Nodes[1].After)
	var catalog model.CanvasCatalog
	endpoint("/catalog", nil, true, &catalog)
	assert.EqualValues(t, 50, catalog.Balance)
	assert.EqualValues(t, 20, catalog.Frozen)
}
