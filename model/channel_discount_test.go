package model

import (
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedDiscountChannel 建渠道行（计数器抵扣的行锁载体）。
func seedDiscountChannel(t *testing.T, id int) {
	t.Helper()
	require.NoError(t, DB.Create(&Channel{Id: id, Name: "discount_channel", Key: "sk-test", Status: common.ChannelStatusEnabled}).Error)
}

// TestChannelDiscountFullPriceAt 锁定「未优惠时间」判定：闭区间、多窗口、
// 无窗口恒 false（窗口只影响应收因子，不影响余额）。
func TestChannelDiscountFullPriceAt(t *testing.T) {
	credit := ChannelDiscountCredit{Windows: []ChannelDiscountWindow{
		{StartAt: 1000, EndAt: 2000},
		{StartAt: 5000, EndAt: 6000},
	}}
	assert.True(t, credit.FullPriceAt(1000), "闭区间起点")
	assert.True(t, credit.FullPriceAt(2000), "闭区间终点")
	assert.True(t, credit.FullPriceAt(1500))
	assert.True(t, credit.FullPriceAt(5500), "第二窗口")
	assert.False(t, credit.FullPriceAt(999))
	assert.False(t, credit.FullPriceAt(2001))
	assert.False(t, credit.FullPriceAt(4999))
	assert.False(t, ChannelDiscountCredit{}.FullPriceAt(1500), "无窗口")
}

// TestResolveChannelDiscountCredits 锁定余额汇总口径：多记录金额累加、
// 删除墓碑跳过、脏区间只丢窗口保留金额、负金额跳过、余额不过期。
func TestResolveChannelDiscountCredits(t *testing.T) {
	records := []ChannelDiscountRecord{
		{Id: 1, ChannelId: 1, AmountQuota: 1000, StartAt: 100, EndAt: 200},
		{Id: 2, ChannelId: 1, AmountQuota: 500}, // 仅金额（无窗口），历史窗口已结束仍累加
		{Id: 3, ChannelId: 1, AmountQuota: 999}, // 将被墓碑删除
		{Id: 4, ChannelId: 1, AmountQuota: 300, StartAt: 500, EndAt: 400}, // 脏区间
		{Id: 5, ChannelId: 1, AmountQuota: -50},                            // 负金额跳过
		{Id: 6, ChannelId: 2, AmountQuota: 700},
	}
	tombstone, err := common.Marshal(map[string]any{"deleted": true})
	require.NoError(t, err)
	chains := map[int][]UpstreamAdjustmentRecord{
		3: {{TargetType: UpstreamAdjustTargetChannelDiscount, TargetId: 3, NewValue: string(tombstone)}},
	}
	credits := resolveChannelDiscountCredits(records, chains)
	assert.Equal(t, int64(1800), credits[1].TotalQuota, "1000+500+300，墓碑与负金额不参与")
	assert.Len(t, credits[1].Windows, 1, "脏区间不产生窗口")
	assert.Equal(t, ChannelDiscountWindow{StartAt: 100, EndAt: 200}, credits[1].Windows[0])
	assert.Equal(t, int64(700), credits[2].TotalQuota)

	// 剩余额度 = max(0, B − 累计应收)，余额不过期。
	assert.Equal(t, int64(800), credits[1].RemainingQuota(1000))
	assert.Equal(t, int64(0), credits[1].RemainingQuota(1800))
	assert.Equal(t, int64(0), credits[1].RemainingQuota(99999))
}

// TestApplyChannelCreditSequentialDeduction 锁定按序抵扣：边界行部分抵扣、
// 余额耗尽后实收=应收、计数器与抵扣额一致。
func TestApplyChannelCreditSequentialDeduction(t *testing.T) {
	truncateTables(t)
	seedDiscountChannel(t, 1)
	require.NoError(t, CreateChannelDiscountRecord(&ChannelDiscountRecord{ChannelId: 1, AmountQuota: 1000}))

	for _, receivable := range []int{400, 400, 400} {
		_, err := ApplyChannelCredit(1, receivable, nil)
		require.NoError(t, err)
	}
	// 手工核对：400 + 400 + 200 = 1000（第三行边界部分抵扣）
	status, err := GetChannelCreditStatus(1)
	require.NoError(t, err)
	assert.Equal(t, int64(1200), status.ReceivableTotal)
	assert.Equal(t, int64(1000), status.CreditUsedTotal)
	assert.Equal(t, int64(0), status.RemainingQuota)

	deducted, err := ApplyChannelCredit(1, 400, nil)
	require.NoError(t, err)
	assert.Equal(t, 0, deducted, "余额耗尽后不再抵扣")
}

// TestApplyChannelCreditBoundaryRow 单行跨边界：应收大于余额时只抵扣余额部分。
func TestApplyChannelCreditBoundaryRow(t *testing.T) {
	truncateTables(t)
	seedDiscountChannel(t, 1)
	require.NoError(t, CreateChannelDiscountRecord(&ChannelDiscountRecord{ChannelId: 1, AmountQuota: 300}))

	deducted, err := ApplyChannelCredit(1, 500, nil)
	require.NoError(t, err)
	assert.Equal(t, 300, deducted)
	status, err := GetChannelCreditStatus(1)
	require.NoError(t, err)
	assert.Equal(t, int64(500), status.ReceivableTotal)
	assert.Equal(t, int64(300), status.CreditUsedTotal)
}

// TestApplyChannelCreditRefundRestore 退款冲销精确回补：回补额钳制在已抵扣
// 累计内，且不小于本行负应收；无 restore 时不回补（保守）。
func TestApplyChannelCreditRefundRestore(t *testing.T) {
	truncateTables(t)
	seedDiscountChannel(t, 1)
	require.NoError(t, CreateChannelDiscountRecord(&ChannelDiscountRecord{ChannelId: 1, AmountQuota: 1000}))

	deducted, err := ApplyChannelCredit(1, 600, nil)
	require.NoError(t, err)
	require.Equal(t, 600, deducted)

	restore := -400
	deducted, err = ApplyChannelCredit(1, -600, &restore)
	require.NoError(t, err)
	assert.Equal(t, -400, deducted, "按原行抵扣精确回补")
	status, err := GetChannelCreditStatus(1)
	require.NoError(t, err)
	assert.Equal(t, int64(0), status.ReceivableTotal)
	assert.Equal(t, int64(200), status.CreditUsedTotal)

	// 回补超过已抵扣累计：钳制到累计值；且回补不得超过本行负应收口径。
	restore = -9999
	deducted, err = ApplyChannelCredit(1, -100, &restore)
	require.NoError(t, err)
	assert.Equal(t, -100, deducted, "回补以本行负应收为上限")
	status, err = GetChannelCreditStatus(1)
	require.NoError(t, err)
	assert.Equal(t, int64(100), status.CreditUsedTotal)

	// 无 restore：负应收只冲累计应收，不回补抵扣。
	_, err = ApplyChannelCredit(1, 600, nil)
	require.NoError(t, err)
	deducted, err = ApplyChannelCredit(1, -600, nil)
	require.NoError(t, err)
	assert.Equal(t, 0, deducted)
}

// TestApplyChannelCreditConcurrent 并发抵扣不超扣不重复扣：B=500，
// 20 路并发各应收 100，总抵扣恰为 500，计数器一致。
func TestApplyChannelCreditConcurrent(t *testing.T) {
	truncateTables(t)
	seedDiscountChannel(t, 1)
	require.NoError(t, CreateChannelDiscountRecord(&ChannelDiscountRecord{ChannelId: 1, AmountQuota: 500}))

	var wg sync.WaitGroup
	deductedCh := make(chan int, 20)
	errCh := make(chan error, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			deducted, err := ApplyChannelCredit(1, 100, nil)
			if err != nil {
				errCh <- err
				return
			}
			deductedCh <- deducted
		}()
	}
	wg.Wait()
	close(deductedCh)
	close(errCh)
	for err := range errCh {
		require.NoError(t, err)
	}
	total := 0
	for deducted := range deductedCh {
		total += deducted
	}
	assert.Equal(t, 500, total, "并发下总抵扣恰为余额 B")
	status, err := GetChannelCreditStatus(1)
	require.NoError(t, err)
	assert.Equal(t, int64(2000), status.ReceivableTotal)
	assert.Equal(t, int64(500), status.CreditUsedTotal)
	assert.Equal(t, int64(0), status.RemainingQuota)
}

