package service

import (
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/shopspring/decimal"
)

// 渠道成本快照：渠道应收 = 纯模型官方价 × 因子。官方价不含分组倍率、用户
// 折扣、工具附加费与订阅加价（那些是售价侧概念）；含模型自身补全/缓存/音频
// 倍率与任务秒数/分辨率倍率（官方价的组成部分）。
// 因子口径：请求时刻落在渠道任一「未优惠时间」窗口内按 100% 原价（因子 1），
// 否则乘以渠道当前进货折扣（缺失键不记录快照）；启用分时计价的模型在空闲
// 时段（北京时间判定）再乘 UpstreamOffpeakFactor（窗口内同样生效，空闲半价
// 是官方定价属性而非渠道优惠）。
// 渠道实收 = 渠道应收 − 余额抵扣：渠道全部有效优惠记录的金额累加为余额 B，
// 从渠道第一条日志起按序累计应收，抵扣前余额 = max(0, B − 之前累计应收)，
// 本行抵扣 = min(应收, 抵扣前余额)，余额不过期。抵扣经渠道行计数器行锁
// 原子更新（model.ApplyChannelCredit），并发下不超扣不重复扣。
// 快照只在计费时写入日志 other.admin_info（普通用户视图自动剥离），
// 查看时不重算；历史日志的口径修正只走显式「重新计算」。

// UpstreamSnapshot 一次请求的渠道成本快照（写入日志 admin_info / 任务列）。
type UpstreamSnapshot struct {
	Paid       int64   // 渠道实收 = 应收 − 抵扣
	Ratio      float64 // 快照因子（窗口内 1，窗口外进货折扣；空闲时段再乘分时系数）
	Official   int64   // 官方价基准（micro 整数，与下游原价同基数）
	Receivable int64   // 渠道应收（整数官方价 × 因子，带符号）
	Deducted   int64   // 本行余额抵扣（带符号，退款冲销为负）
	FullPrice  bool    // 请求时刻在未优惠时间窗口内
	Offpeak    bool    // 分时模型且请求时刻在空闲时段（半价已计入 Ratio）
	Clamp      *common.QuotaClamp
}

// computeUpstreamSnapshot 计算渠道成本快照并原子抵扣余额。未配置折扣
// （缺失键）且不在窗口内、或官方价为零时 ok=false，调用方不记录上游金额
// （前端显示「—」）。officialQuota 为 quota 单位的官方价 decimal，可为负
// （退款冲销行）：负值行不抵扣余额，精确回补走 AttachUpstreamPaidReversal。
func computeUpstreamSnapshot(channelId int, modelName string, officialQuota decimal.Decimal) (UpstreamSnapshot, bool) {
	return computeUpstreamSnapshotAt(channelId, modelName, officialQuota, time.Now().Unix())
}

// computeUpstreamSnapshotAt 按指定时刻计算快照（热路径传当前时间；测试用
// 固定时刻验证忙闲/窗口边界，与重算按日志时间判定同口径）。
func computeUpstreamSnapshotAt(channelId int, modelName string, officialQuota decimal.Decimal, at int64) (UpstreamSnapshot, bool) {
	official, officialClamp := common.QuotaFromDecimalChecked(officialQuota)
	return computeUpstreamSnapshotMicro(channelId, modelName, official, officialClamp, at)
}

// computeUpstreamSnapshotMicro 以已换算为 micro 的官方价为基准计算快照。
// 调用方已持有 micro 官方价（及其饱和标记）时直接走这里，避免 micro → quota
// decimal → micro 的无意义往返。
func computeUpstreamSnapshotMicro(channelId int, modelName string, official int64, officialClamp *common.QuotaClamp, at int64) (UpstreamSnapshot, bool) {
	if official == 0 {
		return UpstreamSnapshot{}, false
	}
	credit := model.GetChannelDiscountCredit(channelId)
	fullPrice := credit.FullPriceAt(at)
	offpeak := model.IsChannelUpstreamOffpeakModel(channelId, modelName) && operation_setting.UpstreamOffpeakAt(at)
	var ratio float64
	if fullPrice {
		ratio = 1
	} else {
		var ok bool
		ratio, ok = model.GetChannelUpstreamDiscountRatio(channelId, modelName)
		if !ok {
			return UpstreamSnapshot{}, false
		}
	}
	if offpeak {
		ratio *= operation_setting.UpstreamOffpeakFactor
	}
	var receivable int64
	var clamp *common.QuotaClamp
	if ratio == 1 {
		receivable, clamp = official, officialClamp
	} else {
		receivable, clamp = common.QuotaScaleChecked(official, ratio)
	}
	if clamp == nil {
		clamp = officialClamp
	}
	deducted, err := model.ApplyChannelCredit(channelId, receivable, nil)
	if err != nil {
		// 抵扣失败不阻断结算：本行按无抵扣快照，计数器未动，重算可修复。
		common.SysError(fmt.Sprintf("apply channel credit failed: channel_id=%d receivable=%d error=%v", channelId, receivable, err))
		deducted = 0
	}
	return UpstreamSnapshot{
		Paid:       receivable - deducted,
		Ratio:      ratio,
		Official:   official,
		Receivable: receivable,
		Deducted:   deducted,
		FullPrice:  fullPrice,
		Offpeak:    offpeak,
		Clamp:      clamp,
	}, true
}

