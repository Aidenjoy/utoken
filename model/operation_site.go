package model

import (
	"context"
	"os"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// 沿用原有站点配置，接口只允许修改名称。
const siteNameOption = "SystemName"

type SiteNameConfig struct {
	Name    string
	Managed bool
	stored  bool
}

type SiteNameChange struct {
	Name, Previous, Reason, RequestID string
}

// ReadSiteName 让超管刷新时直接看到其他实例保存的名称，部署方指定的名称只读。
func ReadSiteName(db *gorm.DB) (SiteNameConfig, error) {
	if name := os.Getenv("CREATIVE_SITE_NAME"); name != "" {
		return SiteNameConfig{Name: name, Managed: true}, nil
	}
	var row Option
	if err := db.Where(&Option{Key: siteNameOption}).Limit(1).Find(&row).Error; err != nil {
		return SiteNameConfig{}, err
	}
	if row.Key != "" {
		return SiteNameConfig{Name: row.Value, stored: true}, nil
	}
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return SiteNameConfig{Name: common.SystemName}, nil
}

// SaveSiteName 按确认时的旧名称检查并发修改，改名和审计一起提交后再更新本站缓存。
func SaveSiteName(ctx context.Context, actor *User, in SiteNameChange) (SiteNameConfig, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Reason = strings.TrimSpace(in.Reason)
	if actor == nil || in.Name == "" || utf8.RuneCountInString(in.Name) > 64 ||
		strings.IndexFunc(in.Name, unicode.IsControl) >= 0 || strings.ContainsAny(in.Name, "\u2028\u2029") ||
		in.Reason == "" || len(in.Reason) > 500 || !codePattern.MatchString(in.RequestID) {
		return SiteNameConfig{}, ErrOperation
	}
	optionSyncMu.Lock()
	defer optionSyncMu.Unlock()
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := operationActor(tx, actor, common.RoleRootUser); err != nil {
			return err
		}
		before, err := ReadSiteName(lockForUpdate(tx))
		if err != nil {
			return err
		}
		if before.Managed || before.Name != in.Previous {
			return ErrRevision
		}
		if before.Name == in.Name {
			return ErrOperation
		}
		row := Option{Key: siteNameOption, Value: in.Name}
		if before.stored {
			err = tx.Model(&row).Update("value", in.Name).Error
		} else {
			err = tx.Create(&row).Error
		}
		if err != nil {
			return err
		}
		return auditOperation(tx, actor, "site", siteNameOption, in.Reason, in.RequestID, before.Name, in.Name)
	})
	if err != nil {
		return SiteNameConfig{}, err
	}
	common.OptionMapRWMutex.Lock()
	if common.OptionMap != nil {
		common.OptionMap[siteNameOption] = in.Name
	}
	common.SystemName = in.Name
	common.OptionMapRWMutex.Unlock()
	return SiteNameConfig{Name: in.Name, stored: true}, nil
}
