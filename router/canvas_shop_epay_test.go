package router

import (
	"crypto/md5"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const canvasTestEpayKey = "isolated-signing-fixture"

// fixtureEpaySignature 根据既有协议独立构造本地测试报文，不连接网关。
func fixtureEpaySignature(fields map[string]string) string {
	var pairs []string
	for k, v := range fields {
		if k != "sign" && k != "sign_type" && v != "" {
			pairs = append(pairs, k+"="+v)
		}
	}
	slices.Sort(pairs)
	return fmt.Sprintf("%x", md5.Sum([]byte(strings.Join(pairs, "&")+canvasTestEpayKey)))
}

// TestCanvasShopEpayHTTP 经真实路由验证画布与桌面订单分流，只使用隔离站点和本地签名通知。
func TestCanvasShopEpayHTTP(t *testing.T) {
	t.Setenv("CANVAS_EMAIL_VERIFICATION", "false")
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "canvas.db")+"?_pragma=busy_timeout(5000)"), &gorm.Config{})
	require.NoError(t, err)
	prev := model.DB
	setup, register, password, turnstile := constant.Setup, common.RegisterEnabled, common.PasswordRegisterEnabled, common.TurnstileCheckEnabled
	secret := common.CryptoSecret
	t.Cleanup(func() {
		conn, _ := db.DB()
		conn.Close()
		model.DB = prev
		common.CryptoSecret = secret
		constant.Setup, common.RegisterEnabled, common.PasswordRegisterEnabled, common.TurnstileCheckEnabled = setup, register, password, turnstile
	})
	constant.Setup, common.RegisterEnabled, common.PasswordRegisterEnabled, common.TurnstileCheckEnabled = true, true, true, false
	common.CryptoSecret = "isolated-canvas-epay-secret"
	t.Setenv("POINTS_EPAY_ENABLED", "true")
	t.Setenv("POINTS_EPAY_COMPLIANCE", "v1")
	t.Setenv("POINTS_EPAY_PID", "fixture")
	t.Setenv("POINTS_EPAY_KEY", canvasTestEpayKey)
	t.Setenv("POINTS_EPAY_ADDRESS", "https://pay.example.invalid")
	t.Setenv("POINTS_EPAY_PUBLIC_URL", "https://site.example.invalid")
	t.Setenv("POINTS_EPAY_METHODS", "test_form")
	t.Setenv("POINTS_EPAY_PRICES", `{"200":125}`)
	model.DB = db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	model.InitCol()
	require.NoError(t, model.MigrateCreativeTables())
	require.NoError(t, model.InitPoints())
	require.NoError(t, model.InitCanvasMembership())
	require.NoError(t, i18n.Init())
	app := gin.New()
	app.Use(sessions.Sessions("session", cookie.NewStore([]byte("epay-test-only"))))
	setCreativeRouter(app)

	var member *http.Cookie
	request := func(method, path, body, key string, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Operation", "1")
		if member != nil {
			r.AddCookie(member)
		}
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		require.Equal(t, status, w.Code, "%s %s", method, path)
		return w
	}
	reg := request("POST", "/api/user/register", `{"username":"epay_member","password":"isolated-test-only"}`, "", 200)
	require.NotEmpty(t, reg.Result().Cookies())
	member = reg.Result().Cookies()[0]
	user, err := model.GetUserByUsername("epay_member")
	require.NoError(t, err)
	const orders = "/api/canvas/orders"
	const buy = `{"id":"light","kind":"pack","cycle":"once","revision":0,"method":"test_form","payable_cents":49900}`
	checkout := func(body, key string) model.CanvasOrder {
		t.Helper()
		w := request("POST", orders, body, key, 200)
		assert.Contains(t, w.Header().Get("Cache-Control"), "no-store")
		assert.NotContains(t, w.Body.String(), canvasTestEpayKey)
		var reply struct{ Data model.CanvasOrder }
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &reply))
		return reply.Data
	}
	// 步骤1：相同意图重放相同快照。支付表单只在下单时返回，不能伪装为扫码材料。
	order := checkout(buy, "buy_pack")
	require.NotNil(t, order.PaymentForm)
	assert.Equal(t, "pending", order.Status)
	assert.Nil(t, order.QRCode)
	assert.Equal(t, "success", order.PaymentForm.Message)
	assert.Equal(t, "https://pay.example.invalid/submit.php", order.PaymentForm.URL)
	fields := order.PaymentForm.Data
	assert.Equal(t, "CV"+order.OrderID, fields["out_trade_no"])
	assert.Equal(t, "https://site.example.invalid/api/user/epay/notify", fields["notify_url"])
	assert.Equal(t, "https://site.example.invalid/wallet?show_history=true", fields["return_url"])
	assert.Equal(t, "499.00", fields["money"])
	assert.Equal(t, "轻量尝鲜", fields["name"])
	assert.Equal(t, fixtureEpaySignature(fields), fields["sign"])
	assert.Equal(t, order.PaymentForm, checkout(buy, "buy_pack").PaymentForm)
	assert.NotContains(t, request("GET", orders+"/"+order.OrderID, "", "", 200).Body.String(), "payment_form")
	request("POST", orders+"/"+order.OrderID+"/cancel", "{}", "", 503)
	t.Setenv("POINTS_EPAY_ENABLED", "false")
	request("POST", orders, buy, "buy_pack", 503)
	t.Setenv("POINTS_EPAY_ENABLED", "true")

	// 步骤2：回调不带 Cookie。商户、金额、签名、重复字段、交易状态都必须通过验证。
	const callback = "/api/user/epay/notify"
	notify := func(method string, values map[string]string, extra string) string {
		t.Helper()
		query := url.Values{}
		for k, v := range values {
			query.Set(k, v)
		}
		query.Set("sign", fixtureEpaySignature(values))
		path, body := callback, query.Encode()+extra
		if method == "GET" {
			path, body = callback+"?"+body, ""
		}
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		require.Equal(t, 200, w.Code)
		return w.Body.String()
	}
	payment := map[string]string{
		"pid": "fixture", "out_trade_no": fields["out_trade_no"], "trade_no": "gateway_pack", "type": "test_form",
		"sign_type": "MD5", "money": "499.00", "trade_status": "TRADE_SUCCESS",
	}
	for k, bad := range map[string]string{"pid": "another", "money": "499.01", "type": "other", "trade_status": "WAIT_BUYER_PAY", "out_trade_no": "CV01", "currency": "USD"} {
		value, exists := payment[k]
		payment[k] = bad
		assert.Equal(t, "fail", notify("POST", payment, ""), k)
		if exists {
			payment[k] = value
		} else {
			delete(payment, k)
		}
	}
	assert.Equal(t, "fail", notify("GET", payment, "&money=499.00"))
	assert.Equal(t, "fail", notify("POST", payment, "&unsigned=value"))
	assert.Contains(t, request("GET", orders+"/"+order.OrderID, "", "", 200).Body.String(), `"status":"pending"`)
	assert.Equal(t, "success", notify("POST", payment, ""))
	assert.Equal(t, "success", notify("GET", payment, ""))
	done := checkout(buy, "buy_pack")
	assert.Equal(t, "fulfilled", done.Status)
	assert.Nil(t, done.PaymentForm)
	assert.Equal(t, order.OrderID, done.OrderID)

	// 步骤3：旧充值使用相同渠道，不允许复用画布流水；换成新流水后仅增加旧钱包。
	gateway := service.LoadCompatEpay(t.Context())
	require.NotNil(t, gateway)
	_, old, err := gateway.Purchase(t.Context(), user.Id, 200, "test_form", "desktop")
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(old["out_trade_no"], "USR"))
	assert.Equal(t, "1.25", old["money"])
	assert.Equal(t, fixtureEpaySignature(old), old["sign"])
	payment["out_trade_no"], payment["money"] = old["out_trade_no"], old["money"]
	assert.Equal(t, "fail", notify("GET", payment, ""))
	payment["trade_no"] = "gateway_desktop"
	assert.Equal(t, "success", notify("POST", payment, ""))
	assert.Equal(t, "success", notify("GET", payment, ""))
	_, paidAt, err := model.CompatWalletStatus(t.Context(), user.Id, old["out_trade_no"])
	require.NoError(t, err)
	assert.Positive(t, paidAt)

	// 步骤4：年付普通会员只发第一期，不代扣，也不为同一笔付款增加旧充值积分。
	const plan = `{"id":"standard","kind":"plan","cycle":"year","revision":0,"method":"test_form","payable_cents":56900}`
	sub := checkout(plan, "buy_plan")
	require.NotNil(t, sub.PaymentForm)
	assert.False(t, sub.Quote.AutoRenew)
	payment["out_trade_no"], payment["money"] = sub.PaymentForm.Data["out_trade_no"], sub.PaymentForm.Data["money"]
	assert.Equal(t, "fail", notify("POST", payment, ""))
	payment["trade_no"] = "gateway_member"
	assert.Equal(t, "success", notify("GET", payment, ""))
	assert.Equal(t, "success", notify("POST", payment, ""))
	assert.Contains(t, request("GET", orders+"/"+sub.OrderID, "", "", 200).Body.String(), `"status":"fulfilled"`)
	current, err := model.ReadCanvasMembership(t.Context(), user.Id)
	require.NoError(t, err)
	assert.Equal(t, "standard", current.PlanID)
	assert.Equal(t, "year", current.Cycle)
	assert.False(t, current.AutoRenew)
	// 普通支付不签约，重复取消不改变本期权益。
	unchanged := request("POST", "/api/canvas/membership/cancel", fmt.Sprintf(`{"plan_id":"standard","expires_at":%d}`, current.ExpiresAt), "", 200)
	assert.Contains(t, unchanged.Body.String(), `"auto_renew":false`)
	assert.Contains(t, request("GET", "/api/canvas/points", "", "", 200).Body.String(), `"member":"1500"`)
	balance, _, err := model.CanvasBalanceFor(t.Context(), user.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 11250, balance.Recharge)
	assert.EqualValues(t, 1500, balance.Member)
	var batches []model.PointBatch
	require.NoError(t, db.Where("user_id = ? AND source = ?", user.Id, "topup").Find(&batches).Error)
	require.Len(t, batches, 1)
	assert.EqualValues(t, 200, batches[0].Remaining)

	// 步骤5：只消费标准版首期 300 分，升档差价按含本期的 12 期计算，已耗金额从新批扣除。
	require.NoError(t, model.SetCanvasOrder(t.Context(), user.Id, []string{"member", "free", "recharge"}))
	var prior model.PointBatch
	require.NoError(t, db.Where("user_id = ? AND source = ?", user.Id, "member").First(&prior).Error)
	_, err = model.ApplyPoints(t.Context(), user.Id, user.Id, model.PointCommand{
		Canvas: true, Action: "debit", RequestKey: "spend_before_upgrade", Amount: 300,
		TaskID: "yh_300", TaskType: "image", Model: "demo", PricedBatches: []model.PointBatch{prior},
	})
	require.NoError(t, err)
	const selection = `{"id":"advanced","kind":"plan","cycle":"year","revision":0}`
	request("POST", "/api/canvas/shop/quote?user_id=2", selection, "", 400)
	quote := request("POST", "/api/canvas/shop/quote", selection, "", 200)
	var quoted struct{ Data model.CanvasPurchaseQuote }
	require.NoError(t, common.Unmarshal(quote.Body.Bytes(), &quoted))
	q := quoted.Data
	assert.Equal(t, []string{"test_form"}, q.Methods)
	assert.False(t, q.AutoRenew)
	assert.True(t, q.Offer.Upgrade)
	assert.Equal(t, "advanced", q.Offer.ID)
	assert.EqualValues(t, 119900, q.Offer.PriceCents)
	assert.EqualValues(t, 63000, q.PayableCents)
	detail := q.UpgradeDetail
	require.NotNil(t, detail)
	assert.Equal(t, "standard", detail.FromPlanID)
	assert.EqualValues(t, 56900, detail.FromPriceCents)
	assert.Equal(t, current.ExpiresAt, detail.ExpiresAt)
	assert.Equal(t, prior.ExpiresAt, detail.PeriodEnd)
	assert.EqualValues(t, 12, detail.RemainingPeriods)
	assert.Positive(t, detail.RemainingSeconds)
	assert.EqualValues(t, 300, detail.UsedPoints)
	assert.EqualValues(t, 1200, detail.ClearPoints)
	assert.EqualValues(t, 4300, detail.BonusPoints)
	assert.Equal(t, "90.43334300", detail.BatchAmount)
	assert.Equal(t, "0.02103101", detail.UnitPrice)

	// 步骤6：托管表单只收差价。即使验签正确，按进阶版全价通知也不能提前替换会员批次。
	const upgrade = `{"id":"advanced","kind":"plan","cycle":"year","revision":0,"method":"test_form","payable_cents":63000}`
	request("POST", orders, strings.Replace(upgrade, "63000", "119900", 1), "upgrade_full_price", 409)
	next := checkout(upgrade, "upgrade_year")
	require.NotNil(t, next.PaymentForm)
	assert.Equal(t, "pending", next.Status)
	assert.Nil(t, next.UpgradeResult)
	assert.Nil(t, next.QRCode)
	assert.Equal(t, q.PayableCents, next.Quote.PayableCents)
	assert.Equal(t, "https://pay.example.invalid/submit.php", next.PaymentForm.URL)
	form := next.PaymentForm.Data
	assert.Equal(t, "CV"+next.OrderID, form["out_trade_no"])
	assert.Equal(t, "630.00", form["money"])
	assert.Equal(t, fixtureEpaySignature(form), form["sign"])
	payment["out_trade_no"], payment["trade_no"], payment["money"] = form["out_trade_no"], "gateway_upgrade", "1199.00"
	assert.Equal(t, "fail", notify("POST", payment, ""))
	pending, err := model.ReadCanvasMembership(t.Context(), user.Id)
	require.NoError(t, err)
	assert.Equal(t, current, pending)
	before, _, err := model.CanvasBalanceFor(t.Context(), user.Id)
	require.NoError(t, err)
	assert.EqualValues(t, 1200, before.Member)

	// 步骤7：同笔通知重放只履约一次，保留原订阅和批次截止，赠送、充值和桌面钱包分开核对。
	payment["money"] = form["money"]
	assert.Equal(t, "success", notify("POST", payment, ""))
	assert.Equal(t, "success", notify("GET", payment, ""))
	fulfilled := checkout(upgrade, "upgrade_year")
	assert.Equal(t, next.OrderID, fulfilled.OrderID)
	assert.Equal(t, "fulfilled", fulfilled.Status)
	assert.Nil(t, fulfilled.PaymentForm)
	assert.Equal(t, next.Quote, fulfilled.Quote)
	require.NotNil(t, fulfilled.UpgradeResult)
	assert.Equal(t, detail.UsedPoints, fulfilled.UpgradeResult.UsedPoints)
	assert.Equal(t, detail.ClearPoints, fulfilled.UpgradeResult.ClearPoints)
	assert.Equal(t, detail.BonusPoints, fulfilled.UpgradeResult.BonusPoints)
	assert.Equal(t, detail.BatchAmount, fulfilled.UpgradeResult.BatchAmount)
	assert.Equal(t, detail.UnitPrice, fulfilled.UpgradeResult.UnitPrice)
	var panel struct {
		Data struct {
			Membership model.CanvasMembership
			Balance    model.CanvasBalance
		}
	}
	require.NoError(t, common.Unmarshal(request("GET", "/api/canvas/points", "", "", 200).Body.Bytes(), &panel))
	active := panel.Data.Membership
	assert.Equal(t, "active", active.Status)
	assert.Equal(t, "advanced", active.PlanID)
	assert.Equal(t, "year", active.Cycle)
	assert.Equal(t, current.ExpiresAt, active.ExpiresAt)
	assert.False(t, active.AutoRenew)
	assert.EqualValues(t, 8, active.Concurrency)
	assert.EqualValues(t, 20, active.StorageGB)
	assert.Equal(t, model.CanvasBalance{
		Member: 4300, Free: balance.Free, Recharge: balance.Recharge, Total: balance.Free + balance.Recharge + 4300,
	}, panel.Data.Balance)
	var grants, desktop []model.PointBatch
	require.NoError(t, db.Where("user_id = ? AND source = ?", user.Id, "member").Order("id").Find(&grants).Error)
	require.Len(t, grants, 2)
	assert.Equal(t, prior.ID, grants[0].ID)
	assert.Zero(t, grants[0].Remaining)
	assert.EqualValues(t, 4300, grants[1].Remaining)
	assert.Equal(t, prior.ExpiresAt, grants[1].ExpiresAt)
	require.NoError(t, db.Where("user_id = ? AND source = ?", user.Id, "topup").Find(&desktop).Error)
	assert.Equal(t, batches, desktop)

	// 步骤8：管理端代购同样先付款后入账。会员与超市权限分别校验，回调重复也只增加一条购买记录。
	const adminBase = "/api/operation/canvas/"
	target := fmt.Sprint(adminBase, "users/", user.Id)
	request("GET", adminBase+"members", "", "", 403)
	request("POST", target+"/orders", buy, "delegated", 403)
	reg = request("POST", "/api/user/register", `{"username":"shop_clerk","password":"isolated-test-only"}`, "", 200)
	member = reg.Result().Cookies()[0]
	operator, err := model.GetUserByUsername("shop_clerk")
	require.NoError(t, err)
	require.NoError(t, db.Model(&model.User{}).Where("id=?", operator.Id).Update("role", common.RoleAdminUser).Error)
	members := request("GET", adminBase+"members?username=epay&status=active&cycle=year&page_size=1", "", "", 200)
	assert.Contains(t, members.Body.String(), `"total":1`)
	changes := request("GET", fmt.Sprint(adminBase, "members/", user.Id, "/changes?type=upgrade"), "", "", 200)
	assert.Contains(t, changes.Body.String(), `"paid_cents":63000`)
	request("GET", target+"/orders/"+order.OrderID, "", "", 404)
	access, err := model.ReadCanvasAccess(db)
	require.NoError(t, err)
	for i, r := range access.Roles {
		if r.ID == "admin" {
			access.Roles[i].Permissions = []string{"shop", "shop.write"}
		}
	}
	require.NoError(t, model.SaveCanvasAccess(t.Context(), operator.Id, access))
	request("GET", adminBase+"members", "", "", 403)
	request("POST", target+"/shop/quote", selection, "", 403)
	request("POST", target+"/orders", plan, "forbidden", 403)
	offers := request("GET", target+"/shop", "", "", 200)
	assert.NotContains(t, offers.Body.String(), `"kind":"plan"`)
	request("POST", target+"/shop/quote", `{"id":"light","kind":"pack","cycle":"once","revision":0}`, "", 200)
	reply := request("POST", target+"/orders", buy, "delegated", 200)
	var delegated struct{ Data model.CanvasOrder }
	require.NoError(t, common.Unmarshal(reply.Body.Bytes(), &delegated))
	require.NotNil(t, delegated.Data.PaymentForm)
	assert.False(t, delegated.Data.CanCancel)
	assert.False(t, delegated.Data.Quote.AutoRenew)
	assert.Equal(t, "pending", delegated.Data.Status)
	request("GET", target+"/orders/"+delegated.Data.OrderID, "", "", 200)
	history := fmt.Sprint(adminBase, "customers/", user.Id, "/purchases?status=available")
	assert.Contains(t, request("GET", history, "", "", 200).Body.String(), `"total":1`)
	payment["money"] = "499.00"
	payment["trade_no"] = "gateway_delegated"
	payment["out_trade_no"] = "CV" + delegated.Data.OrderID
	assert.Equal(t, "success", notify("POST", payment, ""))
	assert.Equal(t, "success", notify("POST", payment, ""))
	packs := request("GET", history, "", "", 200)
	assert.Contains(t, packs.Body.String(), `"total":2`)
	assert.Contains(t, packs.Body.String(), `"actor":"shop_clerk"`)
	customers := request("GET", adminBase+"customers?username=epay&status=available", "", "", 200)
	assert.Contains(t, customers.Body.String(), `"balance":"22500"`)
	request("GET", history+"&page_size=101", "", "", 400)
}
