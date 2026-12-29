package model

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// CanvasExportTask 保存发起人、列表范围与提交时的筛选快照。文件名和路径均由服务端生成。
type CanvasExportTask struct {
	PointAudit
	OperatorID int                           `gorm:"not null;index:idx_canvas_export_task_operator_id_kind"`
	Username   string                        `gorm:"size:64;not null"`
	Kind       string                        `gorm:"size:16;not null;index:idx_canvas_export_task_operator_id_kind"`
	AccountID  int                           `gorm:"not null"`
	Filters    ConfigJSON[CanvasAdminFilter] `gorm:"type:text;not null"`
	Status     string                        `gorm:"size:16;not null;index:idx_canvas_export_task_status"`
	ExpiresAt  int64                         `gorm:"not null"`
	PurgeAt    int64                         `gorm:"not null;index:idx_canvas_export_task_purge_at"`
	RowCount   int64                         `gorm:"not null"`
	FileSize   int64                         `gorm:"not null"`
	// 三库的唯一索引都允许多个 NULL。同一操作者同类任务尚未结束时不重复排队。
	ActiveKey *string `gorm:"size:64;uniqueIndex:uk_canvas_export_task_active_key"`
}

// TableName 区分导出队列与积分记账任务。
func (CanvasExportTask) TableName() string { return "canvas_export_task" }

// canvasExportFlow 与任务状态同事务写入，保留过期和删除历史。
type canvasExportFlow struct {
	PointAudit
	CanvasExportTaskID int64  `gorm:"not null;index:idx_canvas_export_flow_canvas_export_task_id"`
	PreviousStatus     string `gorm:"size:16;not null"`
	Status             string `gorm:"size:16;not null"`
}

// TableName 任务流程只追加，不随任务删除。
func (canvasExportFlow) TableName() string { return "canvas_export_flow" }

// CanvasExportView 任务记录不向客户端返回存储路径和筛选快照。
type CanvasExportView struct {
	ID              int64  `json:"id,string"`
	Kind            string `json:"kind"`
	AccountID       int    `json:"account_id"`
	AccountUsername string `json:"account_username,omitempty"`
	Status          string `json:"status"`
	Username        string `json:"username"`
	CreatedAt       int64  `json:"created_at"`
	ExpiresAt       int64  `json:"expires_at"`
	FileName        string `json:"file_name"`
	RowCount        int64  `json:"row_count"`
	FileSize        int64  `json:"file_size"`
}

var canvasExportDB *gorm.DB

// InitCanvasExports 独立准备导出表，初始化失败时不阻断原账户和生成业务。
func InitCanvasExports() error {
	canvasExportDB = nil
	if !CanvasMembershipReady() {
		return ErrDatabase
	}
	if err := prepareTables(&CanvasExportTask{}, &canvasExportFlow{}); err != nil {
		return err
	}
	canvasExportDB = DB
	return nil
}

// CheckOperator 执行器没有浏览器会话，执行时重新读取有效本地账号及其当前权限。
func (t CanvasExportTask) CheckOperator(ctx context.Context) error {
	var actor User
	if err := DB.WithContext(ctx).Select("id", "status", "role", "password").First(&actor, t.OperatorID).Error; err != nil {
		return err
	}
	if !actor.IsLocalAccount() || actor.Status != common.UserStatusEnabled {
		return ErrCanvasForbidden
	}
	return CheckCanvasExportAccess(ctx, actor.Id, actor.Role, t.Kind)
}

// CanvasExportsReady 只允许当前已迁移连接启动队列和访问任务。
func CanvasExportsReady() bool { return CanvasMembershipReady() && canvasExportDB == DB }

// CheckCanvasExportAccess 每次请求及任务开始前均按目标列表复核权限，禁止跨类型下载。
func CheckCanvasExportAccess(ctx context.Context, uid, role int, kind string) error {
	if !CanvasExportsReady() {
		return ErrDatabase
	}
	permission := "accounts"
	switch kind {
	case "accounts", "batches", "flows":
	case "usage":
		permission = "usage"
	default:
		return ErrPointInput
	}
	access, err := EffectiveCanvasPermissions(DB.WithContext(ctx), uid, role)
	if err != nil {
		return err
	}
	if !slices.Contains(access.Permissions, permission) {
		return ErrCanvasForbidden
	}
	return nil
}

