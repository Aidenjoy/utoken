package controller

import (
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupChannelTopupRate 固定展示币种 CNY、汇率 7.3、QuotaPerUnit 500000，
// 让「站点展示币种金额 → quota」的换算在测试中完全确定。
func setupChannelTopupRate(t *testing.T) {
	t.Helper()
	general := operation_setting.GetGeneralSetting()
	origDisplay := general.QuotaDisplayType
	origRate := operation_setting.USDExchangeRate
	origPerUnit := common.QuotaPerUnit
	general.QuotaDisplayType = operation_setting.QuotaDisplayTypeCNY
	operation_setting.USDExchangeRate = 7.3
	common.QuotaPerUnit = 500000
	t.Cleanup(func() {
		general.QuotaDisplayType = origDisplay
		operation_setting.USDExchangeRate = origRate
		common.QuotaPerUnit = origPerUnit
	})
}

// TestChannelTopupAmountToQuota 锁定录入金额口径：必须为正、最多两位小数、
// 不超上限；0/负数/NaN/Inf/三位小数/换算后为 0 一律拒绝，绝不写入错误口径的记录。
func TestChannelTopupAmountToQuota(t *testing.T) {
	setupChannelTopupRate(t)

	tests := []struct {
		name   string
		amount float64
		want   int64
	}{
		{"整数金额", 200, 13698630},  // ¥200 / 7.3 × 500000
		{"两位小数金额", 0.01, 685},    // ¥0.01 / 7.3 × 500000
		{"一位小数金额", 12.5, 856164}, // ¥12.5 / 7.3 × 500000
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			quota, err := channelTopupAmountToQuota(tt.amount)
			require.NoError(t, err)
			assert.Equal(t, tt.want, quota)
		})
	}

	for _, invalid := range []float64{
		0, -1, -0.01, math.NaN(), math.Inf(1), math.Inf(-1),
		1e9 + 1, 1.001, 0.001, 1e-9,
	} {
		_, err := channelTopupAmountToQuota(invalid)
		assert.Error(t, err, "金额 %v 应被拒绝", invalid)
	}
}

// TestChannelTopupFields 充值时间必填、备注裁剪空白且限长。
func TestChannelTopupFields(t *testing.T) {
	setupChannelTopupRate(t)

	quota, note, err := channelTopupFields(channelTopupRequest{
		Amount: 200, ToppedUpAt: 1700000000, Note: "  上游活动返点  ",
	})
	require.NoError(t, err)
	assert.Equal(t, int64(13698630), quota)
	assert.Equal(t, "上游活动返点", note)

	_, _, err = channelTopupFields(channelTopupRequest{Amount: 200})
	assert.Error(t, err, "缺充值时间应拒绝")

	_, _, err = channelTopupFields(channelTopupRequest{
		Amount: 200, ToppedUpAt: 1700000000, Note: strings.Repeat("备", 513),
	})
	assert.Error(t, err, "备注超长应拒绝")
}

// setupChannelTopupFixture 独立 sqlite 库 + 充值记录管理端路由（管理员视角）。
func setupChannelTopupFixture(t *testing.T) *gin.Engine {
	t.Helper()
	setupChannelTopupRate(t)
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "channel_topup.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	common.MemoryCacheEnabled = false
	model.InitCol()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.SetDatabaseTypes(oldMainType, oldLogType)
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ChannelTopup{}))
	require.NoError(t, db.Create(&model.Channel{
		Id: 1, Type: 1, Status: common.ChannelStatusEnabled, Name: "topup",
		Key: "sk-topup", Models: "gpt-a", Group: "default",
	}).Error)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("id", 900)
		c.Set("username", "admin")
		c.Set("role", common.RoleRootUser)
		c.Next()
	})
	router.GET("/api/channel-topups", GetChannelTopups)
	router.GET("/api/channel-topups/summary", GetChannelTopupSummary)
	router.POST("/api/channel-topups", CreateChannelTopup)
	router.PUT("/api/channel-topups", UpdateChannelTopup)
	router.DELETE("/api/channel-topups/:id", DeleteChannelTopup)
	return router
}

func doChannelTopupRequest(t *testing.T, router *gin.Engine, method, path, body string) map[string]any {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	var resp map[string]any
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &resp))
	return resp
}

