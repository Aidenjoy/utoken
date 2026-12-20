package service

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// LogTaskConsumption 记录任务消费日志和统计信息（仅记录，不涉及实际扣费）。
// 实际扣费已由 BillingSession（PreConsumeBilling + SettleBilling）完成。
// taskID 写入 other，供计费视图把后续差额结算/退款日志折叠回本行。
func LogTaskConsumption(c *gin.Context, info *relaycommon.RelayInfo, taskID string) {
	tokenName := c.GetString("token_name")
	logContent := fmt.Sprintf("操作 %s", info.Action)
	// 支持任务仅按次计费
	if common.StringsContains(constant.TaskPricePatches, info.OriginModelName) {
		logContent = fmt.Sprintf("%s，按次计费", logContent)
	} else {
		if otherRatios := info.PriceData.OtherRatios(); len(otherRatios) > 0 {
			var contents []string
			for key, ra := range otherRatios {
				if 1.0 != ra {
					contents = append(contents, fmt.Sprintf("%s: %.2f", key, ra))
				}
			}
			if len(contents) > 0 {
				logContent = fmt.Sprintf("%s, 计算参数：%s", logContent, strings.Join(contents, ", "))
			}
		}
	}
	other := make(map[string]interface{})
	other["is_task"] = true
	appendBillingInfo(info, other)
	if taskID != "" {
		other["task_id"] = taskID
	}
	other["request_path"] = c.Request.URL.Path
	other["model_price"] = info.PriceData.ModelPrice
	if info.PriceData.ModelRatio > 0 {
		other["model_ratio"] = info.PriceData.ModelRatio
	}
	// 按秒计费的视频任务（wan / happywan）：model_price 是每秒单价而非按次价，
	// 显式标注计费模式，避免前端按 model_price>0 误判为按次计费（与结算行口径一致）。
	if mode := billing_setting.GetBillingMode(info.OriginModelName); mode == billing_setting.BillingModeWan || mode == billing_setting.BillingModeHappyWan {
		other["billing_mode"] = mode
	}
	other["group_ratio"] = info.PriceData.GroupRatioInfo.GroupRatio
	if info.PriceData.GroupRatioInfo.HasSpecialRatio {
		other["user_group_ratio"] = info.PriceData.GroupRatioInfo.GroupSpecialRatio
	}
	if info.IsModelMapped {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = info.UpstreamModelName
	}
	attachQuotaSaturation(c, info, other)
	appendModelDiscountInfo(other, info.ModelDiscountRatio(), info.QuotaBeforeUserDiscount)
	// 按次任务提交即精确计费，直接快照上游支付；token/秒任务提交只有预估额度，
	// 快照留到终态结算按真实用量回填（backfillTaskUpstreamPaid）。
	if info.PriceData.UsePrice || common.StringsContains(constant.TaskPricePatches, info.OriginModelName) {
		AttachUpstreamPaidPerCall(other, info.ChannelId, info.OriginModelName, info.PriceData.ModelPrice)
	}
	// 提交时的消费行对应本次预扣全额（异步任务强制预扣，不走信任旁路），
	// 因此直接取 relayInfo 上已累计的钱包拆分。
	fundingSource, logTestQuota := RelayLogFunding(info, info.PriceData.Quota)
	model.RecordConsumeLog(c, info.UserId, model.RecordConsumeLogParams{
		ChannelId:     info.ChannelId,
		ModelName:     info.OriginModelName,
		TokenName:     tokenName,
		Quota:         info.PriceData.Quota,
		Content:       logContent,
		TokenId:       info.TokenId,
		Group:         info.UsingGroup,
		FundingSource: fundingSource,
		TestQuota:     logTestQuota,
		Other:         other,
	})
	model.UpdateUserConsumption(info.UserId, info.PriceData.Quota, info.BillingSource == BillingSourceSubscription, info.BillingSource == BillingSourceOrganization, true)
	if info.BillingSource != BillingSourceSubscription {
		model.UpdateChannelUsedQuota(info.ChannelId, info.PriceData.Quota)
	}
}

// ---------------------------------------------------------------------------
// 异步任务计费辅助函数
// ---------------------------------------------------------------------------

// resolveTaskToken 通过 TokenId 运行时获取令牌（用于读取 Key 与无限额度标志）。
// 如果令牌已被删除或查询失败，返回 nil。
func resolveTaskToken(ctx context.Context, tokenId int, taskID string) *model.Token {
	token, err := model.GetTokenById(tokenId)
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("获取令牌失败 (tokenId=%d, task=%s): %s", tokenId, taskID, err.Error()))
		return nil
	}
	return token
}

// taskIsSubscription 判断任务是否通过订阅计费。
func taskIsSubscription(task *model.Task) bool {
	return task.PrivateData.BillingSource == BillingSourceSubscription && task.PrivateData.SubscriptionId > 0
}

// taskIsOrganization 判断任务是否由企业额度池实付（成员回落个人钱包时为 false）。
func taskIsOrganization(task *model.Task) bool {
	return task.PrivateData.BillingSource == BillingSourceOrganization
}

