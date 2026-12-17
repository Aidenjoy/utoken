package service

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupCouponServiceFixture 迁移券相关表并注册清理。
// service 包的 TestMain 只迁移计费核心表，券表与企业表（newBillingSession
// 的企业优先判定会查询）在此按需迁移。
func setupCouponServiceFixture(t *testing.T) {
	t.Helper()
	require.NoError(t, model.DB.AutoMigrate(&model.Coupon{}, &model.CouponPreConsumeRecord{}, &model.Organization{}, &model.OrgMember{}))
	model.InitCol()
	cleanup := func() {
		model.DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&model.CouponPreConsumeRecord{})
		model.DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&model.Coupon{})
		model.DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&model.OrgMember{})
		model.DB.Session(&gorm.Session{AllowGlobalUpdate: true}).Unscoped().Delete(&model.Organization{})
	}
	cleanup()
	t.Cleanup(cleanup)
}

func seedServiceCoupon(t *testing.T, userId int, total, used int64, models string) *model.Coupon {
	t.Helper()
	coupon := &model.Coupon{
		UserId:      userId,
		AmountTotal: total,
		AmountUsed:  used,
		Models:      models,
		Status:      model.CouponStatusActive,
		ExpiresAt:   common.GetTimestamp() + 3600,
	}
	require.NoError(t, model.DB.Create(coupon).Error)
	return coupon
}

func getServiceCoupon(t *testing.T, id int) *model.Coupon {
	t.Helper()
	coupon, err := model.GetCouponById(id)
	require.NoError(t, err)
	return coupon
}

// TestNewBillingSessionCouponPriorityAndFallthrough 守护资金源顺序与无感回退：
// 可用券优先于个人计费偏好（wallet_only / subscription_first 都一样）；
// 模型不匹配或整笔余额不足时静默回退钱包，券账目不动、不向用户报错。
func TestNewBillingSessionCouponPriorityAndFallthrough(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name         string
		pref         string
		couponModels string
		couponTotal  int64
		wantSource   string
	}{
		{"coupon beats wallet_only", "wallet_only", "", 1000, BillingSourceCoupon},
		{"coupon beats subscription_first", "subscription_first", "", 1000, BillingSourceCoupon},
		{"model mismatch falls back to wallet", "wallet_only", `["other-model"]`, 1000, BillingSourceWallet},
		{"whole amount insufficient falls back to wallet", "wallet_only", "", 50, BillingSourceWallet},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			truncate(t)
			setupCouponServiceFixture(t)
			seedUser(t, 1, 10000)
			seedSubscription(t, 1, 1, 100000, 0)
			coupon := seedServiceCoupon(t, 1, tt.couponTotal, 0, tt.couponModels)

			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
			relayInfo := &relaycommon.RelayInfo{
				UserId:          1,
				RequestId:       "req-coupon-session",
				OriginModelName: "test-model",
				TokenUnlimited:  true,
			}
			relayInfo.UserSetting.BillingPreference = tt.pref

			session, apiErr := newBillingSession(c, relayInfo, 100)
			require.Nil(t, apiErr)
			require.NotNil(t, session)
			assert.Equal(t, tt.wantSource, relayInfo.BillingSource)

			if tt.wantSource == BillingSourceCoupon {
				assert.Equal(t, coupon.Id, relayInfo.CouponId)
				assert.Equal(t, int64(100), getServiceCoupon(t, coupon.Id).AmountUsed)
				assert.Equal(t, int64(10000), getUserQuota(t, 1), "wallet untouched")
				assert.Equal(t, int64(0), getSubscriptionUsed(t, 1), "subscription untouched")
			} else {
				assert.Equal(t, 0, relayInfo.CouponId)
				assert.Equal(t, int64(0), getServiceCoupon(t, coupon.Id).AmountUsed)
				assert.Equal(t, int64(9900), getUserQuota(t, 1), "wallet charged instead")
			}
		})
	}
}

// TestNewBillingSessionOrganizationBeforeCoupon 守护企业池优先于券：
// 成员请求先扣企业池，券不参与。
func TestNewBillingSessionOrganizationBeforeCoupon(t *testing.T) {
	truncate(t)
	setupCouponServiceFixture(t)
	setupOrgServiceFixture(t)
	gin.SetMode(gin.TestMode)

	org := seedServiceOrg(t, 1, 10000, model.OrgStatusEnabled, false)
	seedServiceMember(t, org, 701, model.OrgRoleMember, 0, model.OrgMemberStatusEnabled)
	coupon := seedServiceCoupon(t, 701, 1000, 0, "")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	relayInfo := &relaycommon.RelayInfo{
		UserId:          701,
		RequestId:       "req-org-coupon",
		OriginModelName: "test-model",
		TokenUnlimited:  true,
	}
	session, apiErr := newBillingSession(c, relayInfo, 100)
	require.Nil(t, apiErr)
	require.NotNil(t, session)
	assert.Equal(t, BillingSourceOrganization, relayInfo.BillingSource)
	assertOrgPool(t, org.Id, 9900, 100)
	assert.Equal(t, int64(0), getServiceCoupon(t, coupon.Id).AmountUsed)
}

