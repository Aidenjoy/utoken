package service

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/types"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMain(m *testing.M) {
	// 文件型 SQLite + DB/LOG_DB 独立连接池：与生产拓扑一致（重算收尾
	// 在 DB 行锁内读 LOG_DB，共享单连接池会自锁）。
	dir, err := os.MkdirTemp("", "newapi-service-test")
	if err != nil {
		panic("failed to create test db dir: " + err.Error())
	}
	dsn := "file:" + dir + "/test.db?_busy_timeout=30000"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		panic("failed to open test db: " + err.Error())
	}
	sqlDB, err := db.DB()
	if err != nil {
		panic("failed to get sql.DB: " + err.Error())
	}
	sqlDB.SetMaxOpenConns(1)

	logDB, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		panic("failed to open test log db: " + err.Error())
	}
	logSQLDB, err := logDB.DB()
	if err != nil {
		panic("failed to get log sql.DB: " + err.Error())
	}
	logSQLDB.SetMaxOpenConns(1)

	model.DB = db
	model.LOG_DB = logDB

	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	common.LogConsumeEnabled = true

	if err := db.AutoMigrate(
		&model.Task{},
		&model.User{},
		&model.Token{},
		&model.Log{},
		&model.LogBody{},
		&model.LogBodyArchive{},
		&model.Channel{},
		&model.TopUp{},
		&model.UserSubscription{},
		&model.SystemTask{},
		&model.SystemTaskLock{},
		&model.QuotaData{},
		&model.UpstreamTrialPlan{},
		&model.UpstreamGraduationRecord{},
		&model.UpstreamAdjustmentRecord{},
		&model.ChannelDiscountRecord{},
		&model.ColdStorageConfig{},
	); err != nil {
		panic("failed to migrate: " + err.Error())
	}

	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// ---------------------------------------------------------------------------
// Seed helpers
// ---------------------------------------------------------------------------

func truncate(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		model.DB.Exec("DELETE FROM tasks")
		model.DB.Exec("DELETE FROM users")
		model.DB.Exec("DELETE FROM tokens")
		model.DB.Exec("DELETE FROM logs")
		model.DB.Exec("DELETE FROM log_bodies")
		model.DB.Exec("DELETE FROM log_bodies_archive")
		model.DB.Exec("DELETE FROM channels")
		model.DB.Exec("DELETE FROM top_ups")
		model.DB.Exec("DELETE FROM user_subscriptions")
		model.DB.Exec("DELETE FROM system_task_locks")
		model.DB.Exec("DELETE FROM system_tasks")
		model.DB.Exec("DELETE FROM quota_data")
		model.DB.Exec("DELETE FROM upstream_trial_plans")
		model.DB.Exec("DELETE FROM upstream_graduation_records")
		model.DB.Exec("DELETE FROM upstream_adjustment_records")
		model.DB.Exec("DELETE FROM channel_discount_records")
		model.DB.Exec("DELETE FROM cold_storage_config")
	})
}

func seedUser(t *testing.T, id int, quota int) {
	t.Helper()
	user := &model.User{Id: id, Username: "test_user", Quota: quota, Status: common.UserStatusEnabled}
	require.NoError(t, model.DB.Create(user).Error)
}

func seedToken(t *testing.T, id int, userId int, key string, remainQuota int) {
	t.Helper()
	token := &model.Token{
		Id:          id,
		UserId:      userId,
		Key:         key,
		Name:        "test_token",
		Status:      common.TokenStatusEnabled,
		RemainQuota: remainQuota,
		UsedQuota:   0,
	}
	require.NoError(t, model.DB.Create(token).Error)
}

func seedSubscription(t *testing.T, id int, userId int, amountTotal int64, amountUsed int64) {
	t.Helper()
	sub := &model.UserSubscription{
		Id:          id,
		UserId:      userId,
		AmountTotal: amountTotal,
		AmountUsed:  amountUsed,
		Status:      "active",
		StartTime:   time.Now().Unix(),
		EndTime:     time.Now().Add(30 * 24 * time.Hour).Unix(),
	}
	require.NoError(t, model.DB.Create(sub).Error)
}

func seedChannel(t *testing.T, id int) {
	t.Helper()
	ch := &model.Channel{Id: id, Name: "test_channel", Key: "sk-test", Status: common.ChannelStatusEnabled}
	require.NoError(t, model.DB.Create(ch).Error)
}

func makeTask(userId, channelId, quota, tokenId int, billingSource string, subscriptionId int) *model.Task {
	return &model.Task{
		TaskID:    "task_" + time.Now().Format("150405.000"),
		UserId:    userId,
		ChannelId: channelId,
		Quota:     quota,
		Status:    model.TaskStatus(model.TaskStatusInProgress),
		Group:     "default",
		Data:      json.RawMessage(`{}`),
		CreatedAt: time.Now().Unix(),
		UpdatedAt: time.Now().Unix(),
		Properties: model.Properties{
			OriginModelName: "test-model",
		},
		PrivateData: model.TaskPrivateData{
			BillingSource:  billingSource,
			SubscriptionId: subscriptionId,
			TokenId:        tokenId,
			BillingContext: &model.TaskBillingContext{
				ModelPrice:      0.02,
				GroupRatio:      1.0,
				OriginModelName: "test-model",
			},
		},
	}
}

