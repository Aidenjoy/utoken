package authz

import (
	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// migrateLegacyPolicies 把旧权限模型切换到菜单页面级模型时的存量策略一次性迁移：
//
//  1. 旧渠道细粒度权限（channel/read|operate|write|sensitive_write|secret_view）整体作废，
//     由 menu/channels 取代。角色基线随后由 seedDefaultPolicies 重建，用户级覆盖直接删除，
//     避免残留记录让旧权限语义在新模型下继续生效。
//  2. 旧「计费与支付-模型定价」（billing/model_pricing）并入系统设置-计费与支付子菜单，
//     用户级覆盖原样改写为 settings/billing，保留 allow/deny 效果，已授权管理员不受影响。
//
// 仅在主节点 Init 时执行，与 seedBuiltInRoles/resetBuiltInRolePolicies 同一批次。
func migrateLegacyPolicies(db *gorm.DB) error {
	if err := db.Where("ptype = ? AND v1 = ?", "p", "channel").Delete(&model.CasbinRule{}).Error; err != nil {
		return err
	}
	return db.Model(&model.CasbinRule{}).
		Where("ptype = ? AND v1 = ? AND v2 = ?", "p", "billing", "model_pricing").
		Updates(map[string]any{"v1": ResourceSettings, "v2": ActionSettingsBilling}).Error
}

// subscriptionBillingSplitMarker 是订阅账单权限拆分迁移的一次性标记 subject，
// 不对应任何真实用户/角色（用户 subject 为 user:N、角色为 role:key），
// 仅作为一条惰性策略行存在，保证迁移只执行一次。
const subscriptionBillingSplitMarker = "__authz_migration__"

// migrateSubscriptionBillingOverrides 把订阅管理（menu/subscriptions）的用户级覆盖
// 一次性复制到订阅账单（menu/subscription_billing）。订阅账单独立成页面前两者共用
// 订阅管理权限，复制保证曾被撤销订阅管理的管理员不会因新权限默认授予而重新看到
// 账单页。标记行存在即跳过，避免重启时把超管后续重新勾选的授权再次覆盖。
func migrateSubscriptionBillingOverrides(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var markerCount int64
		if err := tx.Model(&model.CasbinRule{}).
			Where("ptype = ? AND v0 = ? AND v1 = ? AND v2 = ?", "p", subscriptionBillingSplitMarker, ResourceMenu, ActionMenuSubscriptionBilling).
			Count(&markerCount).Error; err != nil {
			return err
		}
		if markerCount > 0 {
			return nil
		}

		var overrides []model.CasbinRule
		if err := tx.Where("ptype = ? AND v1 = ? AND v2 = ? AND v0 LIKE ?", "p", ResourceMenu, ActionMenuSubscriptions, "user:%").
			Find(&overrides).Error; err != nil {
			return err
		}
		for _, override := range overrides {
			var existing int64
			if err := tx.Model(&model.CasbinRule{}).
				Where("ptype = ? AND v0 = ? AND v1 = ? AND v2 = ?", "p", override.V0, ResourceMenu, ActionMenuSubscriptionBilling).
				Count(&existing).Error; err != nil {
				return err
			}
			if existing > 0 {
				continue
			}
			rule := model.CasbinRule{Ptype: "p", V0: override.V0, V1: ResourceMenu, V2: ActionMenuSubscriptionBilling, V3: override.V3}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&rule).Error; err != nil {
				return err
			}
		}

		marker := model.CasbinRule{Ptype: "p", V0: subscriptionBillingSplitMarker, V1: ResourceMenu, V2: ActionMenuSubscriptionBilling, V3: EffectAllow}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&marker).Error
	})
}
