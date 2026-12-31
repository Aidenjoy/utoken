package model

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	commonRelay "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/types"

	"gorm.io/gorm"
)

type TaskStatus string

func (t TaskStatus) ToVideoStatus() string {
	var status string
	switch t {
	case TaskStatusQueued, TaskStatusSubmitted, TaskStatusNotStart:
		// NOT_START 表示刚提交、等待轮询首次更新，对外应视为排队中而非未知状态
		status = dto.VideoStatusQueued
	case TaskStatusInProgress:
		status = dto.VideoStatusInProgress
	case TaskStatusSuccess:
		status = dto.VideoStatusCompleted
	case TaskStatusFailure:
		status = dto.VideoStatusFailed
	case TaskStatusCancelled:
		// 用户取消：对 OpenAI video 协议消费方没有 cancelled 枚举，按失败上报，
		// 下游中转站才会退还它自己用户的预扣。
		status = dto.VideoStatusFailed
	case TaskStatusTimeoutUnresolved:
		// 超时且上游无法解析、保留预扣待人工核对：对外不谎报成功/失败，按未知处理
		status = dto.VideoStatusUnknown
	default:
		status = dto.VideoStatusUnknown // Default fallback
	}
	return status
}

// ToArkStatus 转换为火山方舟视频任务协议的状态枚举。
func (t TaskStatus) ToArkStatus() string {
	switch t {
	case TaskStatusNotStart, TaskStatusSubmitted, TaskStatusQueued:
		return "queued"
	case TaskStatusInProgress, TaskStatusUnknown:
		return "running"
	case TaskStatusSuccess:
		return "succeeded"
	case TaskStatusFailure:
		return "failed"
	case TaskStatusCancelled:
		return "cancelled"
	case TaskStatusTimeoutUnresolved:
		return "expired"
	default:
		return "running"
	}
}

const (
	TaskStatusNotStart   TaskStatus = "NOT_START"
	TaskStatusSubmitted             = "SUBMITTED"
	TaskStatusQueued                = "QUEUED"
	TaskStatusInProgress            = "IN_PROGRESS"
	TaskStatusFailure               = "FAILURE"
	TaskStatusSuccess               = "SUCCESS"
	TaskStatusUnknown               = "UNKNOWN"
	// TaskStatusTimeoutUnresolved 超时后多轮回源仍无法从上游解析出终态（上游不可达/
	// 记录过期/渠道被删除等）。它不是 FAILURE：不退款、保留预扣估值，等待人工核对，
	// 且被排除出自动轮询以约束负载；管理员可用"重新查询"按钮随时解析（成功即结算、
	// 失败即退款）。
	TaskStatusTimeoutUnresolved = "TIMEOUT_UNRESOLVED"
	// TaskStatusCancelled 用户在任务进入终态前主动取消。它是计费终态：预扣已全额退还，
	// 与 FAILURE/SUCCESS 一样被排除出自动轮询与超时回源；支持取消的上游由对应 API
	// 先取消成功再迁入此状态，本地不再结算，ApplyUpstreamTaskResult 对 CANCELLED 直接拦截。
	TaskStatusCancelled = "CANCELLED"
)

// terminalTaskStatuses 任务的生命周期终态集合：进入其中之一后不再被自动轮询、
// 超时回源与在途统计捞起。新增终态必须登记在这里，否则后台轮询会把已退款/已结算
// 的任务再次推进并产生第二笔资金变动。
var terminalTaskStatuses = []string{
	string(TaskStatusFailure),
	string(TaskStatusSuccess),
	string(TaskStatusTimeoutUnresolved),
	string(TaskStatusCancelled),
}

// unfinishedTaskQuery 追加「未进入终态」过滤（progress 未到 100% 且状态非终态）。
func unfinishedTaskQuery(db *gorm.DB) *gorm.DB {
	return db.Where("progress != ?", "100%").
		Where("status NOT IN ?", terminalTaskStatuses)
}