// taskAdjustFunding 调整任务的资金来源（钱包、订阅、企业池或代金券），delta > 0 表示扣费，delta < 0 表示退还。
// 返回的 QuotaClamp 非 nil 表示券结算发生饱和钳制，调用方须写入日志 admin_info 供审计。
// 返回的 walletTest 是本次钱包变动中由「测试额度」子池承担的金额（扣减与退款均为非负），
// 供日志行落 funding_source + test_quota；非钱包来源恒为 0。
func taskAdjustFunding(task *model.Task, delta int) (*common.QuotaClamp, int, error) {
	if taskIsSubscription(task) {
		return nil, 0, model.PostConsumeUserSubscriptionDelta(task.PrivateData.SubscriptionId, int64(delta))
	}
	if task.PrivateData.BillingSource == BillingSourceOrganization {
		// 企业计费的差额/退款必须回到企业池并同步成员子额度用量，
		// 不能落到成员个人钱包。旧任务未持久化 OrgId 时按当前成员关系回落。
		orgId := task.PrivateData.OrgId
		if orgId <= 0 {
			org, _, err := model.GetActiveOrganizationForUser(task.UserId)
			if err != nil {
				return nil, 0, err
			}
			if org != nil {
				orgId = org.Id
			}
		}
		if orgId <= 0 {
			return nil, 0, fmt.Errorf("task %s billed by organization but org id unresolved", task.TaskID)
		}
		if delta > 0 {
			return nil, 0, model.ConsumeOrgQuota(orgId, task.UserId, delta)
		}
		return nil, 0, model.RefundOrgQuota(orgId, task.UserId, -delta)
	}
	if task.PrivateData.BillingSource == BillingSourceCoupon {
		if task.PrivateData.CouponId <= 0 {
			return nil, 0, fmt.Errorf("task %s billed by coupon but coupon id missing", task.TaskID)
		}
		// requestId 留空：record.post_delta 只跟踪请求级结算，任务差额单独走券余额。
		clamp, err := model.SettleCouponDelta(task.PrivateData.CouponId, "", int64(delta))
		return clamp, 0, err
	}
	if delta > 0 {
		split, err := model.ChargeUserWallet(task.UserId, delta, false)
		return nil, split.Test, err
	}
	// 退款按原扣减拆分对称回补：回查该任务 consume 行上已由测试额度承担的净额，
	// 回查不到（历史行未清洗）则全额回余额池。
	restoreTest := -delta
	if net, err := model.GetTaskConsumeLogTestQuotaNet(task.TaskID); err != nil {
		logger.LogWarn(context.Background(), fmt.Sprintf("读取任务测试额度净额失败 task %s: %s", task.TaskID, err.Error()))
	} else if restoreTest > net {
		restoreTest = net
	}
	if restoreTest < 0 {
		restoreTest = 0
	}
	return nil, restoreTest, model.RefundUserWallet(task.UserId, -delta, restoreTest, false)
}

// taskAdjustTokenQuota 调整任务的令牌额度，delta > 0 表示扣费，delta < 0 表示退还。
// 无限额度令牌没有余额上限，跳过令牌级调整（与预扣费旁路对称），
// 否则结算会把 remain_quota 越扣越负、退费又把它抬回，账目无意义且会触发余额不足告警。
func taskAdjustTokenQuota(ctx context.Context, task *model.Task, delta int) {
	if taskIsSubscription(task) || task.PrivateData.TokenId <= 0 || delta == 0 {
		return
	}
	token := resolveTaskToken(ctx, task.PrivateData.TokenId, task.TaskID)
	if token == nil || token.UnlimitedQuota || token.Key == "" {
		return
	}
	var err error
	if delta > 0 {
		err = model.DecreaseTokenQuota(task.PrivateData.TokenId, token.Key, delta)
	} else {
		err = model.IncreaseTokenQuota(task.PrivateData.TokenId, token.Key, -delta)
	}
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("调整令牌额度失败 (delta=%d, task=%s): %s", delta, task.TaskID, err.Error()))
	}
}

// settleTaskFundingWithRetry 以指数退避重试调整任务资金来源。
//
// 差额结算的资金调整（补扣/退款）失败会导致账目不平：补扣失败平台少收钱，
// 退款失败用户被多扣。这类失败通常是瞬时故障（DB 连接抖动、行锁超时），
// 重试可解决；重试耗尽则记录 recovery 日志，供管理员按 task_id 人工对账。
func settleTaskFundingWithRetry(ctx context.Context, task *model.Task, delta int) (*common.QuotaClamp, int, error) {
	const maxAttempts = 3
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		clamp, walletTest, err := taskAdjustFunding(task, delta)
		if err == nil {
			return clamp, walletTest, nil
		} else {
			lastErr = err
		}
		if attempt < maxAttempts {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
	}

	// 重试耗尽：登记 recovery 记录，包含对账所需的全部关键信息
	direction := "补扣"
	if delta < 0 {
		direction = "退款"
	}
	logger.LogError(ctx, fmt.Sprintf(
		"[BILLING_RECOVERY] 差额结算最终失败，需人工对账: task_id=%s user_id=%d delta=%d(%s) billing_source=%s err=%s",
		task.TaskID, task.UserId, delta, direction,
		task.PrivateData.BillingSource, lastErr.Error(),
	))
	return nil, 0, lastErr
}