// TestShouldTrustDisabledForCoupon 守护券关闭信任旁路：旁路把预扣置 0 会让
// 整笔判定与 request_id 幂等记录失效。钱包在同样条件下仍允许旁路（对照）。
func TestShouldTrustDisabledForCoupon(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	trust := operation_setting.TrustQuotaMicro()
	require.Positive(t, trust)
	info := func() *relaycommon.RelayInfo {
		return &relaycommon.RelayInfo{TokenUnlimited: true, UserQuota: trust + 1}
	}

	couponSession := &BillingSession{relayInfo: info(), funding: &CouponFunding{}}
	assert.False(t, couponSession.shouldTrust(c), "coupon billing must never take the trust bypass")

	walletSession := &BillingSession{relayInfo: info(), funding: &WalletFunding{userId: 1}}
	assert.True(t, walletSession.shouldTrust(c), "wallet with ample quota still trusts (control case)")
}

// TestCouponReserveRollbackOnTokenFailure 守护追加预扣的原子性：
// 券补扣成功但令牌额度不足时，券侧补扣必须回滚；成功路径则两边同步追加。
func TestCouponReserveRollbackOnTokenFailure(t *testing.T) {
	truncate(t)
	setupCouponServiceFixture(t)
	gin.SetMode(gin.TestMode)

	seedUser(t, 1, 10000)
	seedToken(t, 1, 1, "sk-coupon-reserve", 100)
	coupon := seedServiceCoupon(t, 1, 1000, 0, "")

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	relayInfo := &relaycommon.RelayInfo{
		UserId:          1,
		RequestId:       "req-coupon-reserve",
		OriginModelName: "test-model",
		TokenId:         1,
		TokenKey:        "sk-coupon-reserve",
	}
	session, apiErr := newBillingSession(c, relayInfo, 50)
	require.Nil(t, apiErr)
	require.NotNil(t, session)
	assert.Equal(t, int64(50), getServiceCoupon(t, coupon.Id).AmountUsed)
	assert.Equal(t, int64(50), getTokenRemainQuota(t, 1))

	// 追加到 200：券剩 950 够补 150，但令牌只剩 50 → 失败且券侧回滚
	require.Error(t, session.Reserve(200))
	assert.Equal(t, int64(50), getServiceCoupon(t, coupon.Id).AmountUsed)
	assert.Equal(t, int64(50), session.GetPreConsumedQuota())
	assert.Equal(t, int64(50), getTokenRemainQuota(t, 1))

	// 追加到 80：券与令牌都够 → 两边同步 +30
	require.NoError(t, session.Reserve(80))
	assert.Equal(t, int64(80), getServiceCoupon(t, coupon.Id).AmountUsed)
	assert.Equal(t, int64(80), session.GetPreConsumedQuota())
	assert.Equal(t, int64(20), getTokenRemainQuota(t, 1))
}

// TestRefundTaskQuota_Coupon 守护任务失败退款回券不回钱包，
// 且重复退款（轮询/实时查询竞争）只退一次。
func TestRefundTaskQuota_Coupon(t *testing.T) {
	truncate(t)
	setupCouponServiceFixture(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 30, 30, 30
	const preConsumed int64 = 3000
	seedUser(t, userID, 0)
	seedToken(t, tokenID, userID, "sk-coupon-task", 8000)
	seedChannel(t, channelID)
	coupon := seedServiceCoupon(t, userID, 10000, preConsumed, "")

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceCoupon, 0)
	task.PrivateData.CouponId = coupon.Id
	require.NoError(t, model.DB.Create(task).Error)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", userID).Update("used_quota", preConsumed).Error)

	RefundTaskQuota(ctx, task, "coupon task failed")

	assert.Equal(t, int64(0), getServiceCoupon(t, coupon.Id).AmountUsed)
	assert.Equal(t, int64(0), getUserQuota(t, userID), "wallet must not receive the refund")
	assert.Equal(t, int64(0), getUserUsedQuota(t, userID))
	assert.Equal(t, 8000+preConsumed, getTokenRemainQuota(t, tokenID))

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Equal(t, preConsumed, log.Quota)
	var other map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
	assert.Equal(t, BillingSourceCoupon, other["billing_source"])
	assert.Equal(t, float64(coupon.Id), other["coupon_id"])

	// 重复退款：认领失败直接跳过，券账与日志都不变
	RefundTaskQuota(ctx, task, "duplicate refund")
	assert.Equal(t, int64(0), getServiceCoupon(t, coupon.Id).AmountUsed)
	assert.Equal(t, int64(1), countLogs(t))
}