func TestPriceDataOtherRatiosFilterAndSnapshot(t *testing.T) {
	priceData := types.PriceData{}

	priceData.AddOtherRatio("zero", 0)
	priceData.AddOtherRatio("negative", -0.5)
	priceData.AddOtherRatio("nan", math.NaN())
	priceData.AddOtherRatio("inf", math.Inf(1))
	priceData.AddOtherRatio("one", 1)
	priceData.AddOtherRatio("positive", 2.5)

	ratios := priceData.OtherRatios()
	require.Len(t, ratios, 2)
	assert.Equal(t, 1.0, ratios["one"])
	assert.Equal(t, 2.5, ratios["positive"])
	assert.True(t, priceData.HasOtherRatio("one"))
	assert.False(t, priceData.HasOtherRatio("zero"))

	ratios["positive"] = 99
	ratios["new"] = 3
	nextSnapshot := priceData.OtherRatios()
	assert.Equal(t, 2.5, nextSnapshot["positive"])
	assert.NotContains(t, nextSnapshot, "new")
}

func TestPriceDataReplaceAndApplyOtherRatios(t *testing.T) {
	priceData := types.PriceData{}

	replaced := priceData.ReplaceOtherRatios(map[string]float64{
		"zero":     0,
		"negative": -3,
		"nan":      math.NaN(),
		"inf":      math.Inf(1),
		"one":      1,
		"duration": 2,
		"size":     1.5,
	})

	require.True(t, replaced)
	assert.Equal(t, 3.0, priceData.OtherRatioMultiplier())
	assert.Equal(t, 30.0, priceData.ApplyOtherRatiosToFloat(10))
	assert.Equal(t, 10.0, priceData.RemoveOtherRatiosFromFloat(30))
	assert.True(t, decimal.NewFromInt(30).Equal(priceData.ApplyOtherRatiosToDecimal(decimal.NewFromInt(10))))

	replaced = priceData.ReplaceOtherRatios(map[string]float64{
		"zero": 0,
		"nan":  math.NaN(),
	})

	require.False(t, replaced)
	assert.Nil(t, priceData.OtherRatios())
	assert.Equal(t, 1.0, priceData.OtherRatioMultiplier())
}

// TestComputeTaskQuotaByTokensSeedanceSnapshotRatio 锁定 seedance 绝对单价模式的结算边界：
// 模型未配置 ModelRatio 时，按提交/结算快照中由档价/2 合成的倍率计费
// （1M tokens × 27.72 = 27_720_000 quota = $55.44，即 1080p 档绝对价）；
// 快照倍率缺失时放弃重算（保持预扣）。
func TestComputeTaskQuotaByTokensSeedanceSnapshotRatio(t *testing.T) {
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":    `{"seedance-settle-model":"seedance"}`,
		"billing_setting.seedance_config": `{"seedance-settle-model":"{\"1080p\":{\"with_video\":33.12,\"without_video\":55.44}}"}`,
		"group_ratio_setting.group_ratio": `{"default":1}`,
	}))

	t.Run("快照合成倍率计费", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		task.Properties.OriginModelName = "seedance-settle-model"
		bc := task.PrivateData.BillingContext
		bc.OriginModelName = "seedance-settle-model"
		bc.ModelRatio = 27.72 // 1080p 档价 55.44 / 2

		quota, clamp, reason, ok := computeTaskQuotaByTokens(task, 1_000_000)
		require.True(t, ok)
		assert.Nil(t, clamp)
		assert.Equal(t, 27_720_000, quota)
		assert.Contains(t, reason, "modelRatio=27.72")
	})

	t.Run("快照倍率缺失放弃重算", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		task.Properties.OriginModelName = "seedance-settle-model"
		bc := task.PrivateData.BillingContext
		bc.OriginModelName = "seedance-settle-model"
		bc.ModelRatio = 0

		_, _, _, ok := computeTaskQuotaByTokens(task, 1_000_000)
		assert.False(t, ok)
	})
}

