package service

import (
	"encoding/json"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// 「上游实收」净值：读时展示口径 = 上游实付快照 − 返利分摊，绝不落库、
// 绝不改写已发生的调用日志金额。返利按窗口内渠道上游实付合计
//（quota_data.upstream_paid_quota，与运营工作台上游成本同源）的占比
// 分摊到每行：分摊比例 = min(1, 返利金额 / 窗口实付合计)。
// MySQL 5.7 无窗口函数，占比分摊是三库通用且与工作台对账一致的最简口径。
// DataExportEnabled 关闭时 quota_data 无行，合计为 0，跳过分摊（净值=实付）。

type upstreamRebateFraction struct {
	startAt  int64
	endAt    int64
	fraction float64
}

type upstreamNetCalculator struct {
	windows []upstreamRebateFraction
}

// net 返回扣除返利分摊后的净值。adjusted=false 表示无需注入净值字段
// （无快照金额、不在任何窗口、或分摊为 0），前端回退展示实付原值。
// 负值行（退款冲销）按同比例对称回补，保证区间净额口径一致。
func (c *upstreamNetCalculator) net(paid int, at int64) (int, bool) {
	if paid == 0 || len(c.windows) == 0 {
		return paid, false
	}
	total := 0.0
	for _, w := range c.windows {
		if at >= w.startAt && at <= w.endAt {
			total += w.fraction
		}
	}
	if total <= 0 {
		return paid, false
	}
	if total > 1 { // 多窗口重叠最多抵扣到 0，不允许倒贴
		total = 1
	}
	net := paid - common.QuotaRound(float64(paid)*total)
	if (paid > 0 && net < 0) || (paid < 0 && net > 0) {
		net = 0
	}
	if net == paid {
		return paid, false
	}
	return net, true
}

// buildUpstreamNetCalculators 只为有生效返利的渠道构建计算器；
// 无返利时返回 nil，日志/任务列表零额外开销。
func buildUpstreamNetCalculators(channelIds map[int]bool) map[int]*upstreamNetCalculator {
	windows, err := model.ListEffectiveUpstreamRebates()
	if err != nil || len(windows) == 0 {
		return nil
	}
	calculators := make(map[int]*upstreamNetCalculator)
	for _, w := range windows {
		if !channelIds[w.ChannelId] {
			continue
		}
		total, err := model.SumQuotaDataUpstreamPaid(w.ChannelId, w.StartAt, w.EndAt)
		if err != nil || total <= 0 {
			continue
		}
		fraction := float64(w.AmountQuota) / float64(total)
		if fraction > 1 {
			fraction = 1
		}
		calc := calculators[w.ChannelId]
		if calc == nil {
			calc = &upstreamNetCalculator{}
			calculators[w.ChannelId] = calc
		}
		calc.windows = append(calc.windows, upstreamRebateFraction{
			startAt:  w.StartAt,
			endAt:    w.EndAt,
			fraction: fraction,
		})
	}
	return calculators
}

// EnrichLogsUpstreamNet 管理员日志列表读时注入 other.admin_info.upstream_net_quota
// （仅返利生效且金额有变化的行）。只改内存中的返回对象，不写库。
func EnrichLogsUpstreamNet(logs []*model.Log) {
	if len(logs) == 0 {
		return
	}
	channelIds := make(map[int]bool)
	for _, log := range logs {
		if log != nil && log.ChannelId > 0 {
			channelIds[log.ChannelId] = true
		}
	}
	calculators := buildUpstreamNetCalculators(channelIds)
	if len(calculators) == 0 {
		return
	}
	for _, log := range logs {
		if log == nil {
			continue
		}
		calc := calculators[log.ChannelId]
		if calc == nil {
			continue
		}
		other := map[string]interface{}{}
		if err := common.UnmarshalJsonStr(log.Other, &other); err != nil {
			continue
		}
		adminInfo, _ := other["admin_info"].(map[string]interface{})
		if adminInfo == nil {
			continue
		}
		paid, ok := upstreamPaidFromAdminInfo(adminInfo)
		if !ok {
			continue
		}
		net, adjusted := calc.net(paid, log.CreatedAt)
		if !adjusted {
			continue
		}
		adminInfo["upstream_net_quota"] = net
		data, err := common.Marshal(other)
		if err != nil {
			continue
		}
		log.Other = string(data)
	}
}

// UpstreamNetForTasks 管理端任务列表的净值（按 task.ID 索引，仅需要注入的行）。
// 窗口匹配用 SubmitTime：任务 quota_data 聚合行按提交时间落桶，口径一致。
func UpstreamNetForTasks(tasks []*model.Task) map[int64]int {
	if len(tasks) == 0 {
		return nil
	}
	channelIds := make(map[int]bool)
	for _, task := range tasks {
		if task == nil || task.ChannelId <= 0 {
			continue
		}
		if task.UpstreamSnapshotted || task.UpstreamPaidQuota != 0 || task.UpstreamDiscount > 0 {
			channelIds[task.ChannelId] = true
		}
	}
	calculators := buildUpstreamNetCalculators(channelIds)
	if len(calculators) == 0 {
		return nil
	}
	nets := make(map[int64]int)
	for _, task := range tasks {
		if task == nil {
			continue
		}
		calc := calculators[task.ChannelId]
		if calc == nil {
			continue
		}
		if !task.UpstreamSnapshotted && task.UpstreamPaidQuota == 0 && task.UpstreamDiscount <= 0 {
			continue
		}
		if net, adjusted := calc.net(task.UpstreamPaidQuota, task.SubmitTime); adjusted {
			nets[task.ID] = net
		}
	}
	return nets
}

// upstreamPaidFromAdminInfo 读取快照实付值；键不存在（未配置折扣/历史行）
// 返回 ok=false，绝不把缺失当 0。
func upstreamPaidFromAdminInfo(adminInfo map[string]interface{}) (int, bool) {
	switch v := adminInfo["upstream_paid_quota"].(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return common.QuotaRound(v), true
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return common.QuotaRound(f), true
		}
	}
	return 0, false
}
