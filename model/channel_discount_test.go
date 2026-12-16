package model

import (
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/shopspring/decimal"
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

// TestResolveChannelDiscountCredits 锁定余额汇总口径：金额带符号求和
// （正=充值，负=作废/扣回）、删除墓碑跳过、脏区间不产生窗口、余额下限 0、
// 余额不过期。
func TestResolveChannelDiscountCredits(t *testing.T) {
	records := []ChannelDiscountRecord{
		{Id: 1, ChannelId: 1, AmountQuota: 1000},
		{Id: 2, ChannelId: 1, AmountQuota: 500}, // 历史充值仍累加（余额不过期）
		{Id: 3, ChannelId: 1, AmountQuota: 999}, // 将被墓碑删除
		{Id: 4, ChannelId: 1, StartAt: 100, EndAt: 200},
		{Id: 5, ChannelId: 1, AmountQuota: -300},        // 作废/扣回只减少余额
		{Id: 6, ChannelId: 1, StartAt: 500, EndAt: 400}, // 脏区间
		{Id: 7, ChannelId: 2, AmountQuota: 700},
		{Id: 8, ChannelId: 2, AmountQuota: -1000}, // 负超正：余额下限 0
		{Id: 9, ChannelId: 3, AmountQuota: -50},   // 全负：余额下限 0
	}
	tombstone, err := common.Marshal(map[string]any{"deleted": true})
	require.NoError(t, err)
	chains := map[int][]UpstreamAdjustmentRecord{
		3: {{TargetType: UpstreamAdjustTargetChannelDiscount, TargetId: 3, NewValue: string(tombstone)}},
	}
	credits := resolveChannelDiscountCredits(records, chains)
	assert.Equal(t, int64(1200), credits[1].TotalQuota, "1000+500-300，墓碑不参与")
	assert.Len(t, credits[1].Windows, 1, "脏区间不产生窗口")
	assert.Equal(t, ChannelDiscountWindow{StartAt: 100, EndAt: 200}, credits[1].Windows[0])
	assert.Equal(t, int64(0), credits[2].TotalQuota, "700-1000 下限取 0，不产生负余额")
	assert.Equal(t, int64(0), credits[3].TotalQuota, "全负余额下限 0")

	// 剩余额度 = max(0, B − 累计应收)，余额不过期。
	assert.Equal(t, int64(200), credits[1].RemainingQuota(1000))
	assert.Equal(t, int64(0), credits[1].RemainingQuota(1200))
	assert.Equal(t, int64(0), credits[1].RemainingQuota(99999))
	assert.Equal(t, int64(0), credits[2].RemainingQuota(0), "负超正渠道无可抵扣余额")
}

// TestApplyChannelCreditSequentialDeduction 锁定按序抵扣：边界行部分抵扣、
// 余额耗尽后实收=应收、计数器与抵扣额一致。
func TestApplyChannelCreditSequentialDeduction(t *testing.T) {
	truncateTables(t)
	seedDiscountChannel(t, 1)
	require.NoError(t, CreateChannelDiscountRecord(&ChannelDiscountRecord{ChannelId: 1, AmountQuota: 1000}))

	for _, receivable := range []int64{400, 400, 400} {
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
	assert.Equal(t, int64(0), deducted, "余额耗尽后不再抵扣")
}

// TestApplyChannelCreditBoundaryRow 单行跨边界：应收大于余额时只抵扣余额部分。
func TestApplyChannelCreditBoundaryRow(t *testing.T) {
	truncateTables(t)
	seedDiscountChannel(t, 1)
	require.NoError(t, CreateChannelDiscountRecord(&ChannelDiscountRecord{ChannelId: 1, AmountQuota: 300}))

	deducted, err := ApplyChannelCredit(1, 500, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(300), deducted)
	status, err := GetChannelCreditStatus(1)
	require.NoError(t, err)
	assert.Equal(t, int64(500), status.ReceivableTotal)
	assert.Equal(t, int64(300), status.CreditUsedTotal)
}

// TestApplyChannelCreditSignedBalance 带符号余额按序抵扣：B=1000-400=600，
// 跨边界行部分抵扣；负数只减少可用余额，实收不为负、不超过应收。
func TestApplyChannelCreditSignedBalance(t *testing.T) {
	truncateTables(t)
	seedDiscountChannel(t, 1)
	require.NoError(t, CreateChannelDiscountRecord(&ChannelDiscountRecord{ChannelId: 1, AmountQuota: 1000}))
	require.NoError(t, CreateChannelDiscountRecord(&ChannelDiscountRecord{ChannelId: 1, AmountQuota: -400}))

	deducted, err := ApplyChannelCredit(1, 400, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(400), deducted)
	deducted, err = ApplyChannelCredit(1, 400, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(200), deducted, "边界行只抵扣剩余余额 600-400=200")
	status, err := GetChannelCreditStatus(1)
	require.NoError(t, err)
	assert.Equal(t, int64(600), status.TotalQuota, "B = 1000 - 400")
	assert.Equal(t, int64(800), status.ReceivableTotal)
	assert.Equal(t, int64(600), status.CreditUsedTotal)
	assert.Equal(t, int64(0), status.RemainingQuota)

	// 全负余额渠道：不抵扣，实收 = 应收（不为负、不超应收）。
	seedDiscountChannel(t, 2)
	require.NoError(t, CreateChannelDiscountRecord(&ChannelDiscountRecord{ChannelId: 2, AmountQuota: -100}))
	deducted, err = ApplyChannelCredit(2, 500, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(0), deducted)
	status, err = GetChannelCreditStatus(2)
	require.NoError(t, err)
	assert.Equal(t, int64(0), status.TotalQuota)
	assert.Equal(t, int64(0), status.CreditUsedTotal)
}

// TestApplyChannelCreditRefundRestore 退款冲销精确回补：回补额钳制在已抵扣
// 累计内，且不小于本行负应收；无 restore 时不回补（保守）。
func TestApplyChannelCreditRefundRestore(t *testing.T) {
	truncateTables(t)
	seedDiscountChannel(t, 1)
	require.NoError(t, CreateChannelDiscountRecord(&ChannelDiscountRecord{ChannelId: 1, AmountQuota: 1000}))

	deducted, err := ApplyChannelCredit(1, 600, nil)
	require.NoError(t, err)
	require.Equal(t, int64(600), deducted)

	restore := int64(-400)
	deducted, err = ApplyChannelCredit(1, -600, &restore)
	require.NoError(t, err)
	assert.Equal(t, int64(-400), deducted, "按原行抵扣精确回补")
	status, err := GetChannelCreditStatus(1)
	require.NoError(t, err)
	assert.Equal(t, int64(0), status.ReceivableTotal)
	assert.Equal(t, int64(200), status.CreditUsedTotal)

	// 回补超过已抵扣累计：钳制到累计值；且回补不得超过本行负应收口径。
	restore = int64(-9999)
	deducted, err = ApplyChannelCredit(1, -100, &restore)
	require.NoError(t, err)
	assert.Equal(t, int64(-100), deducted, "回补以本行负应收为上限")
	status, err = GetChannelCreditStatus(1)
	require.NoError(t, err)
	assert.Equal(t, int64(100), status.CreditUsedTotal)

	// 无 restore：负应收只冲累计应收，不回补抵扣。
	_, err = ApplyChannelCredit(1, 600, nil)
	require.NoError(t, err)
	deducted, err = ApplyChannelCredit(1, -600, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(0), deducted)
}

// TestApplyChannelCreditConcurrent 并发抵扣不超扣不重复扣：B=500，
// 20 路并发各应收 100，总抵扣恰为 500，计数器一致。
func TestApplyChannelCreditConcurrent(t *testing.T) {
	truncateTables(t)
	seedDiscountChannel(t, 1)
	require.NoError(t, CreateChannelDiscountRecord(&ChannelDiscountRecord{ChannelId: 1, AmountQuota: 500}))

	var wg sync.WaitGroup
	deductedCh := make(chan int64, 20)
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
	var total int64
	for deducted := range deductedCh {
		total += deducted
	}
	assert.Equal(t, int64(500), total, "并发下总抵扣恰为余额 B")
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

// TestMigrateChannelDiscountRecords 锁定 v2 拆分迁移与幂等：渠道级补录
// 拆成 窗口+金额 两条（生效值叠加调整链）、渠道级测试计划拆成 有效期+额度
// 两条、返利映射为一条金额记录（取链上最新生效值）、按模型记录与删除墓碑
// 不映射、重复执行不重复写入、旧表数据保留。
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

	// 返利：原始记录金额 600，调整链修正为 700 → 一条金额记录（旧窗口不参与）。
	rebateValue, err := common.Marshal(map[string]any{"amount_quota": 600, "start_at": 100, "end_at": 200})
	require.NoError(t, err)
	rebate := &UpstreamAdjustmentRecord{
		ChannelId: 46, TargetType: UpstreamAdjustTargetRebate, TargetId: 0,
		NewValue: string(rebateValue), Reason: "上游返利", OperatorId: 9, OperatorName: "op",
	}
	require.NoError(t, DB.Create(rebate).Error)
	rebateAdjust, err := common.Marshal(map[string]any{"amount_quota": 700, "start_at": 100, "end_at": 200})
	require.NoError(t, err)
	require.NoError(t, CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId: 46, TargetType: UpstreamAdjustTargetRebate, TargetId: rebate.Id,
		OldValue: string(rebateValue), NewValue: string(rebateAdjust), Reason: "修正返利",
	}))
	// 金额为 0 的返利：无可映射内容。
	zeroRebate, err := common.Marshal(map[string]any{"amount_quota": 0})
	require.NoError(t, err)
	require.NoError(t, DB.Create(&UpstreamAdjustmentRecord{
		ChannelId: 46, TargetType: UpstreamAdjustTargetRebate, TargetId: 0,
		NewValue: string(zeroRebate), Reason: "空返利",
	}).Error)

	require.NoError(t, migrateChannelDiscountRecords())
	require.NoError(t, migrateChannelDiscountRecords(), "幂等：重复执行不重复写入")

	records, err := ListChannelDiscountRecords(46)
	require.NoError(t, err)
	require.Len(t, records, 5, "补录 2 条 + 测试计划 2 条 + 返利 1 条")
	byLegacy := make(map[string]ChannelDiscountRecord)
	for _, record := range records {
		byLegacy[record.LegacyType] = record
	}
	retroWindow := byLegacy[ChannelDiscountLegacyRetroWindow]
	assert.Equal(t, retro.Id, retroWindow.LegacyId)
	assert.Equal(t, int64(1000), retroWindow.StartAt)
	assert.Equal(t, int64(2000), retroWindow.EndAt)
	assert.Equal(t, int64(0), retroWindow.AmountQuota, "时间记录不携带金额")
	assert.Equal(t, "op", retroWindow.OperatorName)
	retroAmount := byLegacy[ChannelDiscountLegacyRetroAmount]
	assert.Equal(t, retro.Id, retroAmount.LegacyId)
	assert.Equal(t, int64(800), retroAmount.AmountQuota, "取调整链生效值")
	assert.Equal(t, int64(0), retroAmount.StartAt, "金额记录不携带时间")
	assert.Equal(t, int64(0), retroAmount.EndAt)

	trialWindow := byLegacy[ChannelDiscountLegacyTrialWindow]
	assert.Equal(t, int64(4000), trialWindow.StartAt)
	assert.Equal(t, int64(5000), trialWindow.EndAt)
	assert.Equal(t, int64(0), trialWindow.AmountQuota)
	trialAmount := byLegacy[ChannelDiscountLegacyTrialAmount]
	assert.Equal(t, int64(3000), trialAmount.AmountQuota, "额度上限→优惠金额，已用额度不结转")
	assert.Equal(t, int64(0), trialAmount.StartAt)

	rebateAmount := byLegacy[ChannelDiscountLegacyRebateAmount]
	assert.Equal(t, rebate.Id, rebateAmount.LegacyId)
	assert.Equal(t, int64(700), rebateAmount.AmountQuota, "返利取链上最新生效金额")
	assert.Equal(t, int64(0), rebateAmount.StartAt, "返利旧窗口不参与新口径")

	// 拆分后口径生效：余额 = 800+3000+700，窗口两条。
	credit := GetChannelDiscountCredit(46)
	assert.Equal(t, int64(4500), credit.TotalQuota)
	assert.Len(t, credit.Windows, 2)
	assert.True(t, credit.FullPriceAt(1500))
	assert.True(t, credit.FullPriceAt(4500))

	// 旧表数据保留不物理删除。
	var retroCount, planCount int64
	require.NoError(t, DB.Model(&UpstreamGraduationRecord{}).Count(&retroCount).Error)
	require.NoError(t, DB.Model(&UpstreamTrialPlan{}).Count(&planCount).Error)
	assert.Equal(t, int64(3), retroCount)
	assert.Equal(t, int64(2), planCount)
}