// TestComputeTaskQuotaBySeconds 锁定 wan 按秒档价结算边界：
// seconds × pricePerSecond × QuotaPerUnit × 分组倍率 × 附加倍率（跳过 seconds 键），
// 超长时长钳制到 MaxTaskDurationSeconds，非法输入/分组缺失时放弃重算（保持预扣）。
func TestComputeTaskQuotaBySeconds(t *testing.T) {
	truncate(t)
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"group_ratio_setting.group_ratio": `{"default":1,"vip":2}`,
	}))

	t.Run("基础按秒档价", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		quota, ok := ComputeTaskQuotaBySeconds(task, 5, 0.25)
		require.True(t, ok)
		// 5s × $0.25/s × 500000 = 625000
		assert.Equal(t, 625_000, quota)
	})

	t.Run("分组倍率", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		task.Group = "vip"
		quota, ok := ComputeTaskQuotaBySeconds(task, 5, 0.25)
		require.True(t, ok)
		assert.Equal(t, 1_250_000, quota)
	})

	t.Run("跳过seconds快照倍率保留折扣", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		task.PrivateData.BillingContext.OtherRatios = map[string]float64{
			"seconds":       5,
			"user_discount": 0.5,
		}
		quota, ok := ComputeTaskQuotaBySeconds(task, 5, 0.25)
		require.True(t, ok)
		// seconds 键不重复相乘，仅折扣生效：625000 × 0.5
		assert.Equal(t, 312_500, quota)
	})

	t.Run("超长时长钳制", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		quota, ok := ComputeTaskQuotaBySeconds(task, 1e9, 0.25)
		require.True(t, ok)
		// 钳制到 3600s：3600 × 0.25 × 500000
		assert.Equal(t, 450_000_000, quota)
	})

	t.Run("非法输入放弃重算", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		invalid := []struct {
			seconds float64
			price   float64
		}{
			{0, 0.25}, {-1, 0.25}, {math.NaN(), 0.25}, {math.Inf(1), 0.25},
			{5, 0}, {5, -0.25}, {5, math.NaN()}, {5, math.Inf(1)},
		}
		for _, in := range invalid {
			_, ok := ComputeTaskQuotaBySeconds(task, in.seconds, in.price)
			assert.False(t, ok, "seconds=%v price=%v", in.seconds, in.price)
		}
	})

	t.Run("分组缺失放弃重算", func(t *testing.T) {
		task := makeTask(999_999, 1, 100, 0, BillingSourceWallet, 0)
		task.Group = ""
		_, ok := ComputeTaskQuotaBySeconds(task, 5, 0.25)
		assert.False(t, ok)
	})

	t.Run("分组回落用户分组", func(t *testing.T) {
		user := &model.User{Id: 40, Username: "wan_group_user", Group: "vip", Status: common.UserStatusEnabled}
		require.NoError(t, model.DB.Create(user).Error)
		task := makeTask(40, 1, 100, 0, BillingSourceWallet, 0)
		task.Group = ""
		quota, ok := ComputeTaskQuotaBySeconds(task, 5, 0.25)
		require.True(t, ok)
		assert.Equal(t, 1_250_000, quota)
	})
}

// TestResolveHappyWanSeconds 锁定 happywan 输入/输出计费秒数的解析边界：
// 上游拆分时长时分别取 input/output；两个字段都缺失时整段 duration 归为输出秒数
// （与 wan 口径一致，避免漏计）；负值与 NaN/Inf 归零。
func TestResolveHappyWanSeconds(t *testing.T) {
	tests := []struct {
		name       string
		taskResult *relaycommon.TaskInfo
		wantInput  float64
		wantOutput float64
	}{
		{name: "空结果", taskResult: nil},
		{name: "拆分输入输出时长", taskResult: &relaycommon.TaskInfo{Duration: 12, InputDuration: 4, OutputDuration: 8}, wantInput: 4, wantOutput: 8},
		{name: "未拆分时整段归为输出", taskResult: &relaycommon.TaskInfo{Duration: 8}, wantOutput: 8},
		{name: "仅输入时长不回落到总时长", taskResult: &relaycommon.TaskInfo{Duration: 4, InputDuration: 4}, wantInput: 4},
		{name: "负输入归零", taskResult: &relaycommon.TaskInfo{InputDuration: -5, OutputDuration: 8}, wantOutput: 8},
		{name: "NaN输入归零", taskResult: &relaycommon.TaskInfo{InputDuration: math.NaN(), OutputDuration: 8}, wantOutput: 8},
		{name: "Inf输出归零", taskResult: &relaycommon.TaskInfo{InputDuration: 4, OutputDuration: math.Inf(1)}, wantInput: 4},
		{name: "无任何时长", taskResult: &relaycommon.TaskInfo{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inputSeconds, outputSeconds := ResolveHappyWanSeconds(tt.taskResult)
			assert.InDelta(t, tt.wantInput, inputSeconds, 1e-9)
			assert.InDelta(t, tt.wantOutput, outputSeconds, 1e-9)
		})
	}
}