// taskBillingOther 从 task 的 BillingContext 构建日志 Other 字段。
func taskBillingOther(task *model.Task) map[string]interface{} {
	other := make(map[string]interface{})
	other["billing_source"] = task.PrivateData.BillingSource
	if task.PrivateData.BillingSource == BillingSourceCoupon && task.PrivateData.CouponId > 0 {
		other["coupon_id"] = task.PrivateData.CouponId
	}
	if bc := task.PrivateData.BillingContext; bc != nil {
		other["model_price"] = bc.ModelPrice
		if bc.ModelRatio > 0 {
			other["model_ratio"] = bc.ModelRatio
		}
		other["group_ratio"] = bc.GroupRatio
		if priceData := taskBillingContextPriceData(bc); priceData != nil {
			for k, v := range priceData.OtherRatios() {
				other[k] = v
			}
		}
		// 用户折扣额外以 discount 暴露（user_discount 是计费快照键名），
		// 使差额结算/退款日志与提交日志在前端「折扣」列上表现一致。
		if discount, ok := bc.OtherRatios[relaycommon.OtherRatioUserDiscount]; ok && discount > 0 && discount < 1 {
			other["discount"] = discount
		}
	}
	props := task.Properties
	if props.UpstreamModelName != "" && props.UpstreamModelName != props.OriginModelName {
		other["is_model_mapped"] = true
		other["upstream_model_name"] = props.UpstreamModelName
	}
	if props.RequestURL != "" {
		other["request_url"] = props.RequestURL
	}
	// 上游返回的视频计费秒数（wan/seedance）：结算/退款行与预扣回填行保持一致展示。
	if seconds := task.PrivateData.VideoSeconds; seconds > 0 {
		other["video_seconds"] = seconds
	}
	// happywan 上游拆分返回的输入/输出视频时长：只要有一侧就两段都写（缺失侧为 0），
	// 前端统一按「输入 / 输出」展示，避免无输入视频的任务退化成单个总时长。
	if in, out := task.PrivateData.VideoInputSeconds, task.PrivateData.VideoOutputSeconds; in > 0 || out > 0 {
		other["video_input_seconds"] = in
		other["video_output_seconds"] = out
	}
	// 按秒计费的视频任务（wan / happywan）：model_price 是每秒单价而非按次价，
	// 显式标注计费模式，避免前端按 model_price>0 误判为按次计费。
	if mode := billing_setting.GetBillingMode(taskModelName(task)); mode == billing_setting.BillingModeWan || mode == billing_setting.BillingModeHappyWan {
		other["billing_mode"] = mode
	}
	// token 费率缩放前的原始用量与费率是超管对账数据：嵌套在 admin_info 下，
	// model.formatUserLogs 会对非管理员视图剥离整个对象，列天然超管专属。
	if scale := task.TokenRateScale; scale != nil {
		adminInfo, ok := other["admin_info"].(map[string]interface{})
		if !ok || adminInfo == nil {
			adminInfo = map[string]interface{}{}
			other["admin_info"] = adminInfo
		}
		adminInfo["token_rate_scale"] = scale
	}
	return other
}

func taskBillingContextPriceData(bc *model.TaskBillingContext) *types.PriceData {
	if bc == nil || len(bc.OtherRatios) == 0 {
		return nil
	}
	priceData := &types.PriceData{}
	if !priceData.ReplaceOtherRatios(bc.OtherRatios) {
		return nil
	}
	return priceData
}

// taskModelName 从 BillingContext 或 Properties 中获取模型名称。
func taskModelName(task *model.Task) string {
	if bc := task.PrivateData.BillingContext; bc != nil && bc.OriginModelName != "" {
		return bc.OriginModelName
	}
	return task.Properties.OriginModelName
}

// attachTaskLogDiscountOriginal 为差额结算/退款日志补写折前额度（original_quota）。
// 这些日志的 quota 已是折后差额，而 taskBillingOther 只暴露 discount 不写
// original_quota，前端「原价」列会回退为「原价 = 费用」，使退款行原价显示成
// 折后额、与「折扣」列不自洽（预扣行却带折前原价，上下两行对不上）。
// 折前差额 = 折后差额 / discount；复用 appendModelDiscountInfo 的 NaN/边界守卫。
func attachTaskLogDiscountOriginal(other map[string]interface{}, logQuota int) {
	discount, ok := other["discount"].(float64)
	if !ok || logQuota <= 0 {
		return
	}
	appendModelDiscountInfo(other, discount, int(math.Round(float64(logQuota)/discount)))
}

