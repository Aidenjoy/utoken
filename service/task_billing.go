package service

import (
	"context"
	"encoding/base64"
	"fmt"
	"maps"
	"math"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relay/channel/task/taskcommon"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

// LogTaskConsumption 记录任务消费日志和统计信息（仅记录，不涉及实际扣费）。
// 实际扣费已由 BillingSession（PreConsumeBilling + SettleBilling）完成。
// task 写入 other（task_id/上游任务号），供计费视图把后续差额结算/退款日志折叠回本行。
func LogTaskConsumption(c *gin.Context, info *relaycommon.RelayInfo, task *model.Task) {
	tokenName := c.GetString("token_name")
	logContent := []*common.Message{common.NewMessage("Action {{action}}", map[string]any{"action": info.Action})}
	// 支持任务仅按次计费
	if common.StringsContains(constant.TaskPricePatches, info.OriginModelName) {
		logContent = append(logContent, common.NewMessage("Billed per request"))
	} else {
		var contents []string
		if otherRatios := info.PriceData.OtherRatios(); len(otherRatios) > 0 {
			for key, ra := range otherRatios {
				if 1.0 != ra {
					contents = append(contents, fmt.Sprintf("%s: %.2f", key, ra))
				}
			}
		}
		if snap := info.TieredBillingSnapshot; snap != nil {
			for key, value := range snap.UsageFacts {
				contents = append(contents, fmt.Sprintf("%s: %v", key, value))
			}
		}
		if len(contents) > 0 {
			logContent = append(logContent, common.NewMessage("Billing parameters: {{params}}", map[string]any{"params": strings.Join(contents, ", ")}))
		}
	}
	other := model.NewLogOther()
	other.SetPublic("is_task", true)
	appendBillingInfo(info, other)
	other.SetPublic("request_path", c.Request.URL.Path)
	if taskDeliveredInline(c, task) {
		other.SetPublic("task_sync", true)
	}
	other.SetPublic("model_price", info.PriceData.ModelPrice)
	if info.PriceData.ModelRatio > 0 {
		other.SetPublic("model_ratio", info.PriceData.ModelRatio)
	}
	other.SetPublic("group_ratio", info.PriceData.GroupRatioInfo.GroupRatio)
	if info.PriceData.GroupRatioInfo.HasSpecialRatio {
		other.SetPublic("user_group_ratio", info.PriceData.GroupRatioInfo.GroupSpecialRatio)
	}
	if info.IsModelMapped {
		other.SetPublic("is_model_mapped", true)
		other.SetPublic("upstream_model_name", info.UpstreamModelName)
	}
	if snap := info.TieredBillingSnapshot; snap != nil {
		other.SetPublic("billing_mode", "tiered_expr")
		other.SetPublic("expr_b64", base64.StdEncoding.EncodeToString([]byte(snap.ExprString)))
		other.SetPublic("matched_tier", snap.EstimatedTier)
		if len(snap.UsageFacts) > 0 {
			other.SetPublic("usage_facts", snap.UsageFacts)
		}
		setTaskImageCount(other, snap.UsageFacts["image_count"])
	} else {
		setTaskImageCount(other, info.PriceData.OtherRatios()["image_count"])
	}
	appendTaskLogInfo(task, other)
	attachQuotaSaturation(c, info, other)
	appendModelDiscountInfo(other, info.ModelDiscountRatio(), info.QuotaBeforeUserDiscount)
	// 按次任务提交即精确计费，直接快照上游支付；token/秒任务提交只有预估额度，
	// 快照留到终态结算按真实用量回填（backfillTaskUpstreamPaid）。
	if info.PriceData.UsePrice || common.StringsContains(constant.TaskPricePatches, info.OriginModelName) {
		AttachUpstreamPaidPerCall(other, info.ChannelId, info.OriginModelName, info.PriceData.ModelPrice)
	}
	if len(info.RequestPluginSteps) > 0 {
		other.SetAdmin("request_plugins", info.RequestPluginSteps)
	}
	appendRequestPluginRecord(info, other)
	model.RecordConsumeLog(c, info.UserId, model.RecordConsumeLogParams{
		ChannelId: info.ChannelId,
		ModelName: info.OriginModelName,
		TokenName: tokenName,
		Quota:     info.PriceData.Quota,
		Content:   logContent,
		TokenId:   info.TokenId,
		Group:     info.UsingGroup,
		Other:     other,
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
		logger.LogWarn(ctx, common.LogText("failed to get token (tokenId=%d, task=%s): %s", tokenId, taskID, err.Error()))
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
func taskAdjustFunding(task *model.Task, delta int64) (*common.QuotaClamp, error) {
	if taskIsSubscription(task) {
		// 任务结算属于“事后差额”，必须用 main 新增的 SettleUserSubscriptionDelta：
		// 超过剩余点数的正差额填到 AmountTotal 并记录未覆盖部分，而不是像预约
		// 路径（PostConsumeUserSubscriptionDelta）那样直接拒绝。否则超限任务会
		// 永远停在“差额结算失败”，资金与日志对不上账。
		_, err := model.SettleUserSubscriptionDelta(task.PrivateData.SubscriptionId, delta)
		return nil, err
	}
	if task.PrivateData.BillingSource == BillingSourceOrganization {
		// 企业计费的差额/退款必须回到企业池并同步成员子额度用量，
		// 不能落到成员个人钱包。旧任务未持久化 OrgId 时按当前成员关系回落。
		orgId := task.PrivateData.OrgId
		if orgId <= 0 {
			org, _, err := model.GetActiveOrganizationForUser(task.UserId)
			if err != nil {
				return nil, err
			}
			if org != nil {
				orgId = org.Id
			}
		}
		if orgId <= 0 {
			return nil, fmt.Errorf("task %s billed by organization but org id unresolved", task.TaskID)
		}
		if delta > 0 {
			return nil, model.ConsumeOrgQuota(orgId, task.UserId, delta)
		}
		return nil, model.RefundOrgQuota(orgId, task.UserId, -delta)
	}
	if task.PrivateData.BillingSource == BillingSourceCoupon {
		if task.PrivateData.CouponId <= 0 {
			return nil, fmt.Errorf("task %s billed by coupon but coupon id missing", task.TaskID)
		}
		// requestId 留空：record.post_delta 只跟踪请求级结算，任务差额单独走券余额。
		return model.SettleCouponDelta(task.PrivateData.CouponId, "", delta)
	}
	if delta > 0 {
		return nil, model.DecreaseUserQuota(task.UserId, delta, false)
	}
	return nil, model.IncreaseUserQuota(task.UserId, -delta, false)
}

// taskAdjustTokenQuota 调整任务的令牌额度，delta > 0 表示扣费，delta < 0 表示退还。
// 无限额度令牌没有余额上限，跳过令牌级调整（与预扣费旁路对称），
// 否则结算会把 remain_quota 越扣越负、退费又把它抬回，账目无意义且会触发余额不足告警。
func taskAdjustTokenQuota(ctx context.Context, task *model.Task, delta int64) {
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
		logger.LogWarn(ctx, common.LogText("failed to adjust token quota (delta=%d, task=%s): %s", delta, task.TaskID, err.Error()))
	}
}

// settleTaskFundingWithRetry 以指数退避重试调整任务资金来源。
//
// 差额结算的资金调整（补扣/退款）失败会导致账目不平：补扣失败平台少收钱，
// 退款失败用户被多扣。这类失败通常是瞬时故障（DB 连接抖动、行锁超时），
// 重试可解决；重试耗尽则记录 recovery 日志，供管理员按 task_id 人工对账。
func settleTaskFundingWithRetry(ctx context.Context, task *model.Task, delta int64) (*common.QuotaClamp, error) {
	const maxAttempts = 3
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		clamp, err := taskAdjustFunding(task, delta)
		if err == nil {
			return clamp, nil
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
	return nil, lastErr
}

// taskBillingOther 从 task 的 BillingContext 构建日志 Other 字段。
func taskBillingOther(task *model.Task) *model.LogOther {
	other := model.NewLogOther()
	// 前端列表按 is_task 选择任务档位渲染分支，缺失会把差额/退款日志误判成普通 relay 动态计费
	other.SetPublic("is_task", true)
	other.SetPublic("billing_source", task.PrivateData.BillingSource)
	if task.PrivateData.BillingSource == BillingSourceCoupon && task.PrivateData.CouponId > 0 {
		other.SetPublic("coupon_id", task.PrivateData.CouponId)
	}
	if bc := task.PrivateData.BillingContext; bc != nil {
		other.SetPublic("model_price", bc.ModelPrice)
		if bc.ModelRatio > 0 {
			other.SetPublic("model_ratio", bc.ModelRatio)
		}
		other.SetPublic("group_ratio", bc.GroupRatio)
		if priceData := taskBillingContextPriceData(bc); priceData != nil {
			for k, v := range priceData.OtherRatios() {
				if !other.SetPublic(k, v) {
					common.SysError(common.LogText("task billing other ratio key rejected: %s", k))
				}
			}
		}
		// 用户折扣额外以 discount 暴露（user_discount 是计费快照键名），
		// 使差额结算/退款日志与提交日志在前端「折扣」列上表现一致。
		if discount, ok := bc.OtherRatios[relaycommon.OtherRatioUserDiscount]; ok && discount > 0 && discount < 1 {
			other.SetPublic("discount", discount)
		}
		if snap := bc.TieredSnapshot; snap != nil {
			other.SetPublic("billing_mode", "tiered_expr")
			other.SetPublic("expr_b64", base64.StdEncoding.EncodeToString([]byte(snap.ExprString)))
			other.SetPublic("matched_tier", snap.EstimatedTier)
			if len(snap.UsageFacts) > 0 {
				other.SetPublic("usage_facts", snap.UsageFacts)
			}
			setTaskImageCount(other, snap.UsageFacts["image_count"])
		} else if priceData := taskBillingContextPriceData(bc); priceData != nil {
			setTaskImageCount(other, priceData.OtherRatios()["image_count"])
		}
	}
	props := task.Properties
	if props.UpstreamModelName != "" && props.UpstreamModelName != props.OriginModelName {
		other.SetPublic("is_model_mapped", true)
		other.SetPublic("upstream_model_name", props.UpstreamModelName)
	}
	if props.RequestURL != "" {
		other.SetPublic("request_url", props.RequestURL)
	}
	// 上游返回的视频计费秒数（wan/seedance）：结算/退款行与预扣回填行保持一致展示。
	if seconds := task.PrivateData.VideoSeconds; seconds > 0 {
		other.SetPublic("video_seconds", seconds)
	}
	// token 费率缩放前的原始用量与费率是超管对账数据，写入 admin_info（非管理员视图整体剥离）。
	if scale := task.TokenRateScale; scale != nil {
		other.SetAdmin("token_rate_scale", scale)
	}
	appendTaskLogInfo(task, other)
	return other
}

// setTaskImageCount publishes the billed image quantity of an image task as
// other.image_count, the same field the HTTP image relay writes, so the log
// detail shows one "billable image count" regardless of the serving path. The
// value is a host-validated count fact (at most dto.MaxImageN), never a quota.
func setTaskImageCount(other *model.LogOther, value any) {
	count, ok := value.(float64)
	if !ok || count < 0 || count > float64(dto.MaxImageN) {
		return
	}
	other.SetPublic("image_count", common.QuotaRound(count))
}

// taskDeliveredInline reports whether the submitting HTTP request itself
// returns the task deliverable: the upstream completed immediately, or the
// request came through the synchronous OpenAI Images protocol, where the host
// waits for an asynchronous upstream task before answering. The usage log
// presents such requests as synchronous instead of as asynchronous jobs.
func taskDeliveredInline(c *gin.Context, task *model.Task) bool {
	if task != nil && (task.Status == model.TaskStatusSuccess || task.Status == model.TaskStatusFailure) {
		return true
	}
	pinnedValue, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint)
	if !exists {
		return false
	}
	pinned, ok := pinnedValue.(jsplugin.PinnedEndpoint)
	return ok && pinned.Protocol == jsplugin.ProtocolOpenAIImage
}

func appendTaskLogInfo(task *model.Task, other *model.LogOther) {
	if task == nil || other == nil {
		return
	}
	if task.TaskID != "" {
		other.SetPublic("task_id", task.TaskID)
	}
	if task.PrivateData.ResultDiscarded {
		// The result was delivered inline and the upstream snapshot was not
		// persisted, so no artifact can be retrieved for this task.
		other.SetPublic("result_discarded", true)
	}
	if task.PrivateData.Execution != nil {
		AppendTaskPluginAuditInfo(other, task.PrivateData.Execution.TaskPlugin)
	}
	if task.PrivateData.UpstreamTaskID == "" && task.PrivateData.NodeName == "" {
		return
	}
	if task.PrivateData.UpstreamTaskID != "" {
		other.SetRoot("upstream_task_id", task.PrivateData.UpstreamTaskID)
	}
	if task.PrivateData.NodeName != "" {
		other.SetRoot("node_name", task.PrivateData.NodeName)
	}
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
// 折前差额 = 折后差额 / discount；两端都是 micro，除法不引入单位换算。
// 复用 appendModelDiscountInfo 的 NaN/边界守卫。
func attachTaskLogDiscountOriginal(other *model.LogOther, logQuota int64) {
	discount, ok := other.Snapshot()["discount"].(float64)
	if !ok || logQuota <= 0 {
		return
	}
	original, _ := common.MicroFromDecimal(decimal.NewFromInt(logQuota).Div(decimal.NewFromFloat(discount)))
	appendModelDiscountInfo(other, discount, original)
}

// RefundTaskQuota 统一的任务失败退款逻辑。
// 当异步任务失败时，将预扣的 quota 退还给用户（支持钱包、订阅、企业池和代金券），并退还令牌额度。
//
// 退款必须恰好执行一次：后台轮询、超时清扫与客户端实时查询（GET 任务详情）都会对
// 同一个失败任务调用本函数，而资金退还是 quota += N 的非幂等操作。因此先原子认领
// 预扣额度（CAS 置零，见 model.Task.ClaimRefundQuota），认领失败即已退过，直接跳过。
//
// usage 可选传入上游真实 token 用量（prompt, completion）：整单退款日志据此
// 负向冲销预扣回填行，上游对账才能把失败任务净额归零；调用点无用量时省略。
// 返回资金是否已退还（含此前已退过的幂等情形）；失败时认领已归还，可重试。
func RefundTaskQuota(ctx context.Context, task *model.Task, reason string, usage ...int) bool {
	quota, err := task.ClaimRefundQuota()
	if err != nil {
		logger.LogError(ctx, common.LogText("failed to claim the refund quota, task %s: %s", task.TaskID, err.Error()))
		return false
	}
	if quota == 0 {
		logger.LogInfo(ctx, common.LogText("task %s pre-consumed quota was already refunded, skipping", task.TaskID))
		return true
	}

	// 1. 退还资金来源（钱包、订阅、企业池或代金券）
	clamp, err := taskAdjustFunding(task, -quota)
	if err != nil {
		logger.LogWarn(ctx, common.LogText("failed to refund the funding source, task %s: %s", task.TaskID, err.Error()))
		// 归还认领，让后续重试仍能退款；归还失败则登记待人工对账
		if restoreErr := task.RestoreRefundQuota(quota); restoreErr != nil {
			logger.LogError(ctx, fmt.Sprintf(
				"[BILLING_RECOVERY] 退款失败且额度认领归还未成功，需人工对账: task_id=%s user_id=%d quota=%d billing_source=%s err=%s",
				task.TaskID, task.UserId, quota, task.PrivateData.BillingSource, restoreErr.Error(),
			))
		}
		return false
	}

	// 2. 退还令牌额度
	taskAdjustTokenQuota(ctx, task, -quota)

	// 3. 减少已用额度统计（退款不影响请求次数；订阅/企业池付费不动个人钱包）
	if !taskIsSubscription(task) && !taskIsOrganization(task) {
		model.DecreaseUserUsedQuota(task.UserId, quota)
	}
	if !taskIsSubscription(task) {
		model.UpdateChannelUsedQuota(task.ChannelId, -quota)
	}

	// 4. 记录日志
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetPublic("reason", reason)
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
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:             task.UserId,
		LogType:            model.LogTypeRefund,
		Content:            nil,
		ChannelId:          task.ChannelId,
		ModelName:          taskModelName(task),
		Quota:              quota,
		TokenId:            task.PrivateData.TokenId,
		Group:              task.Group,
		PromptTokens:       refundPromptTokens,
		CompletionTokens:   refundCompletionTokens,
		TokenRateScale:     task.TokenRateScale,
		Other:              other,
		NodeName:           task.PrivateData.NodeName,
		QuotaDataCreatedAt: task.SubmitTime,
		CreatedAt:          task.FinishTime,
	})
	// 退款后清除任务上的上游快照（管理端任务日志显示「—」），与日志冲销行对齐。
	// 测试渠道快照 paid=0 也要清除，靠标记判定。
	if task.UpstreamSnapshotted || task.UpstreamPaidQuota != 0 {
		if err := task.ClearUpstreamPaid(); err != nil {
			logger.LogWarn(ctx, common.LogText("failed to clear the task upstream paid snapshot, task %s: %s", task.TaskID, err.Error()))
		}
	}
	return true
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
// reason 写入日志内容（例如按 token 重算或 adaptor 调整）。
// clamps 可选：若计算 actualQuota 时发生额度饱和，将其记入日志 admin_info（仅管理员可见）。
func RecalculateTaskQuota(ctx context.Context, task *model.Task, actualQuota int64, reason *common.Message, clamps ...*common.QuotaClamp) {
	RecalculateTaskQuotaWithUsage(ctx, task, actualQuota, reason, 0, 0, clamps...)
}

// RecalculateTaskQuotaWithUsage 在差额结算的同时记录上游真实 token 用量
// （promptTokens/completionTokens，未知时传 0），使日志页 Tokens 列能展示任务真实消耗。
func RecalculateTaskQuotaWithUsage(ctx context.Context, task *model.Task, actualQuota int64, reason *common.Message, promptTokens, completionTokens int, clamps ...*common.QuotaClamp) {
	if actualQuota < 0 {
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
		logger.LogInfo(ctx, common.LogText("task %s pre-consumed quota matches the actual quota (%s, %s)",
			task.TaskID, logger.LogQuota(actualQuota), reason.Error()))
		return
	}

	logger.LogInfo(ctx, common.LogText("task %s settles the difference: delta=%s (actual %s, pre-consumed %s, %s)",
		task.TaskID,
		logger.LogQuota(quotaDelta),
		logger.LogQuota(actualQuota),
		logger.LogQuota(preConsumedQuota),
		reason.Error(),
	))

	// 调整资金来源（带重试：结算失败意味着平台少收钱或多退款，
	// 不能只记日志放过，重试耗尽后登记待人工处理的工单）
	fundingClamp, err := settleTaskFundingWithRetry(ctx, task, quotaDelta)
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
		logger.LogError(ctx, common.LogText("failed to write back the settled task quota, task %s: %s", task.TaskID, err.Error()))
	}

	// 提交阶段已经累计过一次请求；结算阶段只调整最终用量。
	var logType int
	var logQuota int64
	if quotaDelta > 0 {
		logType = model.LogTypeConsume
		logQuota = quotaDelta
		model.UpdateUserConsumption(task.UserId, quotaDelta, taskIsSubscription(task), taskIsOrganization(task), false)
	} else {
		logType = model.LogTypeRefund
		logQuota = -quotaDelta
		if !taskIsSubscription(task) && !taskIsOrganization(task) {
			model.DecreaseUserUsedQuota(task.UserId, -quotaDelta)
		}
	}
	if !taskIsSubscription(task) {
		model.UpdateChannelUsedQuota(task.ChannelId, quotaDelta)
	}
	other := taskBillingOther(task)
	other.SetPublic("task_id", task.TaskID)
	other.SetPublic("pre_consumed_quota", preConsumedQuota)
	other.SetPublic("actual_quota", actualQuota)
	if taskIsSubscription(task) {
		other.SetAdmin("subscription_base_quota", baseQuota)
		other.SetAdmin("subscription_gross_profit_percent", task.PrivateData.SubscriptionGrossProfitPercent)
	}
	attachTaskLogDiscountOriginal(other, logQuota)
	for _, clamp := range clamps {
		attachQuotaSaturationToOther(other, clamp)
	}
	model.RecordTaskBillingLog(model.RecordTaskBillingLogParams{
		UserId:           task.UserId,
		LogType:          logType,
		Content:          []*common.Message{reason},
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
		Other:              other,
		NodeName:           task.PrivateData.NodeName,
		QuotaDataCreatedAt: task.SubmitTime,
		CreatedAt:          task.FinishTime,
	})
}

// RecalculateTaskQuotaByTokens 根据实际 token 消耗重新计费（异步差额结算）。
// 当任务成功且返回了 totalTokens 时，根据模型倍率和分组倍率重新计算实际扣费额度，
// 与预扣费的差额进行补扣或退还。支持钱包和订阅计费来源。
func RecalculateTaskQuotaByTokens(ctx context.Context, task *model.Task, totalTokens int) bool {
	actualQuota, clamp, reason, ok := computeTaskQuotaByTokens(task, totalTokens)
	if !ok {
		return false
	}
	// 仅有 totalTokens 的上游（如方舟视频 completion=total）按 completion 记录
	RecalculateTaskQuotaWithUsage(ctx, task, actualQuota, reason, 0, totalTokens, clamp)
	return true
}

// ComputeTaskQuotaByTokens 是 computeTaskQuotaByTokens 的导出版（纯计算，不结算），
// 供 adaptor.AdjustBillingOnComplete 复用同一套分组倍率解析与饱和转换，避免重复实现计费公式。
// 调用前若需按响应分辨率重算 seedance 倍率，应先更新 task 的 BillingContext.OtherRatios。
// 返回 (quota, ok)：ok=false 表示模型未配置倍率或分组信息缺失，调用方应放弃重算。
func ComputeTaskQuotaByTokens(task *model.Task, totalTokens int) (int64, bool) {
	quota, _, _, ok := computeTaskQuotaByTokens(task, totalTokens)
	return quota, ok
}

// ComputeTaskQuotaBySeconds 计算 wan 按秒档价的最终额度（纯计算，不结算），
// 供 ali 适配器 AdjustBillingOnComplete 按上游真实 usage.duration × 实际分辨率档价重算。
// 公式：seconds × pricePerSecond × QuotaPerUnit × finalGroupRatio × otherMultiplier（饱和转换）。
// 快照 OtherRatios 中的 "seconds" 键被跳过（秒数已显式传入，避免重复计秒），
// user_discount 等其它附加倍率保留。seconds 钳制到 common.MaxTaskDurationSeconds，
// 防止上游返回荒谬时长溢出成负数。返回 (quota, ok)：ok=false 表示输入无效或分组信息缺失。
func ComputeTaskQuotaBySeconds(task *model.Task, seconds float64, pricePerSecond float64) (int64, bool) {
	if seconds <= 0 || pricePerSecond <= 0 || math.IsNaN(seconds) || math.IsInf(seconds, 0) ||
		math.IsNaN(pricePerSecond) || math.IsInf(pricePerSecond, 0) {
		return 0, false
	}
	if seconds > float64(common.MaxTaskDurationSeconds) {
		seconds = float64(common.MaxTaskDurationSeconds)
	}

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
	finalGroupRatio := groupRatio
	if hasUserGroupRatio {
		finalGroupRatio = userGroupRatio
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

// computeTaskQuotaByTokens 计算任务按 token 的最终额度（纯计算，不结算）。
// 公式：totalTokens × modelRatio × finalGroupRatio × otherMultiplier（饱和转换，防止溢出成负数）。
// 返回 (quota, clamp, reason, ok)：ok=false 表示无法重算（token<=0 / 模型未配倍率 / 分组缺失）。
func computeTaskQuotaByTokens(task *model.Task, totalTokens int) (int64, *common.QuotaClamp, *common.Message, bool) {
	if totalTokens <= 0 {
		return 0, nil, nil, false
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
		return 0, nil, nil, false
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
		return 0, nil, nil, false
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

	reason := common.NewMessage("Recalculated from tokens: tokens {{tokens}}, model ratio {{model_ratio}}, group ratio {{group_ratio}}, other multiplier {{other_multiplier}}", map[string]any{
		"tokens":           totalTokens,
		"model_ratio":      fmt.Sprintf("%.2f", modelRatio),
		"group_ratio":      fmt.Sprintf("%.2f", finalGroupRatio),
		"other_multiplier": fmt.Sprintf("%.4f", otherMultiplier),
	})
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
		if seconds > float64(common.MaxTaskDurationSeconds) {
			seconds = float64(common.MaxTaskDurationSeconds)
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

// EvaluateTaskCompletionUsage evaluates actual facts against the frozen task
// expression. It neither mutates the snapshot nor moves funds: synchronous
// submission and polling have different persistence and settlement barriers.
func EvaluateTaskCompletionUsage(snap *billingexpr.BillingSnapshot, facts map[string]any) (billingexpr.TieredResult, map[string]any, error) {
	if snap == nil {
		return billingexpr.TieredResult{}, nil, fmt.Errorf("task billing snapshot is missing")
	}
	usage := make(map[string]any, len(snap.UsageFacts)+len(facts))
	maps.Copy(usage, snap.UsageFacts)
	maps.Copy(usage, facts)
	result, err := billingexpr.ComputeTieredQuotaWithRequest(snap, billingexpr.TokenParams{}, billingexpr.RequestInput{Usage: usage})
	if err == nil && (result.ActualQuotaBeforeGroup < 0 || math.IsNaN(result.ActualQuotaBeforeGroup)) {
		err = fmt.Errorf("task completion expression produced an invalid cost")
	}
	return result, usage, err
}
