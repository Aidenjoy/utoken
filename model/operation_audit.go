package model

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// OperationAudit 只追加运营变更和审计上下文，不保存登录凭据。
type OperationAudit struct {
	PointAudit
	ActorID   int
	ActorRole int
	Object    string `gorm:"size:128;index:idx_operation_audit_log_object"`
	Action    string `gorm:"size:64"`
	Previous  string `gorm:"type:text"`
	Current   string `gorm:"type:text"`
	Reason    string `gorm:"size:500"`
	RequestID string `gorm:"size:128;uniqueIndex:uk_operation_audit_log_request_id"`
	Result    string `gorm:"size:16"`
}

// TableName 固定审计表名称。
func (OperationAudit) TableName() string { return "operation_audit_log" }

// auditOperation 在业务事务内写入前后快照，失败则由调用方回滚。
func auditOperation(tx *gorm.DB, actor *User, action, object, reason, request string, before, after any) error {
	prev, err := common.Marshal(before)
	if err != nil {
		return err
	}
	next, err := common.Marshal(after)
	if err != nil {
		return err
	}
	return tx.Create(&OperationAudit{PointAudit: pointAudit(strconv.Itoa(actor.Id)), ActorID: actor.Id, ActorRole: actor.Role, Object: object, Action: action, Previous: string(prev), Current: string(next), Reason: reason, RequestID: request, Result: "success"}).Error
}

// BootstrapOperationRoot 仅供离线运维命令调用。双 ID 核验，固定审计键防止重复初始化。
func BootstrapOperationRoot(local int, upstream int64) error {
	if local <= 0 || upstream <= 0 {
		return ErrInvalidCredentials
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var binding UtokenBinding
		if err := lockForUpdate(tx).Where("local_user_id=? AND utoken_user_id=?", local, upstream).First(&binding).Error; err != nil {
			return err
		}
		var user User
		if err := lockForUpdate(tx).Where("status=?", common.UserStatusEnabled).First(&user, local).Error; err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&User{}).Joins("JOIN utoken_bindings ON utoken_bindings.local_user_id=users.id").Where("users.role=?", common.RoleRootUser).Count(&n).Error; err != nil {
			return err
		}
		if n != 0 {
			return errors.New("已有绑定原站的超级管理员")
		}
		if err := auditOperation(tx, &User{Role: common.RoleRootUser}, "bootstrap", fmt.Sprint("user/", local), "offline bootstrap", "bootstrap-root", user.Role, common.RoleRootUser); err != nil {
			return err
		}
		return tx.Model(&user).Update("role", common.RoleRootUser).Error
	})
}
