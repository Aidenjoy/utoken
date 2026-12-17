package model

import (
	"fmt"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedCoupon(t *testing.T, userId int, total, used int64, models string, status string, expiresAt int64) *Coupon {
	t.Helper()
	coupon := &Coupon{
		UserId:      userId,
		AmountTotal: total,
		AmountUsed:  used,
		Models:      models,
		Status:      status,
		ExpiresAt:   expiresAt,
	}
	require.NoError(t, DB.Create(coupon).Error)
	return coupon
}

func getCoupon(t *testing.T, id int) *Coupon {
	t.Helper()
	coupon, err := GetCouponById(id)
	require.NoError(t, err)
	return coupon
}

func countCouponRecords(t *testing.T) int64 {
	t.Helper()
	var count int64
	require.NoError(t, DB.Model(&CouponPreConsumeRecord{}).Count(&count).Error)
	return count
}

// TestPreConsumeCouponWholeAmountRule 守护整笔判定：单张券剩余余额不足即跳过，
// 绝不把多张券拆分凑单；全部不足时返回 ErrCouponNotApplicable 供上层无感回退。
func TestPreConsumeCouponWholeAmountRule(t *testing.T) {
	truncateTables(t)
	now := common.GetTimestamp()
	early := seedCoupon(t, 1, 100, 50, "", CouponStatusActive, now+600) // 剩 50，先到期
	late := seedCoupon(t, 1, 100, 20, "", CouponStatusActive, now+3600) // 剩 80

	// 两券合计 130 >= 100，但单张都不够：不拆分，整体不适用，账目不动
	_, err := PreConsumeCoupon("req-whole-100", 1, "m", 100)
	require.ErrorIs(t, err, ErrCouponNotApplicable)
	assert.Equal(t, int64(50), getCoupon(t, early.Id).AmountUsed)
	assert.Equal(t, int64(20), getCoupon(t, late.Id).AmountUsed)
	assert.Equal(t, int64(0), countCouponRecords(t))

	// 80：早券不够跳过，晚券整笔覆盖，用尽迁移 used_up
	res, err := PreConsumeCoupon("req-whole-80", 1, "m", 80)
	require.NoError(t, err)
	assert.Equal(t, late.Id, res.CouponId)
	assert.Equal(t, int64(50), getCoupon(t, early.Id).AmountUsed)
	lateAfter := getCoupon(t, late.Id)
	assert.Equal(t, int64(100), lateAfter.AmountUsed)
	assert.Equal(t, CouponStatusUsedUp, lateAfter.Status)

	// 50：早券整笔够用，到期早的优先
	res, err = PreConsumeCoupon("req-whole-50", 1, "m", 50)
	require.NoError(t, err)
	assert.Equal(t, early.Id, res.CouponId)
	assert.Equal(t, int64(100), getCoupon(t, early.Id).AmountUsed)
}

// TestPreConsumeCouponModelScope 锁定模型精确匹配契约：空列表=全部模型，
// 非空列表按请求模型名全等匹配（前缀/大小写不算），损坏的 JSON 永不匹配。
func TestPreConsumeCouponModelScope(t *testing.T) {
	tests := []struct {
		name           string
		models         string
		requestModel   string
		wantApplicable bool
	}{
		{"empty scope matches all", "", "any-model", true},
		{"exact match", `["gpt-a","gpt-b"]`, "gpt-b", true},
		{"prefix is not a match", `["gpt-a"]`, "gpt-a-mini", false},
		{"match is case sensitive", `["gpt-a"]`, "GPT-A", false},
		{"corrupted scope never matches", `{bad json`, "gpt-a", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			truncateTables(t)
			coupon := seedCoupon(t, 1, 100, 0, tt.models, CouponStatusActive, common.GetTimestamp()+3600)
			res, err := PreConsumeCoupon("req-scope", 1, tt.requestModel, 10)
			if tt.wantApplicable {
				require.NoError(t, err)
				assert.Equal(t, coupon.Id, res.CouponId)
				assert.Equal(t, int64(10), getCoupon(t, coupon.Id).AmountUsed)
			} else {
				require.ErrorIs(t, err, ErrCouponNotApplicable)
				assert.Equal(t, int64(0), getCoupon(t, coupon.Id).AmountUsed)
			}
		})
	}
}