type Task struct {
	ID         int64                 `json:"id" gorm:"primary_key;AUTO_INCREMENT"`
	CreatedAt  int64                 `json:"created_at" gorm:"index"`
	UpdatedAt  int64                 `json:"updated_at"`
	TaskID     string                `json:"task_id" gorm:"type:varchar(191);index"` // 第三方id，不一定有/ song id\ Task id
	Platform   constant.TaskPlatform `json:"platform" gorm:"type:varchar(30);index"` // 平台
	UserId     int                   `json:"user_id" gorm:"index"`
	Group      string                `json:"group" gorm:"type:varchar(50)"` // 修正计费用
	ChannelId  int                   `json:"channel_id" gorm:"index"`
	Quota      int                   `json:"quota"`
	Action     string                `json:"action" gorm:"type:varchar(40);index"` // 任务类型, song, lyrics, description-mode
	Status     TaskStatus            `json:"status" gorm:"type:varchar(20);index"` // 任务状态
	FailReason string                `json:"fail_reason"`
	SubmitTime int64                 `json:"submit_time" gorm:"index"`
	StartTime  int64                 `json:"start_time" gorm:"index"`
	FinishTime int64                 `json:"finish_time" gorm:"index"`
	Progress   string                `json:"progress" gorm:"type:varchar(20);index"`
	Properties Properties            `json:"properties" gorm:"type:json"`
	Username   string                `json:"username,omitempty" gorm:"-"`
	// ChannelName/ChannelInfo 为列表展示回填的渠道元数据（tasks 表只存 channel_id）。
	ChannelName string `json:"channel_name,omitempty" gorm:"-"`
	ChannelInfo string `json:"channel_info,omitempty" gorm:"-"`
	// 禁止返回给用户，内部可能包含key等隐私信息
	PrivateData TaskPrivateData `json:"-" gorm:"column:private_data;type:json"`
	Data        json.RawMessage `json:"data" gorm:"type:json"`
	// RequestData 用户提交任务时的原始请求体快照（base64 媒体已截断、URL 原样保留），
	// 与 Data（上游响应快照）对称落库，供管理端任务日志回溯「传入参数」；
	// 旧任务为空，前端回退展示 properties。
	RequestData json.RawMessage `json:"request_data,omitempty" gorm:"type:json"`
	// 超时回源退避元数据（sweepTimedOutTasks 使用）：解析尝试次数、下次可解析时刻、
	// 最近一次解析失败原因。用独立列而非 PrivateData JSON，避免与在途轮询并发改写
	// JSON 列时互相覆盖。
	ResolveAttempts  int    `json:"resolve_attempts" gorm:"column:resolve_attempts"`
	NextResolveAt    int64  `json:"next_resolve_at" gorm:"column:next_resolve_at;index"`
	LastResolveError string `json:"last_resolve_error" gorm:"column:last_resolve_error;type:varchar(255)"`
	// TokenRateScale 记录任务 usage 被用户 token 费率缩放前的原始上游用量与所用费率
	//（见 service.ScaleSeedanceTaskUsageByUserRate）。仅内存传递（gorm:"-"）：
	// 结算写日志时随 other.admin_info 落库，供超管核对「原 tokens → 费率 → 计费 tokens」；
	// 不进 tasks 表，也不进任务 JSON 响应。
	TokenRateScale *TaskTokenRateScale `json:"-" gorm:"-"`
	// UpstreamPaidQuota/UpstreamDiscount 上游支付快照（计费时写入：官方价×渠道进货折扣），
	// 仅管理端任务日志经 TaskDto 显式输出，json:"-" 防止任何直接序列化泄露。
	// 用独立列而非 PrivateData JSON：结算/退款定向更新单列，不与在途轮询的
	// JSON 列写入互相覆盖（同 ResolveAttempts 的考量）。0 表示未记录。
	UpstreamPaidQuota int     `json:"-" gorm:"column:upstream_paid_quota"`
	UpstreamDiscount  float64 `json:"-" gorm:"column:upstream_discount"`
	// UpstreamReceivableQuota/UpstreamCreditDeducted 渠道应收（官方价×窗口/折扣
	// 因子）与余额抵扣快照：实收 = 应收 − 抵扣。与实收列同步定向更新。
	UpstreamReceivableQuota int `json:"-" gorm:"column:upstream_receivable_quota"`
	UpstreamCreditDeducted  int `json:"-" gorm:"column:upstream_credit_deducted"`
	// UpstreamSnapshotted 标记快照已写入：测试渠道快照 paid=0 且 ratio=0，
	// 与「未记录」的零值无法区分，必须靠独立标记（历史行无此列时按
	// paid/ratio 非零兜底判定）。退款清零时复位。
	UpstreamSnapshotted bool `json:"-" gorm:"column:upstream_snapshotted"`
}