// TestFinalizeChannelCreditReset 重算收尾：计数器重置为按序重建值 + tail 合计。
func TestFinalizeChannelCreditReset(t *testing.T) {
	truncateTables(t)
	seedDiscountChannel(t, 1)
	_, err := ApplyChannelCredit(1, 999, nil)
	require.NoError(t, err)

	require.NoError(t, FinalizeChannelCreditReset(1, 2000, 1000, func() (int64, int64, error) {
		return 300, 200, nil
	}))
	status, err := GetChannelCreditStatus(1)
	require.NoError(t, err)
	assert.Equal(t, int64(2300), status.ReceivableTotal)
	assert.Equal(t, int64(1200), status.CreditUsedTotal)
}

// TestMigrateChannelDiscountRecords 锁定迁移映射与幂等：渠道级补录直接映射
// （窗口+金额、生效值叠加调整链）、渠道级测试计划额度上限→金额/有效期→窗口、
// 按模型记录与删除墓碑不映射、重复执行不重复写入。
func TestMigrateChannelDiscountRecords(t *testing.T) {
	truncateTables(t)

	// 渠道级补录：窗口 + 金额，调整链把金额修正为 800。
	retro := &UpstreamGraduationRecord{
		ChannelId: 46, ModelName: "", Trigger: UpstreamGraduationTriggerRetro,
		CreditQuota: 500, EffectiveAt: 1000, CreditEndAt: 2000,
		OperatorId: 9, OperatorName: "op", CreatedAt: 900,
	}
	require.NoError(t, DB.Create(retro).Error)
	adjustNew, err := common.Marshal(map[string]any{"credit_quota": 800})
	require.NoError(t, err)
	require.NoError(t, CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId: 46, TargetType: UpstreamAdjustTargetGraduation, TargetId: retro.Id,
		OldValue: `{"credit_quota":500}`, NewValue: string(adjustNew), Reason: "修正",
	}))

	// 按模型补录：不映射。
	require.NoError(t, DB.Create(&UpstreamGraduationRecord{
		ChannelId: 46, ModelName: "gpt-x", Trigger: UpstreamGraduationTriggerRetro,
		CreditQuota: 100, EffectiveAt: 1000, CreditEndAt: 2000, CreatedAt: 900,
	}).Error)

	// 已删除补录（墓碑）：不映射。
	deletedRetro := &UpstreamGraduationRecord{
		ChannelId: 46, ModelName: "", Trigger: UpstreamGraduationTriggerRetro,
		CreditQuota: 100, EffectiveAt: 1000, CreditEndAt: 2000, CreatedAt: 900,
	}
	require.NoError(t, DB.Create(deletedRetro).Error)
	tombstone, err := common.Marshal(map[string]any{"deleted": true})
	require.NoError(t, err)
	require.NoError(t, CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId: 46, TargetType: UpstreamAdjustTargetGraduation, TargetId: deletedRetro.Id,
		OldValue: `{}`, NewValue: string(tombstone), Reason: "删除",
	}))

	// 渠道级测试计划：到期型，额度上限 3000，有效期 [created, expire]。
	require.NoError(t, DB.Create(&UpstreamTrialPlan{
		ChannelId: 46, ModelName: "", EndCondition: UpstreamTrialEndExpire,
		ExpireAt: 5000, QuotaLimit: 3000, QuotaUsed: 1234, Status: UpstreamTrialPlanGraduated,
		CreatedAt: 4000,
	}).Error)
	// 按模型测试计划：不映射。
	require.NoError(t, DB.Create(&UpstreamTrialPlan{
		ChannelId: 46, ModelName: "gpt-x", EndCondition: UpstreamTrialEndExpire,
		ExpireAt: 5000, QuotaLimit: 999, CreatedAt: 4000,
	}).Error)

	require.NoError(t, migrateChannelDiscountRecords())
	require.NoError(t, migrateChannelDiscountRecords(), "幂等：重复执行不重复写入")

	records, err := ListChannelDiscountRecords(46)
	require.NoError(t, err)
	require.Len(t, records, 2)
	byLegacy := make(map[string]ChannelDiscountRecord)
	for _, record := range records {
		byLegacy[record.LegacyType] = record
	}
	migratedRetro := byLegacy[ChannelDiscountLegacyRetro]
	assert.Equal(t, retro.Id, migratedRetro.LegacyId)
	assert.Equal(t, int64(1000), migratedRetro.StartAt)
	assert.Equal(t, int64(2000), migratedRetro.EndAt)
	assert.Equal(t, int64(800), migratedRetro.AmountQuota, "取调整链生效值")
	assert.Equal(t, "op", migratedRetro.OperatorName)

	migratedTrial := byLegacy[ChannelDiscountLegacyTrial]
	assert.Equal(t, int64(3000), migratedTrial.AmountQuota, "额度上限→优惠金额，已用额度不结转")
	assert.Equal(t, int64(4000), migratedTrial.StartAt)
	assert.Equal(t, int64(5000), migratedTrial.EndAt)

	// 旧表数据保留不物理删除。
	var retroCount, planCount int64
	require.NoError(t, DB.Model(&UpstreamGraduationRecord{}).Count(&retroCount).Error)
	require.NoError(t, DB.Model(&UpstreamTrialPlan{}).Count(&planCount).Error)
	assert.Equal(t, int64(3), retroCount)
	assert.Equal(t, int64(2), planCount)
}