// TestPreConsumeCouponOrderingAndIdempotency 守护候选排序（expires_at asc, id asc）、
// request_id 预扣幂等、退款只退一次，以及已退款 requestId 不得再次预扣。
func TestPreConsumeCouponOrderingAndIdempotency(t *testing.T) {
	truncateTables(t)
	now := common.GetTimestamp()
	first := seedCoupon(t, 1, 10, 0, "", CouponStatusActive, now+600)
	sameExpiry := seedCoupon(t, 1, 100, 0, "", CouponStatusActive, now+600)
	later := seedCoupon(t, 1, 100, 0, "", CouponStatusActive, now+3600)

	res, err := PreConsumeCoupon("req-order-1", 1, "m", 10)
	require.NoError(t, err)
	assert.Equal(t, first.Id, res.CouponId, "earliest expiry wins")
	assert.Equal(t, CouponStatusUsedUp, getCoupon(t, first.Id).Status)

	// first 已用尽：同到期时间按 id asc 选中 sameExpiry，而不是更晚到期的 later
	res, err = PreConsumeCoupon("req-order-2", 1, "m", 10)
	require.NoError(t, err)
	assert.Equal(t, sameExpiry.Id, res.CouponId, "same expiry breaks ties by id asc")
	assert.Equal(t, int64(0), getCoupon(t, later.Id).AmountUsed)

	// 同 requestId 重复预扣：返回原结果，不重复扣费、不新增记录
	repeat, err := PreConsumeCoupon("req-order-1", 1, "m", 10)
	require.NoError(t, err)
	assert.Equal(t, first.Id, repeat.CouponId)
	assert.Equal(t, int64(10), repeat.PreConsumed)
	assert.Equal(t, int64(10), getCoupon(t, first.Id).AmountUsed)
	assert.Equal(t, int64(2), countCouponRecords(t))

	// 退款幂等：双调用只退一次
	require.NoError(t, RefundCouponPreConsume("req-order-1"))
	assert.Equal(t, int64(0), getCoupon(t, first.Id).AmountUsed)
	require.NoError(t, RefundCouponPreConsume("req-order-1"))
	assert.Equal(t, int64(0), getCoupon(t, first.Id).AmountUsed)

	var record CouponPreConsumeRecord
	require.NoError(t, DB.Where("request_id = ?", "req-order-1").First(&record).Error)
	assert.Equal(t, "refunded", record.Status)

	// 已退款的 requestId 再预扣必须失败，防止退款后重放
	_, err = PreConsumeCoupon("req-order-1", 1, "m", 10)
	require.Error(t, err)
	assert.Equal(t, int64(0), getCoupon(t, first.Id).AmountUsed)
}