// AttachTaskChannelMeta 批量回填任务的渠道名称与渠道信息（展示用，tasks 表只存 channel_id）。
func AttachTaskChannelMeta(tasks []*Task) {
	channelIds := types.NewSet[int]()
	for _, task := range tasks {
		if task.ChannelId != 0 {
			channelIds.Add(task.ChannelId)
		}
	}
	if channelIds.Len() == 0 {
		return
	}
	metaMap, err := channelMetaByID(channelIds.Items())
	if err != nil {
		return
	}
	for _, task := range tasks {
		meta := metaMap[task.ChannelId]
		task.ChannelName = meta.Name
		task.ChannelInfo = meta.Info
	}
}

// TaskTokenRateScale token 费率缩放前的原始 usage 与所用费率。
type TaskTokenRateScale struct {
	Rate                     float64 `json:"rate"`
	OriginalCompletionTokens int64   `json:"original_completion_tokens"`
	OriginalTotalTokens      int64   `json:"original_total_tokens"`
}

func (t *Task) SetData(data any) {
	b, _ := common.Marshal(data)
	t.Data = json.RawMessage(b)
}

func (t *Task) GetData(v any) error {
	return common.Unmarshal(t.Data, &v)
}

type Properties struct {
	Input             string `json:"input"`
	UpstreamModelName string `json:"upstream_model_name,omitempty"`
	OriginModelName   string `json:"origin_model_name,omitempty"`
	// RequestURL 提交任务时拼接完成的最终上游地址（凭据 query 已脱敏），
	// 供任务日志详情「传入参数」展示；旧任务为空。
	RequestURL string `json:"request_url,omitempty"`
}

func (m *Properties) Scan(val interface{}) error {
	bytesValue, _ := val.([]byte)
	if len(bytesValue) == 0 {
		*m = Properties{}
		return nil
	}
	return common.Unmarshal(bytesValue, m)
}

func (m Properties) Value() (driver.Value, error) {
	if m == (Properties{}) {
		return nil, nil
	}
	return common.Marshal(m)
}

type TaskPrivateData struct {
	SubscriptionPointsRatio        float64 `json:"subscription_points_ratio,omitempty"`
	SubscriptionGrossProfitPercent float64 `json:"subscription_gross_profit_percent,omitempty"`
	Key                            string  `json:"key,omitempty"`
	UpstreamTaskID                 string  `json:"upstream_task_id,omitempty"` // 上游真实 task ID
	ResultURL                      string  `json:"result_url,omitempty"`       // 任务成功后的结果 URL（视频地址等）
	// DeletedAt 是公开协议删除标记；保留本地任务行用于计费与审计，但不再对外返回。
	DeletedAt int64 `json:"deleted_at,omitempty"`
	// 计费上下文：用于异步退款/差额结算（轮询阶段读取）
	BillingSource  string              `json:"billing_source,omitempty"`  // "wallet"、"subscription"、"organization" 或 "coupon"
	SubscriptionId int                 `json:"subscription_id,omitempty"` // 订阅 ID，用于订阅退款
	CouponId       int                 `json:"coupon_id,omitempty"`       // 代金券 ID，用于券差额结算/退款
	OrgId          int                 `json:"org_id,omitempty"`          // 企业 ID，用于企业池差额结算/退款
	TokenId        int                 `json:"token_id,omitempty"`        // 令牌 ID，用于令牌额度退款
	NodeName       string              `json:"node_name,omitempty"`       // 发起任务的节点名，轮询结算阶段据此归属日志而非最后查询节点
	BillingContext *TaskBillingContext `json:"billing_context,omitempty"` // 计费参数快照（用于轮询阶段重新计算）
	// VideoSeconds 为上游终态返回的视频计费时长（秒，wan usage.duration / seedance duration），
	// 随日志 other.video_seconds 展示；仅成功任务写入，旧任务为 0。
	VideoSeconds float64 `json:"video_seconds,omitempty"`
	// VideoInputSeconds/VideoOutputSeconds 为 happywan 上游拆分返回的输入/输出视频时长
	// （usage.input_video_duration / output_video_duration），随日志 other 展示，
	// 供前端把「输入 / 输出」秒数分开显示；其它模型不填，旧任务为 0。
	VideoInputSeconds  float64 `json:"video_input_seconds,omitempty"`
	VideoOutputSeconds float64 `json:"video_output_seconds,omitempty"`
}

