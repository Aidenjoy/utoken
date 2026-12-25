package router

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestCanvasMembershipHTTP 使用真实注册、Cookie、权限和隔离 SQLite 串联画布接口，不接外部支付或渠道。
func TestCanvasMembershipHTTP(t *testing.T) {
	t.Setenv("CANVAS_EMAIL_VERIFICATION", "false")
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "canvas.db")+"?_pragma=busy_timeout(5000)"), &gorm.Config{})
	require.NoError(t, err)
	prev := model.DB
	setup, login, register, password, turnstile := constant.Setup, common.PasswordLoginEnabled, common.RegisterEnabled, common.PasswordRegisterEnabled, common.TurnstileCheckEnabled
	t.Cleanup(func() {
		conn, _ := db.DB()
		conn.Close()
		model.DB = prev
		constant.Setup, common.PasswordLoginEnabled, common.RegisterEnabled, common.PasswordRegisterEnabled, common.TurnstileCheckEnabled = setup, login, register, password, turnstile
	})
	constant.Setup, common.PasswordLoginEnabled, common.RegisterEnabled, common.PasswordRegisterEnabled, common.TurnstileCheckEnabled = true, true, true, true, false
	model.DB = db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	model.InitCol()
	require.NoError(t, model.MigrateCreativeTables())
	require.NoError(t, model.InitPoints())
	require.NoError(t, model.InitCanvasMembership())
	require.NoError(t, i18n.Init())
	app := gin.New()
	app.Use(sessions.Sessions("session", cookie.NewStore([]byte("canvas-test-only"))))
	setCreativeRouter(app)
	// 步骤1：真实注册关联注册礼与首登礼。后续同日重新登录不重复发放。
	request := func(method, path, body string, ck *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if ck != nil {
			req.AddCookie(ck)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Operation", "1")
		if path == "/api/canvas/orders" {
			req.Header.Set("Idempotency-Key", "mock_order_01")
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		require.Equal(t, want, w.Code, "%s %s %s", method, path, w.Body.String())
		if want == 200 && !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") {
			require.Contains(t, w.Body.String(), `"success":true`, path)
		}
		return w
	}
	const base = "/api/canvas/points"
	const admin = "/api/operation/canvas/"
	const credentials = `{"provider":"local","username":"canvas_member","password":"test-only-pass"}`
	request("GET", base, "", nil, 401)
	registered := request("POST", "/api/user/register", credentials, nil, 200)
	member := registered.Result().Cookies()[0]
	panel := request("GET", base, "", member, 200)
	assert.Contains(t, panel.Body.String(), `"free":"100"`)
	assert.Contains(t, panel.Body.String(), `"status":"none"`)
	member = request("POST", "/api/user/login", credentials, nil, 200).Result().Cookies()[0]
	request("GET", "/api/user/self", "", member, 200)
	request("GET", base+"?user_id=2", "", member, 400)
	request("PUT", base+"/order", `{"order":["member","member","free"]}`, member, 400)
	request("PUT", base+"/order", `{"order":["member","recharge","free"]}`, member, 200)
	assert.Contains(t, request("GET", base, "", member, 200).Body.String(), `"order":["member","recharge","free"]`)
	request("PUT", base+"/order", `{"order":["free","member","recharge"]}`, member, 200)
	// 步骤2：相同筛选条件下，列表只取一页，导出取全部并防止 CSV 公式注入。
	list := request("GET", base+"/details?page_size=1", "", member, 200)
	assert.Contains(t, list.Body.String(), `"total":2`)
	assert.Contains(t, list.Body.String(), `"source":"login"`)
	request("GET", base+"/details?page_size=101", "", member, 400)
	request("GET", base+"/details?from=12&until=11", "", member, 400)
	request("GET", base+"/details?task_type=image", "", member, 400)
	request("GET", base+"/details?tab=expired&task_type=video", "", member, 200)
	request("GET", base+"/details?tab=earned&source=login", "", member, 400)
	request("GET", base+"/export?tab=expired&source=manual", "", member, 400)
	request("GET", base+"/export?tab=expired&source=login&source=member", "", member, 400)
	assert.Contains(t, request("GET", base+"/details?tab=expired", "", member, 200).Body.String(), `"items":[]`)
	csvPage := request("GET", base+"/export?tab=earned", "", member, 200)
	assert.Contains(t, csvPage.Header().Get("Content-Disposition"), "points-earned.csv")
	assert.True(t, strings.HasPrefix(csvPage.Body.String(), "\ufeff"))
	rows, err := csv.NewReader(strings.NewReader(csvPage.Body.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 3)
	assert.Equal(t, "20", rows[1][5])
	assert.Equal(t, "80", rows[2][5])
	assert.Contains(t, request("GET", base+"/details?until=1", "", member, 200).Body.String(), `"items":[]`)
	// 步骤3：试算使用可信单价，独立扣退按镜头回溯，切换身份不泄露另一用户数据。
	const usage = `{"model":"wan3.0-video","spec":"720p","usage":{"input":0,"output":5,"cache_read":0,"cache_write":0,"video_with_input":0,"video_without_input":0}}`
	price := request("POST", base+"/quote", usage, member, 200)
	assert.Contains(t, price.Body.String(), `"amount":"3.00000000"`)
	assert.Contains(t, price.Body.String(), `"points":"94"`)
	request("GET", base+"/charges/yh_123", "", member, 404)
	request("GET", base+"/rates", "", member, 200)
	u, err := model.GetUserByUsername("canvas_member")
	require.NoError(t, err)
	debit, err := model.ApplyPoints(t.Context(), u.Id, u.Id, model.PointCommand{Canvas: true, Action: "debit", RequestKey: "canvas_test_spend", Amount: 30, TaskID: "yh_100", TaskType: "image", Project: "=1+2", Model: "demo", Detail: "两张"})
	require.NoError(t, err)
	_, err = model.ApplyPoints(t.Context(), u.Id, u.Id, model.PointCommand{Canvas: true, Action: "refund", RequestKey: "canvas_test_refund", DebitRecordID: debit.Entry.ID})
	require.NoError(t, err)
	spent := request("GET", base+"/details?tab=spent&model=demo&task_type=image&page_size=2", "", member, 200)
	assert.Contains(t, spent.Body.String(), `"total":4`)
	assert.Contains(t, spent.Body.String(), `"action":"refund"`)
	exported := request("GET", base+"/export?tab=spent&model=demo&task_type=image", "", member, 200)
	assert.Equal(t, 4, strings.Count(exported.Body.String(), "'=1+2"))
	assert.NotContains(t, request("GET", base+"/export?tab=spent&model=other", "", member, 200).Body.String(), "yh_100")
	// 步骤4：核对版本、实时角色与跨站保护，使用管理查询返回的完整数据保存。
	operator := request("POST", "/api/user/register", `{"username":"canvas_admin","password":"test-only-pass"}`, nil, 200).Result().Cookies()[0]
	assert.Contains(t, request("GET", base+"/details?tab=spent", "", operator, 200).Body.String(), `"total":0`)
	require.NoError(t, db.Model(&model.User{}).Where("username = ?", "canvas_admin").Update("role", common.RoleAdminUser).Error)
	for _, path := range []string{"benefits", "products", "pricing", "access"} {
		request("GET", admin+path, "", member, 403)
		request("PUT", admin+path, "{}", member, 403)
		get := request("GET", admin+path, "", operator, 200)
		var response struct {
			Data json.RawMessage `json:"data"`
		}
		require.NoError(t, common.Unmarshal(get.Body.Bytes(), &response))
		body := string(response.Data)
		if path == "benefits" {
			body = strings.Replace(body, `"email":"server@yundashi.com"`, `"email":"help@example.invalid"`, 1)
		}
		put := request("PUT", admin+path, body, operator, 200)
		assert.Contains(t, put.Body.String(), `"revision":1`)
		request("PUT", admin+path, body, operator, 409)
	}
	assert.Contains(t, request("GET", base, "", member, 200).Body.String(), "help@example.invalid")
	for _, path := range []string{"users", "accounts", "accounts/" + strconv.Itoa(u.Id) + "/flows", "accounts/" + strconv.Itoa(u.Id) + "/batches", "usage"} {
		request("GET", admin+path, "", member, 403)
		request("GET", admin+path+"?page_size=101", "", operator, 400)
		request("GET", admin+path, "", operator, 200)
	}
	request("GET", admin+"accounts/abc/flows", "", operator, 400)
	request("GET", "/api/canvas/permissions", "", operator, 200)
	request("POST", admin+"users", `{"action":"create","username":"created_qa","role":1,"password":"qa-user-123"}`, operator, 200)
	assert.Contains(t, request("GET", admin+"users?username=created_qa", "", operator, 200).Body.String(), `"total":1`)
	request("POST", admin+"users", `{"action":"create","username":"bad","password":"123"}`, operator, 400)
	request("POST", admin+"users", `{"action":"delete","ids":[`+strconv.Itoa(u.Id)+`]}`, operator, 409)
	for _, origin := range []string{"", "https://outside.invalid"} {
		req := httptest.NewRequest("PUT", admin+"benefits", strings.NewReader("{}"))
		req.AddCookie(operator)
		req.Header.Set("Content-Type", "application/json")
		if origin != "" {
			req.Header.Set("Origin", origin)
			req.Header.Set("X-Operation", "1")
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		assert.Equal(t, 403, w.Code)
	}
	require.NoError(t, db.Model(&model.User{}).Where("username = ?", "canvas_admin").Update("role", common.RoleOperator).Error)
	request("GET", admin+"products", "", operator, 403)
	// 步骤5：未配置签约/支付时仍可确认报价，禁止伪造价格和发分。
	catalog := request("GET", "/api/canvas/shop", "", member, 200)
	assert.Equal(t, 21, strings.Count(catalog.Body.String(), `"purchasable":true`))
	selection := `{"id":"light","cycle":"once","kind":"pack","revision":1}`
	quote := request("POST", "/api/canvas/shop/quote", selection, member, 200)
	assert.Contains(t, quote.Body.String(), `"payable_cents":49900`)
	checkout := strings.TrimSuffix(selection, "}") + `,"method":"demo_scan","payable_cents":49900}`
	request("POST", "/api/canvas/orders", strings.Replace(checkout, "49900", "1", 1), member, 409)
	blocked := request("POST", "/api/canvas/orders", checkout, member, 503)
	assert.Contains(t, blocked.Body.String(), "PAYMENT_UNAVAILABLE")
	request("GET", "/api/canvas/orders/1", "", member, 404)
	request("POST", "/api/canvas/orders/1/cancel", "{}", member, 404)
	request("POST", "/api/canvas/membership/cancel", `{"plan_id":"standard","expires_at":1}`, member, 409)
	assert.Contains(t, request("GET", base, "", member, 200).Body.String(), `"total":"100"`)
	// 步骤6：过期日按原批截止秒过滤，列表和下载只显示本次过期的余量。
	debit, err = model.ApplyPoints(t.Context(), u.Id, u.Id, model.PointCommand{Canvas: true, Action: "debit", RequestKey: "canvas_use_login", Amount: 12, TaskID: "yh_102", TaskType: "image", Model: "demo", Detail: "2K · 输出1张"})
	require.NoError(t, err)
	var loginBatch model.PointBatch
	require.NoError(t, db.Where("user_id=? AND source=?", u.Id, "login").First(&loginBatch).Error)
	at := loginBatch.ExpiresAt
	db.NowFunc = func() time.Time { return time.Unix(at, 0) }
	filter := "?tab=expired&source=login&from=" + strconv.FormatInt(at, 10) + "&until=" + strconv.FormatInt(at+1, 10)
	expired := request("GET", base+"/details"+filter+"&page_size=1", "", member, 200)
	assert.Contains(t, expired.Body.String(), `"total":1`)
	assert.Contains(t, expired.Body.String(), `"original_points":"20"`)
	assert.Contains(t, expired.Body.String(), `"points":"8"`)
	assert.Contains(t, request("GET", base+"/details?tab=expired&until="+strconv.FormatInt(at, 10), "", member, 200).Body.String(), `"total":0`)
	assert.NotContains(t, request("GET", base+"/details"+filter, "", operator, 200).Body.String(), strconv.FormatInt(loginBatch.ID, 10))
	file := request("GET", base+"/export"+filter, "", member, 200)
	assert.Contains(t, file.Header().Get("Content-Disposition"), "points-expired.csv")
	rows, err = csv.NewReader(strings.NewReader(file.Body.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Len(t, rows[1], 11)
	assert.Equal(t, []string{"\ufeff过期时间", "积分来源", "获取详情", "原始获取时间", "原始到账积分", "本次过期积分", "批次编号", "任务类型", "项目名称", "任务 ID", "模型"}, rows[0])
	assert.Equal(t, []string{time.Unix(at, 0).In(time.FixedZone("UTC+8", 8*3600)).Format(time.DateTime), "login", "每日登录"}, rows[1][:3])
	assert.Equal(t, []string{"20", "8"}, rows[1][4:6])
	assert.Contains(t, expired.Body.String(), `"batch_id":"`+rows[1][6]+`"`)
	assert.NotContains(t, expired.Body.String(), `"task_detail"`)
	// 到期后退回的分录同时保留原到账事由和任务摘要，旧 CSV 仍按原有列顺序返回。
	_, err = model.ApplyPoints(t.Context(), u.Id, u.Id, model.PointCommand{Canvas: true, Action: "refund", RequestKey: "canvas_return_login", DebitRecordID: debit.Entry.ID})
	require.NoError(t, err)
	returnFilter := filter + "&task_type=image&model=demo"
	returned := request("GET", base+"/details"+returnFilter, "", member, 200)
	assert.Contains(t, returned.Body.String(), `"task_detail":"2K · 输出1张"`)
	assert.Contains(t, returned.Body.String(), `"detail":"每日登录"`)
	withTask := request("GET", base+"/export"+returnFilter+"&include_task_detail=true", "", member, 200)
	rows, err = csv.NewReader(strings.NewReader(withTask.Body.String())).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Len(t, rows[0], 12)
	assert.Equal(t, "任务详情", rows[0][11])
	assert.Equal(t, []string{"yh_102", "demo", "2K · 输出1张"}, rows[1][9:])
	request("GET", base+"/export?tab=spent&include_task_detail=true", "", member, 400)
	// 步骤7：账本生成的本人任务使用网页会话查账。另一用户即使持有相同任务号也不得看到扣退。
	t.Setenv("CANVAS_VIDEO_MAX_TOKENS", "10000")
	_, err = model.ApplyPoints(t.Context(), u.Id, u.Id, model.PointCommand{Action: "grant", Canvas: true, Source: "register", Amount: 500, ExpiresAt: at + 3600, RequestKey: "video_budget"})
	require.NoError(t, err)
	task, created, err := model.BeginCompatRequest(t.Context(), model.CompatRequest{
		UserID: u.Id, TokenID: 73, ServiceID: model.ChannelServiceID, RequestHash: "canvas_web_video",
		Kind: "video", Model: "doubao-seedance-2.0", Spec: "720p", Digest: "canvas_video",
		Meter: &model.CanvasUsage{Output: 5}, MeterProject: "短片",
	})
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, task.Finish("accepted", 200, "application/json", "video_demo", nil))
	chargeURL := base + "/charges/" + task.PublicID()
	assert.Contains(t, request("GET", chargeURL, "", member, 200).Body.String(), `"status":"frozen"`)
	request("GET", chargeURL, "", operator, 404)
	body := []byte(`{"id":"` + task.PublicID() + `","status":"succeeded"}`)
	_, err = task.CompleteVideo(t.Context(), body, &model.CanvasUsage{VideoWithoutInput: 3000, Spec: "720p"})
	require.NoError(t, err)
	var charged struct {
		Data model.CanvasCharge `json:"data"`
	}
	require.NoError(t, common.Unmarshal(request("GET", chargeURL, "", member, 200).Body.Bytes(), &charged))
	require.NotNil(t, charged.Data.Actual)
	assert.Equal(t, "partial", charged.Data.Status)
	assert.EqualValues(t, 359, charged.Data.Estimate.Points)
	assert.EqualValues(t, 4, charged.Data.ChargedPoints)
	assert.EqualValues(t, 355, charged.Data.ReturnedPoints)
	assert.Equal(t, "0.13800000", charged.Data.Actual.Amount)
	request("GET", chargeURL, "", operator, 404)
	videoCSV := request("GET", base+"/export?tab=spent&task_type=video", "", member, 200)
	assert.Equal(t, 2, strings.Count(videoCSV.Body.String(), "短片"))
}
