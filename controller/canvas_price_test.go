package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// canvasRelayFixture 独立保存每个用例的受管渠道响应、请求凭据与模拟调用计数。
type canvasRelayFixture struct {
	db                    *gorm.DB
	user, admin           *model.User
	calls, polls          atomic.Int32
	terminal, imageResult atomic.Value
	auth, project         string
	request               func(path, key, body string, want int) *httptest.ResponseRecorder
}

// newCanvasRelayFixture 创建仅指向本机的模拟渠道及临时账本，账号从零余额开始。
func newCanvasRelayFixture(t *testing.T) *canvasRelayFixture {
	t.Helper()
	ctx := t.Context()
	db, err := gorm.Open(sqlite.Open(t.TempDir()+"/pricing.db"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	old, secret := model.DB, common.CryptoSecret
	t.Cleanup(func() { model.DB, common.CryptoSecret = old, secret; conn.Close() })
	t.Setenv("CREATIVE_MODEL_ALLOW_LOOPBACK", "true")
	t.Setenv("CANVAS_POINTS_BILLING", "true")
	t.Setenv("CANVAS_VIDEO_MAX_TOKENS", "")
	t.Setenv("CRYPTO_SECRET", "price-test-secret")
	t.Setenv("YUNDASHI_API_KEY", "")
	model.DB, common.CryptoSecret = db, "price-test-secret"
	require.NoError(t, model.MigrateCreativeTables())
	require.NoError(t, model.InitPoints())
	// 先建本站账号再启用赠分，保持本用例从零余额开始。
	user, err := model.CreateLocalAccount(ctx, "channel_user", "demo-password")
	require.NoError(t, err)
	require.NoError(t, model.InitCanvasMembership())
	admin := model.User{Username: "channel_admin", Role: common.RoleRootUser}
	require.NoError(t, admin.Insert())
	token := 7001
	require.NoError(t, model.ImportCompatCredential(model.CompatCredential{Kind: "api", Digest: model.CompatDigest("test-model"), UserID: user.Id, TokenID: &token, ExpiresAt: time.Now().Unix() + 3600, AllowPoints: true}))

	// 步骤1：仅把模型目录和生成协议指向本机，所有请求都经过项目现有的凭证、授权和渠道解析。
	f := &canvasRelayFixture{db: db, user: user, admin: &admin, auth: "Bearer sk-test-model"}
	f.terminal.Store(`{"id":"task123","status":"expired"}`)
	f.imageResult.Store(`{"data":[{"url":"https://example.invalid/test.png"}]}`)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("X-Canvas-Project"))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"doubao-seedream-5-5","type":"image"},{"id":"doubao-seedance-2.0","type":"video"},{"id":"glm-5.4","type":"text"},{"id":"qa-unpriced","type":"text"}]}`)
		case "/v1/chat/completions":
			fmt.Fprint(w, `{"choices":[{"message":{"content":"OK"}}]}`)
		case "/v1/images/generations":
			f.calls.Add(1)
			fmt.Fprint(w, f.imageResult.Load())
		case "/api/video/channel":
			fmt.Fprint(w, `{"success":true,"message":"","data":{"model":"doubao-seedance-2.0","channel_id":1,"channel_name":"test","channel_type":63,"source":"preview","binding_required":true,"asset_upload_enabled":true}}`)
		case "/api/v3/contents/generations/tasks":
			f.calls.Add(1)
			fmt.Fprint(w, `{"id":"task123"}`)
		case "/api/v3/contents/generations/tasks/task123":
			f.polls.Add(1)
			fmt.Fprint(w, f.terminal.Load())
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	cfg := model.ChannelChange{ChannelFields: model.ChannelFields{Name: "test", Enabled: true, BaseURL: upstream.URL}, Key: "test-shared-key", Reason: "test", Confirm: true, RequestID: "test_channel"}
	channel, err := model.ChangeChannel(ctx, &admin, "save", cfg)
	require.NoError(t, err)
	for _, kind := range []string{"image", "video", "text"} {
		channel, err = model.ChangeChannel(ctx, &admin, "sync", model.ChannelChange{Category: kind, Confirm: true, Reason: "test", RequestID: "sync_" + kind, Revision: channel.Revision})
		require.NoError(t, err)
	}
	app := gin.New()
	app.GET("/v1/modelsinfo/canvas", middleware.CompatTokenAuth(), CompatModels)
	app.POST("/v1/chat/completions", middleware.CompatTokenAuth(), CompatRelay)
	app.POST("/v1/images/generations", middleware.CompatTokenAuth(), CompatRelay)
	app.POST("/v1/video/generations", middleware.CompatTokenAuth(), CompatRelay)
	app.GET("/v1/tasks/:id", middleware.CompatTokenAuth(), CompatTask)
	f.request = func(path, key, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", f.auth)
		if f.project != "" {
			r.Header.Set("X-Canvas-Project", f.project)
		}
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		require.Equal(t, want, w.Code, w.Body.String())
		return w
	}
	return f
}

// TestCanvasPriceRelay 验证实际兼容协议、授权令牌、本地渠道、任务重查和 SQLite 账本的闭环。
func TestCanvasPriceRelay(t *testing.T) {
	ctx := t.Context()
	f := newCanvasRelayFixture(t)
	db, user, admin := f.db, f.user, f.admin
	calls, polls, terminal, request := &f.calls, &f.polls, &f.terminal, f.request
	// 步骤2：缺键、超额和歧义数量不能穿透上游；同键回放本地结果。
	const path = "/v1/images/generations"
	const body = `{"model":"doubao-seedream-5-5","size":"2K","prompt":"test","n":1}`
	catalog := request("/v1/modelsinfo/canvas?type=image&tag="+url.QueryEscape("图片模型"), "", "", 200)
	assert.Contains(t, catalog.Body.String(), "doubao-seedream-5-5")
	assert.Contains(t, catalog.Body.String(), `"multiplier":"1"`)
	assert.NotContains(t, catalog.Body.String(), "glm-5.4")
	other := request("/v1/modelsinfo/canvas?type=image&tag="+url.QueryEscape("语言模型"), "", "", 200)
	assert.NotContains(t, other.Body.String(), "doubao-seedream-5-5")
	request("/v1/chat/completions", "", `{"model":"glm-5.4","messages":[{"role":"user","content":"ok"}]}`, 400)
	request(path, "", body, 400)
	request(path, "one", body, 402)
	_, err := model.ApplyPoints(ctx, user.Id, user.Id, model.PointCommand{Canvas: true, Action: "grant", Source: "register", RequestKey: "register", Amount: 2000, ExpiresAt: time.Now().Unix() + 3600})
	require.NoError(t, err)
	request(path, "bad", strings.Replace(body, `"n":1`, `"parameters":{"n":2}`, 1), 400)
	request(path, "many", strings.Replace(body, `"n":1`, `"n":999999`, 1), 400)
	f.project = "bad%0Dname"
	request(path, "one", body, 400)
	f.project = url.PathEscape("样片 A+B")
	result := request(path, "one", body, 200)
	id := result.Header().Get("X-Task-Id")
	require.NotZero(t, taskNumber(id))
	replay := request(path, "one", body, 200)
	assert.Equal(t, id, replay.Header().Get("X-Task-Id"))
	request(path, "one", strings.Replace(body, "test", "changed", 1), 409)
	f.project = "other"
	request(path, "one", body, 409)
	f.project = ""
	spent, _, err := model.CanvasDetails(ctx, user.Id, model.CanvasDetailQuery{Tab: "spent"})
	require.NoError(t, err)
	require.Len(t, spent, 1)
	assert.Equal(t, "样片 A+B", spent[0].Project)
	assert.EqualValues(t, 1, calls.Load())
	image, err := model.ReadCanvasCharge(ctx, user.Id, taskNumber(id))
	require.NoError(t, err)
	assert.Equal(t, "settled", image.Status)
	assert.EqualValues(t, 7, image.ChargedPoints)
	// 步骤3：动态任务固定预扣 25 万 Token，低于标准会员的并发限制按用户生效。
	const video = "/v1/video/generations"
	const payload = `{"model":"doubao-seedance-2.0","duration":5,"prompt":"test","resolution":"720p"}`
	request(video, "video", strings.Replace(payload, "720p", "8k", 1), 400)
	t.Setenv("CANVAS_VIDEO_MAX_TOKENS", "10000")
	var jobs []string
	for i := 0; i < 4; i++ {
		jobs = append(jobs, request(video, fmt.Sprintf("dynamic_%d", i), payload, 200).Header().Get("X-Task-Id"))
	}
	require.Contains(t, request(video, "fifth", payload, 429).Body.String(), "concurrency_limit")
	require.Equal(t, jobs[0], request(video, "dynamic_0", payload, 200).Header().Get("X-Task-Id"))
	require.EqualValues(t, 5, calls.Load())
	for _, job := range jobs[1:] {
		request("/v1/tasks/"+job, "", "", 200)
	}
	dynamicID := taskNumber(jobs[0])
	estimate, err := model.ReadCanvasCharge(ctx, user.Id, dynamicID)
	require.NoError(t, err)
	require.EqualValues(t, 359, estimate.Estimate.Points)
	require.EqualValues(t, 250000, estimate.Estimate.Usage.VideoWithoutInput)
	// 已受理任务不能按新上限、前端自报值或缺失的 usage 收取积分。
	t.Setenv("CANVAS_VIDEO_MAX_TOKENS", "1")
	const succeeded = `{"id":"task123","status":"succeeded","resolution":"720p","content":{"video_url":"https://example.invalid/test.mp4"}`
	for _, suffix := range []string{`}`, `,"usage":{"completion_tokens":-1}}`, `,"usage":{"completion_tokens":3000,"total_tokens":3500}}`} {
		terminal.Store(succeeded + suffix)
		request("/v1/tasks/"+jobs[0], "", "", 503)
		held, err := model.ReadCanvasCharge(ctx, user.Id, dynamicID)
		require.NoError(t, err)
		require.Equal(t, "review", held.Status)
		require.Zero(t, held.ReturnedPoints)
		require.Zero(t, held.ChargedPoints)
	}
	request(video, "dynamic_0", payload, 503)
	terminal.Store(`{"id":"task123","status":"failed"}`)
	request("/v1/tasks/"+jobs[0], "", "", 503)
	terminal.Store(succeeded + `,"usage":{"completion_tokens":3000,"total_tokens":3000}}`)
	request("/v1/tasks/"+jobs[0], "", "", 200)
	request("/v1/tasks/"+jobs[0], "", "", 200)
	charged, err := model.ReadCanvasCharge(ctx, user.Id, dynamicID)
	require.NoError(t, err)
	assert.EqualValues(t, 4, charged.ChargedPoints)
	assert.EqualValues(t, 355, charged.ReturnedPoints)
	require.NotNil(t, charged.Actual)
	assert.Equal(t, "0.13800000", charged.Actual.Amount)
	assert.EqualValues(t, 3000, charged.Actual.Usage.VideoWithoutInput)
	assert.EqualValues(t, 8, polls.Load())
	// 隔离配置改为按秒后，超时只释放一次。
	terminal.Store(`{"id":"task123","status":"expired"}`)
	polls.Store(0)
	prices, err := model.ReadCanvasPricing(ctx)
	require.NoError(t, err)
	for i := range prices.Items {
		p := &prices.Items[i]
		if p.Model == "doubao-seedream-5-5" {
			p.Tags = []string{"语言模型"}
		}
		if p.Model == "doubao-seedance-2.0" {
			value := "0.6"
			p.Mode = "second"
			p.Unit, p.Output, p.VideoWithInput, p.VideoWithoutInput = "second", &value, nil, nil
		}
	}
	_, err = model.SaveCanvasPricing(ctx, admin.Id, prices)
	require.NoError(t, err)
	// 同一凭证立即按新标签筛选，标签不能把图片模型变成文本协议。
	oldTag := request("/v1/modelsinfo/canvas?type=image&tag="+url.QueryEscape("图片模型"), "", "", 200)
	assert.NotContains(t, oldTag.Body.String(), "doubao-seedream-5-5")
	newTag := request("/v1/modelsinfo/canvas?type=image&tag="+url.QueryEscape("语言模型"), "", "", 200)
	var directory struct {
		Data []struct {
			ID, Type string
			Tags     []string
		}
	}
	require.NoError(t, common.Unmarshal(newTag.Body.Bytes(), &directory))
	require.Len(t, directory.Data, 1)
	assert.Equal(t, "doubao-seedream-5-5", directory.Data[0].ID)
	assert.Equal(t, "image", directory.Data[0].Type)
	assert.Equal(t, []string{"语言模型"}, directory.Data[0].Tags)
	textOnly := request("/v1/modelsinfo/canvas?type=text&tag="+url.QueryEscape("语言模型"), "", "", 200)
	assert.NotContains(t, textOnly.Body.String(), "doubao-seedream-5-5")
	assert.Contains(t, textOnly.Body.String(), "glm-5.4")
	// 同步来的新型号没有基准价，不能阻止保存其他型号，也不能被误标成已有报价。
	rates, err := model.ReadCanvasRates(ctx)
	require.NoError(t, err)
	assert.Contains(t, rates.Items, model.CanvasRate{Model: "qa-unpriced", Unit: "million_tokens", Mode: "token", Multiplier: "1", Priced: false})
	submit := request(video, "video", payload, 200)
	videoID := submit.Header().Get("X-Task-Id")
	require.NotZero(t, taskNumber(videoID))
	for range 2 {
		request("/v1/tasks/"+videoID, "", "", 200)
	}
	assert.EqualValues(t, 6, calls.Load())
	charge, err := model.ReadCanvasCharge(ctx, user.Id, taskNumber(videoID))
	require.NoError(t, err)
	assert.Equal(t, "refunded", charge.Status)
	assert.EqualValues(t, 94, charge.ReturnedPoints)
	balance, err := model.ApplyPoints(ctx, user.Id, user.Id, model.PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.Zero(t, balance.Frozen)
	assert.EqualValues(t, 1989, balance.Balance)
	// 步骤4：模拟客户端离线。后台只回查有权限且超过一分钟未查询的冻结任务。
	orphan := taskNumber(request(video, "orphan", payload, 200).Header().Get("X-Task-Id"))
	require.NotZero(t, orphan)
	require.NoError(t, service.RecoverCanvasVideos(ctx))
	assert.EqualValues(t, 1, polls.Load())
	require.NoError(t, db.Model(&model.CompatRequest{}).Where("id=?", orphan).UpdateColumn("update_time", time.Now().Add(-2*time.Minute)).Error)
	require.NoError(t, service.RecoverCanvasVideos(ctx))
	require.NoError(t, service.RecoverCanvasVideos(ctx))
	assert.EqualValues(t, 2, polls.Load())
	recovered, err := model.ReadCanvasCharge(ctx, user.Id, orphan)
	require.NoError(t, err)
	assert.Equal(t, "refunded", recovered.Status)
	revoked := taskNumber(request(video, "revoked", payload, 200).Header().Get("X-Task-Id"))
	require.NoError(t, model.RevokeCompatCredential(model.CompatDigest("test-model")))
	require.NoError(t, db.Model(&model.CompatRequest{}).Where("id=?", revoked).UpdateColumn("update_time", time.Now().Add(-2*time.Minute)).Error)
	require.Error(t, service.RecoverCanvasVideos(ctx))
	assert.EqualValues(t, 2, polls.Load())
	// 步骤5：未授权积分的旧令牌在受管计费开启时不能通过省略项目名绕过扣费。关闭后沿用独立旧协议。
	legacyToken := 7002
	require.NoError(t, model.ImportCompatCredential(model.CompatCredential{Kind: "api", Digest: model.CompatDigest("legacy"), UserID: user.Id, TokenID: &legacyToken, ExpiresAt: time.Now().Unix() + 3600}))
	f.auth = "Bearer sk-legacy"
	before := calls.Load()
	request(path, "", body, 403)
	request(path, "legacy_key", body, 403)
	assert.Equal(t, before, calls.Load())
	t.Setenv("CANVAS_POINTS_BILLING", "false")
	unmetered := taskNumber(request(path, "", body, 200).Header().Get("X-Task-Id"))
	require.NotZero(t, unmetered)
	_, err = model.ReadCanvasCharge(ctx, user.Id, unmetered)
	require.ErrorIs(t, err, model.ErrCanvasNotFound)
}

// TestCanvasRelayMeterEvidence 验证图片缺项不退款、明确失败可退款，视频矛盾计量需等同一任务补齐。
func TestCanvasRelayMeterEvidence(t *testing.T) {
	f := newCanvasRelayFixture(t)
	ctx, uid := t.Context(), f.user.Id
	_, err := model.ApplyPoints(ctx, uid, uid, model.PointCommand{Canvas: true, Action: "grant", Source: "register", RequestKey: "register", Amount: 500, ExpiresAt: time.Now().Unix() + 3600})
	require.NoError(t, err)
	// 步骤1：单图沿用渠道错误协议，多图仅在所有图片已知或整单明确失败时结算。
	const path = "/v1/images/generations"
	for _, tc := range []struct {
		key, result, status string
		count, code         int
		charged, returned   int64
	}{
		{"short_failure", `{"data":[{"error":"failed"}]}`, "review", 2, 502, 0, 0},
		{"short_success", `{"data":[{"url":"https://example.invalid/ok"}]}`, "review", 2, 502, 0, 0},
		{"single_failure", `{"data":[{"error":"failed"}]}`, "refunded", 1, 502, 0, 7},
		{"batch_failure", `{"success":false,"data":[{"error":"failed"}]}`, "refunded", 2, 502, 0, 14},
		{"mixed", `{"data":[{"error":"failed"},{"url":"https://example.invalid/ok"}]}`, "partial", 2, 200, 7, 7},
	} {
		f.imageResult.Store(tc.result)
		body := fmt.Sprintf(`{"model":"doubao-seedream-5-5","size":"2K","prompt":"test","n":%d}`, tc.count)
		id := f.request(path, tc.key, body, tc.code).Header().Get("X-Task-Id")
		if tc.status == "review" {
			before := f.calls.Load()
			assert.Equal(t, id, f.request(path, tc.key, body, 202).Header().Get("X-Task-Id"))
			assert.Equal(t, before, f.calls.Load())
			logs, err := model.ListCanvasUsage(ctx, model.CanvasAdminFilter{RequestID: id, Page: 1, PageSize: 20})
			require.NoError(t, err)
			assert.Zero(t, logs.Total)
		}
		charge, err := model.ReadCanvasCharge(ctx, uid, taskNumber(id))
		require.NoError(t, err, tc.key)
		assert.Equal(t, tc.status, charge.Status, tc.key)
		assert.Equal(t, tc.charged, charge.ChargedPoints, tc.key)
		assert.Equal(t, tc.returned, charge.ReturnedPoints, tc.key)
	}
	// 步骤2：按秒双价的终态中，任一方向的时长冲突都应保留预扣，不得按某一份计量直接结算。
	prices, err := model.ReadCanvasPricing(ctx)
	require.NoError(t, err)
	input, output := "0.3", "0.6"
	prices.Replace = true
	prices.Items = []model.CanvasPrice{{Model: "doubao-seedance-2.0", Mode: "second_io", Spec: "720p", Unit: "second", Input: &input, Output: &output, Multiplier: "1"}}
	_, err = model.SaveCanvasPricing(ctx, f.admin.Id, prices)
	require.NoError(t, err)
	const payload = `{"model":"doubao-seedance-2.0","duration":5,"prompt":"test","resolution":"720p"}`
	id := f.request("/v1/video/generations", "duration", payload, 200).Header().Get("X-Task-Id")
	const result = `{"id":"task123","status":"succeeded","resolution":"720p","content":{"video_url":"https://example.invalid/test.mp4"},"duration":5,"input_duration":0,"usage":`
	for _, usage := range []string{`{"output_seconds":6,"input_seconds":0}`, `{"output_seconds":5,"input_seconds":1}`} {
		f.terminal.Store(result + usage + "}")
		f.request("/v1/tasks/"+id, "", "", 503)
		held, err := model.ReadCanvasCharge(ctx, uid, taskNumber(id))
		require.NoError(t, err)
		assert.Equal(t, "review", held.Status)
		assert.Zero(t, held.ChargedPoints)
		assert.Zero(t, held.ReturnedPoints)
	}
	f.terminal.Store(result + `{"output_seconds":5,"input_seconds":0}}`)
	f.request("/v1/tasks/"+id, "", "", 200)
	charge, err := model.ReadCanvasCharge(ctx, uid, taskNumber(id))
	require.NoError(t, err)
	assert.Equal(t, "settled", charge.Status)
	assert.EqualValues(t, 94, charge.ChargedPoints)
}