// TestRecalculate_CouponNegativeDelta 守护任务差额退还回券：
// 钱包不动，退款日志携带 coupon_id。
func TestRecalculate_CouponNegativeDelta(t *testing.T) {
	truncate(t)
	setupCouponServiceFixture(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 31, 31, 31
	const preConsumed, actualQuota int64 = 5000, 3000
	seedUser(t, userID, 0)
	seedToken(t, tokenID, userID, "sk-coupon-recalc", 8000)
	seedChannel(t, channelID)
	coupon := seedServiceCoupon(t, userID, 10000, preConsumed, "")

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceCoupon, 0)
	task.PrivateData.CouponId = coupon.Id
	require.NoError(t, model.DB.Create(task).Error)

	RecalculateTaskQuotaWithUsage(ctx, task, actualQuota, common.NewMessage("coupon over-charge"), 0, 0)

	assert.Equal(t, int64(actualQuota), getServiceCoupon(t, coupon.Id).AmountUsed)
	assert.Equal(t, int64(0), getUserQuota(t, userID), "wallet must not receive the delta refund")
	assert.Equal(t, 8000+(preConsumed-actualQuota), getTokenRemainQuota(t, tokenID))
	assert.Equal(t, actualQuota, task.Quota)

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeRefund, log.Type)
	assert.Equal(t, preConsumed-actualQuota, log.Quota)
	var other map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
	assert.Equal(t, float64(coupon.Id), other["coupon_id"])
}

// TestRecalculate_CouponPositiveDeltaSaturates 守护任务补扣超过券面额时
// 钳到面额（绝不回绕），且饱和标记写入日志 admin_info.quota_saturation 供审计。
func TestRecalculate_CouponPositiveDeltaSaturates(t *testing.T) {
	truncate(t)
	setupCouponServiceFixture(t)
	ctx := context.Background()

	const userID, tokenID, channelID = 32, 32, 32
	const preConsumed, actualQuota int64 = 4000, 8000
	seedUser(t, userID, 0)
	seedToken(t, tokenID, userID, "sk-coupon-saturate", 8000)
	seedChannel(t, channelID)
	coupon := seedServiceCoupon(t, userID, 5000, preConsumed, "")

	task := makeTask(userID, channelID, preConsumed, tokenID, BillingSourceCoupon, 0)
	task.PrivateData.CouponId = coupon.Id
	require.NoError(t, model.DB.Create(task).Error)

	RecalculateTaskQuotaWithUsage(ctx, task, actualQuota, common.NewMessage("coupon over-run"), 0, 0)

	after := getServiceCoupon(t, coupon.Id)
	assert.Equal(t, int64(5000), after.AmountUsed, "clamped to face value")
	assert.Equal(t, model.CouponStatusUsedUp, after.Status)
	assert.Equal(t, int64(0), getUserQuota(t, userID))

	log := getLastLog(t)
	require.NotNil(t, log)
	assert.Equal(t, model.LogTypeConsume, log.Type)
	assert.Equal(t, actualQuota-preConsumed, log.Quota)
	var other map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
	adminInfo, ok := other["admin_info"].(map[string]interface{})
	require.True(t, ok, "saturation audit must be nested under admin_info")
	assert.Contains(t, adminInfo, "quota_saturation")
}

// TestRefundTaskQuota_CouponMissingIdRestoresClaim 守护坏数据回归：
// 券计费任务缺失 CouponId 时退款失败必须归还认领（供重试），
// 不得误退钱包、不得写退款日志。
func TestRefundTaskQuota_CouponMissingIdRestoresClaim(t *testing.T) {
	truncate(t)
	setupCouponServiceFixture(t)
	ctx := context.Background()

	seedUser(t, 33, 500)
	task := makeTask(33, 0, 3000, 0, BillingSourceCoupon, 0)
	require.NoError(t, model.DB.Create(task).Error)

	RefundTaskQuota(ctx, task, "broken coupon task")

	assert.Equal(t, int64(500), getUserQuota(t, 33), "wallet untouched")
	assert.Equal(t, int64(0), countLogs(t))
	var reloaded model.Task
	require.NoError(t, model.DB.Where("task_id = ?", task.TaskID).First(&reloaded).Error)
	assert.Equal(t, int64(3000), reloaded.Quota, "claim restored for retry")
}