// TestChannelTopupCrud 充值记录完整增删改查：列表按充值时间倒序、累计金额与
// 笔数随增删改同步；编辑只改金额/时间/备注，渠道归属不可变；不存在的渠道与
// 记录被拒绝。
func TestChannelTopupCrud(t *testing.T) {
	router := setupChannelTopupFixture(t)

	// 新增 2 条（充值时间早的一条在前，用于验证倒序）。
	resp := doChannelTopupRequest(t, router, http.MethodPost, "/api/channel-topups",
		`{"channel_id":1,"amount":200,"topped_up_at":1000,"note":"首充"}`)
	require.True(t, resp["success"].(bool), "创建失败: %v", resp["message"])
	firstId := strconv.FormatInt(int64(resp["data"].(map[string]any)["id"].(float64)), 10)
	resp = doChannelTopupRequest(t, router, http.MethodPost, "/api/channel-topups",
		`{"channel_id":1,"amount":50,"topped_up_at":2000,"note":""}`)
	require.True(t, resp["success"].(bool), "创建失败: %v", resp["message"])
	secondId := strconv.FormatInt(int64(resp["data"].(map[string]any)["id"].(float64)), 10)

	// 非法创建：不存在的渠道、缺充值时间、金额非正。
	for _, body := range []string{
		`{"channel_id":999,"amount":100,"topped_up_at":1000}`,
		`{"channel_id":1,"amount":100}`,
		`{"channel_id":1,"amount":0,"topped_up_at":1000}`,
	} {
		resp = doChannelTopupRequest(t, router, http.MethodPost, "/api/channel-topups", body)
		assert.False(t, resp["success"].(bool), "非法创建应被拒绝: %s", body)
	}

	list := doChannelTopupRequest(t, router, http.MethodGet, "/api/channel-topups?channel_id=1", "")
	require.True(t, list["success"].(bool))
	data := list["data"].(map[string]any)
	records := data["records"].([]any)
	require.Len(t, records, 2)
	assert.Equal(t, float64(2000), records[0].(map[string]any)["topped_up_at"], "按充值时间倒序")
	assert.Equal(t, float64(13698630+3424658), data["total_quota"])
	assert.Equal(t, float64(2), data["count"])

	// 编辑：改金额 / 充值时间 / 备注，渠道归属不可变。
	resp = doChannelTopupRequest(t, router, http.MethodPut, "/api/channel-topups",
		`{"id":`+secondId+`,"channel_id":999,"amount":80,"topped_up_at":3000,"note":"改期"}`)
	require.True(t, resp["success"].(bool), "编辑失败: %v", resp["message"])
	list = doChannelTopupRequest(t, router, http.MethodGet, "/api/channel-topups?channel_id=1", "")
	data = list["data"].(map[string]any)
	edited := data["records"].([]any)[0].(map[string]any)
	assert.Equal(t, secondId, strconv.FormatInt(int64(edited["id"].(float64)), 10), "编辑后仍按充值时间倒序")
	assert.Equal(t, float64(5479452), edited["amount_quota"])
	assert.Equal(t, float64(3000), edited["topped_up_at"])
	assert.Equal(t, "改期", edited["note"])
	assert.Equal(t, float64(1), edited["channel_id"], "渠道归属不可变更")
	assert.Equal(t, float64(13698630+5479452), data["total_quota"])
	assert.Equal(t, float64(2), data["count"])

	// 非法编辑：金额非正、记录不存在。
	resp = doChannelTopupRequest(t, router, http.MethodPut, "/api/channel-topups",
		`{"id":`+secondId+`,"amount":0,"topped_up_at":3000}`)
	assert.False(t, resp["success"].(bool))
	resp = doChannelTopupRequest(t, router, http.MethodPut, "/api/channel-topups",
		`{"id":9999,"amount":100,"topped_up_at":3000}`)
	assert.False(t, resp["success"].(bool))

	// 汇总：全部渠道的累计金额与笔数。
	summary := doChannelTopupRequest(t, router, http.MethodGet, "/api/channel-topups/summary", "")
	require.True(t, summary["success"].(bool))
	items := summary["data"].([]any)
	require.Len(t, items, 1)
	assert.Equal(t, float64(1), items[0].(map[string]any)["channel_id"])
	assert.Equal(t, float64(13698630+5479452), items[0].(map[string]any)["total_quota"])
	assert.Equal(t, float64(2), items[0].(map[string]any)["count"])

	// 删除：物理删除后列表与累计同步。
	resp = doChannelTopupRequest(t, router, http.MethodDelete, "/api/channel-topups/"+firstId, "")
	require.True(t, resp["success"].(bool), "删除失败: %v", resp["message"])
	list = doChannelTopupRequest(t, router, http.MethodGet, "/api/channel-topups?channel_id=1", "")
	data = list["data"].(map[string]any)
	require.Len(t, data["records"].([]any), 1)
	assert.Equal(t, float64(5479452), data["total_quota"])
	assert.Equal(t, float64(1), data["count"])

	// 重复删除与不存在的渠道列表。
	resp = doChannelTopupRequest(t, router, http.MethodDelete, "/api/channel-topups/"+firstId, "")
	assert.False(t, resp["success"].(bool))
	resp = doChannelTopupRequest(t, router, http.MethodGet, "/api/channel-topups?channel_id=999", "")
	assert.False(t, resp["success"].(bool))
}