// TaskBillingContext 记录任务提交时的计费参数，以便轮询阶段可以重新计算额度。
type TaskBillingContext struct {
	ModelPrice      float64            `json:"model_price,omitempty"`       // 模型单价
	GroupRatio      float64            `json:"group_ratio,omitempty"`       // 分组倍率
	ModelRatio      float64            `json:"model_ratio,omitempty"`       // 模型倍率
	OtherRatios     map[string]float64 `json:"other_ratios,omitempty"`      // 附加倍率（时长、分辨率等）
	OriginModelName string             `json:"origin_model_name,omitempty"` // 模型名称，必须为OriginModelName
	PerCallBilling  bool               `json:"per_call_billing,omitempty"`  // 按次计费：跳过轮询阶段的差额结算
	HasVideo        bool               `json:"has_video,omitempty"`         // seedance：提交时请求是否含视频输入，结算按响应分辨率重算时复用
}

// GetUpstreamTaskID 获取上游真实 task ID（用于与 provider 通信）
// 旧数据没有 UpstreamTaskID 时，TaskID 本身就是上游 ID
func (t *Task) GetUpstreamTaskID() string {
	if t.PrivateData.UpstreamTaskID != "" {
		return t.PrivateData.UpstreamTaskID
	}
	return t.TaskID
}

func (t *Task) IsDeleted() bool {
	return t.PrivateData.DeletedAt > 0
}

// MarkDeleted 仅更新删除标记，避免覆盖轮询或结算并发写入的其他任务字段。
func (t *Task) MarkDeleted() error {
	t.PrivateData.DeletedAt = time.Now().Unix()
	return DB.Model(t).Update("private_data", t.PrivateData).Error
}

// UpdateUpstreamPaid 定向更新上游支付快照（结算回填/按次提交），不触碰其他
// 字段，避免覆盖轮询并发写入。测试渠道 paid=0/ratio=0 也是有效快照，
// 由 upstream_snapshotted 标记区分「未记录」。清除快照走 ClearUpstreamPaid。
// receivable/deducted 为渠道应收与余额抵扣快照（实收 = 应收 − 抵扣）。
func (t *Task) UpdateUpstreamPaid(paid int, ratio float64, receivable int, deducted int) error {
	t.UpstreamPaidQuota = paid
	t.UpstreamDiscount = ratio
	t.UpstreamReceivableQuota = receivable
	t.UpstreamCreditDeducted = deducted
	t.UpstreamSnapshotted = true
	return DB.Model(&Task{}).Where("id = ?", t.ID).Updates(map[string]any{
		"upstream_paid_quota":       paid,
		"upstream_discount":         ratio,
		"upstream_receivable_quota": receivable,
		"upstream_credit_deducted":  deducted,
		"upstream_snapshotted":      true,
	}).Error
}

// ClearUpstreamPaid 退款后清除上游快照（管理端任务日志回到「—」）。
func (t *Task) ClearUpstreamPaid() error {
	t.UpstreamPaidQuota = 0
	t.UpstreamDiscount = 0
	t.UpstreamReceivableQuota = 0
	t.UpstreamCreditDeducted = 0
	t.UpstreamSnapshotted = false
	return DB.Model(&Task{}).Where("id = ?", t.ID).Updates(map[string]any{
		"upstream_paid_quota":       0,
		"upstream_discount":         0,
		"upstream_receivable_quota": 0,
		"upstream_credit_deducted":  0,
		"upstream_snapshotted":      false,
	}).Error
}

// UpdateTaskUpstreamPaidByTaskID 「重新计算」按对外 task_id 定向修正任务上游
// 快照：只修正仍持有快照的任务（退款已清除快照的不回写），不触碰其他字段。
// 返回修正行数（任务不存在或已清快照时为 0）。
func UpdateTaskUpstreamPaidByTaskID(taskID string, paid int, ratio float64, receivable int, deducted int) (int64, error) {
	if taskID == "" {
		return 0, nil
	}
	res := DB.Model(&Task{}).
		Where("task_id = ? AND upstream_snapshotted = ?", taskID, true).
		Updates(map[string]any{
			"upstream_paid_quota":       paid,
			"upstream_discount":         ratio,
			"upstream_receivable_quota": receivable,
			"upstream_credit_deducted":  deducted,
		})
	return res.RowsAffected, res.Error
}

// GetResultURL 获取任务结果 URL（视频地址等）。
// 旧成功任务把结果地址存在 FailReason 中；非成功任务的 FailReason 是错误信息，不能作为结果地址返回。
func (t *Task) GetResultURL() string {
	if t.PrivateData.ResultURL != "" {
		return t.PrivateData.ResultURL
	}
	if t.Status == TaskStatusSuccess {
		return t.FailReason
	}
	return ""
}