// TestMigrateChannelDiscountRecordCount 逐条平铺不合并：3 个时间来源 +
// 2 个金额来源 = 恰好 5 条互斥记录（添加几次就是几条）。
func TestMigrateChannelDiscountRecordCount(t *testing.T) {
	truncateTables(t)
	// 补录 A：仅窗口（金额 0）。
	require.NoError(t, DB.Create(&UpstreamGraduationRecord{
		ChannelId: 7, Trigger: UpstreamGraduationTriggerRetro,
		EffectiveAt: 1000, CreditEndAt: 2000, CreatedAt: 900,
	}).Error)
	// 补录 B：窗口 + 金额 → 拆 2 条。
	require.NoError(t, DB.Create(&UpstreamGraduationRecord{
		ChannelId: 7, Trigger: UpstreamGraduationTriggerRetro,
		CreditQuota: 200, EffectiveAt: 3000, CreditEndAt: 4000, CreatedAt: 2900,
	}).Error)
	// 测试计划：仅有效期（额度 0）。
	require.NoError(t, DB.Create(&UpstreamTrialPlan{
		ChannelId: 7, EndCondition: UpstreamTrialEndExpire, ExpireAt: 6000, CreatedAt: 5000,
	}).Error)
	// 返利：仅金额。
	rebateValue, err := common.Marshal(map[string]any{"amount_quota": 300})
	require.NoError(t, err)
	require.NoError(t, DB.Create(&UpstreamAdjustmentRecord{
		ChannelId: 7, TargetType: UpstreamAdjustTargetRebate, TargetId: 0, NewValue: string(rebateValue),
	}).Error)

	require.NoError(t, migrateChannelDiscountRecords())
	records, err := ListChannelDiscountRecords(7)
	require.NoError(t, err)
	require.Len(t, records, 5, "3 时间 + 2 金额 = 5 行，逐条不合并")
	windows, amounts := 0, 0
	for _, record := range records {
		if record.AmountQuota != 0 {
			amounts++
			assert.Equal(t, int64(0), record.StartAt, "金额记录无时间字段")
			assert.Equal(t, int64(0), record.EndAt)
		} else {
			windows++
			assert.Greater(t, record.StartAt, int64(0), "时间记录起止成对")
			assert.GreaterOrEqual(t, record.EndAt, record.StartAt)
		}
	}
	assert.Equal(t, 3, windows)
	assert.Equal(t, 2, amounts)
}