// View 即使清理任务尚未执行，也按同一截止时刻拒绝过期下载。
func (t CanvasExportTask) View() CanvasExportView {
	status := t.Status
	if status == "completed" && t.ExpiresAt <= DB.NowFunc().Unix() {
		status = "expired"
	}
	prefix := "point-" + t.Kind
	if t.Kind == "usage" {
		prefix = "usage-logs"
	}
	if t.AccountID > 0 {
		prefix += "-" + strconv.Itoa(t.AccountID)
	}
	stamp := t.CreateTime.In(time.FixedZone("UTC+8", 8*3600)).Format("20060102-150405")
	return CanvasExportView{
		ID: t.ID, Kind: t.Kind, AccountID: t.AccountID, Username: t.Username, Status: status,
		CreatedAt: t.CreateTime.Unix(), ExpiresAt: t.ExpiresAt, RowCount: t.RowCount, FileSize: t.FileSize,
		FileName: prefix + "-" + stamp + ".csv",
	}
}

// LoadFilters 仅在执行单条任务时解析其筛选快照，损坏的记录按单次导出失败处理，不能阻塞后续任务或清理。
func (t *CanvasExportTask) LoadFilters(ctx context.Context) error {
	if err := DB.WithContext(ctx).Select("filters").Where("status = ? AND deleted = 0", "running").First(t, t.ID).Error; err != nil {
		return err
	}
	if !t.Filters.Data.Valid() {
		return ErrPointInput
	}
	return nil
}

// PageBefore 根据上批末行主键推进游标，不受列表页码和单页数量影响。
func (t CanvasExportTask) PageBefore(id int64) CanvasAdminFilter {
	q := t.Filters.Data
	q.Page, q.PageSize, q.WithSources = 1, 100, true
	q.exportBefore = &id
	return q
}

// CreateCanvasExport 冻结账号和筛选范围，导出全量命中数据，忽略页面位置。
func CreateCanvasExport(ctx context.Context, uid int, username, kind string, accountID int, q CanvasAdminFilter) (CanvasExportView, error) {
	detail := kind == "batches" || kind == "flows"
	if uid <= 0 || !q.Valid() || accountID < 0 || detail != (accountID > 0) {
		return CanvasExportView{}, ErrPointInput
	}
	key := fmt.Sprintf("%d/%s", uid, kind)
	task := CanvasExportTask{
		PointAudit: pointAudit(strconv.Itoa(uid)), OperatorID: uid, Username: username,
		Kind: kind, AccountID: accountID, Filters: ConfigJSON[CanvasAdminFilter]{Data: q}, ActiveKey: &key,
	}
	if err := task.Transition(ctx, "pending"); err != nil {
		return CanvasExportView{}, err
	}
	return task.View(), nil
}

