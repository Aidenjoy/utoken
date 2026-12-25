//go:build canvasqa

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/router"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const adminAPI = "/api/operation/canvas/"

// accessFixture 为独立临时库创建超管，所有业务操作均走有 Cookie 鉴权的项目路由。
type accessFixture struct {
	t     *testing.T
	app   *gin.Engine
	owner int
	root  *http.Cookie
}

// newAccessFixture 每个用例单独迁移，退出时关闭并自动清理临时库，恢复应用开关。
func newAccessFixture(t *testing.T) accessFixture {
	t.Helper()
	setup, login := constant.Setup, common.PasswordLoginEnabled
	t.Cleanup(func() { constant.Setup, common.PasswordLoginEnabled = setup, login })
	constant.Setup, common.PasswordLoginEnabled = true, true
	database(t)
	require.NoError(t, i18n.Init())
	u, err := service.RegisterLocal(t.Context(), "console_owner", "qa-admin-test")
	require.NoError(t, err)
	require.NoError(t, model.DB.Model(u).Update("role", common.RoleRootUser).Error)
	app := gin.New()
	app.Use(middleware.RequestId(), sessions.Sessions("session", cookie.NewStore([]byte("local-qa-only"))))
	router.SetRouter(app, router.WebAssets{IndexPage: []byte("<html></html>")})
	f := accessFixture{t: t, app: app, owner: u.Id}
	f.root = f.login("console_owner")
	return f
}