// TestComputeTaskQuotaByInputOutputSeconds 锁定 happywan 按输入/输出秒数分别计价的结算边界：
// (inputSeconds × inputPrice + outputSeconds × outputPrice) × QuotaPerUnit × 分组倍率 ×
// 附加倍率（跳过 seconds 键），两个秒数各自钳制到 MaxTaskDurationSeconds，
// 非法输入/总价为 0/分组缺失时放弃重算（保持预扣）。
func TestComputeTaskQuotaByInputOutputSeconds(t *testing.T) {
	truncate(t)
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"group_ratio_setting.group_ratio": `{"default":1,"vip":2}`,
	}))

	t.Run("输入输出分别计价", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		quota, ok := ComputeTaskQuotaByInputOutputSeconds(task, 4, 8, 0.125, 0.5)
		require.True(t, ok)
		// (4s × $0.125 + 8s × $0.5) × 500000 = 4.5 × 500000
		assert.Equal(t, 2_250_000, quota)
	})

	t.Run("输入单价为0只计输出", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		quota, ok := ComputeTaskQuotaByInputOutputSeconds(task, 4, 8, 0, 0.5)
		require.True(t, ok)
		assert.Equal(t, 2_000_000, quota)
	})

	t.Run("分组倍率", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		task.Group = "vip"
		quota, ok := ComputeTaskQuotaByInputOutputSeconds(task, 4, 8, 0.125, 0.5)
		require.True(t, ok)
		assert.Equal(t, 4_500_000, quota)
	})

	t.Run("跳过seconds快照倍率保留折扣", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		task.PrivateData.BillingContext.OtherRatios = map[string]float64{
			"seconds":       8,
			"user_discount": 0.5,
		}
		quota, ok := ComputeTaskQuotaByInputOutputSeconds(task, 4, 8, 0.125, 0.5)
		require.True(t, ok)
		// seconds 键不重复相乘，仅折扣生效：2250000 × 0.5
		assert.Equal(t, 1_125_000, quota)
	})

	t.Run("超长时长分别钳制", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		quota, ok := ComputeTaskQuotaByInputOutputSeconds(task, 1e9, 1e9, 0.125, 0.5)
		require.True(t, ok)
		// 两个秒数各自钳制到 3600s：(3600 × 0.125 + 3600 × 0.5) × 500000
		assert.Equal(t, 1_125_000_000, quota)
	})

	t.Run("非法输入放弃重算", func(t *testing.T) {
		task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
		invalid := []struct {
			inputSeconds  float64
			outputSeconds float64
			inputPrice    float64
			outputPrice   float64
		}{
			{-1, 8, 0.125, 0.5}, {4, -8, 0.125, 0.5},
			{4, 8, -0.125, 0.5}, {4, 8, 0.125, -0.5},
			{math.NaN(), 8, 0.125, 0.5}, {4, math.Inf(1), 0.125, 0.5},
			{4, 8, math.NaN(), 0.5}, {4, 8, 0.125, math.Inf(1)},
			{0, 0, 0.125, 0.5}, {4, 8, 0, 0},
		}
		for _, in := range invalid {
			_, ok := ComputeTaskQuotaByInputOutputSeconds(task, in.inputSeconds, in.outputSeconds, in.inputPrice, in.outputPrice)
			assert.False(t, ok, "input=%v output=%v inPrice=%v outPrice=%v", in.inputSeconds, in.outputSeconds, in.inputPrice, in.outputPrice)
		}
	})

	t.Run("分组缺失放弃重算", func(t *testing.T) {
		task := makeTask(999_999, 1, 100, 0, BillingSourceWallet, 0)
		task.Group = ""
		_, ok := ComputeTaskQuotaByInputOutputSeconds(task, 4, 8, 0.125, 0.5)
		assert.False(t, ok)
	})
}

func TestTaskBillingOtherFiltersHistoricalOtherRatios(t *testing.T) {
	task := makeTask(1, 1, 100, 0, BillingSourceWallet, 0)
	task.PrivateData.BillingContext.OtherRatios = map[string]float64{
		"seconds":  2,
		"identity": 1,
		"zero":     0,
		"negative": -1,
		"nan":      math.NaN(),
		"inf":      math.Inf(1),
	}

	other := taskBillingOther(task)

	assert.Equal(t, 2.0, other["seconds"])
	assert.Equal(t, 1.0, other["identity"])
	assert.NotContains(t, other, "zero")
	assert.NotContains(t, other, "negative")
	assert.NotContains(t, other, "nan")
	assert.NotContains(t, other, "inf")
}

func TestTaskBillingContextPriceDataFiltersMultiplier(t *testing.T) {
	priceData := taskBillingContextPriceData(&model.TaskBillingContext{
		OtherRatios: map[string]float64{
			"seconds":  2,
			"size":     3,
			"identity": 1,
			"zero":     0,
			"negative": -1,
			"nan":      math.NaN(),
			"inf":      math.Inf(1),
		},
	})

	require.NotNil(t, priceData)
	assert.Equal(t, 6.0, priceData.OtherRatioMultiplier())
	assert.Equal(t, map[string]float64{
		"seconds":  2,
		"size":     3,
		"identity": 1,
	}, priceData.OtherRatios())
}

// ---------------------------------------------------------------------------
// Read-back helpers
// ---------------------------------------------------------------------------

func getUserQuota(t *testing.T, id int) int {
	t.Helper()
	var user model.User
	require.NoError(t, model.DB.Select("quota").Where("id = ?", id).First(&user).Error)
	return user.Quota
}

func getUserUsedQuota(t *testing.T, id int) int {
	t.Helper()
	var user model.User
	require.NoError(t, model.DB.Select("used_quota").Where("id = ?", id).First(&user).Error)
	return user.UsedQuota
}

func getTokenRemainQuota(t *testing.T, id int) int {
	t.Helper()
	var token model.Token
	require.NoError(t, model.DB.Select("remain_quota").Where("id = ?", id).First(&token).Error)
	return token.RemainQuota
}

func getTokenUsedQuota(t *testing.T, id int) int {
	t.Helper()
	var token model.Token
	require.NoError(t, model.DB.Select("used_quota").Where("id = ?", id).First(&token).Error)
	return token.UsedQuota
}

func getSubscriptionUsed(t *testing.T, id int) int64 {
	t.Helper()
	var sub model.UserSubscription
	require.NoError(t, model.DB.Select("amount_used").Where("id = ?", id).First(&sub).Error)
	return sub.AmountUsed
}

