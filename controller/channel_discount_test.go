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
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupChannelDiscountRate 固定展示币种为 CNY、汇率 7.3（金额换算确定性）。
func setupChannelDiscountRate(t *testing.T) {
	t.Helper()
	origDisplay := operation_setting.GetGeneralSetting().QuotaDisplayType
	origRate := operation_setting.USDExchangeRate
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeCNY
	operation_setting.USDExchangeRate = 7.3
	t.Cleanup(func() {
		operation_setting.GetGeneralSetting().QuotaDisplayType = origDisplay
		operation_setting.USDExchangeRate = origRate
	})
}

// TestValidateChannelDiscountCreate 锁定两类互斥校验：record_type 二选一，
// 时间记录不能携带金额、起止成对必填且有序；金额记录不能携带时间、金额
// 必填非 0 带符号（正=充值，负=作废/扣回），NaN/Inf/超上限拒绝。
func TestValidateChannelDiscountCreate(t *testing.T) {
	setupChannelDiscountRate(t)
	amount := func(v float64) *float64 { return &v }
	tests := []struct {
		name    string
		req     channelDiscountCreateRequest
		wantErr bool
	}{
		{"时间记录合法", channelDiscountCreateRequest{RecordType: "window", StartAt: 1000, EndAt: 2000}, false},
		{"时间记录起止相等合法", channelDiscountCreateRequest{RecordType: "window", StartAt: 1000, EndAt: 1000}, false},
		{"时间记录携带金额拒绝", channelDiscountCreateRequest{RecordType: "window", StartAt: 1000, EndAt: 2000, Amount: amount(100)}, true},
		{"时间记录携带 0 金额也拒绝", channelDiscountCreateRequest{RecordType: "window", StartAt: 1000, EndAt: 2000, Amount: amount(0)}, true},
		{"时间记录缺开始拒绝", channelDiscountCreateRequest{RecordType: "window", EndAt: 2000}, true},
		{"时间记录缺结束拒绝", channelDiscountCreateRequest{RecordType: "window", StartAt: 1000}, true},
		{"时间记录结束早于开始拒绝", channelDiscountCreateRequest{RecordType: "window", StartAt: 2000, EndAt: 1000}, true},
		{"正金额（充值）合法", channelDiscountCreateRequest{RecordType: "amount", Amount: amount(200)}, false},
		{"负金额（作废/扣回）合法", channelDiscountCreateRequest{RecordType: "amount", Amount: amount(-50)}, false},
		{"金额记录携带时间拒绝", channelDiscountCreateRequest{RecordType: "amount", Amount: amount(200), StartAt: 1000, EndAt: 2000}, true},
		{"金额记录只携带开始也拒绝", channelDiscountCreateRequest{RecordType: "amount", Amount: amount(200), StartAt: 1000}, true},
		{"金额缺失拒绝", channelDiscountCreateRequest{RecordType: "amount"}, true},
		{"金额 0 拒绝", channelDiscountCreateRequest{RecordType: "amount", Amount: amount(0)}, true},
		{"金额 NaN 拒绝", channelDiscountCreateRequest{RecordType: "amount", Amount: amount(math.NaN())}, true},
		{"金额正无穷拒绝", channelDiscountCreateRequest{RecordType: "amount", Amount: amount(math.Inf(1))}, true},
		{"金额负无穷拒绝", channelDiscountCreateRequest{RecordType: "amount", Amount: amount(math.Inf(-1))}, true},
		{"金额超上限拒绝", channelDiscountCreateRequest{RecordType: "amount", Amount: amount(1e9 + 1)}, true},
		{"负金额超下限拒绝", channelDiscountCreateRequest{RecordType: "amount", Amount: amount(-1e9 - 1)}, true},
		{"极小金额换算为 0 拒绝", channelDiscountCreateRequest{RecordType: "amount", Amount: amount(1e-12)}, true},
		{"record_type 缺失拒绝", channelDiscountCreateRequest{StartAt: 1000, EndAt: 2000}, true},
		{"record_type 非法拒绝", channelDiscountCreateRequest{RecordType: "both", StartAt: 1000, EndAt: 2000, Amount: amount(100)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateChannelDiscountCreate(tt.req)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// TestChannelDiscountAmountToQuota 金额换算带符号：正负同口径换算、
// 0/NaN/Inf 拒绝，换算绝不产生错误口径的余额。
func TestChannelDiscountAmountToQuota(t *testing.T) {
	setupChannelDiscountRate(t)
	positive, err := channelDiscountAmountToQuota(200)
	require.NoError(t, err)
	negative, err := channelDiscountAmountToQuota(-200)
	require.NoError(t, err)
	assert.Equal(t, -positive, negative, "正负金额换算对称")
	assert.Greater(t, positive, int64(0))
	// ¥200 @ 7.3 → 200/7.3×QuotaPerUnit quota，十进制换算后落到 micro 口径。
	expected := common.QuotaFromDecimal(decimal.NewFromFloat(200).
		Div(decimal.NewFromFloat(7.3)).
		Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
	assert.Equal(t, expected, positive)
	for _, invalid := range []float64{0, math.NaN(), math.Inf(1), math.Inf(-1), 1e10, -1e10} {
		_, err := channelDiscountAmountToQuota(invalid)
		assert.Error(t, err)
	}
}

// TestValidateChannelDiscountAdjustFields 编辑类型互斥：时间记录只能改
// 起止时间/备注，金额记录只能改正负金额/备注；金额修正仍受非 0 约束。
func TestValidateChannelDiscountAdjustFields(t *testing.T) {
	setupChannelDiscountRate(t)
	amount := func(v float64) *float64 { return &v }
	ts := func(v int64) *int64 { return &v }
	tests := []struct {
		name    string
		kind    string
		req     channelDiscountAdjustRequest
		wantErr bool
	}{
		{"时间记录改起止合法", "window", channelDiscountAdjustRequest{StartAt: ts(1000), EndAt: ts(2000)}, false},
		{"时间记录改备注合法", "window", channelDiscountAdjustRequest{Note: new(string)}, false},
		{"时间记录改金额拒绝", "window", channelDiscountAdjustRequest{Amount: amount(100)}, true},
		{"金额记录改正金额合法", "amount", channelDiscountAdjustRequest{Amount: amount(300)}, false},
		{"金额记录改负金额合法", "amount", channelDiscountAdjustRequest{Amount: amount(-50)}, false},
		{"金额记录改 0 拒绝", "amount", channelDiscountAdjustRequest{Amount: amount(0)}, true},
		{"金额记录改开始时间拒绝", "amount", channelDiscountAdjustRequest{StartAt: ts(1000)}, true},
		{"金额记录改结束时间拒绝", "amount", channelDiscountAdjustRequest{EndAt: ts(2000)}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateChannelDiscountAdjustFields(tt.kind, tt.req)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// setupChannelDiscountFixture 独立 sqlite 库 + 渠道优惠管理端路由（管理员视角）。
func setupChannelDiscountFixture(t *testing.T) (*gorm.DB, *gin.Engine) {
	t.Helper()
	setupChannelDiscountRate(t)
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "channel_discount.db")), &gorm.Config{})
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
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.ChannelDiscountRecord{}, &model.UpstreamAdjustmentRecord{}))
	require.NoError(t, db.Create(&model.Channel{
		Id: 1, Type: 1, Status: common.ChannelStatusEnabled, Name: "discount",
		Key: "sk-discount", Models: "gpt-a", Group: "default",
	}).Error)

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("id", 900)
		c.Set("username", "admin")
		c.Set("role", common.RoleRootUser)
		c.Next()
	})
	router.GET("/api/channel-discounts", GetChannelDiscounts)
	router.GET("/api/channel-discounts/credit-status", GetChannelDiscountCreditStatus)
	router.POST("/api/channel-discounts", CreateChannelDiscount)
	router.POST("/api/channel-discounts/adjust", AdjustChannelDiscount)
	router.POST("/api/channel-discounts/delete", DeleteChannelDiscount)
	return db, router
}

func doChannelDiscountRequest(t *testing.T, router *gin.Engine, method, path, body string) map[string]any {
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

// TestChannelDiscountFlatListAndEdit 逐条平铺列表与编辑：添加 3 次时间 +
// 2 次金额 = 5 行不合并；时间行改起止、金额行改正负金额各自生效；跨类型
// 修改与互斥创建被后端拒绝；删除后列表不再出现；余额为带符号求和。
func TestChannelDiscountFlatListAndEdit(t *testing.T) {
	_, router := setupChannelDiscountFixture(t)

	// 3 条时间 + 2 条金额（一正一负）。
	for _, body := range []string{
		`{"channel_id":1,"record_type":"window","start_at":1000,"end_at":2000}`,
		`{"channel_id":1,"record_type":"window","start_at":3000,"end_at":4000}`,
		`{"channel_id":1,"record_type":"window","start_at":5000,"end_at":6000}`,
		`{"channel_id":1,"record_type":"amount","amount":200}`,
		`{"channel_id":1,"record_type":"amount","amount":-50}`,
	} {
		resp := doChannelDiscountRequest(t, router, http.MethodPost, "/api/channel-discounts", body)
		require.True(t, resp["success"].(bool), "创建失败: %v", resp["message"])
	}
	// 互斥创建后端拒绝（不依赖前端隐藏字段）。
	resp := doChannelDiscountRequest(t, router, http.MethodPost, "/api/channel-discounts",
		`{"channel_id":1,"record_type":"window","start_at":1000,"end_at":2000,"amount":100}`)
	assert.False(t, resp["success"].(bool))
	resp = doChannelDiscountRequest(t, router, http.MethodPost, "/api/channel-discounts",
		`{"channel_id":1,"record_type":"amount","amount":0}`)
	assert.False(t, resp["success"].(bool))

	list := doChannelDiscountRequest(t, router, http.MethodGet, "/api/channel-discounts?channel_id=1", "")
	require.True(t, list["success"].(bool))
	data := list["data"].(map[string]any)
	records := data["records"].([]any)
	require.Len(t, records, 5, "3 时间 + 2 金额 = 5 行，逐条不合并")
	byId := make(map[float64]map[string]any)
	windows, amounts := 0, 0
	for _, item := range records {
		record := item.(map[string]any)
		byId[record["id"].(float64)] = record
		if record["record_type"].(string) == "window" {
			windows++
			assert.Equal(t, float64(0), record["effective_amount_quota"], "时间行不出现金额")
		} else {
			amounts++
			assert.Equal(t, float64(0), record["effective_start_at"], "金额行不出现时间")
			assert.Equal(t, float64(0), record["effective_end_at"])
		}
	}
	assert.Equal(t, 3, windows)
	assert.Equal(t, 2, amounts)

	// 余额 = 带符号求和（¥200 - ¥50 @ 7.3）。
	credit := data["credit"].(map[string]any)
	expectedTotal := common.QuotaFromDecimal(decimal.NewFromFloat(200).
		Div(decimal.NewFromFloat(7.3)).
		Mul(decimal.NewFromFloat(common.QuotaPerUnit))) -
		common.QuotaFromDecimal(decimal.NewFromFloat(50).
			Div(decimal.NewFromFloat(7.3)).
			Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
	assert.Equal(t, float64(expectedTotal), credit["total_quota"])

	// 编辑时间行：改起止时间。
	var windowId, amountId float64
	for id, record := range byId {
		if record["record_type"].(string) == "window" && windowId == 0 {
			windowId = id
		}
		if record["record_type"].(string) == "amount" && record["effective_amount_quota"].(float64) > 0 {
			amountId = id
		}
	}
	resp = doChannelDiscountRequest(t, router, http.MethodPost, "/api/channel-discounts/adjust",
		`{"record_id":`+strconv.FormatInt(int64(windowId), 10)+`,"reason":"延长窗口","start_at":1000,"end_at":9000}`)
	require.True(t, resp["success"].(bool), "时间行编辑失败: %v", resp["message"])
	// 编辑金额行：正改负（作废）。
	resp = doChannelDiscountRequest(t, router, http.MethodPost, "/api/channel-discounts/adjust",
		`{"record_id":`+strconv.FormatInt(int64(amountId), 10)+`,"reason":"上游作废","amount":-80}`)
	require.True(t, resp["success"].(bool), "金额行编辑失败: %v", resp["message"])
	// 跨类型编辑拒绝：时间行改金额、金额行改时间。
	resp = doChannelDiscountRequest(t, router, http.MethodPost, "/api/channel-discounts/adjust",
		`{"record_id":`+strconv.FormatInt(int64(windowId), 10)+`,"reason":"x","amount":100}`)
	assert.False(t, resp["success"].(bool))
	resp = doChannelDiscountRequest(t, router, http.MethodPost, "/api/channel-discounts/adjust",
		`{"record_id":`+strconv.FormatInt(int64(amountId), 10)+`,"reason":"x","start_at":1000,"end_at":2000}`)
	assert.False(t, resp["success"].(bool))

	list = doChannelDiscountRequest(t, router, http.MethodGet, "/api/channel-discounts?channel_id=1", "")
	records = list["data"].(map[string]any)["records"].([]any)
	require.Len(t, records, 5, "编辑不增行")
	for _, item := range records {
		record := item.(map[string]any)
		if record["id"].(float64) == windowId {
			assert.Equal(t, float64(9000), record["effective_end_at"])
		}
		if record["id"].(float64) == amountId {
			expected := common.QuotaFromDecimal(decimal.NewFromFloat(-80).
				Div(decimal.NewFromFloat(7.3)).
				Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
			assert.Equal(t, float64(expected), record["effective_amount_quota"])
		}
	}
	// 编辑后余额 = -80 - 50（¥）→ 下限 0。
	credit = list["data"].(map[string]any)["credit"].(map[string]any)
	assert.Equal(t, float64(0), credit["total_quota"], "负超正余额下限 0")

	// 删除一条时间行：列表 4 行，档案墓碑留痕。
	resp = doChannelDiscountRequest(t, router, http.MethodPost, "/api/channel-discounts/delete",
		`{"record_id":`+strconv.FormatInt(int64(windowId), 10)+`,"reason":"录错"}`)
	require.True(t, resp["success"].(bool))
	list = doChannelDiscountRequest(t, router, http.MethodGet, "/api/channel-discounts?channel_id=1", "")
	records = list["data"].(map[string]any)["records"].([]any)
	assert.Len(t, records, 4, "删除后列表不再出现该行")
}
