package controller

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupUpstreamBillingFixture 提供独立 sqlite 库与上游额度路由（管理员视角）。
func setupUpstreamBillingFixture(t *testing.T) (*gorm.DB, *gin.Engine) {
	t.Helper()
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "upstream_billing.db")), &gorm.Config{})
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
	require.NoError(t, db.AutoMigrate(
		&model.Channel{}, &model.Ability{}, &model.Log{}, &model.User{},
		&model.ChannelUpstreamRecharge{}, &model.ChannelUpstreamReconciliation{},
	))

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("id", 900)
		c.Set("role", common.RoleRootUser)
		c.Next()
	})
	router.GET("/billing/channel/upstream_billing", GetChannelUpstreamBilling)
	router.POST("/billing/channel/upstream_billing/recharge", CreateChannelUpstreamRecharge)
	router.GET("/billing/channel/upstream_billing/recharges", GetChannelUpstreamRecharges)
	router.POST("/billing/channel/upstream_billing/reconcile", ReconcileChannelUpstreamBilling)
	router.GET("/billing/channel/upstream_billing/reconciliations", GetChannelUpstreamReconciliations)
	router.PUT("/channel", UpdateChannel)
	return db, router
}

func seedUpstreamBillingChannel(t *testing.T, db *gorm.DB, cfg dto.UpstreamTestSettings) {
	t.Helper()
	channel := &model.Channel{
		Id: 1, Type: 1, Status: common.ChannelStatusEnabled, Name: "upstream",
		Key: "sk-upstream", Models: "gpt-a", Group: "default",
	}
	channel.SetOtherSettings(dto.ChannelOtherSettings{UpstreamTest: cfg})
	require.NoError(t, db.Create(channel).Error)
	require.NoError(t, model.SaveChannelUpstreamPrices(1, model.ChannelUpstreamPrices{
		"gpt-a": {Input: 1, Output: 0},
	}))
}

func doUpstreamBillingRequest(t *testing.T, router *gin.Engine, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	router.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	return w
}

type upstreamBillingStatusResp struct {
	Success bool                              `json:"success"`
	Data    model.ChannelUpstreamBillingStatus `json:"data"`
}

func getUpstreamBillingStatus(t *testing.T, router *gin.Engine) model.ChannelUpstreamBillingStatus {
	t.Helper()
	var resp upstreamBillingStatusResp
	require.NoError(t, common.Unmarshal(doUpstreamBillingRequest(t, router, http.MethodGet, "/billing/channel/upstream_billing?channel_id=1", "").Body.Bytes(), &resp))
	require.True(t, resp.Success)
	return resp.Data
}