// GenerateTaskID 生成对外暴露的 task_xxxx 格式 ID
func GenerateTaskID() string {
	key, _ := common.GenerateRandomCharsKey(32)
	return "task_" + key
}

func (p *TaskPrivateData) Scan(val interface{}) error {
	bytesValue, _ := val.([]byte)
	if len(bytesValue) == 0 {
		return nil
	}
	return common.Unmarshal(bytesValue, p)
}

func (p TaskPrivateData) Value() (driver.Value, error) {
	if (p == TaskPrivateData{}) {
		return nil, nil
	}
	return common.Marshal(p)
}

// SyncTaskQueryParams 用于包含所有搜索条件的结构体，可以根据需求添加更多字段
type SyncTaskQueryParams struct {
	Platform       constant.TaskPlatform
	ChannelID      string
	TaskID         string
	UserID         string
	Username       string
	Action         string
	Status         string
	StartTimestamp int64
	EndTimestamp   int64
	UserIDs        []int
}

// applyTaskUsernameFilter 按用户名过滤任务。tasks 表只存 user_id，
// 经 users 表子查询映射；匹配语义与通用日志 applyExplicitLogTextFilter
// 一致：默认精确，含 % 时 LIKE 模糊。
func applyTaskUsernameFilter(query *gorm.DB, username string) *gorm.DB {
	if username == "" {
		return query
	}
	if strings.Contains(username, "%") {
		return query.Where("user_id IN (SELECT id FROM users WHERE username LIKE ?)", username)
	}
	return query.Where("user_id IN (SELECT id FROM users WHERE username = ?)", username)
}

func InitTask(platform constant.TaskPlatform, relayInfo *commonRelay.RelayInfo) *Task {
	properties := Properties{}
	privateData := TaskPrivateData{}
	if relayInfo != nil && relayInfo.ChannelMeta != nil {
		if relayInfo.ChannelMeta.ChannelType == constant.ChannelTypeGemini ||
			relayInfo.ChannelMeta.ChannelType == constant.ChannelTypeVertexAi {
			privateData.Key = relayInfo.ChannelMeta.ApiKey
		}
		if relayInfo.UpstreamModelName != "" {
			properties.UpstreamModelName = relayInfo.UpstreamModelName
		}
		if relayInfo.OriginModelName != "" {
			properties.OriginModelName = relayInfo.OriginModelName
		}
	}
	if relayInfo != nil && relayInfo.UpstreamRequestURL != "" {
		properties.RequestURL = relayInfo.UpstreamRequestURL
	}

	// 使用预生成的公开 ID（如果有），否则新生成
	taskID := ""
	if relayInfo.TaskRelayInfo != nil && relayInfo.TaskRelayInfo.PublicTaskID != "" {
		taskID = relayInfo.TaskRelayInfo.PublicTaskID
	} else {
		taskID = GenerateTaskID()
	}

	t := &Task{
		TaskID:      taskID,
		UserId:      relayInfo.UserId,
		Group:       relayInfo.UsingGroup,
		SubmitTime:  time.Now().Unix(),
		Status:      TaskStatusNotStart,
		Progress:    "0%",
		ChannelId:   relayInfo.ChannelId,
		Platform:    platform,
		Properties:  properties,
		PrivateData: privateData,
	}
	return t
}

func TaskGetAllUserTask(userId int, startIdx int, num int, queryParams SyncTaskQueryParams) []*Task {
	var tasks []*Task
	var err error

	// 初始化查询构建器
	query := DB.Where("user_id = ?", userId)

	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.StartTimestamp != 0 {
		// 假设您已将前端传来的时间戳转换为数据库所需的时间格式，并处理了时间戳的验证和解析
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}

	// 获取数据
	err = query.Omit("channel_id").Order("id desc").Limit(num).Offset(startIdx).Find(&tasks).Error
	if err != nil {
		return nil
	}

	return tasks
}

