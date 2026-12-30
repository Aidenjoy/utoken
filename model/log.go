package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"

	"gorm.io/gorm"
)

func applyExplicitLogTextFilter(tx *gorm.DB, column string, value string) (*gorm.DB, error) {
	if value == "" {
		return tx, nil
	}
	if strings.Contains(value, "%") {
		condition, pattern, err := buildLogLikeCondition(column, value)
		if err != nil {
			return nil, err
		}
		return tx.Where(condition, pattern), nil
	}
	return tx.Where(column+" = ?", value), nil
}

func buildLogLikeCondition(column string, value string) (string, string, error) {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		pattern, err := sanitizeClickHouseLikePattern(value)
		if err != nil {
			return "", "", err
		}
		return column + " LIKE ?", pattern, nil
	}

	pattern, err := sanitizeLikePattern(value)
	if err != nil {
		return "", "", err
	}
	return column + " LIKE ? ESCAPE '!'", pattern, nil
}

func sanitizeClickHouseLikePattern(input string) (string, error) {
	input = strings.ReplaceAll(input, `\`, `\\`)
	input = strings.ReplaceAll(input, `_`, `\_`)

	if err := validateLikePattern(input); err != nil {
		return "", err
	}
	return input, nil
}

// Log 保存调用审计；Quota 是钱包金额额度，SubscriptionQuota 独立保存订阅扣减，均使用原始 quota 单位。
type Log struct {
	// BillingPurchaseAmount/Method are read-only fields for merged billing rows, never log columns.
	BillingPurchaseAmount *float64 `json:"purchase_amount,omitempty" gorm:"-"`
	BillingPaymentMethod  string   `json:"payment_method,omitempty" gorm:"-"`

	SubscriptionQuota int    `json:"subscription_quota" gorm:"type:int;not null;default:0"`
	Id                int    `json:"id" gorm:"index:idx_created_at_id,priority:2;index:idx_user_id_id,priority:2"`
	UserId            int    `json:"user_id" gorm:"index;index:idx_user_id_id,priority:1"`
	CreatedAt         int64  `json:"created_at" gorm:"bigint;index:idx_created_at_id,priority:1;index:idx_created_at_type"`
	Type              int    `json:"type" gorm:"index:idx_created_at_type"`
	Content           string `json:"content"`
	Username          string `json:"username" gorm:"index;index:index_username_model_name,priority:2;default:''"`
	TokenName         string `json:"token_name" gorm:"index;default:''"`
	ModelName         string `json:"model_name" gorm:"index;index:index_username_model_name,priority:1;default:''"`
	Quota             int    `json:"quota" gorm:"default:0"`
	PromptTokens      int    `json:"prompt_tokens" gorm:"default:0"`
	CompletionTokens  int    `json:"completion_tokens" gorm:"default:0"`
	UseTime           int    `json:"use_time" gorm:"default:0"`
	IsStream          bool   `json:"is_stream"`
	ChannelId         int    `json:"channel" gorm:"index"`
	ChannelName       string `json:"channel_name" gorm:"->"`
	ChannelInfo       string `json:"channel_info" gorm:"->"`
	TokenId           int    `json:"token_id" gorm:"default:0;index;index:idx_logs_token_id_client_request_id,priority:1"`
	Group             string `json:"group" gorm:"index"`
	Ip                string `json:"ip" gorm:"index;default:''"`
	RequestId         string `json:"request_id,omitempty" gorm:"type:varchar(64);index:idx_logs_request_id;default:''"`
	UpstreamRequestId string `json:"upstream_request_id,omitempty" gorm:"type:varchar(128);index:idx_logs_upstream_request_id;default:''"`
	ClientRequestId   string `json:"-" gorm:"type:varchar(32);index:idx_logs_token_id_client_request_id,priority:2"`
	Other             string `json:"other"`
	// TaskID 异步任务 ID（预扣/结算/退款行）。此前只存于 other JSON，按任务定位日志行只能
	// other LIKE '%"task_id":"x"%' 全表扫描，而每次查询已成功的任务都会重放结算回填（任务
	// 查询接口因此退化成秒级）。三库都无法给 JSON 内的字段建索引（同 cache_hit/task_settle
	// 先例），故加真列；写入由 createLog 从 other 派生，历史行由 backfillLogTaskID 回填。
	TaskID string `json:"task_id,omitempty" gorm:"type:varchar(191);index:idx_logs_task_id;default:''"`
	// UpstreamPromptTokens/UpstreamCompletionTokens 记录上游真实 token 用量，
	// 供渠道账单中心与上游对账。0 表示未单独记录，真实值回退
	// prompt_tokens/completion_tokens（历史数据与未被费率缩放的链路天然为 0）。
	// 目前唯一与计费 tokens 不一致的链路是 seedance 任务的用户 token 费率缩放。
	UpstreamPromptTokens     int `json:"upstream_prompt_tokens" gorm:"default:0"`
	UpstreamCompletionTokens int `json:"upstream_completion_tokens" gorm:"default:0"`
	// CacheHit 为 true 表示响应缓存回放：不打上游、quota=0，上游对账必须排除。
	// 此前只存于 other JSON，SQL 过滤跨三库不可行（同 quota_data.cache_hits 先例），
	// 故加真列；默认值由写入路径设置，不用 gorm 布尔默认 tag。
	CacheHit bool `json:"cache_hit" gorm:"index"`
	// TaskSettle 标记异步任务的差额结算行（RecalculateTaskQuota 写入）。
	// 结算行记录的是任务全量用量而非差额，任务真实用量以预扣回填行为准；
	// 上游对账（渠道账单中心）只统计 consume 且非 settle 行，排除本行避免双计。
	// 整单退款行（RefundTaskQuota）不带本标记，仅供明细审计展示。
	TaskSettle bool `json:"task_settle" gorm:"index"`
	// HttpStatus 记录 API 审计日志（type=8/9）的响应 HTTP 状态码，供通用日志列表
	// 按成功/失败筛选。此前只存于 other JSON，SQL 过滤跨三库不可行（同 cache_hit、
	// task_settle 先例），故加真列；非 API 行与历史行为 0，展示层回落 other 兜底。
	HttpStatus int `json:"http_status" gorm:"index;default:0"`
	// FundingSource 记录本行的资金来源（写入时一次算定，供统计/账单直接读原始列）：
	// coupon / subscription / organization / test_quota / balance / mixed / channel_test；
	// 空串表示历史行无法重建（由读取侧回退 other JSON 兜底）。
	// 与 cache_hit/task_settle/http_status 同理加真列：other JSON 无法跨三库 SQL 过滤。
	FundingSource string `json:"funding_source" gorm:"type:varchar(32);not null;default:''"`
	// TestQuota 是本行由钱包「测试额度」子池承担的金额，恒满足 0 <= TestQuota <= Quota
	// （退款行 quota 存正数，TestQuota 同步存正数，净额 = consume − refund）。
	// 非钱包行（券/订阅/企业池）恒为 0。
	TestQuota int `json:"test_quota" gorm:"not null;default:0"`
	// BalanceQuota 是本行由测试额度以外的资金（余额池/企业池/券/订阅）承担的金额，
	// 与 TestQuota 一起把 Quota 拆成两份，恒满足 BalanceQuota + TestQuota = Quota。
	// 例外：渠道测试行不扣任何用户/企业资金，两个子列恒为 0（求和等式对它不成立）。
	// 由 createLog 统一派生，任何写入路径都不必单独维护；历史行由清洗任务回填。
	BalanceQuota int `json:"balance_quota" gorm:"not null;default:0"`
}

// UpstreamTokenUsage 返回上游对账口径的真实 token 用量：
// 任务差额结算行计 0（用量以预扣回填行为准），其余行优先取 upstream 列，
// 为 0 时回退计费 tokens 列（两者在无费率缩放时相等）。
func (log *Log) UpstreamTokenUsage() (prompt, completion int) {
	if log.TaskSettle {
		return 0, 0
	}
	prompt, completion = log.PromptTokens, log.CompletionTokens
	if log.UpstreamPromptTokens > 0 {
		prompt = log.UpstreamPromptTokens
	}
	if log.UpstreamCompletionTokens > 0 {
		completion = log.UpstreamCompletionTokens
	}
	return prompt, completion
}

// don't use iota, avoid change log type value
const (
	LogTypeUnknown = 0
	LogTypeTopup   = 1
	LogTypeConsume = 2
	LogTypeManage  = 3
	LogTypeSystem  = 4
	LogTypeError   = 5
	LogTypeRefund  = 6
	LogTypeLogin   = 7
	// LogTypeApiCall 非计费 API 调用审计行（素材库写类接口），quota 恒为 0，
	// 不计入消费/对账统计（均按 type=2/6 过滤）。
	LogTypeApiCall = 8
	// LogTypeApiQuery 查询类 API 调用审计行（素材库查询接口，客户端高频轮询），quota 恒为 0。
	// 与写类（LogTypeApiCall）分型：写入走缓冲批量落库（见 log_api_call_buffer.go），
	// 避免轮询高峰逐条 INSERT；受系统设置 LogQueryApiCallEnabled 开关门控。
	LogTypeApiQuery = 9
)

func ensureLogRequestId(log *Log) {
	if log != nil && log.RequestId == "" {
		log.RequestId = common.NewRequestId()
	}
}

// ensureLogTaskID 从 other JSON 派生 task_id 真列。所有写日志的路径都只往 other 塞
// task_id（预扣/结算/退款），在此统一落列，读侧才能走索引；显式赋值优先。
func ensureLogTaskID(log *Log) {
	if log == nil || log.TaskID != "" || strings.TrimSpace(log.Other) == "" {
		return
	}
	var other struct {
		TaskID string `json:"task_id"`
	}
	if err := common.UnmarshalJsonStr(log.Other, &other); err != nil {
		return
	}
	log.TaskID = other.TaskID
}

// taskIDOtherLike 构造按 other JSON 定位任务日志行的 LIKE 模式（ClickHouse 与回退共用）。
func taskIDOtherLike(taskID string) string {
	return fmt.Sprintf(`%%"task_id":"%s"%%`, taskID)
}

// taskLogScope 给查询加上「定位某任务日志行」的条件。
// 关系型库走 task_id 真列（命中 idx_logs_task_id）；ClickHouse 日志表按 other LIKE
// 过滤（列存下全列扫描代价可接受，且历史行未回填真列）。
// prefix 为列名前缀：列表查询带 join 时传 "logs." 避免歧义，单表查询传空串。
func taskLogScope(tx *gorm.DB, taskID, prefix string) *gorm.DB {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		return tx.Where(prefix+"other LIKE ?", taskIDOtherLike(taskID))
	}
	return tx.Where(prefix+"task_id = ?", taskID)
}

// taskPreConsumeLog 定位任务最早的 consume 日志行（预扣行），用量/秒数/请求 ID/上游快照
// 的读写共用这一个入口。结算行（task_settle=true）与退款行（type=refund）必须排除：
// 读侧改走 task_id 真列后，若预扣行尚未回填而结算行已带列，索引查询会命中结算行并把
// 数据写错行。索引查询落空时回退 other LIKE（历史行未回填或回填失败），结算与退款口径
// 与改造前一致；回填完成后回退不再触发。ClickHouse 无 task_id/task_settle 列，保持 LIKE。
func taskPreConsumeLog(taskID string) (*Log, error) {
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		pre := &Log{}
		err := LOG_DB.Where("type = ?", LogTypeConsume).
			Where("other LIKE ?", taskIDOtherLike(taskID)).
			Order("id ASC").First(pre).Error
		return pre, err
	}
	preConsume := func() *gorm.DB {
		return LOG_DB.Where("type = ?", LogTypeConsume).
			Where("task_settle IS NULL OR task_settle = ?", false)
	}
	pre := &Log{}
	err := preConsume().Where("task_id = ?", taskID).Order("id ASC").First(pre).Error
	if err == nil || !errors.Is(err, gorm.ErrRecordNotFound) {
		return pre, err
	}
	pre = &Log{}
	err = preConsume().Where("other LIKE ?", taskIDOtherLike(taskID)).Order("id ASC").First(pre).Error
	return pre, err
}

func createLog(log *Log) error {
	ensureLogRequestId(log)
	ensureLogTaskID(log)
	if log.Quota > 0 {
		if log.TestQuota < 0 {
			log.TestQuota = 0
		}
		if log.TestQuota > log.Quota {
			log.TestQuota = log.Quota
		}
	} else {
		// 金额为 0 或负数（管理类审计行）不涉及两个子池，测试金额恒 0。
		log.TestQuota = 0
	}
	log.BalanceQuota = log.Quota - log.TestQuota
	if log.FundingSource == FundingSourceChannelTest {
		// 渠道测试行不扣任何用户/企业资金：两个子列恒 0，不能把名义金额记到任一池子上。
		log.TestQuota = 0
		log.BalanceQuota = 0
	}
	return LOG_DB.Create(log).Error
}

func clickHouseLogOrder(prefix string) string {
	return prefix + "created_at desc, " + prefix + "request_id desc"
}

func assignDisplayLogIds(logs []*Log, startIdx int) {
	for i := range logs {
		logs[i].Id = startIdx + i + 1
	}
}

// StripAdminOnlyLogFields 就地剥离普通用户与代理商不应看到的上游/内部字段：渠道、
// 上游请求标识与原始 tokens，Other 内的上游地址、模型映射、协议转换、管理员审计信息，
// 以及全部内部费率/单价/分层计费表达式与任务倍率（时长、分辨率、张数等）。
// 用户自身的零售折扣与折前原价（discount/original_quota）保留，供「原价 / 折扣」列展示。
// 费率只对超管对账有意义，普通用户/令牌/代理商/企业管理员经日志 F12 都不应能反推成本口径。
// 与 formatUserLogs 的区别是不重排展示 id，
// 因此适用于按时间排序、需保持原始 id 的场景（如代理商账单消耗复用 GetBillingConsumption
// 返回的原始日志）。
func StripAdminOnlyLogFields(logs []*Log) {
	for i := range logs {
		logs[i].ChannelId = 0
		logs[i].ChannelName = ""
		logs[i].ChannelInfo = ""
		logs[i].TokenId = 0
		logs[i].UpstreamRequestId = ""
		logs[i].ClientRequestId = ""
		logs[i].UpstreamPromptTokens = 0
		logs[i].UpstreamCompletionTokens = 0
		logs[i].Content = sanitizeUserLogContent(logs[i].Content)
		var otherMap map[string]interface{}
		otherMap, _ = common.StrToMap(logs[i].Other)
		if otherMap != nil {
			// Remove admin-only debug fields.
			delete(otherMap, "admin_info")
			delete(otherMap, "channel_id")
			delete(otherMap, "channel_name")
			delete(otherMap, "channel_type")
			// Remove operation-audit details (operator/route info), admin-only.
			delete(otherMap, "audit_info")
			// delete(otherMap, "reject_reason")
			delete(otherMap, "stream_status")
			delete(otherMap, "request_url")
			delete(otherMap, "request_conversion")
			delete(otherMap, "is_model_mapped")
			delete(otherMap, "upstream_model_name")
			// Remove internal billing rates: every *_ratio* / *_price* multiplier and unit
			// price (Contains, not HasSuffix, so variants like cache_creation_ratio_5m are
			// caught), resolution-keyed ratios, tiered-billing expressions, and the task
			// OtherRatios expanded to top level (duration/resolution/count multipliers).
			for key := range otherMap {
				if strings.Contains(key, "_ratio") || strings.Contains(key, "_price") ||
					strings.HasPrefix(key, "resolution-") {
					delete(otherMap, key)
				}
			}
			for _, key := range userHiddenBillingKeys {
				delete(otherMap, key)
			}
		}
		logs[i].Other = common.MapToJsonStr(otherMap)
	}
}

// userHiddenBillingKeys 是不带 _ratio/_price 后缀、却仍暴露内部计费口径的 Other 键：
// 分层计费表达式，以及任务提交/结算展开到顶层的时长、尺寸、张数等倍率。
// 注意：discount/original_quota 不在此列——它们是用户自己的零售折扣与折前原价
// （非上游成本口径），前端「原价 / 折扣」两列对普通用户也依赖这两个键展示。
var userHiddenBillingKeys = []string{
	"billing_mode", "expr_b64", "matched_tier",
	"user_discount", "seconds", "size", "n", "duration", "video_input", "prompt_extend",
}

// sanitizeUserLogContent 剥离任务计费日志正文里嵌入的费率/倍率明细，仅保留动作标签，
// 避免普通用户经日志内容反推内部计费公式。覆盖两类写入：提交日志的
// 「, 计算参数：seconds: 4.00, size: 1.67」与差额结算的
// 「token重算：tokens=..., modelRatio=..., groupRatio=..., otherMultiplier=...」。
// 超管视图不走 StripAdminOnlyLogFields，正文原样保留供对账。
func sanitizeUserLogContent(content string) string {
	if idx := strings.Index(content, "计算参数"); idx != -1 {
		content = strings.TrimRight(content[:idx], ", ，、 ")
	}
	for _, marker := range []string{"modelRatio=", "groupRatio=", "otherMultiplier=", "modelPrice=", "completionRatio="} {
		idx := strings.Index(content, marker)
		if idx == -1 {
			continue
		}
		if sep := strings.LastIndexAny(content[:idx], "：:"); sep != -1 {
			content = content[:sep]
		} else {
			content = content[:idx]
		}
		content = strings.TrimRight(content, ", ，、 ")
		break
	}
	return content
}

func formatUserLogs(logs []*Log, startIdx int) {
	StripAdminOnlyLogFields(logs)
	assignDisplayLogIds(logs, startIdx)
}

func GetLogByTokenId(tokenId int) (logs []*Log, err error) {
	order := "id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("")
	}
	err = LOG_DB.Model(&Log{}).Where("token_id = ?", tokenId).Order(order).Limit(common.MaxRecentItems).Find(&logs).Error
	formatUserLogs(logs, 0)
	return logs, err
}

// GetLogUserIdByRequestId 按 request_id 查日志行的归属用户，用于 bodies 接口的可见范围鉴权。
// request_id 为空或查不到日志行时返回 (0, false, nil)。
func GetLogUserIdByRequestId(requestId string) (int, bool, error) {
	if requestId == "" {
		return 0, false, nil
	}
	var log Log
	err := LOG_DB.Select("user_id").Where("request_id = ?", requestId).Limit(1).First(&log).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, false, nil
		}
		return 0, false, err
	}
	return log.UserId, true, nil
}

func RecordLog(userId int, logType int, content string) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, group := GetUsernameAndGroupById(userId)
	log := &Log{
		UserId:    userId,
		Username:  username,
		Group:     group,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record log: " + err.Error())
	}
}

// RecordLogWithAdminInfo 记录操作日志，并将管理员相关信息存入 Other.admin_info，
func RecordLogWithAdminInfo(userId int, logType int, content string, adminInfo map[string]interface{}) {
	if logType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, group := GetUsernameAndGroupById(userId)
	log := &Log{
		UserId:    userId,
		Username:  username,
		Group:     group,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   content,
	}
	if len(adminInfo) > 0 {
		other := map[string]interface{}{
			"admin_info": adminInfo,
		}
		log.Other = common.MapToJsonStr(other)
	}
	if err := createLog(log); err != nil {
		common.SysLog("failed to record log: " + err.Error())
	}
}

// buildOpField 构建语言无关的操作描述（写入 Other.op）。
// 前端依据 action(稳定操作标识) + params(结构化参数) 在渲染期用 i18n 本地化展示，
// 因此不在数据库中存储自然语言句子。
func buildOpField(action string, params map[string]interface{}) map[string]interface{} {
	op := map[string]interface{}{
		"action": action,
	}
	if len(params) > 0 {
		op["params"] = params
	}
	return op
}

// RecordLoginLog 记录用户登录成功的审计日志（type=LogTypeLogin）。
// username 由调用方传入（登录流程已持有用户对象），避免额外的数据库查询。
// content 为英文兜底文本（用于导出等非本地化场景）；action+params 供前端本地化渲染。
// extra 可携带 login_method、user_agent 等附加信息（普通用户可见）。
func RecordLoginLog(userId int, username string, group string, content string, ip string, action string, params map[string]interface{}, extra map[string]interface{}) {
	other := map[string]interface{}{}
	for k, v := range extra {
		other[k] = v
	}
	other["op"] = buildOpField(action, params)
	log := &Log{
		UserId:    userId,
		Username:  username,
		Group:     group,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeLogin,
		Content:   content,
		Ip:        ip,
		Other:     common.MapToJsonStr(other),
	}
	if err := createLog(log); err != nil {
		common.SysLog("failed to record login log: " + err.Error())
	}
}

// RecordOperationAuditLog 记录管理/高危操作审计日志（type=LogTypeManage）。
// logUserId 为日志归属者，管理审计日志应归属实际操作者；目标资源/用户放入
// action params。username 内部按 logUserId 查询。content 为英文兜底文本（供导出等非本地化场景使用）。
// action+params 写入 Other.op，供前端本地化渲染（普通用户可见，不含敏感信息）。
// adminInfo 存放操作者身份（写入 Other.admin_info，普通用户查询时剥离）；
// auditInfo 存放路由/方法/结果等中间件兜底信息（写入 Other.audit_info，普通用户查询时剥离）。
func RecordOperationAuditLog(logUserId int, content string, ip string, action string, params map[string]interface{}, adminInfo map[string]interface{}, auditInfo map[string]interface{}) {
	username, group := GetUsernameAndGroupById(logUserId)
	other := map[string]interface{}{
		"op": buildOpField(action, params),
	}
	if len(adminInfo) > 0 {
		other["admin_info"] = adminInfo
	}
	if len(auditInfo) > 0 {
		other["audit_info"] = auditInfo
	}
	log := &Log{
		UserId:    logUserId,
		Username:  username,
		Group:     group,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeManage,
		Content:   content,
		Ip:        ip,
		Other:     common.MapToJsonStr(other),
	}
	if err := createLog(log); err != nil {
		common.SysLog("failed to record operation audit log: " + err.Error())
	}
}

func RecordTopupLog(userId int, content string, callerIp string, paymentMethod string, callbackPaymentMethod string) {
	username, group := GetUsernameAndGroupById(userId)
	adminInfo := map[string]interface{}{
		"server_ip":               common.GetIp(),
		"node_name":               common.NodeName,
		"caller_ip":               callerIp,
		"payment_method":          paymentMethod,
		"callback_payment_method": callbackPaymentMethod,
		"version":                 common.Version,
	}
	other := map[string]interface{}{
		"admin_info": adminInfo,
	}
	log := &Log{
		UserId:    userId,
		Username:  username,
		Group:     group,
		CreatedAt: common.GetTimestamp(),
		Type:      LogTypeTopup,
		Content:   content,
		Ip:        callerIp,
		Other:     common.MapToJsonStr(other),
	}
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record topup log: " + err.Error())
	}
}

func RecordErrorLog(c *gin.Context, userId int, channelId int, modelName string, tokenName string, content string, tokenId int, useTimeSeconds int,
	isStream bool, group string, other map[string]interface{}) {
	logger.LogInfo(c, fmt.Sprintf("record error log: userId=%d, channelId=%d, modelName=%s, tokenName=%s, content=%s", userId, channelId, modelName, tokenName, common.LocalLogPreview(content)))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	otherStr := common.MapToJsonStr(other)
	// 判断是否需要记录 IP
	needRecordIp := false
	if settingMap, err := GetUserSetting(userId, false); err == nil {
		if settingMap.RecordIpLog {
			needRecordIp = true
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        common.GetTimestamp(),
		Type:             LogTypeError,
		Content:          content,
		PromptTokens:     0,
		CompletionTokens: 0,
		TokenName:        tokenName,
		ModelName:        modelName,
		Quota:            0,
		ChannelId:        channelId,
		TokenId:          tokenId,
		UseTime:          useTimeSeconds,
		IsStream:         isStream,
		Group:            group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		Other:             otherStr,
	}
	err := createLog(log)
	if err != nil {
		logger.LogError(c, "failed to record log: "+err.Error())
	}
}

type RecordConsumeLogParams struct {
	ChannelId        int    `json:"channel_id"`
	PromptTokens     int    `json:"prompt_tokens"`
	CompletionTokens int    `json:"completion_tokens"`
	ModelName        string `json:"model_name"`
	TokenName        string `json:"token_name"`
	Quota            int    `json:"quota"`
	Content          string `json:"content"`
	TokenId          int    `json:"token_id"`
	UseTimeSeconds   int    `json:"use_time_seconds"`
	IsStream         bool   `json:"is_stream"`
	Group            string `json:"group"`
	// OrgId 是消费归属的企业（组织），0 表示非企业成员。
	// 留空时由 RecordConsumeLog 从请求上下文回落，因此既有调用点无需逐个改动
	// 即可获得企业维度的用量统计。
	OrgId int `json:"org_id"`
	// CacheHit 为 true 表示本次响应来自响应缓存回放，Quota 必为 0；
	// CacheSavedQuota 记录“如果打上游本应扣多少”，仅用于报表统计节省额度。
	CacheHit        bool `json:"cache_hit,omitempty"`
	CacheSavedQuota int  `json:"cache_saved_quota,omitempty"`
	// UpstreamPromptTokens/UpstreamCompletionTokens 为上游真实 token 用量，
	// 0 表示与计费 tokens 一致（回退口径），见 Log 同名字段注释。
	UpstreamPromptTokens     int                    `json:"upstream_prompt_tokens,omitempty"`
	UpstreamCompletionTokens int                    `json:"upstream_completion_tokens,omitempty"`
	Other                    map[string]interface{} `json:"other"`
	// FundingSource 显式指定本行资金来源（见 FundingSource* 常量）。留空时仅按
	// other.billing_source 派生；仍无法判定则留空，由读取侧回退 other JSON 兜底。
	FundingSource string `json:"funding_source,omitempty"`
	// TestQuota 是本行由钱包「测试额度」子池承担的金额（0..Quota）；
	// 钱包行必须与 FundingSource 一起由调用方传入（拆分在扣减时已确定）。
	TestQuota int `json:"test_quota,omitempty"`
}

// resolveLogFunding 确定一条日志行的 funding_source 与 test_quota。
// 优先取调用方显式传入（拆分在扣减时已确定），其次按 other.billing_source 派生；
// 两者都缺失时留空：宁可留空由读取侧兜底，也不猜错资金性质。
func resolveLogFunding(explicit string, other map[string]interface{}, quota int, testQuota int) (string, int) {
	if explicit != "" {
		test := testQuota
		if explicit != FundingSourceTestQuota && explicit != FundingSourceMixed {
			test = 0
		}
		if test < 0 {
			test = 0
		}
		if test > quota {
			test = quota
		}
		return explicit, test
	}
	if other != nil {
		switch other["billing_source"] {
		case FundingSourceCoupon:
			return FundingSourceCoupon, 0
		case FundingSourceSubscription:
			return FundingSourceSubscription, 0
		case FundingSourceOrganization:
			return FundingSourceOrganization, 0
		}
	}
	return "", 0
}

// accumulateCouponQuotaUsed 券消费行落库成功后累加 users.coupon_quota_used。
// 口径与原「按日志聚合」保持一致：只累计 consume 行的 quota，退款行不冲减。
func accumulateCouponQuotaUsed(log *Log) {
	if log.Type != LogTypeConsume || log.FundingSource != FundingSourceCoupon {
		return
	}
	IncreaseUserCouponQuotaUsed(log.UserId, int64(log.Quota))
}

const couponQuotaUsedBackfillOption = "CouponQuotaUsedBackfillV1"

// backfillUserCouponQuotaUsed 一次性把历史券消耗写进 users.coupon_quota_used，口径与
// 写入侧一致：只累计 consume 行，退款行不冲减；funding_source 真列优先，历史行回退
// other JSON。以回填开始时的最大日志 id 为界，之后新写入的券消费由写入侧累加，不重复计入。
func backfillUserCouponQuotaUsed() error {
	var opt Option
	err := DB.Where(commonKeyCol+" = ?", couponQuotaUsedBackfillOption).First(&opt).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if opt.Value == "done" {
		return nil
	}
	var maxId int64
	if err := LOG_DB.Table("logs").Select("COALESCE(MAX(id), 0)").Scan(&maxId).Error; err != nil {
		return err
	}
	couponCond, couponArgs := logFundingSourceMatch(FundingSourceCoupon)
	var rows []struct {
		UserId int   `gorm:"column:user_id"`
		Quota  int64 `gorm:"column:quota"`
	}
	if err := LOG_DB.Table("logs").
		Select("user_id, COALESCE(SUM(quota), 0) AS quota").
		Where("type = ?", LogTypeConsume).
		Where("id <= ?", maxId).
		Where(couponCond, couponArgs...).
		Group("user_id").
		Find(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		IncreaseUserCouponQuotaUsed(row.UserId, row.Quota)
	}
	opt = Option{Key: couponQuotaUsedBackfillOption, Value: "done"}
	return DB.Save(&opt).Error
}

// RecordConsumeLog 按用户及本次调用的计费结果写入消费日志，创作站请求号仅用于对账。
func RecordConsumeLog(c *gin.Context, userId int, params RecordConsumeLogParams) {
	if !common.LogConsumeEnabled {
		return
	}
	logger.LogInfo(c, fmt.Sprintf("record consume log: userId=%d, params=%s", userId, common.GetJsonString(params)))
	username := c.GetString("username")
	requestId := c.GetString(common.RequestIdKey)
	upstreamRequestId := c.GetString(common.UpstreamRequestIdKey)
	createdAt := common.GetTimestamp()
	// 企业归属：显式传参优先，否则取令牌鉴权写入上下文的企业标识。
	// 这里按"成员归属"而非"谁付费"记账，因此企业池不足回落个人钱包时
	// 用量仍计入企业报表，实际付款方由 other.billing_source 区分。
	orgId := params.OrgId
	if orgId == 0 {
		orgId = common.GetContextKeyInt(c, constant.ContextKeyUserOrgId)
	}
	otherStr := common.MapToJsonStr(params.Other)
	// 判断是否需要记录 IP
	needRecordIp := false
	if settingMap, err := GetUserSetting(userId, false); err == nil {
		if settingMap.RecordIpLog {
			needRecordIp = true
		}
	}
	log := &Log{
		UserId:           userId,
		Username:         username,
		CreatedAt:        createdAt,
		Type:             LogTypeConsume,
		Content:          params.Content,
		PromptTokens:     params.PromptTokens,
		CompletionTokens: params.CompletionTokens,
		TokenName:        params.TokenName,
		ModelName:        params.ModelName,
		Quota:            params.Quota,
		ChannelId:        params.ChannelId,
		TokenId:          params.TokenId,
		UseTime:          params.UseTimeSeconds,
		IsStream:         params.IsStream,
		Group:            params.Group,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:                requestId,
		UpstreamRequestId:        upstreamRequestId,
		Other:                    otherStr,
		CacheHit:                 params.CacheHit,
		UpstreamPromptTokens:     params.UpstreamPromptTokens,
		UpstreamCompletionTokens: params.UpstreamCompletionTokens,
	}
	// 仅在有令牌归属的原消费行保存单个有效请求号，不覆盖网关计费幂等号。
	if params.TokenId > 0 && c.Request != nil {
		ids := c.Request.Header.Values("Idempotency-Key")
		if len(ids) == 1 && ValidUsageCostRequestID(ids[0]) {
			log.ClientRequestId = ids[0]
		}
	}
	log.FundingSource, log.TestQuota = resolveLogFunding(params.FundingSource, params.Other, params.Quota, params.TestQuota)
	log.splitSubscriptionCharge()
	err := createLog(log)
	if err != nil {
		logger.LogError(c, "failed to record log: "+err.Error())
	} else {
		accumulateCouponQuotaUsed(log)
	}
	if common.DataExportEnabled {
		// 资金性质一律以落库的 funding_source 真列为准（显式传入优先、other 兜底），
		// 不能只看 other.billing_source：MJ 等路径显式落列而 other 不带 billing_source，
		// 只读 other 会把券/企业池消耗漏记进 quota_data。
		couponQuota := 0
		if log.FundingSource == FundingSourceCoupon {
			couponQuota = log.Quota
		}
		upstreamPaid := 0
		if !params.CacheHit {
			upstreamPaid = upstreamPaidFromOther(params.Other)
		}
		orgPaid := 0
		if log.FundingSource == FundingSourceOrganization {
			orgPaid = log.Quota
		}
		LogQuotaData(QuotaDataLogParams{
			UserID:            userId,
			OrgId:             orgId,
			Username:          username,
			ModelName:         params.ModelName,
			Quota:             log.Quota,
			SubscriptionQuota: log.SubscriptionQuota,
			CouponQuota:       couponQuota,
			CreatedAt:         createdAt,
			TokenUsed:         params.PromptTokens + params.CompletionTokens,
			UseGroup:          params.Group,
			TokenID:           params.TokenId,
			ChannelID:         params.ChannelId,
			NodeName:          common.NodeName,
			CacheHit:          params.CacheHit,
			CacheSavedQuota:   params.CacheSavedQuota,
			UpstreamPaidQuota: upstreamPaid,
			OrgPaidQuota:      orgPaid,
			TestQuota:         log.TestQuota,
		})
	}
}

// RecordApiCallLogParams API 调用审计日志（type=LogTypeApiCall，quota=0）参数。
type RecordApiCallLogParams struct {
	// ModelName 为接口名（素材库 Action 等），供日志列表模型列展示与筛选。
	ModelName string
	Content   string
	TokenName string
	TokenId   int
	ChannelId int
	// UseTimeSeconds 请求处理耗时（秒）。
	UseTimeSeconds int
	// IsQuery 标记查询类接口（客户端高频轮询），受 LogQueryApiCallEnabled 开关门控；
	// 写类接口（false）始终记录。
	IsQuery bool
	Other   map[string]interface{}
}

// RecordApiCallLog 记录一条非计费的 API 调用审计日志：覆盖素材库 10 个 Action 等
// 不产生消费日志的接口，展示于「使用日志-通用日志」。写类同步单条 INSERT；查询类
// （高频轮询）入队缓冲、由后台任务批量落库，并可通过系统设置开关整体关闭。
func RecordApiCallLog(c *gin.Context, userId int, params RecordApiCallLogParams) {
	if params.IsQuery && !common.LogQueryApiCallEnabled {
		return
	}
	username := c.GetString("username")
	if username == "" {
		// Ark 素材库 AK/SK 鉴权不写 username，回查缓存补齐。
		username, _ = GetUsernameById(userId, false)
	}
	needRecordIp := false
	if settingMap, err := GetUserSetting(userId, false); err == nil {
		needRecordIp = settingMap.RecordIpLog
	}
	logType := LogTypeApiCall
	if params.IsQuery {
		logType = LogTypeApiQuery
	}

	// 从 other 抽取 http_status 落到真列，供列表按成功/失败跨库 SQL 过滤
	// （同 cache_hit/task_settle 先例）。调用方仍只写 params.Other，无需感知该列。
	httpStatus := 0
	if raw, ok := params.Other["http_status"]; ok {
		switch v := raw.(type) {
		case int:
			httpStatus = v
		case float64:
			httpStatus = int(v)
		}
	}

	log := &Log{
		UserId:    userId,
		Username:  username,
		CreatedAt: common.GetTimestamp(),
		Type:      logType,
		Content:   params.Content,
		ModelName: params.ModelName,
		TokenName: params.TokenName,
		TokenId:   params.TokenId,
		ChannelId: params.ChannelId,
		UseTime:   params.UseTimeSeconds,
		Ip: func() string {
			if needRecordIp {
				return c.ClientIP()
			}
			return ""
		}(),
		RequestId:  c.GetString(common.RequestIdKey),
		HttpStatus: httpStatus,
		Other:      common.MapToJsonStr(params.Other),
	}
	if params.IsQuery {
		// 查询类只入队（Redis 列表 / 内存队列），由冲刷任务批量落库。
		ensureLogRequestId(log)
		enqueueApiCallLog(log)
		return
	}
	if err := createLog(log); err != nil {
		logger.LogError(c, "failed to record api call log: "+err.Error())
	}
}

type RecordTaskBillingLogParams struct {
	UserId    int
	LogType   int
	Content   string
	ChannelId int
	ModelName string
	Quota     int
	TokenId   int
	Group     string
	// OrgId 是任务消费归属的企业（组织）。0 时按任务发起人回查企业上下文，
	// 因为异步任务结算时已经没有请求上下文可用。
	OrgId            int
	PromptTokens     int // 结算时上游返回的实际 prompt token 数（无则为 0）
	CompletionTokens int // 结算时上游返回的实际 completion/total token 数（无则为 0）
	// TaskSettle 标记差额结算行（结算/部分退款）：其 tokens 是任务全量用量而非差额，
	// 上游对账（渠道账单中心）只统计 consume 且非 settle 行，本行被排除。
	// 真实用量以预扣回填行为准（成功任务才会回填）；整单退款不标记，
	// 其 tokens 仅供明细审计展示（失败任务预扣行未回填，对账净额自然为 0）。
	TaskSettle bool
	// TokenRateScale 非空表示结算 tokens 已被用户费率缩放，取其原始值写入
	// upstream tokens 列（存正值，供明细/审计追溯缩放前的上游真实用量）。
	TokenRateScale *TaskTokenRateScale
	Other          map[string]interface{}
	NodeName       string // 任务发起节点；为空时回退当前节点
	// QuotaDataCreatedAt 为任务提交时刻（task.SubmitTime）。结算修正落到提交
	// 同一小时桶，避免差额/退款跨桶跨天漂移；为 0 时回退日志时间。
	QuotaDataCreatedAt int64
	// CreatedAt 为日志展示时间。结算/退款是异步事件，实际落库时刻可能远晚于
	// 任务完成时刻（轮询延迟或管理员补录），直接用 now 会让消费记录显示在错误
	// 日期、远离同任务的预扣行。传任务完成时刻（task.FinishTime）让时间回归真实
	// 发生点；为 0 时回退当前时间。仅影响展示与时间筛选，不改动额度，统计桶仍由
	// QuotaDataCreatedAt（提交时刻）决定。
	CreatedAt int64
	// RequestId 复用任务预扣消费日志行的请求 ID：差额结算/退款行是同一任务的另一
	// 条日志，生成新 ID 会让用户看到「一次调用两个请求 ID」。为空时由 createLog 兜底。
	RequestId string
	// FundingSource 显式指定本行资金来源；留空时仅按 other.billing_source 派生。
	FundingSource string
	// TestQuota 是本行由钱包「测试额度」子池承担的金额（退款行为回补到测试池的部分）。
	TestQuota int
}

func RecordTaskBillingLog(params RecordTaskBillingLogParams) {
	if params.LogType == LogTypeConsume && !common.LogConsumeEnabled {
		return
	}
	username, _ := GetUsernameById(params.UserId, false)
	tokenName := ""
	if params.TokenId > 0 {
		if token, err := GetTokenById(params.TokenId); err == nil {
			tokenName = token.Name
		}
	}
	createdAt := params.CreatedAt
	if createdAt == 0 {
		createdAt = common.GetTimestamp()
	}
	orgId := params.OrgId
	if orgId == 0 {
		// 异步任务结算是低频路径，回查一次企业归属的开销可忽略。
		if resolvedOrgId, _, err := GetUserOrgContext(params.UserId); err == nil {
			orgId = resolvedOrgId
		}
	}
	// 上游真实 tokens：优先取费率缩放前的原始值，否则用传入的计费 tokens。
	// 存正值：差额结算行（TaskSettle=true）与整单退款行都被上游对账聚合排除，
	// 此处写入仅供明细审计视图展示「缩放前原始用量」。
	upstreamPrompt := int64(params.PromptTokens)
	upstreamCompletion := int64(params.CompletionTokens)
	if scale := params.TokenRateScale; scale != nil {
		upstreamPrompt = scale.OriginalTotalTokens - scale.OriginalCompletionTokens
		if upstreamPrompt < 0 {
			upstreamPrompt = 0
		}
		upstreamCompletion = scale.OriginalCompletionTokens
	}
	log := &Log{
		UserId:           params.UserId,
		Username:         username,
		CreatedAt:        createdAt,
		Type:             params.LogType,
		Content:          params.Content,
		PromptTokens:     params.PromptTokens,
		CompletionTokens: params.CompletionTokens,
		TokenName:        tokenName,
		ModelName:        params.ModelName,
		Quota:            params.Quota,
		ChannelId:        params.ChannelId,
		TokenId:          params.TokenId,
		Group:            params.Group,
		Other:            common.MapToJsonStr(params.Other),
		RequestId:        params.RequestId,
		// 结算行标记见 Log.TaskSettle 注释：上游对账只认预扣回填行，避免双计。
		TaskSettle:               params.TaskSettle,
		UpstreamPromptTokens:     int(upstreamPrompt),
		UpstreamCompletionTokens: int(upstreamCompletion),
	}
	log.FundingSource, log.TestQuota = resolveLogFunding(params.FundingSource, params.Other, params.Quota, params.TestQuota)
	log.splitSubscriptionCharge()
	err := createLog(log)
	if err != nil {
		common.SysLog("failed to record task billing log: " + err.Error())
	} else {
		accumulateCouponQuotaUsed(log)
	}
	if common.DataExportEnabled {
		nodeName := params.NodeName
		if nodeName == "" {
			nodeName = common.NodeName
		}
		// 差额结算/退款只修正提交时刻的小时桶：额度按日志类型带符号，不计请求
		// 次数，使报表里一次任务用量始终归并为一条净额记录。
		quotaDataCreatedAt := params.QuotaDataCreatedAt
		if quotaDataCreatedAt == 0 {
			quotaDataCreatedAt = createdAt
		}
		quota := log.Quota
		subscriptionQuota := log.SubscriptionQuota
		testQuota := log.TestQuota
		couponQuota := 0
		if log.FundingSource == FundingSourceCoupon {
			couponQuota = log.Quota
		}
		orgPaid := 0
		if log.FundingSource == FundingSourceOrganization {
			orgPaid = log.Quota
		}
		if params.LogType == LogTypeRefund {
			quota = -quota
			subscriptionQuota = -subscriptionQuota
			couponQuota = -couponQuota
			testQuota = -testQuota
			// 池实付跟随资金字段取负（退款冲销），与上游快照的预置符号不同。
			orgPaid = -orgPaid
		}
		LogQuotaData(QuotaDataLogParams{
			UserID:            params.UserId,
			OrgId:             orgId,
			Username:          username,
			ModelName:         params.ModelName,
			Quota:             quota,
			SubscriptionQuota: subscriptionQuota,
			CouponQuota:       couponQuota,
			CreatedAt:         quotaDataCreatedAt,
			TokenUsed:         params.PromptTokens + params.CompletionTokens,
			UseGroup:          params.Group,
			TokenID:           params.TokenId,
			ChannelID:         params.ChannelId,
			NodeName:          nodeName,
			Adjustment:        true,
			// 快照已带符号（退款冲销为负），不随上面资金字段二次取负。
			UpstreamPaidQuota: upstreamPaidFromOther(params.Other),
			OrgPaidQuota:      orgPaid,
			TestQuota:         testQuota,
		})
	}
}

// mergeTokenRateScaleIntoOther 把费率缩放快照合并进日志 other 的 admin_info 下，
// 保留 admin_info 既有键（如 quota_saturation）；other 为空或非法时新建对象。
// 合并失败（marshal 错误）时返回原串，绝不阻断回填。
func mergeTokenRateScaleIntoOther(otherStr string, scale *TaskTokenRateScale) string {
	other := map[string]interface{}{}
	if strings.TrimSpace(otherStr) != "" {
		_ = common.UnmarshalJsonStr(otherStr, &other)
	}
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	if adminInfo == nil {
		adminInfo = map[string]interface{}{}
	}
	adminInfo["token_rate_scale"] = scale
	other["admin_info"] = adminInfo
	data, err := common.Marshal(other)
	if err != nil {
		return otherStr
	}
	return string(data)
}

// mergeVideoSecondsIntoOther 把上游返回的视频计费秒数写入日志 other 顶层的
// video_seconds（用户可见；不能用 seconds/duration，那两个键是提交时的倍率快照，
// 在 userHiddenBillingKeys 中对普通用户隐藏）。合并失败时返回原串，绝不阻断回填。
func mergeVideoSecondsIntoOther(otherStr string, seconds float64) string {
	other := map[string]interface{}{}
	if strings.TrimSpace(otherStr) != "" {
		_ = common.UnmarshalJsonStr(otherStr, &other)
	}
	other["video_seconds"] = seconds
	data, err := common.Marshal(other)
	if err != nil {
		return otherStr
	}
	return string(data)
}

// UpdateTaskConsumeLogUsage 回填任务预扣消费日志的真实 token 用量与耗时。
// 异步任务提交时预扣消费日志 tokens=0，结算差额另起新行，原行永远显示 0；
// 差额为 0（预扣准确）时甚至没有差额行，tokens 完全丢失，用户在对账时看不到
// 真实消耗。此函数按 task_id 定位该任务最早一条 consume 日志（即预扣行），
// 仅补展示字段（tokens/耗时），不改动 quota 等资金字段，返回影响行数。
// upstreamPrompt/upstreamCompletion 为费率缩放前的上游真实 tokens（无缩放传 0
// 走回退口径）：预扣回填行是上游对账唯一计入行，必须携带真实值。
// scale 非空时同时把缩放快照合并进该行 other.admin_info.token_rate_scale，使超管
// 在使用日志的消耗行（而非仅结算行）也能看到「原始 tokens / 费率」。
// videoSeconds > 0 时把上游返回的视频计费秒数写入 other.video_seconds（wan 按秒计费
// 时 tokens 为 0，秒数是唯一用量展示）。
// 仅当该行 tokens 仍全为 0 时才回填（SUCCESS→SUCCESS 漏结算补偿会重放本函数），
// 返回影响行数 >0 即首次回填，调用方据此保证上游成本累计恰好执行一次。
func UpdateTaskConsumeLogUsage(taskID string, promptTokens, completionTokens, useTime, upstreamPrompt, upstreamCompletion int, videoSeconds float64, scale *TaskTokenRateScale) (int64, error) {
	if taskID == "" {
		return 0, nil
	}
	pre, err := taskPreConsumeLog(taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	updates := map[string]any{
		"prompt_tokens":              promptTokens,
		"completion_tokens":          completionTokens,
		"use_time":                   useTime,
		"upstream_prompt_tokens":     upstreamPrompt,
		"upstream_completion_tokens": upstreamCompletion,
	}
	if scale != nil || videoSeconds > 0 {
		otherStr := pre.Other
		if scale != nil {
			otherStr = mergeTokenRateScaleIntoOther(otherStr, scale)
		}
		if videoSeconds > 0 {
			otherStr = mergeVideoSecondsIntoOther(otherStr, videoSeconds)
		}
		updates["other"] = otherStr
	}
	res := LOG_DB.Model(&Log{}).Where("id = ?", pre.Id).
		Where("COALESCE(prompt_tokens, 0) = 0 AND COALESCE(completion_tokens, 0) = 0").
		Where("COALESCE(upstream_prompt_tokens, 0) = 0 AND COALESCE(upstream_completion_tokens, 0) = 0").
		Updates(updates)
	return res.RowsAffected, res.Error
}

// UpdateTaskConsumeLogVideoSeconds 把 happywan 上游拆分返回的输入/输出视频时长回填到
// 任务预扣消费日志行的 other（video_input_seconds / video_output_seconds）。
// 与 UpdateTaskConsumeLogUsage 分开：后者带「仅首次回填」幂等条件并据此累计上游成本，
// 而秒数拆分只是展示字段，重放时直接覆盖为最新值即可。
// 只要有一侧时长就两段都写（缺失侧写 0）：前端统一按「输入 / 输出」两段展示，
// 否则无输入视频的任务会退化成单个总时长，与有输入的任务格式不一致。
func UpdateTaskConsumeLogVideoSeconds(taskID string, inputSeconds, outputSeconds float64) error {
	if taskID == "" || (inputSeconds <= 0 && outputSeconds <= 0) {
		return nil
	}
	pre, err := taskPreConsumeLog(taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	other := map[string]interface{}{}
	if strings.TrimSpace(pre.Other) != "" {
		_ = common.UnmarshalJsonStr(pre.Other, &other)
	}
	other["video_input_seconds"] = inputSeconds
	other["video_output_seconds"] = outputSeconds
	data, err := common.Marshal(other)
	if err != nil {
		return err
	}
	return LOG_DB.Model(&Log{}).Where("id = ?", pre.Id).Update("other", string(data)).Error
}

// GetTaskConsumeLogRequestId 读取任务预扣消费日志行的请求 ID，供差额结算/退款行复用：
// 同一任务的多条日志必须指向同一次请求，否则用户会看到「一次调用两个请求 ID」。
// 无预扣行（历史任务）时返回空串，由 createLog 兜底生成。
func GetTaskConsumeLogRequestId(taskID string) (string, error) {
	if taskID == "" {
		return "", nil
	}
	pre, err := taskPreConsumeLog(taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", nil
		}
		return "", err
	}
	return pre.RequestId, nil
}

// GetTaskConsumeLogTestQuotaNet 汇总某任务全部 consume/refund 日志行上已由
// 「测试额度」子池承担的净额（consume − refund），供退款按原扣减拆分对称回补。
// 无预扣行、历史行未清洗或净额为负时返回 0：此时退款全额回余额池，
// 绝不虚增测试额度（同 GetTaskConsumeLogUpstreamPaid 的「无快照不冲销」原则）。
func GetTaskConsumeLogTestQuotaNet(taskID string) (int, error) {
	if taskID == "" {
		return 0, nil
	}
	var row struct {
		Net   int `gorm:"column:net"`
		Count int `gorm:"column:row_count"`
	}
	sumNet := func(tx *gorm.DB) error {
		return tx.Table("logs").
			Select(`COALESCE(SUM(CASE WHEN type = ? THEN test_quota WHEN type = ? THEN -test_quota ELSE 0 END), 0) AS net, COUNT(*) AS row_count`,
				LogTypeConsume, LogTypeRefund).
			Where("type IN ?", []int{LogTypeConsume, LogTypeRefund}).
			Scan(&row).Error
	}
	if err := sumNet(taskLogScope(LOG_DB, taskID, "")); err != nil {
		return 0, err
	}
	if row.Count == 0 && !common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		// 历史行未回填 task_id 时回退 other LIKE，口径与回填前一致。
		if err := sumNet(LOG_DB.Where("other LIKE ?", taskIDOtherLike(taskID))); err != nil {
			return 0, err
		}
	}
	if row.Net < 0 {
		return 0, nil
	}
	return row.Net, nil
}

// upstreamPaidFromOther 读取日志 other.admin_info.upstream_paid_quota 快照（已带符号）。
// live 路径为 int；从 JSON 反序列化回来可能是 float64/json.Number，统一走 quota 数学 helper。
// 无快照（未配置折扣）返回 0，运营工作台据此不计上游成本。
func upstreamPaidFromOther(other map[string]interface{}) int {
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	if adminInfo == nil {
		return 0
	}
	switch v := adminInfo["upstream_paid_quota"].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return common.QuotaRound(v)
	case json.Number:
		f, err := v.Float64()
		if err != nil {
			return 0
		}
		return common.QuotaRound(f)
	}
	return 0
}

// MergeUpstreamSnapshotIntoAdminInfo 把渠道成本快照统一写入 admin_info：
// upstream_paid_quota（渠道实收）、upstream_discount（快照折扣/窗口因子，
// 含分时系数）、upstream_official_quota（官方价基准）、channel_receivable_quota
// （渠道应收）、channel_credit_deducted（余额抵扣，0 时清除键）、channel_full_price
// （未优惠时间窗口内 100% 原价，false 时清除键）、upstream_offpeak（分时模型
// 空闲时段半价标记，false 时清除键）。热路径与重算/回填共用，保证键口径一致。
func MergeUpstreamSnapshotIntoAdminInfo(adminInfo map[string]interface{}, paid int, ratio float64, official int, receivable int, deducted int, fullPrice bool, offpeak bool) {
	adminInfo["upstream_paid_quota"] = paid
	adminInfo["upstream_discount"] = ratio
	adminInfo["upstream_official_quota"] = official
	adminInfo["channel_receivable_quota"] = receivable
	if deducted != 0 {
		adminInfo["channel_credit_deducted"] = deducted
	} else {
		delete(adminInfo, "channel_credit_deducted")
	}
	if fullPrice {
		adminInfo["channel_full_price"] = true
	} else {
		delete(adminInfo, "channel_full_price")
	}
	if offpeak {
		adminInfo["upstream_offpeak"] = true
	} else {
		delete(adminInfo, "upstream_offpeak")
	}
}

// mergeUpstreamPaidIntoOther 把上游支付快照合并进日志 other 的 admin_info 下，
// 保留既有键；other 为空或非法时新建对象。合并失败时返回原串，绝不阻断回填。
// clamp 非 nil 且行内尚无饱和标记时补记审计（提交时已记录的优先保留）。
func mergeUpstreamPaidIntoOther(otherStr string, paid int, ratio float64, official int, receivable int, deducted int, fullPrice bool, offpeak bool, clamp *common.QuotaClamp) string {
	other := map[string]interface{}{}
	if strings.TrimSpace(otherStr) != "" {
		_ = common.UnmarshalJsonStr(otherStr, &other)
	}
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	if adminInfo == nil {
		adminInfo = map[string]interface{}{}
	}
	MergeUpstreamSnapshotIntoAdminInfo(adminInfo, paid, ratio, official, receivable, deducted, fullPrice, offpeak)
	if clamp != nil {
		if _, exists := adminInfo["quota_saturation"]; !exists {
			adminInfo["quota_saturation"] = clamp.AuditMap()
		}
	}
	other["admin_info"] = adminInfo
	data, err := common.Marshal(other)
	if err != nil {
		return otherStr
	}
	return string(data)
}

// UpdateTaskConsumeLogUpstreamPaid 把结算时算出的上游支付快照回填到任务预扣
// 消费日志行（上游对账唯一计入行）的 other.admin_info，不改动资金字段。
// 与 UpdateTaskConsumeLogUsage 分开调用：快照必须用 adaptor 调整后的最终
// BillingContext 计算，而 tokens 回填发生在 adaptor 调整之前。
func UpdateTaskConsumeLogUpstreamPaid(taskID string, paid int, ratio float64, official int, receivable int, deducted int, fullPrice bool, offpeak bool, clamp *common.QuotaClamp) (int64, error) {
	if taskID == "" {
		return 0, nil
	}
	pre, err := taskPreConsumeLog(taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return 0, nil
		}
		return 0, err
	}
	res := LOG_DB.Model(&Log{}).Where("id = ?", pre.Id).
		Update("other", mergeUpstreamPaidIntoOther(pre.Other, paid, ratio, official, receivable, deducted, fullPrice, offpeak, clamp))
	return res.RowsAffected, res.Error
}

// TaskConsumeLogUpstreamSnapshot 任务预扣消费日志行上的上游支付快照（调用时点口径）。
// Present=false 表示该行从未写过快照（未配置折扣或历史行），退款不得据此冲销。
// Receivable/Deducted 为渠道应收与余额抵扣（老快照缺失时 Receivable 回退 Paid、
// Deducted=0，冲销口径与改造前一致）。
type TaskConsumeLogUpstreamSnapshot struct {
	Paid       int
	Ratio      float64
	Official   int
	Receivable int
	Deducted   int
	FullPrice  bool
	Offpeak    bool
	Present    bool
}

// GetTaskConsumeLogUpstreamPaid 读取任务预扣消费日志行的上游支付快照。
// 退款冲销必须以提交/回填时点的快照为准（之后改折扣不影响历史账），
// 因此精确取回 paid/ratio/official 原值，而不是按当前配置重算。
func GetTaskConsumeLogUpstreamPaid(taskID string) (*TaskConsumeLogUpstreamSnapshot, error) {
	if taskID == "" {
		return &TaskConsumeLogUpstreamSnapshot{}, nil
	}
	pre, err := taskPreConsumeLog(taskID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &TaskConsumeLogUpstreamSnapshot{}, nil
		}
		return nil, err
	}
	snapshot := &TaskConsumeLogUpstreamSnapshot{}
	other := map[string]interface{}{}
	if strings.TrimSpace(pre.Other) == "" {
		return snapshot, nil
	}
	if err := common.UnmarshalJsonStr(pre.Other, &other); err != nil {
		return snapshot, nil
	}
	adminInfo, _ := other["admin_info"].(map[string]interface{})
	if adminInfo == nil {
		return snapshot, nil
	}
	if _, exists := adminInfo["upstream_paid_quota"]; !exists {
		return snapshot, nil
	}
	snapshot.Present = true
	snapshot.Paid = upstreamPaidFromOther(other)
	switch v := adminInfo["upstream_discount"].(type) {
	case float64:
		snapshot.Ratio = v
	case json.Number:
		if f, err := v.Float64(); err == nil {
			snapshot.Ratio = f
		}
	}
	switch v := adminInfo["upstream_official_quota"].(type) {
	case float64:
		snapshot.Official = common.QuotaRound(v)
	case json.Number:
		if f, err := v.Float64(); err == nil {
			snapshot.Official = common.QuotaRound(f)
		}
	}
	if receivable, ok := adminInfoQuotaValue(adminInfo, "channel_receivable_quota"); ok {
		snapshot.Receivable = receivable
	} else {
		snapshot.Receivable = snapshot.Paid // 老快照无应收列：实收即应收（无抵扣）
	}
	if deducted, ok := adminInfoQuotaValue(adminInfo, "channel_credit_deducted"); ok {
		snapshot.Deducted = deducted
	}
	snapshot.FullPrice, _ = adminInfo["channel_full_price"].(bool)
	snapshot.Offpeak, _ = adminInfo["upstream_offpeak"].(bool)
	return snapshot, nil
}

// adminInfoQuotaValue 读取 admin_info 里的 quota 快照值（带符号）。
// live 路径为 int；JSON 反序列化回来可能是 float64/json.Number，统一走
// quota 数学 helper；键不存在返回 ok=false，绝不把缺失当 0。
func adminInfoQuotaValue(adminInfo map[string]interface{}, key string) (int, bool) {
	switch v := adminInfo[key].(type) {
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

// applyCommonStatusFilter 按接口成功/失败状态过滤日志（通用日志列表用）。口径与前端
// deriveCommonLogStatus 一致：http_status>=400 失败；1xx-3xx 成功；http_status=0
// （非 API 行/历史行）时按 type 兜底——type=5 失败、type=0 未知（两者均不纳入成功/
// 失败），其余类型成功。status 为空或 "all" 时不过滤。
func applyCommonStatusFilter(tx *gorm.DB, status string) *gorm.DB {
	switch status {
	case "error":
		return tx.Where("(logs.http_status >= 400 OR (logs.http_status = 0 AND logs.type = ?))", LogTypeError)
	case "success":
		return tx.Where("((logs.http_status >= 100 AND logs.http_status < 400) OR (logs.http_status = 0 AND logs.type NOT IN (?, ?)))", LogTypeUnknown, LogTypeError)
	default:
		return tx
	}
}

// LogListFilter 管理端日志列表/导出共用的筛选条件（与 GetAllLogs 查询参数同源）。
type LogListFilter struct {
	LogType           int
	StartTimestamp    int64
	EndTimestamp      int64
	ModelName         string
	Username          string
	TokenName         string
	Channel           int
	Group             string
	RequestId         string
	UpstreamRequestId string
	TaskID            string
	Status            string
	// LogTypes/ChannelIDs 多值筛选（IN），空表示不限；与单值 LogType/Channel
	// 叠加生效。供渠道看板计费导出限定 consume+refund 行与多渠道范围。
	LogTypes   []int
	ChannelIDs []int
}

func applyLogListFilters(tx *gorm.DB, filter LogListFilter) (*gorm.DB, error) {
	if filter.LogType != LogTypeUnknown {
		tx = tx.Where("logs.type = ?", filter.LogType)
	}
	if len(filter.LogTypes) > 0 {
		tx = tx.Where("logs.type IN ?", filter.LogTypes)
	}
	var err error
	if tx, err = applyExplicitLogTextFilter(tx, "logs.model_name", filter.ModelName); err != nil {
		return nil, err
	}
	if tx, err = applyExplicitLogTextFilter(tx, "logs.username", filter.Username); err != nil {
		return nil, err
	}
	if filter.TokenName != "" {
		tx = tx.Where("logs.token_name = ?", filter.TokenName)
	}
	if filter.RequestId != "" {
		tx = tx.Where("logs.request_id = ?", filter.RequestId)
	}
	if filter.UpstreamRequestId != "" {
		tx = tx.Where("logs.upstream_request_id = ?", filter.UpstreamRequestId)
	}
	if filter.StartTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", filter.StartTimestamp)
	}
	if filter.EndTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", filter.EndTimestamp)
	}
	if filter.Channel != 0 {
		tx = tx.Where("logs.channel_id = ?", filter.Channel)
	}
	if len(filter.ChannelIDs) > 0 {
		tx = tx.Where("logs.channel_id IN ?", filter.ChannelIDs)
	}
	if filter.Group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", filter.Group)
	}
	if filter.TaskID != "" {
		tx = taskLogScope(tx, filter.TaskID, "logs.")
	}
	return applyCommonStatusFilter(tx, filter.Status), nil
}

// ScanLogsForExport 导出专用分批扫描：非 ClickHouse 按主键游标（id 升序，
// afterId 传上一批末行 id）；ClickHouse 无稳定主键，按列表同款稳定排序 +
// offset 分页（offset 传已扫行数）。只读，不改任何行。
func ScanLogsForExport(filter LogListFilter, afterId int64, offset int, limit int) ([]*Log, error) {
	tx, err := applyLogListFilters(LOG_DB.Model(&Log{}), filter)
	if err != nil {
		return nil, err
	}
	logs := make([]*Log, 0, limit)
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		err = tx.Order(clickHouseLogOrder("logs.")).Limit(limit).Offset(offset).Find(&logs).Error
	} else {
		err = tx.Where("logs.id > ?", afterId).Order("logs.id").Limit(limit).Find(&logs).Error
	}
	if err != nil {
		return nil, err
	}
	if err := attachLogChannelNames(logs); err != nil {
		return nil, err
	}
	return logs, nil
}

// SumChannelUpstreamSnapshotTail 汇总渠道 id > afterId 的 consume/refund 行
// 快照合计（应收/抵扣，带符号），供重算收尾在渠道行锁内补齐运行期间热路径
// 写入的行。无快照的行贡献 0；老快照缺应收列时回退实付。仅支持有主键的
// 日志库（ClickHouse 无稳定 id，重算整体不支持）。
func SumChannelUpstreamSnapshotTail(channelId int, afterId int) (int64, int64, error) {
	var receivableSum, deductedSum int64
	cursor := afterId
	for {
		logs := make([]*Log, 0, 500)
		err := LOG_DB.Model(&Log{}).
			Where("channel_id = ? AND type IN (?, ?) AND id > ?", channelId, LogTypeConsume, LogTypeRefund, cursor).
			Order("id").Limit(500).Find(&logs).Error
		if err != nil {
			return 0, 0, err
		}
		if len(logs) == 0 {
			return receivableSum, deductedSum, nil
		}
		for _, log := range logs {
			cursor = log.Id
			other := map[string]interface{}{}
			if strings.TrimSpace(log.Other) == "" {
				continue
			}
			if err := common.UnmarshalJsonStr(log.Other, &other); err != nil {
				continue
			}
			adminInfo, _ := other["admin_info"].(map[string]interface{})
			if adminInfo == nil {
				continue
			}
			receivable, ok := adminInfoQuotaValue(adminInfo, "channel_receivable_quota")
			if !ok {
				receivable, ok = adminInfoQuotaValue(adminInfo, "upstream_paid_quota")
			}
			if ok {
				receivableSum += int64(receivable)
			}
			if deducted, ok := adminInfoQuotaValue(adminInfo, "channel_credit_deducted"); ok {
				deductedSum += int64(deducted)
			}
		}
	}
}

// GetChannelFirstLogAt 渠道首条日志的精确时间（秒）。notBefore 为 quota_data
// 定位的最早小时桶起点：沿 created_at 索引从该时刻向后取第一条命中行，
// 避免在 logs 大表上按渠道全量排序。channelID==0 表示全部真实渠道。
// 无命中返回 0（日志已清理等场景由调用方回退小时桶时间）。
func GetChannelFirstLogAt(channelID int, notBefore int64) (int64, error) {
	tx := LOG_DB.Model(&Log{}).Where("created_at >= ?", notBefore)
	if channelID > 0 {
		tx = tx.Where("channel_id = ?", channelID)
	} else {
		tx = tx.Where("channel_id > 0")
	}
	var times []int64
	if err := tx.Order("created_at ASC").Limit(1).Pluck("created_at", &times).Error; err != nil {
		return 0, err
	}
	if len(times) == 0 {
		return 0, nil
	}
	return times[0], nil
}

func GetAllLogs(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, startIdx int, num int, channel int, group string, requestId string, upstreamRequestId string, taskID string, status string) (logs []*Log, total int64, err error) {
	tx, err := applyLogListFilters(LOG_DB, LogListFilter{
		LogType:           logType,
		StartTimestamp:    startTimestamp,
		EndTimestamp:      endTimestamp,
		ModelName:         modelName,
		Username:          username,
		TokenName:         tokenName,
		Channel:           channel,
		Group:             group,
		RequestId:         requestId,
		UpstreamRequestId: upstreamRequestId,
		TaskID:            taskID,
		Status:            status,
	})
	if err != nil {
		return nil, 0, err
	}
	err = tx.Model(&Log{}).Count(&total).Error
	if err != nil {
		return nil, 0, err
	}
	order := "logs.created_at desc, logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		return nil, 0, err
	}
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		assignDisplayLogIds(logs, startIdx)
	}

	if err := attachLogChannelNames(logs); err != nil {
		return logs, total, err
	}

	return logs, total, err
}

// channelMeta 渠道的展示元数据（名称 + 仅展示用渠道信息）。
type channelMeta struct {
	Name string
	Info string
}

// channelMetaByID 批量读取渠道展示元数据。内存缓存开启时走 CacheGetChannel，
// 否则一次性批量查库，避免逐条 N+1。
func channelMetaByID(channelIds []int) (map[int]channelMeta, error) {
	result := make(map[int]channelMeta, len(channelIds))
	if len(channelIds) == 0 {
		return result, nil
	}
	if common.MemoryCacheEnabled {
		for _, channelId := range channelIds {
			cacheChannel, err := CacheGetChannel(channelId)
			if err != nil {
				continue
			}
			info := ""
			if cacheChannel.Info != nil {
				info = *cacheChannel.Info
			}
			result[channelId] = channelMeta{Name: cacheChannel.Name, Info: info}
		}
		return result, nil
	}
	type channelMetaRow struct {
		Id   int     `gorm:"column:id"`
		Name string  `gorm:"column:name"`
		Info *string `gorm:"column:info"`
	}
	var rows []channelMetaRow
	if err := DB.Table("channels").Select("id, name, info").Where("id IN ?", channelIds).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		info := ""
		if row.Info != nil {
			info = *row.Info
		}
		result[row.Id] = channelMeta{Name: row.Name, Info: info}
	}
	return result, nil
}

// attachLogChannelNames 批量回填日志的渠道名称与渠道信息（channels 字段不在 logs 表内）。
// 内存缓存开启时走 CacheGetChannel，否则一次性批量查库，避免逐条 N+1。
func attachLogChannelNames(logs []*Log) error {
	channelIds := types.NewSet[int]()
	for _, log := range logs {
		if log.ChannelId != 0 {
			channelIds.Add(log.ChannelId)
		}
	}
	if channelIds.Len() == 0 {
		return nil
	}

	metaMap, err := channelMetaByID(channelIds.Items())
	if err != nil {
		return err
	}
	for i := range logs {
		meta := metaMap[logs[i].ChannelId]
		logs[i].ChannelName = meta.Name
		logs[i].ChannelInfo = meta.Info
	}
	return nil
}

const logSearchCountLimit = 10000

func GetUserLogs(userId int, logType int, startTimestamp int64, endTimestamp int64, modelName string, tokenName string, startIdx int, num int, group string, requestId string, upstreamRequestId string, taskID string, status string) (logs []*Log, total int64, err error) {
	var tx *gorm.DB
	if logType == LogTypeUnknown {
		tx = LOG_DB.Where("logs.user_id = ?", userId)
	} else {
		tx = LOG_DB.Where("logs.user_id = ? and logs.type = ?", userId, logType)
	}

	if tx, err = applyExplicitLogTextFilter(tx, "logs.model_name", modelName); err != nil {
		return nil, 0, err
	}
	if tokenName != "" {
		tx = tx.Where("logs.token_name = ?", tokenName)
	}
	if requestId != "" {
		tx = tx.Where("logs.request_id = ?", requestId)
	}
	if upstreamRequestId != "" {
		tx = tx.Where("logs.upstream_request_id = ?", upstreamRequestId)
	}
	if startTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", endTimestamp)
	}
	if group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", group)
	}
	if taskID != "" {
		tx = taskLogScope(tx, taskID, "logs.")
	}
	tx = applyCommonStatusFilter(tx, status)
	err = tx.Model(&Log{}).Limit(logSearchCountLimit).Count(&total).Error
	if err != nil {
		common.SysError("failed to count user logs: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}
	order := "logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		common.SysError("failed to search user logs: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}

	formatUserLogs(logs, startIdx)
	return logs, total, err
}

// GetAgentScopedLogs 返回限定在一组用户 ID（代理商自己 + 其成员）内的日志。
// 与 GetAllLogs 不同，它不接受 channel/username/upstream_request_id 等管理员维度的
// 自由筛选，范围完全由服务端传入的 userIds 决定；结尾走 formatUserLogs 剥离
// admin_info/audit_info/stream_status 与渠道名（保留 username/user_id 以区分成员），
// 因此代理商拿到的字段口径与普通用户的 self 视图一致（最小权限）。
func GetAgentScopedLogs(userIds []int, logType int, startTimestamp int64, endTimestamp int64, modelName string, tokenName string, startIdx int, num int, group string, requestId string, taskID string, status string) (logs []*Log, total int64, err error) {
	if len(userIds) == 0 {
		return nil, 0, nil
	}
	var tx *gorm.DB
	if logType == LogTypeUnknown {
		tx = LOG_DB.Where("logs.user_id IN ?", userIds)
	} else {
		tx = LOG_DB.Where("logs.user_id IN ? and logs.type = ?", userIds, logType)
	}

	if tx, err = applyExplicitLogTextFilter(tx, "logs.model_name", modelName); err != nil {
		return nil, 0, err
	}
	if tokenName != "" {
		tx = tx.Where("logs.token_name = ?", tokenName)
	}
	if requestId != "" {
		tx = tx.Where("logs.request_id = ?", requestId)
	}
	if startTimestamp != 0 {
		tx = tx.Where("logs.created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("logs.created_at <= ?", endTimestamp)
	}
	if group != "" {
		tx = tx.Where("logs."+logGroupCol+" = ?", group)
	}
	if taskID != "" {
		tx = taskLogScope(tx, taskID, "logs.")
	}
	tx = applyCommonStatusFilter(tx, status)
	err = tx.Model(&Log{}).Limit(logSearchCountLimit).Count(&total).Error
	if err != nil {
		common.SysError("failed to count agent scoped logs: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}
	order := "logs.id desc"
	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		order = clickHouseLogOrder("logs.")
	}
	err = tx.Order(order).Limit(num).Offset(startIdx).Find(&logs).Error
	if err != nil {
		common.SysError("failed to search agent scoped logs: " + err.Error())
		return nil, 0, errors.New("查询日志失败")
	}

	formatUserLogs(logs, startIdx)
	return logs, total, err
}

// Stat 返回筛选范围内的钱包用量、订阅点数、优惠券消耗、测试额度消耗及实时请求速率。
// Quota 为含优惠券的总额口径，CouponQuota 单列其中的券消耗供展示拆分；
// TestQuota 直接汇总 logs.test_quota 原始列（写入时一次算定），不再现场推算。
type Stat struct {
	SubscriptionQuota int `json:"subscription_quota"`
	Quota             int `json:"quota"`
	CouponQuota       int `json:"coupon_quota"`
	TestQuota         int `json:"test_quota"`
	Rpm               int `json:"rpm"`
	Tpm               int `json:"tpm"`
}

// logFundingSourceMatch 判定某行资金来源是否为 source：优先读 funding_source 真列，
// 历史行（列仍为空、清洗任务尚未覆盖）回退 other JSON 空白无关匹配。
// 返回 SQL 片段与绑定参数，跨 SQLite/MySQL/PostgreSQL/ClickHouse 可用。
func logFundingSourceMatch(source string) (string, []interface{}) {
	return "(COALESCE(funding_source, '') = ? OR (COALESCE(funding_source, '') = '' AND replace(COALESCE(other, ''), ' ', '') LIKE ?))",
		[]interface{}{source, `%"billing_source":"` + source + `"%`}
}

// logFundingSourceNotMatch 判定某行资金来源不是 source（历史行回退 other JSON）。
func logFundingSourceNotMatch(source string) (string, []interface{}) {
	return "(COALESCE(funding_source, '') <> ? AND (COALESCE(funding_source, '') <> '' OR replace(COALESCE(other, ''), ' ', '') NOT LIKE ?))",
		[]interface{}{source, `%"billing_source":"` + source + `"%`}
}

// LogFundingSourceMatches 判断单条日志的资金来源是否为 source：真列优先，
// 历史行（列为空）回退 other.billing_source，口径与 logFundingSourceMatch 的 SQL 一致。
func LogFundingSourceMatches(log *Log, source string) bool {
	if log == nil {
		return false
	}
	if log.FundingSource != "" {
		return log.FundingSource == source
	}
	if log.Other == "" {
		return false
	}
	other, err := common.StrToMap(log.Other)
	if err != nil {
		return false
	}
	value, _ := other["billing_source"].(string)
	return value == source
}

// SumUsedQuota 按日志筛选条件分别汇总钱包金额与订阅点数，兼容点数仍存于 quota 的历史日志。
func SumUsedQuota(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string, channel int, group string) (stat Stat, err error) {
	subscriptionCond, subscriptionArgs := logFundingSourceMatch(FundingSourceSubscription)
	couponCond, couponArgs := logFundingSourceMatch(FundingSourceCoupon)
	selectArgs := make([]interface{}, 0, len(subscriptionArgs)*2+len(couponArgs))
	selectArgs = append(selectArgs, subscriptionArgs...)
	selectArgs = append(selectArgs, subscriptionArgs...)
	selectArgs = append(selectArgs, couponArgs...)
	tx := LOG_DB.Table("logs").Select(`COALESCE(SUM(CASE WHEN subscription_quota > 0 OR `+subscriptionCond+` THEN 0 ELSE quota END), 0) AS quota,
		COALESCE(SUM(CASE WHEN subscription_quota > 0 THEN subscription_quota WHEN `+subscriptionCond+` THEN quota ELSE 0 END), 0) AS subscription_quota,
		COALESCE(SUM(CASE WHEN `+couponCond+` THEN quota ELSE 0 END), 0) AS coupon_quota,
		COALESCE(SUM(COALESCE(test_quota, 0)), 0) AS test_quota`, selectArgs...)

	// 为rpm和tpm创建单独的查询
	rpmTpmQuery := LOG_DB.Table("logs").Select("count(*) rpm, COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0) tpm")

	if tx, err = applyExplicitLogTextFilter(tx, "username", username); err != nil {
		return stat, err
	}
	if rpmTpmQuery, err = applyExplicitLogTextFilter(rpmTpmQuery, "username", username); err != nil {
		return stat, err
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
		rpmTpmQuery = rpmTpmQuery.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if tx, err = applyExplicitLogTextFilter(tx, "model_name", modelName); err != nil {
		return stat, err
	}
	if rpmTpmQuery, err = applyExplicitLogTextFilter(rpmTpmQuery, "model_name", modelName); err != nil {
		return stat, err
	}
	if channel != 0 {
		tx = tx.Where("channel_id = ?", channel)
		rpmTpmQuery = rpmTpmQuery.Where("channel_id = ?", channel)
	}
	if group != "" {
		tx = tx.Where(logGroupCol+" = ?", group)
		rpmTpmQuery = rpmTpmQuery.Where(logGroupCol+" = ?", group)
	}

	tx = tx.Where("type = ?", LogTypeConsume)
	rpmTpmQuery = rpmTpmQuery.Where("type = ?", LogTypeConsume)

	// 只统计最近60秒的rpm和tpm
	rpmTpmQuery = rpmTpmQuery.Where("created_at >= ?", time.Now().Add(-60*time.Second).Unix())

	// 执行查询
	if err := tx.Scan(&stat).Error; err != nil {
		common.SysError("failed to query log stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}
	if err := rpmTpmQuery.Scan(&stat).Error; err != nil {
		common.SysError("failed to query rpm/tpm stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}

	return stat, nil
}

// SumUsedQuotaByUserIds 与 SumUsedQuota 同构，但以 user_id IN (?) 取代 username 文本
// 过滤，供代理商范围化 stat 端点使用：范围完全由服务端传入的 userIds 决定，不接受
// channel 等管理员维度筛选。userIds 为空时返回零值 stat（绝不回退为全量）。
func SumUsedQuotaByUserIds(userIds []int, logType int, startTimestamp int64, endTimestamp int64, modelName string, tokenName string, group string) (stat Stat, err error) {
	if len(userIds) == 0 {
		return stat, nil
	}
	subscriptionCond, subscriptionArgs := logFundingSourceMatch(FundingSourceSubscription)
	couponCond, couponArgs := logFundingSourceMatch(FundingSourceCoupon)
	selectArgs := make([]interface{}, 0, len(subscriptionArgs)*2+len(couponArgs))
	selectArgs = append(selectArgs, subscriptionArgs...)
	selectArgs = append(selectArgs, subscriptionArgs...)
	selectArgs = append(selectArgs, couponArgs...)
	tx := LOG_DB.Table("logs").Select(`COALESCE(SUM(CASE WHEN subscription_quota > 0 OR `+subscriptionCond+` THEN 0 ELSE quota END), 0) AS quota,
		COALESCE(SUM(CASE WHEN subscription_quota > 0 THEN subscription_quota WHEN `+subscriptionCond+` THEN quota ELSE 0 END), 0) AS subscription_quota,
		COALESCE(SUM(CASE WHEN `+couponCond+` THEN quota ELSE 0 END), 0) AS coupon_quota,
		COALESCE(SUM(COALESCE(test_quota, 0)), 0) AS test_quota`, selectArgs...).Where("user_id IN ?", userIds)

	// 为rpm和tpm创建单独的查询
	rpmTpmQuery := LOG_DB.Table("logs").Select("count(*) rpm, COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0) tpm").Where("user_id IN ?", userIds)

	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
		rpmTpmQuery = rpmTpmQuery.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if tx, err = applyExplicitLogTextFilter(tx, "model_name", modelName); err != nil {
		return stat, err
	}
	if rpmTpmQuery, err = applyExplicitLogTextFilter(rpmTpmQuery, "model_name", modelName); err != nil {
		return stat, err
	}
	if group != "" {
		tx = tx.Where(logGroupCol+" = ?", group)
		rpmTpmQuery = rpmTpmQuery.Where(logGroupCol+" = ?", group)
	}

	tx = tx.Where("type = ?", LogTypeConsume)
	rpmTpmQuery = rpmTpmQuery.Where("type = ?", LogTypeConsume)

	// 只统计最近60秒的rpm和tpm
	rpmTpmQuery = rpmTpmQuery.Where("created_at >= ?", time.Now().Add(-60*time.Second).Unix())

	// 执行查询
	if err := tx.Scan(&stat).Error; err != nil {
		common.SysError("failed to query agent scoped log stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}
	if err := rpmTpmQuery.Scan(&stat).Error; err != nil {
		common.SysError("failed to query agent scoped rpm/tpm stat: " + err.Error())
		return stat, errors.New("查询统计数据失败")
	}

	return stat, nil
}

func SumUsedToken(logType int, startTimestamp int64, endTimestamp int64, modelName string, username string, tokenName string) (token int) {
	tx := LOG_DB.Table("logs").Select("COALESCE(sum(prompt_tokens), 0) + COALESCE(sum(completion_tokens), 0)")
	if username != "" {
		tx = tx.Where("username = ?", username)
	}
	if tokenName != "" {
		tx = tx.Where("token_name = ?", tokenName)
	}
	if startTimestamp != 0 {
		tx = tx.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp != 0 {
		tx = tx.Where("created_at <= ?", endTimestamp)
	}
	if modelName != "" {
		tx = tx.Where("model_name = ?", modelName)
	}
	tx.Where("type = ?", LogTypeConsume).Scan(&token)
	return token
}

func CountOldLog(ctx context.Context, targetTimestamp int64) (int64, error) {
	var total int64
	if err := LOG_DB.WithContext(ctx).Model(&Log{}).Where("created_at < ?", targetTimestamp).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func DeleteOldLogBatch(ctx context.Context, targetTimestamp int64, limit int) (int64, error) {
	if limit <= 0 {
		limit = 100
	}
	if nil != ctx.Err() {
		return 0, ctx.Err()
	}

	if common.UsingLogDatabase(common.DatabaseTypeClickHouse) {
		// ClickHouse DELETE is a heavy mutation that rewrites data parts, so
		// per-batch mutations would be pathologically slow. Remove all matching
		// rows in a single synchronous mutation regardless of limit; the reported
		// count lets the caller's progress loop complete in one pass.
		total, err := CountOldLog(ctx, targetTimestamp)
		if err != nil {
			return 0, err
		}
		if total == 0 {
			return 0, nil
		}
		if err := LOG_DB.WithContext(ctx).Exec(
			"ALTER TABLE logs DELETE WHERE created_at < ? SETTINGS mutations_sync = 1",
			targetTimestamp,
		).Error; err != nil {
			return 0, err
		}
		return total, nil
	}

	result := LOG_DB.WithContext(ctx).Where("created_at < ?", targetTimestamp).Limit(limit).Delete(&Log{})
	if nil != result.Error {
		return 0, result.Error
	}
	return result.RowsAffected, nil
}

// splitSubscriptionCharge 将已计算的订阅扣费移入独立字段；退款方向继续由日志 Type 表示。
// 这里只拆分审计记录，不改变实际扣费，也不对额度再次乘倍率或做展示换算。
// 判定读 funding_source 真列而非 other JSON（写入时已由 resolveLogFunding 算定）。
func (log *Log) splitSubscriptionCharge() {
	if log.FundingSource == FundingSourceSubscription {
		log.SubscriptionQuota = log.Quota
		log.Quota = 0
	}
}