func getLastLog(t *testing.T) *model.Log {
	t.Helper()
	var log model.Log
	err := model.LOG_DB.Order("id desc").First(&log).Error
	if err != nil {
		return nil
	}
	return &log
}

func countLogs(t *testing.T) int64 {
	t.Helper()
	var count int64
	model.LOG_DB.Model(&model.Log{}).Count(&count)
	return count
}

// ===========================================================================
// RefundTaskQuota tests
// ===========================================================================

func TestRefundTaskQuota_Wallet(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 1, 1, 1
	const initQuota, preConsumed = 10000, 3000
	const tokenRemain = 5000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-test-key", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	require.NoError(t, model.DB.Create(task).Error)

	// Simulate the pre-consume step that increases used_quota
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", userID).Update("used_quota", preConsumed).Error)

	RefundTaskQuota(ctx, task, "task failed: upstream error")

	// User quota should increase by preConsumed
	assert.Equal(t, initQuota+preConsumed, getUserQuota(t, userID))

	// used_quota should decrease by preConsumed (full refund)
	assert.Equal(t, 0, getUserUsedQuota(t, userID))

	// Token remain_quota should increase, used_quota should decrease
	assert.Equal(t, tokenRemain+preConsumed, getTokenRemainQuota(t, tokenID))
	assert.Equal(t, -preConsumed, getTokenUsedQuota(t, tokenID))

	// A refund log should be created
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Equal(t, preConsumed, log.Quota)
	assert.Equal(t, "test-model", log.ModelName)
}

func TestRefundTaskQuota_Subscription(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID, subID = 2, 2, 2, 1
	const preConsumed = 2000
	const subTotal, subUsed int64 = 100000, 50000
	const tokenRemain = 8000

	seedUser(t, userID, 0)
	seedToken(t, tokenID, userID, "sk-sub-key", tokenRemain)
	seedChannel(t, channelID)
	seedSubscription(t, subID, userID, subTotal, subUsed)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceSubscription, subID)
	require.NoError(t, model.DB.Create(task).Error)

	RefundTaskQuota(ctx, task, "subscription task failed")

	// Subscription used should decrease by preConsumed
	assert.Equal(t, subUsed-int64(preConsumed), getSubscriptionUsed(t, subID))

	// Subscription refunds only restore points; API key monetary balances stay unchanged.
	assert.Equal(t, tokenRemain, getTokenRemainQuota(t, tokenID))

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
}

func TestRefundTaskQuota_Organization(t *testing.T) {
	truncate(t)
	ctx := context.Background()
	setupOrgServiceFixture(t)

	const userID, channelID = 20, 20
	const poolQuota, preConsumed = 10000, 3000

	org := seedServiceOrg(t, 1, poolQuota, model.OrgStatusEnabled, false)
	member := seedServiceMember(t, org, userID, model.OrgRoleMember, 0, model.OrgMemberStatusEnabled)
	seedChannel(t, channelID)

	// Simulate the pre-consume step: pool -3000, org/member used +3000
	require.NoError(t, model.ConsumeOrgQuota(org.Id, userID, preConsumed))

	task := makeTask(userID, channelID, preConsumed, 0, BillingSourceOrganization, 0)
	task.PrivateData.OrgId = org.Id
	require.NoError(t, model.DB.Create(task).Error)

	RefundTaskQuota(ctx, task, "org task failed")

	// Refund must return to the org pool and roll back member sub-quota used
	assertOrgPool(t, org.Id, poolQuota, 0)
	assertMemberUsed(t, member.Id, 0)

	// Member personal wallet must not receive the refund
	assert.Equal(t, 0, getUserQuota(t, userID))

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Equal(t, preConsumed, log.Quota)
}

func TestRefundTaskQuota_ZeroQuota(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID = 3
	seedUser(t, userID, 5000)

	task := makeTask(userID, 0, 0, 0, BillingSourceWallet, 0)
	require.NoError(t, model.DB.Create(task).Error)

	RefundTaskQuota(ctx, task, "zero quota task")

	// No change to user quota
	assert.Equal(t, 5000, getUserQuota(t, userID))

	// No log created
	assert.Equal(t, int64(0), countLogs(t))
}

func TestRefundTaskQuota_NoToken(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, channelID = 4, 4
	const initQuota, preConsumed = 10000, 1500

	seedUser(t, userID, initQuota)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, 0, BillingSourceWallet, 0) // TokenId=0
	require.NoError(t, model.DB.Create(task).Error)

	RefundTaskQuota(ctx, task, "no token task failed")

	// User quota refunded
	assert.Equal(t, initQuota+preConsumed, getUserQuota(t, userID))

	// Log created
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
}

// ===========================================================================
// RecalculateTaskQuota tests
// ===========================================================================

func TestRecalculate_PositiveDelta(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 10, 10, 10
	const initQuota, preConsumed = 10000, 2000
	const actualQuota = 3000 // under-charged by 1000
	const tokenRemain = 5000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-recalc-pos", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)

	RecalculateTaskQuota(ctx, task, actualQuota, "adaptor adjustment", 0, 0)

	// User quota should decrease by the delta (1000 additional charge)
	assert.Equal(t, initQuota-(actualQuota-preConsumed), getUserQuota(t, userID))

	// Token should also be charged the delta
	assert.Equal(t, tokenRemain-(actualQuota-preConsumed), getTokenRemainQuota(t, tokenID))

	// task.Quota should be updated to actualQuota
	assert.Equal(t, actualQuota, task.Quota)

	// Log type should be Consume (additional charge)
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeConsume, log.Type)
	assert.Equal(t, actualQuota-preConsumed, log.Quota)
}