func applyTaskListFilters(query *gorm.DB, queryParams SyncTaskQueryParams) *gorm.DB {
	if queryParams.ChannelID != "" {
		query = query.Where("channel_id = ?", queryParams.ChannelID)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.UserID != "" {
		query = query.Where("user_id = ?", queryParams.UserID)
	}
	if len(queryParams.UserIDs) != 0 {
		query = query.Where("user_id in (?)", queryParams.UserIDs)
	}
	query = applyTaskUsernameFilter(query, queryParams.Username)
	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.StartTimestamp != 0 {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}
	return query
}

func TaskGetAllTasks(startIdx int, num int, queryParams SyncTaskQueryParams) []*Task {
	var tasks []*Task
	query := applyTaskListFilters(DB, queryParams)
	err := query.Order("id desc").Limit(num).Offset(startIdx).Find(&tasks).Error
	if err != nil {
		return nil
	}

	return tasks
}

// TaskScanForExport 导出专用分批扫描：主键游标 id 升序（afterId 传上一批末行
// id），与列表筛选同源。只读，不改任何行。
func TaskScanForExport(queryParams SyncTaskQueryParams, afterId int64, limit int) ([]*Task, error) {
	tasks := make([]*Task, 0, limit)
	query := applyTaskListFilters(DB, queryParams).Where("id > ?", afterId)
	if err := query.Order("id").Limit(limit).Find(&tasks).Error; err != nil {
		return nil, err
	}
	AttachTaskChannelMeta(tasks)
	return tasks, nil
}

func GetTimedOutUnfinishedTasks(cutoffUnix int64, limit int) []*Task {
	var tasks []*Task
	err := unfinishedTaskQuery(DB).
		Where("submit_time < ?", cutoffUnix).
		Order("submit_time").
		Limit(limit).
		Find(&tasks).Error
	if err != nil {
		return nil
	}
	return tasks
}

// CountInFlightTasksByChannelIDs 统计给定渠道下仍在途（未进入终态、未被挂起标记）的
// 异步任务数。用于删除渠道前的护栏：删除会丢失回源凭证（key/base_url），使这些
// 任务永远无法解析。禁用渠道不受影响（缓存仍保留禁用渠道，可继续回源）。
func CountInFlightTasksByChannelIDs(ids []int) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	var count int64
	err := unfinishedTaskQuery(DB.Model(&Task{}).Where("channel_id in (?)", ids)).
		Count(&count).Error
	return count, err
}

func GetAllUnFinishSyncTasks(limit int) []*Task {
	var tasks []*Task
	var err error
	// get all tasks progress is not 100%
	err = unfinishedTaskQuery(DB).Limit(limit).Order("id").Find(&tasks).Error
	if err != nil {
		return nil
	}
	return tasks
}

// HasUnfinishedSyncTasks reports whether at least one async (Suno/video) task is
// still in progress. It is a cheap existence check (LIMIT 1) used to decide
// whether the async_task_poll system task needs to run; when no task is pending
// the scheduler skips creating a row entirely.
func HasUnfinishedSyncTasks() bool {
	var id int64
	err := unfinishedTaskQuery(DB.Model(&Task{})).
		Limit(1).
		Pluck("id", &id).Error
	return err == nil && id != 0
}

func GetByOnlyTaskId(taskId string) (*Task, bool, error) {
	if taskId == "" {
		return nil, false, nil
	}
	var task *Task
	var err error
	err = DB.Where("task_id = ?", taskId).First(&task).Error
	exist, err := RecordExist(err)
	if err != nil {
		return nil, false, err
	}
	return task, exist, err
}

func GetByTaskId(userId int, taskId string) (*Task, bool, error) {
	if taskId == "" {
		return nil, false, nil
	}
	var task *Task
	var err error
	err = DB.Where("user_id = ? and task_id = ?", userId, taskId).
		First(&task).Error
	exist, err := RecordExist(err)
	if err != nil {
		return nil, false, err
	}
	return task, exist, err
}

func GetByTaskIds(userId int, taskIds []any) ([]*Task, error) {
	if len(taskIds) == 0 {
		return nil, nil
	}
	var task []*Task
	var err error
	err = DB.Where("user_id = ? and task_id in (?)", userId, taskIds).
		Find(&task).Error
	if err != nil {
		return nil, err
	}
	return task, nil
}

// ListArkTasks 查询当前用户的方舟同族视频任务。模型、服务等级、删除标记和 Key
// 权限需要读取 JSON 或请求上下文，由公开 API 层继续过滤后再分页，保证 total 准确。
func ListArkTasks(userId int, taskIds []string, statuses []TaskStatus) ([]*Task, error) {
	platforms := []string{
		strconv.Itoa(constant.ChannelTypeArkNative),
		strconv.Itoa(constant.ChannelTypeBaiduDataBuilder),
		strconv.Itoa(constant.ChannelTypeTurboKZ),
		strconv.Itoa(constant.ChannelTypeSandAI),
	}
	query := DB.Where("user_id = ? AND platform IN ?", userId, platforms)
	if len(taskIds) > 0 {
		query = query.Where("task_id IN ?", taskIds)
	}
	if len(statuses) > 0 {
		query = query.Where("status IN ?", statuses)
	}
	var tasks []*Task
	if err := query.Order("id DESC").Find(&tasks).Error; err != nil {
		return nil, err
	}
	return tasks, nil
}