// Transition 以当前状态为条件更新任务并追加流水，避免并发删除和失败重试覆盖终态。
func (t *CanvasExportTask) Transition(ctx context.Context, next string) error {
	if t.ID <= 0 {
		return ErrPointInput
	}
	previous, actor := t.Status, "system"
	switch {
	case previous == "" && next == "pending":
		actor = t.CreateBy
	case previous == "pending" && next == "running":
	case previous == "running" && next == "completed":
		t.ActiveKey = nil
		t.ExpiresAt = DB.NowFunc().Add(24 * time.Hour).Unix()
		t.PurgeAt = t.ExpiresAt
	case (previous == "running" || previous == "completed") && next == "failed":
		t.ActiveKey, t.ExpiresAt, t.PurgeAt = nil, 0, DB.NowFunc().Unix()
	case previous == "completed" && next == "expired" && t.ExpiresAt <= DB.NowFunc().Unix():
		t.PurgeAt = 0
	case (previous == "failed" || previous == "completed" || previous == "expired") && next == "deleted":
		t.Deleted, actor, t.PurgeAt = 1, t.CreateBy, DB.NowFunc().Unix()
	default:
		return ErrPointConflict
	}
	t.Status, t.UpdateBy = next, actor
	return DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		// 步骤1：首次提交由唯一索引防重，后续仅写状态和文件元数据，不覆盖查询条件。
		if previous == "" {
			if err := tx.Create(t).Error; err != nil {
				if isUniqueViolation(err) {
					return ErrPointConflict
				}
				return err
			}
		} else {
			result := tx.Model(t).Where("status=? AND deleted=0", previous).
				Select("Status", "UpdateBy", "UpdateTime", "RowCount", "FileSize", "ExpiresAt", "PurgeAt", "Deleted", "ActiveKey").Updates(t)
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrPointConflict
			}
		}
		// 步骤2：状态和操作人随任务一起提交。流水失败时回滚任务。
		return tx.Create(&canvasExportFlow{
			PointAudit: pointAudit(actor), CanvasExportTaskID: t.ID, PreviousStatus: previous, Status: next,
		}).Error
	})
}

// ListCanvasExports 仅列出本人在当前列表发起且未删除的任务。
func ListCanvasExports(ctx context.Context, uid int, kind string, q CanvasAdminFilter) (CanvasAdminPage[CanvasExportView], error) {
	out := CanvasAdminPage[CanvasExportView]{Items: []CanvasExportView{}}
	db := DB.WithContext(ctx).Model(&CanvasExportTask{}).Where("operator_id=? AND kind=? AND deleted=0", uid, kind)
	if err := db.Count(&out.Total).Error; err != nil {
		return out, err
	}
	var tasks []CanvasExportTask
	if err := db.Omit("Filters").Order("id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Find(&tasks).Error; err != nil {
		return out, err
	}
	for _, task := range tasks {
		out.Items = append(out.Items, task.View())
	}
	return out, nil
}

// FindCanvasExport 将发起人和类型同时纳入定位条件，避免凭任务号访问他人文件。
func FindCanvasExport(ctx context.Context, uid int, kind string, id int64) (CanvasExportTask, error) {
	var task CanvasExportTask
	result := DB.WithContext(ctx).Omit("Filters").Where("operator_id=? AND kind=? AND id=? AND deleted=0", uid, kind, id).Limit(1).Find(&task)
	if result.Error == nil && result.RowsAffected == 0 {
		return task, ErrCanvasNotFound
	}
	return task, result.Error
}

// NextCanvasExport 由持租约的单一执行器按提交顺序取任务，重启时先收尾中断任务。
func NextCanvasExport(ctx context.Context) (CanvasExportTask, error) {
	var task CanvasExportTask
	err := DB.WithContext(ctx).Omit("Filters").Where("status IN ? AND deleted=0", []string{"pending", "running"}).
		Order("id").Limit(1).Find(&task).Error
	if err == nil && task.Status == "pending" {
		err = task.Transition(ctx, "running")
	}
	return task, err
}

// CanvasExportsToPurge 获取到期及删除、失败后尚未完成清理的文件。进程重启后仍可重试。
func CanvasExportsToPurge(ctx context.Context) ([]CanvasExportTask, error) {
	var tasks []CanvasExportTask
	err := DB.WithContext(ctx).Omit("Filters").Where("purge_at>0 AND purge_at<=?", DB.NowFunc().Unix()).
		Order("purge_at").Limit(100).Find(&tasks).Error
	return tasks, err
}

// ConfirmPurge 文件移除后记录过期流水，已失败或已删除任务只清除待处理标记。
func (t CanvasExportTask) ConfirmPurge(ctx context.Context) error {
	if t.Status == "completed" {
		return t.Transition(ctx, "expired")
	}
	return DB.WithContext(ctx).Model(&t).Where("status=?", t.Status).UpdateColumn("purge_at", 0).Error
}
