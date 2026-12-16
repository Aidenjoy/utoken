package model

import (
	"context"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/internal/operation"
	"gorm.io/gorm"
)

// operationSubject 只读账户投影，沿用平台软删除范围，不加载邮箱、口令及凭证。
func operationSubject(tx *gorm.DB, uid int) (operation.Subject, error) {
	var subject operation.Subject
	err := tx.Model(&User{}).Select("id", "role", "status").Where("id=?", uid).Take(&subject).Error
	return subject, err
}

// loginEvent 为原站登录生成兼容旧版持久键的事实。重试必须复用原始 at。
func loginEvent(uid, role int, previous int64, at time.Time) ActivityEvent {
	e := operation.EventV1{UserID: uid, Kind: "USER_LOGIN", Source: "session", Object: fmt.Sprint(at.UnixNano()), At: at}
	return ActivityEvent{PointAudit: pointAudit("system"), EventKey: e.Key(), Kind: e.Kind, Source: e.Source, UserID: e.UserID, LocalRole: role, PreviousLogin: previous, OccurredAt: e.At.UnixMilli(), Object: e.Object, Status: "pending"}
}

// EnqueueLogin 登录路径只追加一次事实，避免等待预算锁。匹配和发放由持久任务执行。
func EnqueueLogin(ctx context.Context, u *User, at time.Time) error {
	event := loginEvent(u.Id, u.Role, u.LastLoginAt, at)
	db := DB.WithContext(ctx)
	err := db.Create(&event).Error
	if err != nil && ctx.Err() == nil {
		// 超时可能发生在提交之后，按原事件键核实，不能覆盖已完成状态。
		var n int64
		if db.Model(&ActivityEvent{}).Where("event_key=?", event.EventKey).Count(&n).Error == nil && n == 1 {
			return nil
		}
	}
	return err
}
