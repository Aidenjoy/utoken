package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/shopspring/decimal"
)

// 上游支付金额快照：进货成本 = 纯模型官方价 × 渠道进货折扣。
// 官方价不含分组倍率、用户折扣、工具附加费与订阅加价（那些是售价侧概念）；
// 含模型自身补全/缓存/音频倍率与任务秒数/分辨率倍率（官方价的组成部分）。
// 快照只在计费时写入日志 other.admin_info（普通用户视图自动剥离），查看时不重算，
// 因此之后修改折扣不会改变历史账目。

// upstreamPaidSnapshot 计算上游支付额度快照。未配置折扣（缺失键）或官方价为零时
// ok=false，调用方不记录上游金额（前端显示「—」）；显式 0 = 测试渠道，
// ok=true 且 paid=0（上游 0 成本，下游计费不受影响）。officialQuota 可为负（退款冲销行）。
func upstreamPaidSnapshot(channelId int, modelName string, officialQuota decimal.Decimal) (paid int, ratio float64, clamp *common.QuotaClamp, ok bool) {
	if officialQuota.IsZero() {
		return 0, 0, nil, false
	}
	ratio, ok = model.GetChannelUpstreamDiscountRatio(channelId, modelName)
	if !ok {
		return 0, 0, nil, false
	}
	// 测试渠道（显式 0）：先走转正引擎——到期/额度触达即转正，
	// 边界请求按转正后的折扣计价；仍在测试期则维持 0 成本。
	if ratio == 0 && officialQuota.IsPositive() {
		ratio = resolveTrialGraduation(channelId, modelName, officialQuota)
	}
	paid, clamp = common.QuotaFromDecimalChecked(officialQuota.Mul(decimal.NewFromFloat(ratio)))
	return paid, ratio, clamp, true
}

// attachUpstreamPaid 把上游支付快照写入 other.admin_info：
// upstream_paid_quota（上游支付）、upstream_discount（快照时的折扣 ratio）、
// upstream_official_quota（官方价基准，审计用）。未配置折扣时 no-op。
func attachUpstreamPaid(other map[string]interface{}, channelId int, modelName string, officialQuota decimal.Decimal) {
	if other == nil {
		return
	}
	paid, ratio, paidClamp, ok := upstreamPaidSnapshot(channelId, modelName, officialQuota)
	if !ok {
		return
	}
	official, officialClamp := common.QuotaFromDecimalChecked(officialQuota)
	if paidClamp == nil {
		paidClamp = officialClamp
	}
	adminInfo, ok := other["admin_info"].(map[string]interface{})
	if !ok || adminInfo == nil {
		adminInfo = map[string]interface{}{}
		other["admin_info"] = adminInfo
	}
	adminInfo["upstream_paid_quota"] = paid
	adminInfo["upstream_discount"] = ratio
	adminInfo["upstream_official_quota"] = official
	attachQuotaSaturationToOther(other, paidClamp)
}

// AttachUpstreamPaidPerCall 按次计费路径（MJ、按次任务）的上游支付快照：
// 官方价 = 模型固定价格 × QuotaPerUnit（不含分组倍率）。
func AttachUpstreamPaidPerCall(other map[string]interface{}, channelId int, modelName string, modelPrice float64) {
	officialQuota := decimal.NewFromFloat(modelPrice).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	attachUpstreamPaid(other, channelId, modelName, officialQuota)
}

// UpstreamPaidPerCallSnapshot 按次任务提交时的上游支付快照值（供写入任务独立列）。
func UpstreamPaidPerCallSnapshot(channelId int, modelName string, modelPrice float64) (paid int, ratio float64, ok bool) {
	officialQuota := decimal.NewFromFloat(modelPrice).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	paid, ratio, _, ok = upstreamPaidSnapshot(channelId, modelName, officialQuota)
	return paid, ratio, ok
}

// AttachUpstreamPaidReversal 退款冲销：把预扣消费日志行上的上游快照按原值
// 负向写入退款日志 other.admin_info（调用时点口径，之后改折扣不影响历史账）。
// 无快照（未配置折扣/历史行）时 no-op，绝不按当前配置重算。
func AttachUpstreamPaidReversal(other map[string]interface{}, snapshot *model.TaskConsumeLogUpstreamSnapshot) {
	if other == nil || snapshot == nil || !snapshot.Present {
		return
	}
	adminInfo, ok := other["admin_info"].(map[string]interface{})
	if !ok || adminInfo == nil {
		adminInfo = map[string]interface{}{}
		other["admin_info"] = adminInfo
	}
	adminInfo["upstream_paid_quota"] = -snapshot.Paid
	adminInfo["upstream_discount"] = snapshot.Ratio
	adminInfo["upstream_official_quota"] = -snapshot.Official
}