// TestUpstreamRechargeRequiresCommercial 锁定充值契约：测试期内拒绝录入充值，
// 转商用后充值落流水并纳入推算余额。
func TestUpstreamRechargeRequiresCommercial(t *testing.T) {
	db, router := setupUpstreamBillingFixture(t)
	seedUpstreamBillingChannel(t, db, dto.UpstreamTestSettings{Mode: dto.UpstreamTestModeQuota, TrialQuotaUSD: 10})
	model.AccumulateChannelUpstreamCost(1, "gpt-a", 6e6, 0)

	var rejected struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(doUpstreamBillingRequest(t, router, http.MethodPost, "/billing/channel/upstream_billing/recharge", `{"channel_id":1,"amount_usd":20}`).Body.Bytes(), &rejected))
	assert.False(t, rejected.Success)

	// 耗尽测试额度转正式后充值成功。
	model.AccumulateChannelUpstreamCost(1, "gpt-a", 6e6, 0)
	var accepted struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(doUpstreamBillingRequest(t, router, http.MethodPost, "/billing/channel/upstream_billing/recharge", `{"channel_id":1,"amount_usd":20,"note":"首充"}`).Body.Bytes(), &accepted))
	require.True(t, accepted.Success)

	status := getUpstreamBillingStatus(t, router)
	assert.Equal(t, model.UpstreamPhaseCommercial, status.Phase)
	// 推算余额 = 测试额度 10 + 充值 20 − 测试消耗 10 − 正式消耗 2 = 18 USD。
	assert.Equal(t, common.QuotaFromFloatInt64(18*common.QuotaPerUnit), status.ExpectedBalanceQuota)

	var list struct {
		Success bool `json:"success"`
		Data    struct {
			Items []model.ChannelUpstreamRecharge `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(doUpstreamBillingRequest(t, router, http.MethodGet, "/billing/channel/upstream_billing/recharges?channel_id=1", "").Body.Bytes(), &list))
	require.True(t, list.Success)
	require.Len(t, list.Data.Items, 1)
	assert.Equal(t, common.QuotaFromFloatInt64(20*common.QuotaPerUnit), list.Data.Items[0].AmountQuota)
	assert.Equal(t, "首充", list.Data.Items[0].Note)
}

type reconcileResp struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    struct {
		ExpectedBalanceQuota int64 `json:"expected_balance_quota"`
		DiffQuota            int64 `json:"diff_quota"`
		ToleranceQuota       int64 `json:"tolerance_quota"`
		NoteRequired         bool  `json:"note_required"`
		Saved                bool  `json:"saved"`
	} `json:"data"`
}

// TestUpstreamReconcileTolerance 锁定对账（盘点）契约：容差内免备注直接落库，
// 超容差必须备注；预览不落库；容差有 $2 下限。
func TestUpstreamReconcileTolerance(t *testing.T) {
	db, router := setupUpstreamBillingFixture(t)
	seedUpstreamBillingChannel(t, db, dto.UpstreamTestSettings{Mode: dto.UpstreamTestModeQuota, TrialQuotaUSD: 10})
	model.AccumulateChannelUpstreamCost(1, "gpt-a", 6e6, 0)
	// 推算余额 = 10 − 6 = 4 USD；无近期日志，容差取 $2 下限。

	var preview reconcileResp
	require.NoError(t, common.Unmarshal(doUpstreamBillingRequest(t, router, http.MethodPost, "/billing/channel/upstream_billing/reconcile", `{"channel_id":1,"actual_balance_usd":10,"preview":true}`).Body.Bytes(), &preview))
	require.True(t, preview.Success)
	assert.True(t, preview.Data.NoteRequired)
	assert.False(t, preview.Data.Saved)
	assert.Equal(t, common.QuotaFromFloatInt64(2*common.QuotaPerUnit), preview.Data.ToleranceQuota)
	assert.Equal(t, common.QuotaFromFloatInt64(6*common.QuotaPerUnit), preview.Data.DiffQuota)

	// 超容差且无备注：拒绝且不落流水。
	var rejected reconcileResp
	require.NoError(t, common.Unmarshal(doUpstreamBillingRequest(t, router, http.MethodPost, "/billing/channel/upstream_billing/reconcile", `{"channel_id":1,"actual_balance_usd":10}`).Body.Bytes(), &rejected))
	assert.False(t, rejected.Success)

	// 容差内（差 $0.5）：免备注落库。
	var within reconcileResp
	require.NoError(t, common.Unmarshal(doUpstreamBillingRequest(t, router, http.MethodPost, "/billing/channel/upstream_billing/reconcile", `{"channel_id":1,"actual_balance_usd":4.5}`).Body.Bytes(), &within))
	require.True(t, within.Success)
	assert.False(t, within.Data.NoteRequired)
	assert.True(t, within.Data.Saved)

	// 超容差带备注：落库并保留容差快照。
	var noted reconcileResp
	require.NoError(t, common.Unmarshal(doUpstreamBillingRequest(t, router, http.MethodPost, "/billing/channel/upstream_billing/reconcile", `{"channel_id":1,"actual_balance_usd":10,"note":"上游溢出赠送"}`).Body.Bytes(), &noted))
	require.True(t, noted.Success)
	assert.True(t, noted.Data.Saved)

	var list struct {
		Success bool `json:"success"`
		Data    struct {
			Items []model.ChannelUpstreamReconciliation `json:"items"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(doUpstreamBillingRequest(t, router, http.MethodGet, "/billing/channel/upstream_billing/reconciliations?channel_id=1", "").Body.Bytes(), &list))
	require.True(t, list.Success)
	require.Len(t, list.Data.Items, 2)
	assert.Equal(t, "上游溢出赠送", list.Data.Items[0].Note)
	assert.Equal(t, common.QuotaFromFloatInt64(2*common.QuotaPerUnit), list.Data.Items[0].ToleranceQuota)
	assert.Equal(t, model.UpstreamPhaseTrial, list.Data.Items[0].Phase)
}

// TestUpstreamReconcileTimeModeTrialBlocked 锁定时间模式测试期不开放对账。
func TestUpstreamReconcileTimeModeTrialBlocked(t *testing.T) {
	db, router := setupUpstreamBillingFixture(t)
	seedUpstreamBillingChannel(t, db, dto.UpstreamTestSettings{
		Mode: dto.UpstreamTestModeTime, CommercialAt: time.Now().Unix() + 3600,
	})
	var rejected reconcileResp
	require.NoError(t, common.Unmarshal(doUpstreamBillingRequest(t, router, http.MethodPost, "/billing/channel/upstream_billing/reconcile", `{"channel_id":1,"actual_balance_usd":0}`).Body.Bytes(), &rejected))
	assert.False(t, rejected.Success)
}

// TestUpstreamCostCountersNotWritable 锁定计数器防回写：通用渠道编辑端点
// 携带计数器字段被清零，库中累计值不变。
func TestUpstreamCostCountersNotWritable(t *testing.T) {
	db, router := setupUpstreamBillingFixture(t)
	seedUpstreamBillingChannel(t, db, dto.UpstreamTestSettings{Mode: dto.UpstreamTestModeQuota, TrialQuotaUSD: 10})
	model.AccumulateChannelUpstreamCost(1, "gpt-a", 6e6, 0)

	var resp struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(doUpstreamBillingRequest(t, router, http.MethodPut, "/channel", `{"id":1,"upstream_trial_cost":0,"upstream_paid_cost":999999,"upstream_commercial_at":1}`).Body.Bytes(), &resp))
	require.True(t, resp.Success)

	var channel model.Channel
	require.NoError(t, db.First(&channel, 1).Error)
	assert.Equal(t, common.QuotaFromFloatInt64(6*common.QuotaPerUnit), channel.UpstreamTrialCost)
	assert.Zero(t, channel.UpstreamPaidCost)
	assert.Zero(t, channel.UpstreamCommercialAt)
}