// TestMigrateChannelDiscount46 #46 手工补录拆分验证：¥200（汇率 7.3 换算
// quota）与历史优惠窗口拆成两条后都生效——余额含 ¥200、窗口内按官方价。
func TestMigrateChannelDiscount46(t *testing.T) {
	truncateTables(t)
	seedDiscountChannel(t, 46)
	// ¥200 → quota，与 controller 换算口径一致（200 / 7.3 × QuotaPerUnit）。
	credit200 := decimal.NewFromFloat(200).
		Div(decimal.NewFromFloat(7.3)).
		Mul(decimal.NewFromFloat(common.QuotaPerUnit)).Round(0).IntPart()
	retro := &UpstreamGraduationRecord{
		ChannelId: 46, Trigger: UpstreamGraduationTriggerRetro,
		CreditQuota: credit200, EffectiveAt: 1000, CreditEndAt: 2000,
		OperatorName: "op", CreatedAt: 900,
	}
	require.NoError(t, DB.Create(retro).Error)

	require.NoError(t, migrateChannelDiscountRecords())
	records, err := ListChannelDiscountRecords(46)
	require.NoError(t, err)
	require.Len(t, records, 2, "#46 补录拆成 时间 + 金额 两条")

	credit := GetChannelDiscountCredit(46)
	assert.Equal(t, credit200, credit.TotalQuota, "¥200 余额生效")
	require.Len(t, credit.Windows, 1)
	assert.Equal(t, ChannelDiscountWindow{StartAt: 1000, EndAt: 2000}, credit.Windows[0])
	assert.True(t, credit.FullPriceAt(1500), "拆分后时间窗生效")
	assert.False(t, credit.FullPriceAt(2500))

	// 窗口与余额同时参与抵扣：应收 100 全额抵扣（余额充足）。
	deducted, err := ApplyChannelCredit(46, 100, nil)
	require.NoError(t, err)
	assert.Equal(t, int64(100), deducted)
	status, err := GetChannelCreditStatus(46)
	require.NoError(t, err)
	assert.Equal(t, credit200-100, status.RemainingQuota)
}