// exchange 发起独立应用内 HTTP 请求，区分 200 业务失败、HTTP 拒绝和未注册的写路由。
func (f accessFixture) exchange(cookie *http.Cookie, method, path string, body any, status int, out any) *httptest.ResponseRecorder {
	t := f.t
	t.Helper()
	payload, err := common.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(method, path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Operation", "1")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp := httptest.NewRecorder()
	f.app.ServeHTTP(resp, req)
	require.Equal(t, status, resp.Code, method+" "+path)
	if status == 200 {
		result := struct {
			Success bool
			Data    any
		}{Data: out}
		require.NoError(t, common.Unmarshal(resp.Body.Bytes(), &result))
		require.True(t, result.Success, method+" "+path)
	}
	return resp
}

// login 获取真实登录会话，后续权限检查不重新登录。
func (f accessFixture) login(name string) *http.Cookie {
	f.t.Helper()
	resp := f.exchange(nil, "POST", "/api/user/login", struct{ Username, Password string }{name, "qa-admin-test"}, 200, nil)
	require.Len(f.t, resp.Result().Cookies(), 1)
	return resp.Result().Cookies()[0]
}

// access 读取当前权限配置用于版本、排序和冲突回滚核验。
func (f accessFixture) access() model.CanvasAccessConfig {
	f.t.Helper()
	var cfg model.CanvasAccessConfig
	f.exchange(f.root, "GET", adminAPI+"access", nil, 200, &cfg)
	return cfg
}

// TestCanvasAccessDefaultsHTTP 对照管理端 97–126、155–250、417 行，检查默认值、顺序和不可变来源。
func TestCanvasAccessDefaultsHTTP(t *testing.T) {
	f := newAccessFixture(t)
	cfg := f.access()
	expected := []struct {
		kind, name, remark string
		items              []string
	}{
		{"Model Tag", "标签", "模型标签", []string{"语言模型", "图片模型", "视频模型", "音频模型"}},
		{"Billing Method", "计费方式", "模型计费方式", []string{"按量计费", "按秒计费", "按张计费"}},
		{"Pricing Mode", "模式", "模型定价模式", []string{"按 Token", "按秒分辨率", "按秒输入/输出分辨率", "按Token分辨率", "按张输入输出"}},
		{"Arrival Source", "到账来源", "积分到账来源", []string{"注册礼", "每日登录", "积分超市", "会员发放", "升档补发", "失败退回"}},
		{"Consume Source", "消耗来源", "积分消耗来源", []string{"生成消耗", "升档清零"}},
		{"Expire Source", "过期来源", "积分过期来源", []string{"到期清零"}},
	}
	require.Len(t, cfg.Dictionaries, len(expected))
	seen := map[string]bool{}
	for i, d := range cfg.Dictionaries {
		want := expected[i]
		assert.Equal(t, want.kind, d.Type)
		assert.Equal(t, want.name, d.Name)
		assert.Equal(t, want.remark, d.Remark)
		assert.Equal(t, i+1, d.Sort)
		assert.Positive(t, d.CreatedAt)
		require.Len(t, d.Items, len(want.items))
		for j, v := range d.Items {
			require.NotEmpty(t, v.ID)
			assert.False(t, seen[v.ID])
			seen[v.ID] = true
			assert.Equal(t, want.items[j], v.Value)
			assert.Equal(t, j+1, v.Sort)
			assert.Positive(t, v.CreatedAt)
		}
	}
	assert.Equal(t, "默认模式", cfg.Dictionaries[2].Items[0].Remark)
	assert.Equal(t, "到账 = 充 + 赠，记在同一批", cfg.Dictionaries[3].Items[2].Remark)
	roles := map[string]model.CanvasRole{}
	for _, r := range cfg.Roles {
		assert.Positive(t, r.CreatedAt)
		roles[r.Name] = r
	}
	require.Len(t, roles, 3)
	assert.Contains(t, roles, "普通用户")
	assert.Empty(t, roles["普通用户"].Permissions)
	assert.ElementsMatch(t, []string{"users", "users.write"}, roles["运营"].Permissions)
	var menu, buttons []string
	for i, m := range cfg.Menus {
		assert.Equal(t, i+1, m.Sort)
		assert.True(t, m.Enabled)
		assert.Positive(t, m.CreatedAt)
		if m.Type == "button" {
			buttons = append(buttons, m.Permission)
		} else {
			assert.Equal(t, "menu", m.Type)
			menu = append(menu, m.Permission)
		}
	}
	assert.ElementsMatch(t, []string{"accounts", "usage", "pricing", "benefits", "products", "users", "access", "shop", "members"}, menu)
	assert.ElementsMatch(t, []string{"pricing.write", "benefits.write", "products.write", "users.write", "access.write", "shop.write", "members.write"}, buttons)
	assert.ElementsMatch(t, append(menu, buttons...), roles["管理员"].Permissions)
	for i := 3; i < 6; i++ {
		for _, action := range []string{"rename", "delete", "append"} {
			trial := f.access()
			items := &trial.Dictionaries[i].Items
			switch action {
			case "rename":
				(*items)[0].Value = "新的流水来源"
			case "delete":
				*items = (*items)[1:]
			case "append":
				*items = append(*items, model.CanvasDictionaryItem{ID: "qa_new", Value: "新增来源", Sort: 20})
			}
			f.exchange(f.root, "PUT", adminAPI+"access", trial, 400, nil)
		}
	}
	require.Equal(t, cfg, f.access())
	reordered := f.access()
	reordered.Dictionaries[3].Items[0].Sort = 9
	reordered.Menus[0].Sort = 77
	f.exchange(f.root, "PUT", adminAPI+"access", reordered, 200, nil)
	saved := f.access()
	items := saved.Dictionaries[3].Items
	slices.SortFunc(items, func(a, b model.CanvasDictionaryItem) int { return a.Sort - b.Sort })
	assert.Equal(t, "每日登录", items[0].Value)
	assert.Equal(t, "注册礼", items[len(items)-1].Value)
	assert.Contains(t, saved.Menus, reordered.Menus[0])
	cfg.Revision = saved.Revision
	f.exchange(f.root, "PUT", adminAPI+"access", cfg, 200, nil)
	assert.Equal(t, cfg.Dictionaries, f.access().Dictionaries)
}

// TestCanvasLivePermissionsHTTP 验证同一会话的权限撤销、角色上限和批量更新原子性。
func TestCanvasLivePermissionsHTTP(t *testing.T) {
	f := newAccessFixture(t)
	original := f.access()
	cfg := f.access()
	cfg.Roles = append(cfg.Roles, model.CanvasRole{ID: "qa_staff", Name: "测试财务", Permissions: []string{"usage", "accounts", "benefits", "benefits.write"}})
	f.exchange(f.root, "PUT", adminAPI+"access", cfg, 200, nil)
	create := func(name string, role int, roles ...string) (int, *http.Cookie) {
		t.Helper()
		f.exchange(f.root, "POST", adminAPI+"users", model.CanvasUserAction{Action: "create", Username: name, Password: "qa-admin-test", Role: role, Roles: roles}, 200, nil)
		var result model.CanvasAdminPage[model.CanvasDirectoryRow]
		f.exchange(f.root, "GET", adminAPI+"users?username="+name, nil, 200, &result)
		require.Len(t, result.Items, 1)
		return result.Items[0].ID, f.login(name)
	}
	id, staff := create("finance_reader", 10, "qa_staff")
	operatorID, op := create("junior_manager", 5)
	userID, ordinary := create("standard_member", 1)
	for _, c := range []*http.Cookie{op, ordinary} {
		f.exchange(c, "GET", adminAPI+"accounts", nil, 403, nil)
		f.exchange(c, "GET", adminAPI+"usage", nil, 403, nil)
		f.exchange(c, "PUT", adminAPI+"access", cfg, 403, nil)
	}
	f.exchange(op, "POST", adminAPI+"users", model.CanvasUserAction{Action: "create", Username: "privileged", Password: "qa-admin-test", Role: 5}, 403, nil)
	f.exchange(op, "POST", adminAPI+"users", model.CanvasUserAction{Action: "status", IDs: []int{id}, Status: 2}, 403, nil)
	f.exchange(op, "POST", adminAPI+"users", model.CanvasUserAction{Action: "roles", IDs: []int{userID}, Role: 5}, 403, nil)
	f.exchange(op, "GET", adminAPI+"users", nil, 200, nil)
	const operations = "/api/operation/admin/"
	target := strconv.Itoa(userID)
	legacy := "/api/operation/points/" + target
	reads := []string{operations + "account?user=" + target, operations + "records?user=" + target,
		operations + "batches?user=" + target, legacy, legacy + "/history"}
	// 旧目录和积分路由必须分别受 users 和 accounts 约束，不能借运营身份读取用户资产。
	f.exchange(op, "GET", operations+"users", nil, 200, nil)
	f.exchange(staff, "GET", operations+"users", nil, 403, nil)
	for _, path := range reads {
		f.exchange(staff, "GET", path, nil, 200, nil)
		f.exchange(op, "GET", path, nil, 403, nil)
	}
	for _, action := range []string{"grant", "debit", "refund"} {
		f.exchange(staff, "POST", legacy+"/"+action, model.PointCommand{Action: action, Amount: 1}, 403, nil)
	}
	// 低角色目标排在前面，遇到同级目标后必须全部回滚。
	peerID, _ := create("peer_operator", 5)
	f.exchange(op, "POST", adminAPI+"users", model.CanvasUserAction{Action: "status", IDs: []int{userID, peerID}, Status: 2}, 403, nil)
	f.exchange(ordinary, "GET", "/api/user/self", nil, 200, nil)
	for _, status := range []int{2, 1} {
		f.exchange(f.root, "POST", adminAPI+"users", model.CanvasUserAction{Action: "status", IDs: []int{id, operatorID}, Status: status}, 200, nil)
		code := 200
		if status == 2 {
			code = 403
		}
		f.exchange(staff, "GET", adminAPI+"usage", nil, code, nil)
		f.exchange(op, "GET", adminAPI+"users", nil, code, nil)
	}
	var benefits model.CanvasBenefits
	f.exchange(staff, "GET", adminAPI+"benefits", nil, 200, &benefits)
	f.exchange(staff, "PUT", adminAPI+"benefits", benefits, 200, nil)
	cfg = f.access()
	for i, m := range cfg.Menus {
		if m.Permission == "usage" || m.Permission == "benefits.write" {
			cfg.Menus[i].Enabled = false
		}
	}
	f.exchange(f.root, "PUT", adminAPI+"access", cfg, 200, nil)
	var perms model.CanvasPermissions
	f.exchange(staff, "GET", "/api/canvas/permissions", nil, 200, &perms)
	assert.ElementsMatch(t, []string{"accounts", "benefits"}, perms.Permissions)
	f.exchange(staff, "GET", adminAPI+"usage", nil, 403, nil)
	f.exchange(staff, "GET", adminAPI+"benefits", nil, 200, &benefits)
	f.exchange(staff, "PUT", adminAPI+"benefits", benefits, 403, nil)
	f.exchange(staff, "GET", adminAPI+"accounts", nil, 200, nil)
	f.exchange(f.root, "POST", adminAPI+"users", model.CanvasUserAction{Action: "roles", IDs: []int{id}, Role: 10, Roles: []string{}}, 200, nil)
	f.exchange(staff, "GET", adminAPI+"accounts", nil, 403, nil)
	f.exchange(staff, "GET", "/api/canvas/permissions", nil, 200, &perms)
	assert.Empty(t, perms.Permissions)
	for _, path := range append(reads, operations+"users") {
		f.exchange(staff, "GET", path, nil, 403, nil)
	}
	cfg = f.access()
	for i, m := range cfg.Menus {
		if m.Permission == "users" || m.Permission == "accounts" {
			cfg.Menus[i].Enabled = false
		}
	}
	f.exchange(f.root, "PUT", adminAPI+"access", cfg, 200, nil)
	f.exchange(op, "GET", operations+"users", nil, 403, nil)
	f.exchange(op, "GET", adminAPI+"users", nil, 403, nil)
	for _, path := range reads {
		f.exchange(f.root, "GET", path, nil, 403, nil)
	}
	original.Revision = f.access().Revision
	f.exchange(f.root, "PUT", adminAPI+"access", original, 200, nil)
	f.exchange(op, "GET", operations+"users", nil, 200, nil)
	f.exchange(f.root, "GET", legacy, nil, 200, nil)
}

// TestCanvasConfigAuditHTTP 成功只记录一份脱敏快照，冲突不得产生第二份业务变更。
func TestCanvasConfigAuditHTTP(t *testing.T) {
	f := newAccessFixture(t)
	var before, after model.CanvasBenefits
	f.exchange(f.root, "GET", adminAPI+"benefits", nil, 200, &before)
	assert.Equal(t, "server@yundashi.com", before.Support.Email)
	assert.Equal(t, "https://resseedance.tos-cn-beijing.volces.com/2026-09-28/1_director/qun_kefu.jpg", before.Support.QRURL)
	change := before
	change.Support = model.CanvasSupport{Email: "test@example.invalid", QRURL: "https://example.invalid/qr.png"}
	change.RegisterPoints = 98
	f.exchange(f.root, "PUT", adminAPI+"benefits", change, 200, nil)
	rejected := change
	rejected.RegisterPoints = 999
	f.exchange(f.root, "PUT", adminAPI+"benefits", rejected, 409, nil)
	f.exchange(f.root, "GET", adminAPI+"benefits", nil, 200, &after)
	change.Revision++
	assert.Equal(t, change, after)
	var rows []model.OperationAudit
	require.NoError(t, model.DB.Where("action=? AND result=?", "canvas.benefits", "success").Find(&rows).Error)
	require.Len(t, rows, 1)
	entry := rows[0]
	assert.Equal(t, f.owner, entry.ActorID)
	assert.Equal(t, common.RoleRootUser, entry.ActorRole)
	assert.False(t, entry.CreateTime.IsZero())
	assert.Equal(t, "canvas/benefits", entry.Object)
	for _, s := range []string{before.Support.Email, before.Support.QRURL, change.Support.Email, change.Support.QRURL} {
		assert.NotContains(t, entry.Previous+entry.Current, s)
	}
	var previous, current model.CanvasBenefits
	require.NoError(t, common.UnmarshalJsonStr(entry.Previous, &previous))
	require.NoError(t, common.UnmarshalJsonStr(entry.Current, &current))
	assert.Equal(t, before.RegisterPoints, previous.RegisterPoints)
	assert.Equal(t, change.RegisterPoints, current.RegisterPoints)
	assert.NotEqual(t, previous.Support, current.Support)
	require.NoError(t, model.DB.Where("action=? AND result=?", "canvas.benefits", "failed").Find(&rows).Error)
	require.Len(t, rows, 1)
	assert.Equal(t, "null", rows[0].Previous)
	assert.Equal(t, "null", rows[0].Current)
	before.Revision = after.Revision
	f.exchange(f.root, "PUT", adminAPI+"benefits", before, 200, nil)
}

// TestCanvasReadOnlyHTTP 积分列表、批次、流水、会员变更、购买记录及生成使用日志均只读。
func TestCanvasReadOnlyHTTP(t *testing.T) {
	f := newAccessFixture(t)
	id := strconv.Itoa(f.owner)
	var initial model.CanvasAdminPage[model.CanvasAccountView]
	f.exchange(f.root, "GET", adminAPI+"accounts?username=console_owner", nil, 200, &initial)
	require.Len(t, initial.Items, 1)
	payload := struct {
		Balance int
		Due     string
	}{0, "0.00"}
	for _, path := range []string{"accounts", "accounts/" + id + "/batches", "accounts/" + id + "/flows", "members/" + id + "/changes", "customers/" + id + "/purchases", "usage"} {
		f.exchange(f.root, "GET", adminAPI+path, nil, 200, nil)
		for _, method := range []string{"PUT", "PATCH", "DELETE"} {
			f.exchange(f.root, method, adminAPI+path, payload, 404, nil)
		}
	}
	var final model.CanvasAdminPage[model.CanvasAccountView]
	f.exchange(f.root, "GET", adminAPI+"accounts?username=console_owner", nil, 200, &final)
	assert.Equal(t, initial, final)
	assert.EqualValues(t, 100, final.Items[0].Balance.Total)
}