func TestRecalculate_NegativeDelta(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 11, 11, 11
	const initQuota, preConsumed = 10000, 5000
	const actualQuota = 3000 // over-charged by 2000
	const tokenRemain = 5000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-recalc-neg", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)

	// Simulate the pre-consume step that increases used_quota
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", userID).Update("used_quota", preConsumed).Error)

	RecalculateTaskQuota(ctx, task, actualQuota, "adaptor adjustment", 0, 196425)

	// User quota should increase by abs(delta) = 2000 (refund overpayment)
	assert.Equal(t, initQuota+(preConsumed-actualQuota), getUserQuota(t, userID))

	// used_quota should decrease by refund amount (preConsumed - actualQuota = 2000)
	// remaining used_quota = preConsumed - (preConsumed - actualQuota) = actualQuota
	assert.Equal(t, actualQuota, getUserUsedQuota(t, userID))

	// Token should be refunded the difference
	assert.Equal(t, tokenRemain+(preConsumed-actualQuota), getTokenRemainQuota(t, tokenID))

	// task.Quota updated
	assert.Equal(t, actualQuota, task.Quota)

	// Log type should be Refund，且差额结算日志必须落实际上游 token 用量
	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Equal(t, preConsumed-actualQuota, log.Quota)
	assert.Equal(t, 0, log.PromptTokens)
	assert.Equal(t, 196425, log.CompletionTokens)
}

func TestRecalculate_OrganizationNegativeDelta(t *testing.T) {
	truncate(t)
	ctx := context.Background()
	setupOrgServiceFixture(t)

	const userID, channelID = 21, 21
	const poolQuota, preConsumed = 10000, 5000
	const actualQuota = 3000 // over-charged by 2000

	org := seedServiceOrg(t, 1, poolQuota, model.OrgStatusEnabled, false)
	member := seedServiceMember(t, org, userID, model.OrgRoleMember, poolQuota, model.OrgMemberStatusEnabled)
	seedChannel(t, channelID)

	require.NoError(t, model.ConsumeOrgQuota(org.Id, userID, preConsumed))

	task := makeTask(userID, channelID, preConsumed, 0, BillingSourceOrganization, 0)
	task.PrivateData.OrgId = org.Id

	RecalculateTaskQuota(ctx, task, actualQuota, "adaptor adjustment", 0, 38800)

	// Delta refund must land on the org pool: 10000-5000+2000, used 5000-2000
	assertOrgPool(t, org.Id, poolQuota-preConsumed+(preConsumed-actualQuota), actualQuota)
	assertMemberUsed(t, member.Id, actualQuota)

	// Member personal wallet must not receive the refund
	assert.Equal(t, 0, getUserQuota(t, userID))

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Equal(t, preConsumed-actualQuota, log.Quota)
}

// TestRecalculate_OrganizationLegacyTaskResolvesOrgFromMembership 守护部署窗口内的
// 旧任务回落：PrivateData 未持久化 OrgId 时按当前成员关系解析企业，差额仍回企业池。
func TestRecalculate_OrganizationLegacyTaskResolvesOrgFromMembership(t *testing.T) {
	truncate(t)
	ctx := context.Background()
	setupOrgServiceFixture(t)

	const userID, channelID = 22, 22
	const poolQuota, preConsumed = 10000, 4000
	const actualQuota = 1000

	org := seedServiceOrg(t, 1, poolQuota, model.OrgStatusEnabled, false)
	member := seedServiceMember(t, org, userID, model.OrgRoleMember, 0, model.OrgMemberStatusEnabled)
	seedChannel(t, channelID)

	require.NoError(t, model.ConsumeOrgQuota(org.Id, userID, preConsumed))

	task := makeTask(userID, channelID, preConsumed, 0, BillingSourceOrganization, 0)
	// 旧任务：OrgId 未落库

	RecalculateTaskQuota(ctx, task, actualQuota, "adaptor adjustment", 0, 0)

	assertOrgPool(t, org.Id, poolQuota-preConsumed+(preConsumed-actualQuota), actualQuota)
	assertMemberUsed(t, member.Id, actualQuota)
	assert.Equal(t, 0, getUserQuota(t, userID))
}

func TestRecalculate_ZeroDelta(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID = 12
	const initQuota, preConsumed = 10000, 3000

	seedUser(t, userID, initQuota)

	task := makeTask(userID, 0, preConsumed, 0, BillingSourceWallet, 0)

	RecalculateTaskQuota(ctx, task, preConsumed, "exact match", 0, 0)

	// No change to user quota
	assert.Equal(t, initQuota, getUserQuota(t, userID))

	// No log created (delta is zero)
	assert.Equal(t, int64(0), countLogs(t))
}