func (Task *Task) Insert() error {
	var err error
	err = DB.Create(Task).Error
	return err
}

type taskSnapshot struct {
	Status     TaskStatus
	Progress   string
	StartTime  int64
	FinishTime int64
	FailReason string
	ResultURL  string
	Data       json.RawMessage
}

func (s taskSnapshot) Equal(other taskSnapshot) bool {
	return s.Status == other.Status &&
		s.Progress == other.Progress &&
		s.StartTime == other.StartTime &&
		s.FinishTime == other.FinishTime &&
		s.FailReason == other.FailReason &&
		s.ResultURL == other.ResultURL &&
		bytes.Equal(s.Data, other.Data)
}

func (t *Task) Snapshot() taskSnapshot {
	return taskSnapshot{
		Status:     t.Status,
		Progress:   t.Progress,
		StartTime:  t.StartTime,
		FinishTime: t.FinishTime,
		FailReason: t.FailReason,
		ResultURL:  t.PrivateData.ResultURL,
		Data:       t.Data,
	}
}

// Update 保存任务的全部字段，但排除 quota。
// quota 只能由 UpdateQuota（差额结算）和 ClaimRefundQuota（失败退款）显式写入：
// 轮询与客户端实时查询各自持有任务副本，若整体覆盖 quota，内存里的旧预扣额度会把
// 已退款（quota=0）的行改回去，让同一笔预扣被重复退款。
func (Task *Task) Update() error {
	var err error
	err = DB.Omit("quota").Save(Task).Error
	return err
}

func (t *Task) UpdateQuota() error {
	return DB.Model(t).Update("quota", t.Quota).Error
}

// ClaimRefundQuota 原子认领任务的预扣额度用于失败退款（CAS 把 quota 置零）。
// 返回认领到的额度；返回 0 表示无可退额度或已被其他调用方认领，调用方必须跳过退款。
// 退款的资金调整不是幂等操作，"恰好退一次"完全依赖这里的认领。
func (t *Task) ClaimRefundQuota() (int, error) {
	if t.Quota <= 0 {
		return 0, nil
	}
	claimed := t.Quota
	result := DB.Model(t).Where("quota = ?", claimed).Update("quota", 0)
	if result.Error != nil {
		return 0, result.Error
	}
	if result.RowsAffected == 0 {
		return 0, nil
	}
	t.Quota = 0
	return claimed, nil
}

// RestoreRefundQuota 归还认领后退款失败的额度（CAS：仅当 quota 仍为 0），
// 使下一次重试还能认领；否则一次瞬时 DB 故障会变成用户永久少退。
func (t *Task) RestoreRefundQuota(amount int) error {
	if amount <= 0 {
		return nil
	}
	result := DB.Model(t).Where("quota = ?", 0).Update("quota", amount)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected > 0 {
		t.Quota = amount
	}
	return nil
}