// RefundTaskQuota 统一的任务失败退款逻辑。
// 当异步任务失败时，将预扣的 quota 退还给用户（支持钱包和订阅），并退还令牌额度。
//
// 退款必须恰好执行一次：后台轮询、超时清扫与客户端实时查询（GET 任务详情）都会对
// 同一个失败任务调用本函数，而资金退还是 quota += N 的非幂等操作。因此先原子认领
// 预扣额度（CAS 置零，见 model.Task.ClaimRefundQuota），认领失败即已退过，直接跳过。
//
// usage 可选传入上游真实 token 用量（prompt, completion）：整单退款日志据此
// 负向冲销预扣回填行，上游对账才能把失败任务净额归零；调用点无用量时省略。
func RefundTaskQuota(ctx context.Context, task *model.Task, reason string, usage ...int) {
	quota, err := task.ClaimRefundQuota()
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("认领退款额度失败 task %s: %s", task.TaskID, err.Error()))
		return
	}
	if quota == 0 {
		logger.LogInfo(ctx, fmt.Sprintf("任务 %s 的预扣额度已被退款，跳过重复退款", task.TaskID))
		return
	}

	// 1. 退还资金来源（钱包、订阅、企业池或代金券）
	clamp, refundTest, err := taskAdjustFunding(task, -quota)
	if err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("退还资金来源失败 task %s: %s", task.TaskID, err.Error()))
		// 归还认领，让后续重试仍能退款；归还失败则登记待人工对账
		if restoreErr := task.RestoreRefundQuota(quota); restoreErr != nil {
			logger.LogError(ctx, fmt.Sprintf(
				"[BILLING_RECOVERY] 退款失败且额度认领归还未成功，需人工对账: task_id=%s user_id=%d quota=%d billing_source=%s err=%s",
				task.TaskID, task.UserId, quota, task.PrivateData.BillingSource, restoreErr.Error(),
			))
		}
		return
	}

	// 2. 退还令牌额度
	taskAdjustTokenQuota(ctx, task, -quota)

	// 3. 减少已用额度统计（退款不影响请求次数；订阅/企业池付费不动个人钱包）
	if !taskIsSubscription(task) && !taskIsOrganization(task) {
		model.DecreaseUserUsedQuota(task.UserId, quota)
	}

	// 4. 记录日志
	other := taskBillingOther(task)
	other["task_id"] = task.TaskID
	other["reason"] = reason
	attachTaskLogDiscountOriginal(other, quota)
	if clamp != nil {
		attachQuotaSaturationToOther(other, clamp)
	}
	// 上游冲销：优先按预扣消费日志行上的快照原值负向冲销（调用时点口径，
	// 之后改折扣不影响历史账），覆盖按次任务与已结算回填的 token/秒任务，
	// 使对账净额归零。无快照（未配置折扣/历史行）时按次任务退回当前配置估算，
	// token/秒任务不记录上游成本（显示「—」）。
	snapshot, snapErr := model.GetTaskConsumeLogUpstreamPaid(task.TaskID)
	if snapErr != nil {
		logger.LogWarn(ctx, fmt.Sprintf("读取任务上游快照失败 task %s: %s", task.TaskID, snapErr.Error()))
	}
	if snapshot != nil && snapshot.Present {
		AttachUpstreamPaidReversal(other, task.ChannelId, snapshot)
	} else if bc := task.PrivateData.BillingContext; bc != nil && bc.PerCallBilling {
		official := decimal.NewFromFloat(bc.ModelPrice).Mul(decimal.NewFromFloat(common.QuotaPerUnit))
		attachUpstreamPaid(other, task.ChannelId, taskModelName(task), official.Neg())
	}
	refundPromptTokens, refundCompletionTokens := 0, 0
	if len(usage) >= 2 {
		refundPromptTokens, refundCompletionTokens = usage[0], usage[1]
	}
	// 退款行与预扣行是同一任务的两条日志：复用预扣行的请求 ID，避免用户看到
	// 「一次调用两个请求 ID」。
	requestId, requestIdErr := model.GetTaskConsumeLogRequestId(task.TaskID)
	if requestIdErr != nil {
		logger.LogWarn(ctx, fmt.Sprintf("读取任务预扣日志请求 ID 失败 task %s: %s", task.TaskID, requestIdErr.Error()))
	}
	// 退款行与预扣行是同一任务的两条日志：test_quota 按本次实际回补测试池的金额落列，
	// 与 taskAdjustFunding 的对称回补保持一致（绝不高于原扣减的测试额度净额）。
	refundSource, refundLogTest := RelayLogFundingWithTest(task.PrivateData.BillingSource, quota, refundTest)
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:             task.UserId,
		LogType:            model.LogTypeRefund,
		Content:            "",
		ChannelId:          task.ChannelId,
		ModelName:          taskModelName(task),
		Quota:              quota,
		TokenId:            task.PrivateData.TokenId,
		Group:              task.Group,
		PromptTokens:       refundPromptTokens,
		CompletionTokens:   refundCompletionTokens,
		TokenRateScale:     task.TokenRateScale,
		FundingSource:      refundSource,
		TestQuota:          refundLogTest,
		Other:              other,
		NodeName:           task.PrivateData.NodeName,
		QuotaDataCreatedAt: task.SubmitTime,
		CreatedAt:          task.FinishTime,
		RequestId:          requestId,
	})
	// 退款后清除任务上的上游快照（管理端任务日志显示「—」），与日志冲销行对齐。
	// 测试渠道快照 paid=0 也要清除，靠标记判定。
	if task.UpstreamSnapshotted || task.UpstreamPaidQuota != 0 {
		if err := task.ClearUpstreamPaid(); err != nil {
			logger.LogWarn(ctx, fmt.Sprintf("清除任务上游支付快照失败 task %s: %s", task.TaskID, err.Error()))
		}
	}
}

// CancelVideoTask 用户在任务进入终态前主动取消：CAS 迁到 CANCELLED 并全额退还预扣。
// 支持取消的上游必须先由调用方取消成功，再进入这里；本地的口径是停止轮询、
// 不再结算、预扣退回——用户放弃结果时不应为它付费。
// 返回任务当前状态：CANCELLED 表示本次取消生效；SUCCESS/FAILURE 等表示取消到达前
// 任务已被轮询/实时查询推进到终态（计费已按该终态处理），调用方应据此如实展示。
func CancelVideoTask(ctx context.Context, task *model.Task) (model.TaskStatus, error) {
	switch task.Status {
	case model.TaskStatusSuccess, model.TaskStatusFailure, model.TaskStatusCancelled, model.TaskStatusTimeoutUnresolved:
		return task.Status, nil
	}
	oldStatus := task.Status
	task.Status = model.TaskStatusCancelled
	task.Progress = taskcommon.ProgressComplete
	task.FailReason = "用户取消"
	task.FinishTime = time.Now().Unix()
	won, err := task.UpdateWithStatus(oldStatus)
	if err != nil {
		return "", err
	}
	if !won {
		// 轮询/实时查询抢先推进到终态：以 DB 现状为准，不退款（终态已各自处理计费）
		latest, exist, getErr := model.GetByOnlyTaskId(task.TaskID)
		if getErr != nil || !exist || latest == nil {
			return "", fmt.Errorf("reload task %s after cancel CAS loss: %w", task.TaskID, getErr)
		}
		return latest.Status, nil
	}
	RefundTaskQuota(ctx, task, "用户取消任务")
	return model.TaskStatusCancelled, nil
}