func TestRecalculate_ActualQuotaZero(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID = 13
	const initQuota = 10000

	seedUser(t, userID, initQuota)

	task := makeTask(userID, 0, 5000, 0, BillingSourceWallet, 0)

	RecalculateTaskQuota(ctx, task, 0, "zero actual", 0, 0)

	// No change (early return)
	assert.Equal(t, initQuota, getUserQuota(t, userID))
	assert.Equal(t, int64(0), countLogs(t))
}

func TestRecalculate_Subscription_NegativeDelta(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID, subID = 14, 14, 14, 2
	const preConsumed = 5000
	const actualQuota = 2000 // over-charged by 3000
	const subTotal, subUsed int64 = 100000, 50000
	const tokenRemain = 8000

	seedUser(t, userID, 0)
	seedToken(t, tokenID, userID, "sk-sub-recalc", tokenRemain)
	seedChannel(t, channelID)
	seedSubscription(t, subID, userID, subTotal, subUsed)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceSubscription, subID)

	RecalculateTaskQuota(ctx, task, actualQuota, "subscription over-charge", 0, 0)

	// Subscription used should decrease by delta (refund 3000)
	assert.Equal(t, subUsed-int64(preConsumed-actualQuota), getSubscriptionUsed(t, subID))

	// Subscription adjustments do not modify API key monetary balances.
	assert.Equal(t, tokenRemain, getTokenRemainQuota(t, tokenID))

	assert.Equal(t, actualQuota, task.Quota)

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
}

// ===========================================================================
// CAS + Billing integration tests
// Simulates the flow in updateVideoSingleTask (service/task_polling.go)
// ===========================================================================

// simulatePollBilling reproduces the CAS + billing logic from updateVideoSingleTask.
// It takes a persisted task (already in DB), applies the new status, and performs
// the conditional update + billing exactly as the polling loop does.
func simulatePollBilling(ctx context.Context, task *model.Task, newStatus model.TaskStatus, actualQuota int) {
	snap := task.Snapshot()

	shouldRefund := false
	shouldSettle := false
	quota := task.Quota

	task.Status = newStatus
	switch string(newStatus) {
	case model.TaskStatusSuccess:
		task.Progress = "100%"
		task.FinishTime = 9999
		shouldSettle = true
	case model.TaskStatusFailure:
		task.Progress = "100%"
		task.FinishTime = 9999
		task.FailReason = "upstream error"
		if quota != 0 {
			shouldRefund = true
		}
	default:
		task.Progress = "50%"
	}

	isDone := task.Status == model.TaskStatus(model.TaskStatusSuccess) || task.Status == model.TaskStatus(model.TaskStatusFailure)
	if isDone && snap.Status != task.Status {
		won, err := task.UpdateWithStatus(snap.Status)
		if err != nil {
			shouldRefund = false
			shouldSettle = false
		} else if !won {
			shouldRefund = false
			shouldSettle = false
		}
	} else if !snap.Equal(task.Snapshot()) {
		_, _ = task.UpdateWithStatus(snap.Status)
	}

	if shouldSettle && actualQuota > 0 {
		RecalculateTaskQuota(ctx, task, actualQuota, "test settle", 0, 0)
	}
	if shouldRefund {
		RefundTaskQuota(ctx, task, task.FailReason)
	}
}

func TestCASGuardedRefund_Win(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 20, 20, 20
	const initQuota, preConsumed = 10000, 4000
	const tokenRemain = 6000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-cas-refund-win", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatus(model.TaskStatusInProgress)
	require.NoError(t, model.DB.Create(task).Error)

	simulatePollBilling(ctx, task, model.TaskStatus(model.TaskStatusFailure), 0)

	// CAS wins: task in DB should now be FAILURE
	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusFailure, reloaded.Status)

	// Refund should have happened
	assert.Equal(t, initQuota+preConsumed, getUserQuota(t, userID))
	assert.Equal(t, tokenRemain+preConsumed, getTokenRemainQuota(t, tokenID))

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
}

func TestCASGuardedRefund_Lose(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 21, 21, 21
	const initQuota, preConsumed = 10000, 4000
	const tokenRemain = 6000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-cas-refund-lose", tokenRemain)
	seedChannel(t, channelID)

	// Create task with IN_PROGRESS in DB
	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatus(model.TaskStatusInProgress)
	require.NoError(t, model.DB.Create(task).Error)

	// Simulate another process already transitioning to FAILURE
	model.DB.Model(&model.Task{}).Where("id = ?", task.ID).Update("status", model.TaskStatusFailure)

	// Our process still has the old in-memory state (IN_PROGRESS) and tries to transition
	// task.Status is still IN_PROGRESS in the snapshot
	simulatePollBilling(ctx, task, model.TaskStatus(model.TaskStatusFailure), 0)

	// CAS lost: user quota should NOT change (no double refund)
	assert.Equal(t, initQuota, getUserQuota(t, userID))
	assert.Equal(t, tokenRemain, getTokenRemainQuota(t, tokenID))

	// No billing log should be created
	assert.Equal(t, int64(0), countLogs(t))
}