// TestMigrateChannelDiscountV1CombinedSplit v1 合并记录（窗口+金额同条，
// 含 legacy 与手工）追加墓碑后拆成两条互斥记录，生效值取链上最新值，
// 拆分幂等、余额与窗口口径不变。
func TestMigrateChannelDiscountV1CombinedSplit(t *testing.T) {
	truncateTables(t)
	// v1 迁移产物：legacy_type=retro 的合并记录，调整链把金额修正为 900。
	combined := &ChannelDiscountRecord{
		ChannelId: 46, StartAt: 1000, EndAt: 2000, AmountQuota: 500,
		Note: "v1 合并记录", LegacyType: ChannelDiscountLegacyRetro, LegacyId: 88,
		CreatedAt: 900,
	}
	require.NoError(t, CreateChannelDiscountRecord(combined))
	adjustNew, err := common.Marshal(map[string]any{"amount_quota": 900})
	require.NoError(t, err)
	require.NoError(t, CreateUpstreamAdjustmentRecord(&UpstreamAdjustmentRecord{
		ChannelId: 46, TargetType: UpstreamAdjustTargetChannelDiscount, TargetId: combined.Id,
		OldValue: `{"amount_quota":500}`, NewValue: string(adjustNew), Reason: "修正",
	}))
	// 手工合并记录（legacy 空）同样拆分。
	manual := &ChannelDiscountRecord{
		ChannelId: 46, StartAt: 3000, EndAt: 4000, AmountQuota: 100, CreatedAt: 2900,
	}
	require.NoError(t, CreateChannelDiscountRecord(manual))

	require.NoError(t, migrateChannelDiscountRecords())
	require.NoError(t, migrateChannelDiscountRecords(), "幂等：不重复拆分")

	records, err := ListChannelDiscountRecords(46)
	require.NoError(t, err)
	require.Len(t, records, 6, "两条合并记录（墓碑留痕）+ 各拆 2 条")
	adjustments, err := ListChannelDiscountAdjustments(46)
	require.NoError(t, err)
	active, deleted := 0, 0
	for _, record := range records {
		chain := make([]UpstreamAdjustmentRecord, 0)
		for _, adjustment := range adjustments {
			if adjustment.TargetId == record.Id {
				chain = append(chain, adjustment)
			}
		}
		effective := ResolveChannelDiscountEffective(&record, chain)
		if effective.Deleted {
			deleted++
			continue
		}
		hasWindow := effective.StartAt > 0 && effective.EndAt >= effective.StartAt
		hasAmount := effective.AmountQuota != 0
		assert.False(t, hasWindow && hasAmount, "生效记录必须互斥")
		assert.True(t, hasWindow || hasAmount)
		active++
	}
	assert.Equal(t, 4, active)
	assert.Equal(t, 2, deleted, "原合并记录追加删除墓碑")

	// 生效值口径不变：900+100，两窗口。
	credit := GetChannelDiscountCredit(46)
	assert.Equal(t, int64(1000), credit.TotalQuota, "拆分取链上最新生效值 900+100")
	assert.Len(t, credit.Windows, 2)
	assert.True(t, credit.FullPriceAt(1500))
	assert.True(t, credit.FullPriceAt(3500))
}
