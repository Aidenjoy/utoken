package controller

func clearChannelReadOnlyFields(channel *PatchChannel, requestData map[string]any) {
	if _, ok := requestData["created_time"]; ok {
		channel.CreatedTime = 0
	}
	if _, ok := requestData["test_time"]; ok {
		channel.TestTime = 0
	}
	if _, ok := requestData["response_time"]; ok {
		channel.ResponseTime = 0
	}
	if _, ok := requestData["balance"]; ok {
		channel.Balance = 0
	}
	if _, ok := requestData["balance_updated_time"]; ok {
		channel.BalanceUpdatedTime = 0
	}
	if _, ok := requestData["used_quota"]; ok {
		channel.UsedQuota = 0
	}
	// upstream_prices 是平台机密且由专用接口管理：清零后 GORM Updates 会跳过
	// 该零值列，从而保留数据库已配置的费率卡，客户端无法通过通用编辑端点注入。
	if _, ok := requestData["upstream_prices"]; ok {
		channel.UpstreamPrices = ""
	}
	// upstream_discounts 同为平台机密（进货折扣），由专用接口管理，同样清零防注入。
	if _, ok := requestData["upstream_discounts"]; ok {
		channel.UpstreamDiscounts = ""
	}
	// upstream_offpeak_models 同为平台机密（分时计价模型集合），由专用接口管理。
	if _, ok := requestData["upstream_offpeak_models"]; ok {
		channel.UpstreamOffpeakModels = ""
	}
	// 上游测试期计数器只由结算钩子原子累加，通用编辑端点清零防回写。
	if _, ok := requestData["upstream_trial_cost"]; ok {
		channel.UpstreamTrialCost = 0
	}
	if _, ok := requestData["upstream_paid_cost"]; ok {
		channel.UpstreamPaidCost = 0
	}
	if _, ok := requestData["upstream_commercial_at"]; ok {
		channel.UpstreamCommercialAt = 0
	}
	// 渠道优惠余额计数器只由结算热路径/重算收尾写入，通用编辑端点清零防回写。
	if _, ok := requestData["channel_receivable_total"]; ok {
		channel.ChannelReceivableTotal = 0
	}
	if _, ok := requestData["channel_credit_used_total"]; ok {
		channel.ChannelCreditUsedTotal = 0
	}
}