// RecalculateTaskQuota 通用的异步差额结算。
// actualQuota 是任务完成后的实际应扣额度，与预扣额度 (task.Quota) 做差额结算。
// reason 用于日志记录（例如 "token重算" 或 "adaptor调整"）。
// promptTokens/completionTokens 为上游返回的实际 token 用量（未知时传 0），
// 随差额结算日志落库，使日志页 Tokens 列能展示任务真实消耗。
// clamps 可选：若计算 actualQuota 时发生额度饱和，将其记入日志 admin_info（仅管理员可见）。
func RecalculateTaskQuota(ctx context.Context, task *model.Task, actualQuota int, reason string, promptTokens, completionTokens int, clamps ...*common.QuotaClamp) {
	if actualQuota <= 0 {
		return
	}
	baseQuota := actualQuota
	if taskIsSubscription(task) {
		charged, clamp := common.SubscriptionQuotaWithMarkup(actualQuota, task.PrivateData.SubscriptionGrossProfitPercent, task.PrivateData.SubscriptionPointsRatio)
		actualQuota = charged
		clamps = append(clamps, clamp)
	}
	preConsumedQuota := task.Quota
	quotaDelta := actualQuota - preConsumedQuota

	if quotaDelta == 0 {
		logger.LogInfo(ctx, fmt.Sprintf("任务 %s 预扣费准确（%s，%s）",
			task.TaskID, logger.LogQuota(actualQuota), reason))
		return
	}

	logger.LogInfo(ctx, fmt.Sprintf("任务 %s 差额结算：delta=%s（实际：%s，预扣：%s，%s）",
		task.TaskID,
		logger.LogQuota(quotaDelta),
		logger.LogQuota(actualQuota),
		logger.LogQuota(preConsumedQuota),
		reason,
	))

	// 调整资金来源（带重试：结算失败意味着平台少收钱或多退款，
	// 不能只记日志放过，重试耗尽后登记待人工处理的工单）
	fundingClamp, walletTest, err := settleTaskFundingWithRetry(ctx, task, quotaDelta)
	if err != nil {
		logger.LogError(ctx, fmt.Sprintf("差额结算资金调整最终失败 task %s: %s", task.TaskID, err.Error()))
		return
	}
	if fundingClamp != nil {
		clamps = append(clamps, fundingClamp)
	}

	// 调整令牌额度
	taskAdjustTokenQuota(ctx, task, quotaDelta)

	task.Quota = actualQuota
	if err := task.UpdateQuota(); err != nil {
		logger.LogError(ctx, fmt.Sprintf("差额结算回写 quota 失败 task %s: %s", task.TaskID, err.Error()))
	}

	var logType int
	var logQuota int
	if quotaDelta > 0 {
		logType = model.LogTypeConsume
		logQuota = quotaDelta
		model.UpdateUserConsumption(task.UserId, quotaDelta, taskIsSubscription(task), taskIsOrganization(task), false)
		if !taskIsSubscription(task) {
			model.UpdateChannelUsedQuota(task.ChannelId, quotaDelta)
		}
	} else {
		logType = model.LogTypeRefund
		logQuota = -quotaDelta
		if !taskIsSubscription(task) && !taskIsOrganization(task) {
			model.DecreaseUserUsedQuota(task.UserId, -quotaDelta)
		}
	}
	other := taskBillingOther(task)
	other["task_id"] = task.TaskID
	other["pre_consumed_quota"] = preConsumedQuota
	other["actual_quota"] = actualQuota
	if taskIsSubscription(task) {
		admin, _ := other["admin_info"].(map[string]interface{})
		if admin == nil {
			admin = make(map[string]interface{})
			other["admin_info"] = admin
		}
		admin["subscription_base_quota"] = baseQuota

		admin["subscription_gross_profit_percent"] = task.PrivateData.SubscriptionGrossProfitPercent
	}
	attachTaskLogDiscountOriginal(other, logQuota)
	for _, clamp := range clamps {
		attachQuotaSaturationToOther(other, clamp)
	}
	// 差额行与预扣行是同一任务的两条日志：复用预扣行的请求 ID，避免用户看到
	// 「一次调用两个请求 ID」。
	requestId, requestIdErr := model.GetTaskConsumeLogRequestId(task.TaskID)
	if requestIdErr != nil {
		logger.LogWarn(ctx, fmt.Sprintf("读取任务预扣日志请求 ID 失败 task %s: %s", task.TaskID, requestIdErr.Error()))
	}
	// 差额行只对应本次 delta：test_quota 取 taskAdjustFunding 返回的本次拆分，
	// 而不是任务累计值，否则补扣行会把预扣行的拆分重复计入。
	settleSource, settleLogTest := RelayLogFundingWithTest(task.PrivateData.BillingSource, logQuota, walletTest)
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:           task.UserId,
		LogType:          logType,
		Content:          reason,
		ChannelId:        task.ChannelId,
		ModelName:        taskModelName(task),
		Quota:            logQuota,
		TokenId:          task.PrivateData.TokenId,
		Group:            task.Group,
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		// 差额结算/部分退款行都是全量用量快照：标记 TaskSettle 使上游对账
		// 排除本行，并携带费率缩放前原始值供审计追溯。
		TaskSettle:         true,
		TokenRateScale:     task.TokenRateScale,
		FundingSource:      settleSource,
		TestQuota:          settleLogTest,
		Other:              other,
		NodeName:           task.PrivateData.NodeName,
		QuotaDataCreatedAt: task.SubmitTime,
		CreatedAt:          task.FinishTime,
		RequestId:          requestId,
	})
}

// RecalculateTaskQuotaByTokens 根据实际 token 消耗重新计费（异步差额结算）。
// 当任务成功且返回了 totalTokens 时，根据模型倍率和分组倍率重新计算实际扣费额度，
// 与预扣费的差额进行补扣或退还。支持钱包和订阅计费来源。
func RecalculateTaskQuotaByTokens(ctx context.Context, task *model.Task, totalTokens int) {
	actualQuota, clamp, reason, ok := computeTaskQuotaByTokens(task, totalTokens)
	if !ok {
		return
	}
	// 仅有 totalTokens 的上游（如方舟视频 completion=total）按 completion 记录
	RecalculateTaskQuota(ctx, task, actualQuota, reason, 0, totalTokens, clamp)
}