// UpdateWithStatus performs a conditional UPDATE guarded by fromStatus (CAS).
// Returns (true, nil) if this caller won the update, (false, nil) if
// another process already moved the task out of fromStatus.
//
// Uses Model().Select("*").Updates() instead of Save() because GORM's Save
// falls back to INSERT ON CONFLICT when the WHERE-guarded UPDATE matches
// zero rows, which silently bypasses the CAS guard.
//
// quota 被排除（同 Update）：状态/进度同步不得覆盖退款认领写入的 quota=0。
func (t *Task) UpdateWithStatus(fromStatus TaskStatus) (bool, error) {
	result := DB.Model(t).Where("status = ?", fromStatus).Select("*").Omit("quota").Updates(t)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

// TaskBulkUpdate performs an unconditional bulk UPDATE by upstream task_id strings.
// Same caveats as TaskBulkUpdateByID — no CAS guard.
func TaskBulkUpdate(taskIds []string, params map[string]any) error {
	if len(taskIds) == 0 {
		return nil
	}
	return DB.Model(&Task{}).
		Where("task_id in (?)", taskIds).
		Updates(params).Error
}

// TaskBulkUpdateByID performs an unconditional bulk UPDATE by primary key IDs.
// WARNING: This function has NO CAS (Compare-And-Swap) guard — it will overwrite
// any concurrent status changes. DO NOT use in billing/quota lifecycle flows
// (e.g., timeout, success, failure transitions that trigger refunds or settlements).
// For status transitions that involve billing, use Task.UpdateWithStatus() instead.
func TaskBulkUpdateByID(ids []int64, params map[string]any) error {
	if len(ids) == 0 {
		return nil
	}
	return DB.Model(&Task{}).
		Where("id in (?)", ids).
		Updates(params).Error
}

type TaskQuotaUsage struct {
	Mode  string  `json:"mode"`
	Count float64 `json:"count"`
}

// TaskCountAllTasks returns total tasks that match the given query params (admin usage)
func TaskCountAllTasks(queryParams SyncTaskQueryParams) int64 {
	var total int64
	query := DB.Model(&Task{})
	if queryParams.ChannelID != "" {
		query = query.Where("channel_id = ?", queryParams.ChannelID)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.UserID != "" {
		query = query.Where("user_id = ?", queryParams.UserID)
	}
	if len(queryParams.UserIDs) != 0 {
		query = query.Where("user_id in (?)", queryParams.UserIDs)
	}
	query = applyTaskUsernameFilter(query, queryParams.Username)
	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.StartTimestamp != 0 {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}
	_ = query.Count(&total).Error
	return total
}

// TaskCountAllUserTask returns total tasks for given user
func TaskCountAllUserTask(userId int, queryParams SyncTaskQueryParams) int64 {
	var total int64
	query := DB.Model(&Task{}).Where("user_id = ?", userId)
	if queryParams.TaskID != "" {
		query = query.Where("task_id = ?", queryParams.TaskID)
	}
	if queryParams.Action != "" {
		query = query.Where("action = ?", queryParams.Action)
	}
	if queryParams.Status != "" {
		query = query.Where("status = ?", queryParams.Status)
	}
	if queryParams.Platform != "" {
		query = query.Where("platform = ?", queryParams.Platform)
	}
	if queryParams.StartTimestamp != 0 {
		query = query.Where("submit_time >= ?", queryParams.StartTimestamp)
	}
	if queryParams.EndTimestamp != 0 {
		query = query.Where("submit_time <= ?", queryParams.EndTimestamp)
	}
	_ = query.Count(&total).Error
	return total
}

var arkTaskResponseFields = []string{
	"id", "model", "status", "content", "created_at", "draft", "duration",
	"error", "execution_expires_after", "frames", "framespersecond", "generate_audio",
	"output_format", "priority", "ratio", "resolution", "safety_identifier", "seed",
	"service_tier", "tools", "updated_at", "usage",
}

// ToArkTask 将本地上游快照转换为方舟公开任务结构。只保留官方字段，并以本地
// 公开 ID、模型和生命周期状态覆盖快照，避免映射 ID 或取消前的旧状态泄露出去。
func (t *Task) ToArkTask() map[string]any {
	var snapshot map[string]any
	if len(t.Data) > 0 {
		_ = common.Unmarshal(t.Data, &snapshot)
	}
	item := make(map[string]any, len(arkTaskResponseFields))
	for _, field := range arkTaskResponseFields {
		if value, ok := snapshot[field]; ok {
			item[field] = value
		}
	}
	item["id"] = t.TaskID
	item["status"] = t.Status.ToArkStatus()
	if t.Properties.OriginModelName != "" {
		item["model"] = t.Properties.OriginModelName
	} else if t.Properties.UpstreamModelName != "" {
		item["model"] = t.Properties.UpstreamModelName
	}
	createdAt := t.SubmitTime
	if createdAt == 0 {
		createdAt = t.CreatedAt
	}
	updatedAt := t.UpdatedAt
	if updatedAt == 0 {
		updatedAt = t.FinishTime
	}
	if updatedAt == 0 {
		updatedAt = createdAt
	}
	item["created_at"] = createdAt
	item["updated_at"] = updatedAt
	if _, ok := item["service_tier"]; !ok {
		item["service_tier"] = "default"
	}
	return item
}

func (t *Task) ToOpenAIVideo() *dto.OpenAIVideo {
	openAIVideo := dto.NewOpenAIVideo()
	openAIVideo.ID = t.TaskID
	openAIVideo.Status = t.Status.ToVideoStatus()
	openAIVideo.Model = t.Properties.OriginModelName
	openAIVideo.SetProgressStr(t.Progress)
	openAIVideo.CreatedAt = t.CreatedAt
	openAIVideo.CompletedAt = t.UpdatedAt
	openAIVideo.SetMetadata("url", t.GetResultURL())
	return openAIVideo
}