// TestSettleCouponDeltaClampAndLedger 守护结算安全不变量：负差额钳 0、正差额钳面额，
// 两者都返回饱和标记供审计；record.post_delta 只累计实际生效差额；空 requestId 不写账本。
func TestSettleCouponDeltaClampAndLedger(t *testing.T) {
	truncateTables(t)
	coupon := seedCoupon(t, 1, 100, 0, "", CouponStatusActive, common.GetTimestamp()+3600)
	_, err := PreConsumeCoupon("req-settle", 1, "m", 60)
	require.NoError(t, err)

	// 负差额超过已用：钳 0 + underflow 审计，账本记实际生效的 -60
	clamp, err := SettleCouponDelta(coupon.Id, "req-settle", -100)
	require.NoError(t, err)
	require.NotNil(t, clamp)
	assert.Equal(t, common.QuotaClampUnderflow, clamp.Kind)
	assert.Equal(t, int64(0), getCoupon(t, coupon.Id).AmountUsed)
	var record CouponPreConsumeRecord
	require.NoError(t, DB.Where("request_id = ?", "req-settle").First(&record).Error)
	assert.Equal(t, int64(-60), record.PostDelta)

	// 正差额超过面额：钳面额 + overflow 审计，用尽迁移 used_up
	clamp, err = SettleCouponDelta(coupon.Id, "req-settle", 500)
	require.NoError(t, err)
	require.NotNil(t, clamp)
	assert.Equal(t, common.QuotaClampOverflow, clamp.Kind)
	after := getCoupon(t, coupon.Id)
	assert.Equal(t, int64(100), after.AmountUsed)
	assert.Equal(t, CouponStatusUsedUp, after.Status)
	require.NoError(t, DB.Where("request_id = ?", "req-settle").First(&record).Error)
	assert.Equal(t, int64(40), record.PostDelta, "-60 + 100 applied")

	// 空 requestId（任务差额路径）不触碰请求账本；used_up 退回后复活 active
	clamp, err = SettleCouponDelta(coupon.Id, "", -100)
	require.NoError(t, err)
	assert.Nil(t, clamp)
	after = getCoupon(t, coupon.Id)
	assert.Equal(t, int64(0), after.AmountUsed)
	assert.Equal(t, CouponStatusActive, after.Status)
	require.NoError(t, DB.Where("request_id = ?", "req-settle").First(&record).Error)
	assert.Equal(t, int64(40), record.PostDelta)

	// delta 0 是 no-op
	clamp, err = SettleCouponDelta(coupon.Id, "req-settle", 0)
	require.NoError(t, err)
	assert.Nil(t, clamp)
}

// TestCouponRefundRevivalRules 守护状态机：used_up 退款后未过期回置 active，
// expired/revoked 退款只平账、永不复活。
func TestCouponRefundRevivalRules(t *testing.T) {
	truncateTables(t)
	now := common.GetTimestamp()
	tests := []struct {
		name       string
		status     string
		expiresAt  int64
		wantStatus string
	}{
		{"used_up unexpired revives", CouponStatusUsedUp, now + 3600, CouponStatusActive},
		{"used_up past expiry stays used_up", CouponStatusUsedUp, now - 10, CouponStatusUsedUp},
		{"expired never revives", CouponStatusExpired, now + 3600, CouponStatusExpired},
		{"revoked never revives", CouponStatusRevoked, now + 3600, CouponStatusRevoked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			truncateTables(t)
			coupon := seedCoupon(t, 1, 100, 100, "", tt.status, tt.expiresAt)
			record := &CouponPreConsumeRecord{
				RequestId:   "req-revival",
				UserId:      1,
				CouponId:    coupon.Id,
				PreConsumed: 100,
				Status:      "consumed",
			}
			require.NoError(t, DB.Create(record).Error)

			require.NoError(t, RefundCouponPreConsume("req-revival"))
			after := getCoupon(t, coupon.Id)
			assert.Equal(t, int64(0), after.AmountUsed)
			assert.Equal(t, tt.wantStatus, after.Status)
		})
	}
}

// TestReserveCouponDeltaStrictBound 守护追加预扣的严格上界：仅活跃且未过期券、
// 剩余余额足够才允许，超限直接失败且账目不动（绝不回绕）。
func TestReserveCouponDeltaStrictBound(t *testing.T) {
	truncateTables(t)
	now := common.GetTimestamp()
	coupon := seedCoupon(t, 1, 100, 90, "", CouponStatusActive, now+3600)

	require.Error(t, ReserveCouponDelta(coupon.Id, 20), "remaining 10 cannot cover 20")
	assert.Equal(t, int64(90), getCoupon(t, coupon.Id).AmountUsed)

	require.NoError(t, ReserveCouponDelta(coupon.Id, 10))
	after := getCoupon(t, coupon.Id)
	assert.Equal(t, int64(100), after.AmountUsed)
	assert.Equal(t, CouponStatusUsedUp, after.Status)

	require.Error(t, ReserveCouponDelta(coupon.Id, 1), "used_up is not active")

	expired := seedCoupon(t, 1, 100, 0, "", CouponStatusActive, now-10)
	require.Error(t, ReserveCouponDelta(expired.Id, 1), "past expiry is not active")
	assert.Equal(t, int64(0), getCoupon(t, expired.Id).AmountUsed)

	require.Error(t, ReserveCouponDelta(coupon.Id, 0))
}