// ComputeTaskQuotaByTokens 是 computeTaskQuotaByTokens 的导出版（纯计算，不结算），
// 供 adaptor.AdjustBillingOnComplete 复用同一套分组倍率解析与饱和转换，避免重复实现计费公式。
// 调用前若需按响应分辨率重算 seedance 倍率，应先更新 task 的 BillingContext.OtherRatios。
// 返回 (quota, ok)：ok=false 表示模型未配置倍率或分组信息缺失，调用方应放弃重算。
func ComputeTaskQuotaByTokens(task *model.Task, totalTokens int) (int, bool) {
	quota, _, _, ok := computeTaskQuotaByTokens(task, totalTokens)
	return quota, ok
}

// taskFinalGroupRatio 解析任务的最终分组倍率（用户专属倍率优先于分组倍率）。
// 任务未记录分组时回查用户分组；仍为空返回 ok=false，调用方应放弃重算。
func taskFinalGroupRatio(task *model.Task) (float64, bool) {
	group := task.Group
	if group == "" {
		user, err := model.GetUserById(task.UserId, false)
		if err == nil {
			group = user.Group
		}
	}
	if group == "" {
		return 0, false
	}
	groupRatio := ratio_setting.GetGroupRatio(group)
	userGroupRatio, hasUserGroupRatio := ratio_setting.GetGroupGroupRatio(group, group)
	if hasUserGroupRatio {
		return userGroupRatio, true
	}
	return groupRatio, true
}

// ComputeTaskQuotaBySeconds 计算 wan 按秒档价的最终额度（纯计算，不结算），
// 供 ali 适配器 AdjustBillingOnComplete 按上游真实 usage.duration × 实际分辨率档价重算。
// 公式：seconds × pricePerSecond × QuotaPerUnit × finalGroupRatio × otherMultiplier（饱和转换）。
// 快照 OtherRatios 中的 "seconds" 键被跳过（秒数已显式传入，避免重复计秒），
// user_discount 等其它附加倍率保留。seconds 钳制到 MaxTaskDurationSeconds，
// 防止上游返回荒谬时长溢出成负数。返回 (quota, ok)：ok=false 表示输入无效或分组信息缺失。
func ComputeTaskQuotaBySeconds(task *model.Task, seconds float64, pricePerSecond float64) (int, bool) {
	if seconds <= 0 || pricePerSecond <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) ||
		math.IsNaN(pricePerSecond) || math.IsInf(pricePerSecond, 0) {
		return 0, false
	}
	if seconds > float64(relaycommon.MaxTaskDurationSeconds) {
		seconds = float64(relaycommon.MaxTaskDurationSeconds)
	}

	finalGroupRatio, ok := taskFinalGroupRatio(task)
	if !ok {
		return 0, false
	}

	// OtherRatios() 已过滤非正/NaN/Inf 倍率；跳过 seconds 避免与显式秒数重复相乘
	otherMultiplier := 1.0
	if priceData := taskBillingContextPriceData(task.PrivateData.BillingContext); priceData != nil {
		for key, ratio := range priceData.OtherRatios() {
			if key == "seconds" {
				continue
			}
			otherMultiplier *= ratio
		}
	}

	quota, _ := common.QuotaFromFloatChecked(seconds * pricePerSecond * common.QuotaPerUnit * finalGroupRatio * otherMultiplier)
	return quota, true
}

// ResolveHappyWanSeconds 从上游任务结果解析 happywan 的输入/输出计费秒数。
// 上游未拆分输入/输出时长（两个字段都缺失）时，整段 usage.duration 归为输出秒数，
// 与 wan 模式口径一致，避免漏计；负值与 NaN/Inf 归零。
func ResolveHappyWanSeconds(taskResult *relaycommon.TaskInfo) (inputSeconds, outputSeconds float64) {
	if taskResult == nil {
		return 0, 0
	}
	inputSeconds = taskResult.InputDuration
	outputSeconds = taskResult.OutputDuration
	if inputSeconds <= 0 && outputSeconds <= 0 && taskResult.Duration > 0 {
		outputSeconds = taskResult.Duration
	}
	if inputSeconds < 0 || math.IsNaN(inputSeconds) || math.IsInf(inputSeconds, 0) {
		inputSeconds = 0
	}
	if outputSeconds < 0 || math.IsNaN(outputSeconds) || math.IsInf(outputSeconds, 0) {
		outputSeconds = 0
	}
	return inputSeconds, outputSeconds
}

// ComputeTaskQuotaByInputOutputSeconds 计算 happywan 按输入/输出秒数分别计价的最终额度
// （纯计算，不结算），供适配器 AdjustBillingOnComplete 按上游真实输入/输出时长 × 实际
// 分辨率档的输入/输出单价重算。
// 公式：(inputSeconds × inputPrice + outputSeconds × outputPrice) × QuotaPerUnit ×
// finalGroupRatio × otherMultiplier（饱和转换）。快照 OtherRatios 中的 "seconds" 键被跳过
// （秒数已显式传入），user_discount 等其它附加倍率保留。两个秒数各自钳制到
// MaxTaskDurationSeconds，防止上游返回荒谬时长溢出成负数。
// 返回 (quota, ok)：ok=false 表示输入无效、总价为 0 或分组信息缺失。
func ComputeTaskQuotaByInputOutputSeconds(task *model.Task, inputSeconds, outputSeconds, inputPrice, outputPrice float64) (int, bool) {
	for _, v := range []float64{inputSeconds, outputSeconds, inputPrice, outputPrice} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
	}
	if inputSeconds < 0 || outputSeconds < 0 || inputPrice < 0 || outputPrice < 0 {
		return 0, false
	}
	maxSeconds := float64(relaycommon.MaxTaskDurationSeconds)
	inputSeconds = min(inputSeconds, maxSeconds)
	outputSeconds = min(outputSeconds, maxSeconds)
	cost := inputSeconds*inputPrice + outputSeconds*outputPrice
	if cost <= 0 {
		return 0, false
	}

	finalGroupRatio, ok := taskFinalGroupRatio(task)
	if !ok {
		return 0, false
	}

	otherMultiplier := 1.0
	if priceData := taskBillingContextPriceData(task.PrivateData.BillingContext); priceData != nil {
		for key, ratio := range priceData.OtherRatios() {
			if key == "seconds" {
				continue
			}
			otherMultiplier *= ratio
		}
	}

	quota, _ := common.QuotaFromFloatChecked(cost * common.QuotaPerUnit * finalGroupRatio * otherMultiplier)
	return quota, true
}

