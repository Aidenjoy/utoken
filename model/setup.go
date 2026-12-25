package model

import (
	"context"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Setup struct {
	ID            uint   `json:"id" gorm:"primaryKey"`
	Version       string `json:"version" gorm:"type:varchar(50);not null"`
	InitializedAt int64  `json:"initialized_at" gorm:"type:bigint;not null"`
}

func GetSetup() *Setup {
	var setup Setup
	err := DB.First(&setup).Error
	if err != nil {
		return nil
	}
	return &setup
}

// SetupLocalRoot 初始化时将安装标记和首个本站超管一起提交，避免并发请求创建多个超管。
func SetupLocalRoot(ctx context.Context, username, password string) error {
	hash, err := localPasswordHash(password)
	if err != nil {
		return err
	}
	return DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		// 步骤1：复核历史安装状态。固定首行 ID 使并发初始化仅有一次可提交。
		var count int64
		if err := tx.Model(&Setup{}).Count(&count).Error; err != nil || count != 0 {
			return ErrDatabase
		}
		if err := tx.Model(&User{}).Where("role = ?", common.RoleRootUser).Count(&count).Error; err != nil || count != 0 {
			return ErrDatabase
		}
		if err := tx.Create(&Setup{ID: 1, Version: common.Version, InitializedAt: time.Now().Unix()}).Error; err != nil {
			return err
		}
		// 步骤2：使用与普通注册相同的用户名和口令格式，初始化不发注册礼。
		return tx.Create(&User{Username: strings.ToLower(username), Password: hash, Role: common.RoleRootUser,
			Status: common.UserStatusEnabled, DisplayName: "Root User"}).Error
	})
}