func TestCASGuardedSettle_Win(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 22, 22, 22
	const initQuota, preConsumed = 10000, 5000
	const actualQuota = 3000 // over-charged, should get partial refund
	const tokenRemain = 8000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-cas-settle-win", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.Status = model.TaskStatus(model.TaskStatusInProgress)
	require.NoError(t, model.DB.Create(task).Error)

	simulatePollBilling(ctx, task, model.TaskStatus(model.TaskStatusSuccess), actualQuota)

	// CAS wins: task should be SUCCESS
	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.EqualValues(t, model.TaskStatusSuccess, reloaded.Status)

	// Settlement should refund the over-charge (5000 - 3000 = 2000 back to user)
	assert.Equal(t, initQuota+(preConsumed-actualQuota), getUserQuota(t, userID))
	assert.Equal(t, tokenRemain+(preConsumed-actualQuota), getTokenRemainQuota(t, tokenID))

	// task.Quota should be updated to actualQuota
	assert.Equal(t, actualQuota, task.Quota)
}

func TestNonTerminalUpdate_NoBilling(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, channelID = 23, 23
	const initQuota, preConsumed = 10000, 3000

	seedUser(t, userID, initQuota)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, 0, BillingSourceWallet, 0)
	task.Status = model.TaskStatus(model.TaskStatusInProgress)
	task.Progress = "20%"
	require.NoError(t, model.DB.Create(task).Error)

	// Simulate a non-terminal poll update (still IN_PROGRESS, progress changed)
	simulatePollBilling(ctx, task, model.TaskStatus(model.TaskStatusInProgress), 0)

	// User quota should NOT change
	assert.Equal(t, initQuota, getUserQuota(t, userID))

	// No billing log
	assert.Equal(t, int64(0), countLogs(t))

	// Task progress should be updated in DB
	var reloaded model.Task
	require.NoError(t, model.DB.First(&reloaded, task.ID).Error)
	assert.Equal(t, "50%", reloaded.Progress)
}

// ===========================================================================
// Mock adaptor for settleTaskBillingOnComplete tests
// ===========================================================================

type mockAdaptor struct {
	adjustReturn int
}

func (m *mockAdaptor) Init(_ *relaycommon.RelayInfo) {}
func (m *mockAdaptor) FetchTask(string, string, map[string]any, string) (*http.Response, error) {
	return nil, nil
}
func (m *mockAdaptor) ParseTaskResult([]byte) (*relaycommon.TaskInfo, error) { return nil, nil }
func (m *mockAdaptor) AdjustBillingOnComplete(_ *model.Task, _ *relaycommon.TaskInfo) int {
	return m.adjustReturn
}

// ===========================================================================
// PerCallBilling tests — settleTaskBillingOnComplete
// ===========================================================================

func TestSettle_PerCallBilling_SkipsAdaptorAdjust(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 30, 30, 30
	const initQuota, preConsumed = 10000, 5000
	const tokenRemain = 8000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-percall-adaptor", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.PrivateData.BillingContext.PerCallBilling = true

	adaptor := &mockAdaptor{adjustReturn: 2000}
	taskResult := &relaycommon.TaskInfo{Status: model.TaskStatusSuccess}

	settleTaskBillingOnComplete(ctx, adaptor, task, taskResult)

	// Per-call: no adjustment despite adaptor returning 2000
	assert.Equal(t, initQuota, getUserQuota(t, userID))
	assert.Equal(t, tokenRemain, getTokenRemainQuota(t, tokenID))
	assert.Equal(t, preConsumed, task.Quota)
	assert.Equal(t, int64(0), countLogs(t))
}

func TestSettle_PerCallBilling_SkipsTotalTokens(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 31, 31, 31
	const initQuota, preConsumed = 10000, 4000
	const tokenRemain = 7000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-percall-tokens", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	task.PrivateData.BillingContext.PerCallBilling = true

	adaptor := &mockAdaptor{adjustReturn: 0}
	taskResult := &relaycommon.TaskInfo{Status: model.TaskStatusSuccess, TotalTokens: 9999}

	settleTaskBillingOnComplete(ctx, adaptor, task, taskResult)

	// Per-call: no recalculation by tokens
	assert.Equal(t, initQuota, getUserQuota(t, userID))
	assert.Equal(t, tokenRemain, getTokenRemainQuota(t, tokenID))
	assert.Equal(t, preConsumed, task.Quota)
	assert.Equal(t, int64(0), countLogs(t))
}

func TestSettle_NonPerCallBilling_AppliesAdaptorAdjustment(t *testing.T) {
	truncate(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 32, 32, 32
	const initQuota, preConsumed = 10000, 5000
	const adaptorQuota = 3000
	const tokenRemain = 8000

	seedUser(t, userID, initQuota)
	seedToken(t, tokenID, userID, "sk-nonpercall-adj", tokenRemain)
	seedChannel(t, channelID)

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceWallet, 0)
	// PerCallBilling defaults to false

	adaptor := &mockAdaptor{adjustReturn: adaptorQuota}
	taskResult := &relaycommon.TaskInfo{Status: model.TaskStatusSuccess}

	settleTaskBillingOnComplete(ctx, adaptor, task, taskResult)

	// Non-per-call: adaptor adjustment applies (refund 2000)
	assert.Equal(t, initQuota+(preConsumed-adaptorQuota), getUserQuota(t, userID))
	assert.Equal(t, tokenRemain+(preConsumed-adaptorQuota), getTokenRemainQuota(t, tokenID))
	assert.Equal(t, adaptorQuota, task.Quota)

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
}