// computeTaskQuotaByTokens 计算任务按 token 的最终额度（纯计算，不结算）。
// 公式：totalTokens × modelRatio × finalGroupRatio × otherMultiplier（饱和转换，防止溢出成负数）。
// 返回 (quota, clamp, reason, ok)：ok=false 表示无法重算（token<=0 / 模型未配倍率 / 分组缺失）。
func computeTaskQuotaByTokens(task *model.Task, totalTokens int) (int, *common.QuotaClamp, string, bool) {
	if totalTokens <= 0 {
		return 0, nil, "", false
	}

	modelName := taskModelName(task)

	// 获取模型价格和倍率
	modelRatio, hasRatioSetting, _ := ratio_setting.GetModelRatio(modelName)
	// seedance 绝对单价模式（管理员已配置 seedance_config）：倍率以提交/结算快照中按
	// 档价（每百万 token 实际单价/2）合成的值为准（AdjustSeedanceBillingOnComplete 已按
	// 响应分辨率覆盖快照），不再使用 ModelRatio×video_input 相对公式，也不要求配置 ModelRatio。
	if bc := task.PrivateData.BillingContext; bc != nil && bc.ModelRatio > 0 &&
		billing_setting.GetBillingMode(modelName) == billing_setting.BillingModeSeedance {
		if _, ok := billing_setting.GetSeedanceConfig(modelName); ok {
			modelRatio = bc.ModelRatio
			hasRatioSetting = true
		}
	}
	// 只有配置了倍率(非固定价格)时才按 token 重新计费
	if !hasRatioSetting || modelRatio <= 0 {
		return 0, nil, "", false
	}

	// 获取用户和组的倍率信息
	group := task.Group
	if group == "" {
		user, err := model.GetUserById(task.UserId, false)
		if err == nil {
			group = user.Group
		}
	}
	if group == "" {
		return 0, nil, "", false
	}

	groupRatio := ratio_setting.GetGroupRatio(group)
	userGroupRatio, hasUserGroupRatio := ratio_setting.GetGroupGroupRatio(group, group)

	var finalGroupRatio float64
	if hasUserGroupRatio {
		finalGroupRatio = userGroupRatio
	} else {
		finalGroupRatio = groupRatio
	}

	// 计算 OtherRatios 乘积（视频折扣、时长等）
	otherMultiplier := 1.0
	if priceData := taskBillingContextPriceData(task.PrivateData.BillingContext); priceData != nil {
		otherMultiplier = priceData.OtherRatioMultiplier()
	}

	// 计算实际应扣费额度: totalTokens * modelRatio * groupRatio * otherMultiplier（饱和转换，防止溢出成负数）
	actualQuota, clamp := common.QuotaFromFloatChecked(float64(totalTokens) * modelRatio * finalGroupRatio * otherMultiplier)

	reason := fmt.Sprintf("token重算：tokens=%d, modelRatio=%.2f, groupRatio=%.2f, otherMultiplier=%.4f", totalTokens, modelRatio, finalGroupRatio, otherMultiplier)
	return actualQuota, clamp, reason, true
}