// attachUpstreamPaid 把渠道成本快照写入 other.admin_info：
// upstream_paid_quota（渠道实收）、upstream_discount（快照因子）、
// upstream_official_quota（官方价基准）、channel_receivable_quota（渠道应收）、
// channel_credit_deducted / channel_full_price（抵扣与窗口标记）。
// 未配置折扣且不在窗口内时 no-op。
func attachUpstreamPaid(other map[string]interface{}, channelId int, modelName string, officialQuota decimal.Decimal) {
	if other == nil {
		return
	}
	snapshot, ok := computeUpstreamSnapshot(channelId, modelName, officialQuota)
	if !ok {
		return
	}
	writeUpstreamSnapshot(other, snapshot)
}

// attachUpstreamPaidMicro 与 attachUpstreamPaid 同口径，官方价已是 micro 整数。
func attachUpstreamPaidMicro(other map[string]interface{}, channelId int, modelName string, official int64, officialClamp *common.QuotaClamp) {
	if other == nil {
		return
	}
	snapshot, ok := computeUpstreamSnapshotMicro(channelId, modelName, official, officialClamp, time.Now().Unix())
	if !ok {
		return
	}
	writeUpstreamSnapshot(other, snapshot)
}

func writeUpstreamSnapshot(other map[string]interface{}, snapshot UpstreamSnapshot) {
	adminInfo, ok := other["admin_info"].(map[string]interface{})
	if !ok || adminInfo == nil {
		adminInfo = map[string]interface{}{}
		other["admin_info"] = adminInfo
	}
	model.MergeUpstreamSnapshotIntoAdminInfo(adminInfo, snapshot.Paid, snapshot.Ratio, snapshot.Official, snapshot.Receivable, snapshot.Deducted, snapshot.FullPrice, snapshot.Offpeak)
	attachQuotaSaturationToOther(other, snapshot.Clamp)
}

// AttachUpstreamPaidPerCall 按次计费路径（MJ、按次任务）的渠道成本快照：
// 官方价 = 模型固定价格 × QuotaPerUnit（不含分组倍率）。
func AttachUpstreamPaidPerCall(other map[string]interface{}, channelId int, modelName string, modelPrice float64) {
	officialQuota := decimal.NewFromFloat(modelPrice).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	attachUpstreamPaid(other, channelId, modelName, officialQuota)
}

// UpstreamPaidPerCallSnapshot 按次任务提交时的渠道成本快照值（供写入任务独立列）。
func UpstreamPaidPerCallSnapshot(channelId int, modelName string, modelPrice float64) (UpstreamSnapshot, bool) {
	officialQuota := decimal.NewFromFloat(modelPrice).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
	return computeUpstreamSnapshot(channelId, modelName, officialQuota)
}

// AttachUpstreamPaidReversal 退款冲销：把预扣消费日志行上的快照按原值负向
// 写入退款日志 other.admin_info（调用时点口径，之后改折扣不影响历史账），
// 并精确回补余额抵扣（计数器负向累加，行锁原子）。无快照（未配置折扣/
// 历史行）时 no-op，绝不按当前配置重算。老快照无应收列时应收回退实收原值。
func AttachUpstreamPaidReversal(other map[string]interface{}, channelId int, snapshot *model.TaskConsumeLogUpstreamSnapshot) {
	if other == nil || snapshot == nil || !snapshot.Present {
		return
	}
	receivable := snapshot.Receivable
	deducted := snapshot.Deducted
	adminInfo, ok := other["admin_info"].(map[string]interface{})
	if !ok || adminInfo == nil {
		adminInfo = map[string]interface{}{}
		other["admin_info"] = adminInfo
	}
	model.MergeUpstreamSnapshotIntoAdminInfo(adminInfo, -snapshot.Paid, snapshot.Ratio, -snapshot.Official, -receivable, -deducted, snapshot.FullPrice, snapshot.Offpeak)
	restore := -deducted
	if _, err := model.ApplyChannelCredit(channelId, -receivable, &restore); err != nil {
		common.SysError(fmt.Sprintf("restore channel credit failed: channel_id=%d receivable=%d error=%v", channelId, receivable, err))
	}
}