// TestPreConsumeCouponConcurrentTotalBounded 守护并发预扣不变量：
// 面额 100、每笔 30，8 个并发请求最多 3 笔成功，总扣绝不超过面额。
func TestPreConsumeCouponConcurrentTotalBounded(t *testing.T) {
	truncateTables(t)
	coupon := seedCoupon(t, 1, 100, 0, "", CouponStatusActive, common.GetTimestamp()+3600)

	const workers = 8
	var wg sync.WaitGroup
	var mu sync.Mutex
	success := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := PreConsumeCoupon(fmt.Sprintf("req-conc-%d", i), 1, "m", 30)
			if err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			} else {
				assert.ErrorIs(t, err, ErrCouponNotApplicable)
			}
		}(i)
	}
	wg.Wait()

	assert.Equal(t, 3, success)
	assert.Equal(t, int64(90), getCoupon(t, coupon.Id).AmountUsed)
	assert.Equal(t, int64(3), countCouponRecords(t))
}

// TestCouponSettleAndRefundAfterExpiry 守护过期边界：过期前预扣成功的请求，
// 过期后仍可正常结算与退款（账要平），但券状态保持 expired 不复活。
func TestCouponSettleAndRefundAfterExpiry(t *testing.T) {
	truncateTables(t)
	now := common.GetTimestamp()
	coupon := seedCoupon(t, 1, 100, 0, "", CouponStatusActive, now+3600)
	_, err := PreConsumeCoupon("req-expiry", 1, "m", 60)
	require.NoError(t, err)

	// 模拟到期 ticker 把券置为 expired
	require.NoError(t, DB.Model(&Coupon{}).Where("id = ?", coupon.Id).
		Updates(map[string]interface{}{"status": CouponStatusExpired, "expires_at": now - 1}).Error)

	clamp, err := SettleCouponDelta(coupon.Id, "req-expiry", -20)
	require.NoError(t, err)
	assert.Nil(t, clamp)
	after := getCoupon(t, coupon.Id)
	assert.Equal(t, int64(40), after.AmountUsed)
	assert.Equal(t, CouponStatusExpired, after.Status)

	require.NoError(t, RefundCouponPreConsume("req-expiry"))
	after = getCoupon(t, coupon.Id)
	assert.Equal(t, int64(0), after.AmountUsed)
	assert.Equal(t, CouponStatusExpired, after.Status)
}

// TestExpireDueCoupons 守护到期批量作废：只处理 active 且已到期的券，
// 未到期/已作废/已用尽的券不动，重复执行幂等。
func TestExpireDueCoupons(t *testing.T) {
	truncateTables(t)
	now := common.GetTimestamp()
	due := seedCoupon(t, 1, 100, 0, "", CouponStatusActive, now-10)
	future := seedCoupon(t, 1, 100, 0, "", CouponStatusActive, now+3600)
	revoked := seedCoupon(t, 1, 100, 0, "", CouponStatusRevoked, now-10)
	usedUp := seedCoupon(t, 1, 100, 100, "", CouponStatusUsedUp, now-10)

	n, err := ExpireDueCoupons(10)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.Equal(t, CouponStatusExpired, getCoupon(t, due.Id).Status)
	assert.Equal(t, CouponStatusActive, getCoupon(t, future.Id).Status)
	assert.Equal(t, CouponStatusRevoked, getCoupon(t, revoked.Id).Status)
	assert.Equal(t, CouponStatusUsedUp, getCoupon(t, usedUp.Id).Status)

	n, err = ExpireDueCoupons(10)
	require.NoError(t, err)
	assert.Equal(t, 0, n, "second run is a no-op")
}