// computeTaskOfficialQuota 从最终 BillingContext 与上游真实用量推导纯模型官方价
// （分组倍率取 1、剔除 user_discount；秒数/分辨率等官方倍率保留），供上游支付快照。
// 与 computeTaskQuotaByTokens / ComputeTaskQuotaBySeconds 同构，必须在 adaptor
// 调整 BillingContext（如 seedance 按响应分辨率覆盖倍率）之后调用。
// ok=false 表示无法纯算（上下文缺失/按次任务/用量缺失），调用方不记录上游金额。
func computeTaskOfficialQuota(task *model.Task, taskResult *relaycommon.TaskInfo) (decimal.Decimal, bool) {
	bc := task.PrivateData.BillingContext
	if bc == nil || bc.PerCallBilling || taskResult == nil {
		return decimal.Decimal{}, false
	}
	modelName := taskModelName(task)

	// wan 按秒档价：官方价 = 真实秒数 × 响应分辨率档价 × QuotaPerUnit × 官方倍率。
	if billing_setting.GetBillingMode(modelName) == billing_setting.BillingModeWan {
		resolution := strings.TrimSpace(taskResult.Resolution)
		if resolution == "" || taskResult.Duration <= 0 {
			return decimal.Decimal{}, false
		}
		tierPrice, ok := billing_setting.GetWanTierPrice(modelName, resolution)
		if !ok {
			return decimal.Decimal{}, false
		}
		seconds := taskResult.Duration
		if seconds > float64(relaycommon.MaxTaskDurationSeconds) {
			seconds = float64(relaycommon.MaxTaskDurationSeconds)
		}
		otherMultiplier := 1.0
		if priceData := taskBillingContextPriceData(bc); priceData != nil {
			for key, ratio := range priceData.OtherRatios() {
				// seconds 已显式计入，user_discount 是售价侧折扣，均剔除
				if key == "seconds" || key == relaycommon.OtherRatioUserDiscount {
					continue
				}
				otherMultiplier *= ratio
			}
		}
		return decimal.NewFromFloat(seconds).
			Mul(decimal.NewFromFloat(tierPrice)).
			Mul(decimal.NewFromFloat(common.QuotaPerUnit)).
			Mul(decimal.NewFromFloat(otherMultiplier)), true
	}

	// happywan 按输入/输出秒数分别计价：官方价 = (输入秒 × 输入档价 + 输出秒 × 输出档价)
	// × QuotaPerUnit × 官方倍率。
	if billing_setting.GetBillingMode(modelName) == billing_setting.BillingModeHappyWan {
		tier, ok := billing_setting.GetHappyWanTierPrice(modelName, strings.TrimSpace(taskResult.Resolution))
		if !ok {
			return decimal.Decimal{}, false
		}
		inputSeconds, outputSeconds := ResolveHappyWanSeconds(taskResult)
		if inputSeconds <= 0 && outputSeconds <= 0 {
			return decimal.Decimal{}, false
		}
		otherMultiplier := 1.0
		if priceData := taskBillingContextPriceData(bc); priceData != nil {
			for key, ratio := range priceData.OtherRatios() {
				// seconds 已显式计入，user_discount 是售价侧折扣，均剔除
				if key == "seconds" || key == relaycommon.OtherRatioUserDiscount {
					continue
				}
				otherMultiplier *= ratio
			}
		}
		return decimal.NewFromFloat(inputSeconds).Mul(decimal.NewFromFloat(tier.Input)).
			Add(decimal.NewFromFloat(outputSeconds).Mul(decimal.NewFromFloat(tier.Output))).
			Mul(decimal.NewFromFloat(common.QuotaPerUnit)).
			Mul(decimal.NewFromFloat(otherMultiplier)), true
	}

	// token 计费：官方价 = 上游真实 tokens × 模型倍率 × 官方倍率。
	// 被用户 token 费率缩放过的任务（seedance）用缩放前原始 tokens：上游按真实用量收钱。
	totalTokens := taskResult.TotalTokens
	if scale := task.TokenRateScale; scale != nil && scale.OriginalTotalTokens > 0 {
		totalTokens = int(scale.OriginalTotalTokens)
	}
	if totalTokens <= 0 {
		return decimal.Decimal{}, false
	}
	modelRatio, hasRatioSetting, _ := ratio_setting.GetModelRatio(modelName)
	// seedance 绝对单价模式：倍率以结算快照（已按响应分辨率覆盖）为准
	if bc.ModelRatio > 0 && billing_setting.GetBillingMode(modelName) == billing_setting.BillingModeSeedance {
		if _, ok := billing_setting.GetSeedanceConfig(modelName); ok {
			modelRatio = bc.ModelRatio
			hasRatioSetting = true
		}
	}
	if !hasRatioSetting || modelRatio <= 0 {
		return decimal.Decimal{}, false
	}
	otherMultiplier := 1.0
	if priceData := taskBillingContextPriceData(bc); priceData != nil {
		for key, ratio := range priceData.OtherRatios() {
			if key == relaycommon.OtherRatioUserDiscount {
				continue
			}
			otherMultiplier *= ratio
		}
	}
	return decimal.NewFromInt(int64(totalTokens)).
		Mul(decimal.NewFromFloat(modelRatio)).
		Mul(decimal.NewFromFloat(otherMultiplier)), true
}

// backfillTaskUpstreamPaid 终态结算后把上游支付快照回填进预扣消费日志行
// （上游对账唯一计入行）并写入任务独立列。已快照（按次提交/前次结算/
// SUCCESS→SUCCESS 补偿重放）直接跳过：调用时点快照是权威，不重算不重复
// 累加 quota_data 上游成本。历史行无标记列时按 paid/ratio 非零兜底。
func backfillTaskUpstreamPaid(ctx context.Context, task *model.Task, taskResult *relaycommon.TaskInfo) {
	if task.UpstreamSnapshotted || task.UpstreamPaidQuota != 0 || task.UpstreamDiscount > 0 {
		return
	}
	officialQuota, ok := computeTaskOfficialQuota(task, taskResult)
	if !ok {
		return
	}
	snapshot, ok := computeUpstreamSnapshot(task.ChannelId, taskModelName(task), officialQuota)
	if !ok {
		return
	}
	official, officialClamp := common.QuotaFromDecimalChecked(officialQuota)
	if snapshot.Clamp == nil {
		snapshot.Clamp = officialClamp
	}
	if _, err := model.UpdateTaskConsumeLogUpstreamPaid(task.TaskID, snapshot.Paid, snapshot.Ratio, official, snapshot.Receivable, snapshot.Deducted, snapshot.FullPrice, snapshot.Offpeak, snapshot.Clamp); err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("回填任务上游支付快照失败 task %s: %s", task.TaskID, err.Error()))
	}
	if err := task.UpdateUpstreamPaid(snapshot.Paid, snapshot.Ratio, snapshot.Receivable, snapshot.Deducted); err != nil {
		logger.LogWarn(ctx, fmt.Sprintf("写入任务上游支付快照失败 task %s: %s", task.TaskID, err.Error()))
	}
	// token/秒计任务提交时还没有快照，预扣的 quota_data 行上游为 0；结算算出快照后
	// 补一条仅含上游成本的修正行（落到提交小时桶），供运营工作台聚合上游成本。
	if common.DataExportEnabled {
		username, _ := model.GetUsernameById(task.UserId, false)
		orgId := 0
		if resolvedOrgId, _, err := model.GetUserOrgContext(task.UserId); err == nil {
			orgId = resolvedOrgId
		}
		nodeName := task.PrivateData.NodeName
		if nodeName == "" {
			nodeName = common.NodeName
		}
		model.LogQuotaData(model.QuotaDataLogParams{
			UserID:            task.UserId,
			OrgId:             orgId,
			Username:          username,
			ModelName:         taskModelName(task),
			CreatedAt:         task.SubmitTime,
			UseGroup:          task.Group,
			TokenID:           task.PrivateData.TokenId,
			ChannelID:         task.ChannelId,
			NodeName:          nodeName,
			Adjustment:        true,
			UpstreamPaidQuota: snapshot.Paid,
		})
	}
}
