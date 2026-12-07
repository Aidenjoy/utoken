package model

import (
	"errors"
	"fmt"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// DiscountTemplateUser 记录模板已应用到用户的关联；关联存在 ⇒ 用户折扣等于模板折扣。
type DiscountTemplateUser struct {
	Id         int   `json:"id"`
	TemplateId int   `json:"template_id" gorm:"uniqueIndex:idx_discount_template_user,priority:1"`
	UserId     int   `json:"user_id" gorm:"uniqueIndex:idx_discount_template_user,priority:2;index"`
	CreatedAt  int64 `json:"created_at" gorm:"bigint"`
}

// AppliedUserBrief 模板列表悬停名单用的用户摘要，不落库。
type AppliedUserBrief struct {
	Id       int    `json:"id"`
	Username string `json:"username"`
}

// DiscountTemplateUserDetail 应用用户列表行：关联 + 用户摘要，不落库。
type DiscountTemplateUserDetail struct {
	UserId      int    `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	CreatedAt   int64  `json:"created_at"`
}

// appliedUsersPreviewMax 限制列表内联返回的悬停名单长度，超出部分前端以 "+N more" 提示。
const appliedUsersPreviewMax = 100

func (r *DiscountTemplateUser) BeforeCreate(tx *gorm.DB) error {
	r.CreatedAt = common.GetTimestamp()
	return nil
}

func dedupePositiveIds(ids []int) []int {
	unique := make([]int, 0, len(ids))
	seen := make(map[int]bool, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	return unique
}

func refreshModelDiscountsCacheForUsers(userIds []int, discountsJSON string) {
	for _, userId := range userIds {
		if err := updateUserModelDiscountsCache(userId, discountsJSON); err != nil {
			common.SysLog(fmt.Sprintf("failed to refresh model discounts cache (userId=%d): %s", userId, err.Error()))
		}
	}
}

// ApplyDiscountTemplateToUsers 覆盖所选用户折扣为模板值并建立关联，同时解除其与其他模板的关联。
func ApplyDiscountTemplateToUsers(templateId int, userIds []int) error {
	if templateId <= 0 {
		return errors.New("invalid discount template id")
	}
	uniqueIds := dedupePositiveIds(userIds)
	if len(uniqueIds) == 0 {
		return nil
	}
	var template DiscountTemplate
	if err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("id = ?", templateId).First(&template).Error; err != nil {
			return err
		}
		var existingUsers []int
		if err := tx.Model(&User{}).Where("id IN ?", uniqueIds).Pluck("id", &existingUsers).Error; err != nil {
			return err
		}
		if len(existingUsers) != len(uniqueIds) {
			return errors.New("包含不存在的用户")
		}
		if err := tx.Where("user_id IN ? AND template_id <> ?", uniqueIds, templateId).
			Delete(&DiscountTemplateUser{}).Error; err != nil {
			return err
		}
		var linked []int
		if err := tx.Model(&DiscountTemplateUser{}).
			Where("template_id = ? AND user_id IN ?", templateId, uniqueIds).
			Pluck("user_id", &linked).Error; err != nil {
			return err
		}
		linkedSet := make(map[int]bool, len(linked))
		for _, id := range linked {
			linkedSet[id] = true
		}
		rows := make([]DiscountTemplateUser, 0, len(uniqueIds))
		for _, id := range uniqueIds {
			if !linkedSet[id] {
				rows = append(rows, DiscountTemplateUser{TemplateId: templateId, UserId: id})
			}
		}
		if len(rows) > 0 {
			if err := tx.Create(&rows).Error; err != nil {
				return err
			}
		}
		return tx.Model(&User{}).Where("id IN ?", uniqueIds).
			Update("model_discounts", template.Discounts).Error
	}); err != nil {
		return err
	}
	refreshModelDiscountsCacheForUsers(uniqueIds, template.Discounts)
	return nil
}

// RemoveDiscountTemplateUsers 解除所选用户与模板的关联并清空其折扣回原价；未关联者不受影响。
func RemoveDiscountTemplateUsers(templateId int, userIds []int) error {
	if templateId <= 0 {
		return errors.New("invalid discount template id")
	}
	uniqueIds := dedupePositiveIds(userIds)
	if len(uniqueIds) == 0 {
		return nil
	}
	var linked []int
	if err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&DiscountTemplateUser{}).
			Where("template_id = ? AND user_id IN ?", templateId, uniqueIds).
			Pluck("user_id", &linked).Error; err != nil {
			return err
		}
		if len(linked) == 0 {
			return nil
		}
		if err := tx.Where("template_id = ? AND user_id IN ?", templateId, linked).
			Delete(&DiscountTemplateUser{}).Error; err != nil {
			return err
		}
		return tx.Model(&User{}).Where("id IN ?", linked).
			Update("model_discounts", "").Error
	}); err != nil {
		return err
	}
	refreshModelDiscountsCacheForUsers(linked, "")
	return nil
}

// ListDiscountTemplateUsers 分页返回模板已应用的用户（关联 + 用户摘要）。
func ListDiscountTemplateUsers(templateId int, pageInfo *common.PageInfo) error {
	if templateId <= 0 {
		return errors.New("invalid discount template id")
	}
	var total int64
	if err := DB.Model(&DiscountTemplateUser{}).Where("template_id = ?", templateId).Count(&total).Error; err != nil {
		return err
	}
	var rows []DiscountTemplateUser
	if err := DB.Where("template_id = ?", templateId).
		Order("created_at desc, id desc").
		Offset(pageInfo.GetStartIdx()).Limit(pageInfo.PageSize).
		Find(&rows).Error; err != nil {
		return err
	}
	details := make([]DiscountTemplateUserDetail, 0, len(rows))
	if len(rows) > 0 {
		userIds := make([]int, 0, len(rows))
		for _, r := range rows {
			userIds = append(userIds, r.UserId)
		}
		var users []User
		if err := DB.Where("id IN ?", userIds).Find(&users).Error; err != nil {
			return err
		}
		userById := make(map[int]User, len(users))
		for _, u := range users {
			userById[u.Id] = u
		}
		for _, r := range rows {
			u, ok := userById[r.UserId]
			if !ok {
				continue
			}
			details = append(details, DiscountTemplateUserDetail{
				UserId:      u.Id,
				Username:    u.Username,
				DisplayName: u.DisplayName,
				CreatedAt:   r.CreatedAt,
			})
		}
	}
	pageInfo.Total = int(total)
	pageInfo.Items = details
	return nil
}

// SetUserModelDiscountsWithTemplate 写单用户折扣并重置其模板关联（templateId>0 归属该模板，否则解除全部）。
func SetUserModelDiscountsWithTemplate(userId int, discountsJSON string, templateId int) error {
	if userId <= 0 {
		return errors.New("invalid user id")
	}
	if err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&User{}).Where("id = ?", userId).
			Update("model_discounts", discountsJSON).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", userId).Delete(&DiscountTemplateUser{}).Error; err != nil {
			return err
		}
		if templateId > 0 {
			return tx.Create(&DiscountTemplateUser{TemplateId: templateId, UserId: userId}).Error
		}
		return nil
	}); err != nil {
		return err
	}
	refreshModelDiscountsCacheForUsers([]int{userId}, discountsJSON)
	return nil
}

// UnlinkUserFromTemplates 解除用户与所有模板的关联（手动保存折扣时调用），不改动折扣本身。
func UnlinkUserFromTemplates(userId int) error {
	if userId <= 0 {
		return errors.New("invalid user id")
	}
	return DB.Where("user_id = ?", userId).Delete(&DiscountTemplateUser{}).Error
}

// GetUserDiscountTemplateId 返回用户当前归属的模板 id，无关联返回 0。
func GetUserDiscountTemplateId(userId int) (int, error) {
	var row DiscountTemplateUser
	err := DB.Where("user_id = ?", userId).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return row.TemplateId, nil
}

// attachAppliedUsers 为模板列表填充应用用户计数与 capped 悬停名单。
func attachAppliedUsers(templates []DiscountTemplate) error {
	if len(templates) == 0 {
		return nil
	}
	ids := make([]int, 0, len(templates))
	for _, t := range templates {
		ids = append(ids, t.Id)
	}
	type templateCount struct {
		TemplateId int
		Cnt        int64
	}
	var counts []templateCount
	if err := DB.Model(&DiscountTemplateUser{}).
		Select("template_id, COUNT(*) AS cnt").
		Where("template_id IN ?", ids).
		Group("template_id").Scan(&counts).Error; err != nil {
		return err
	}
	countByTemplate := make(map[int]int64, len(counts))
	for _, c := range counts {
		countByTemplate[c.TemplateId] = c.Cnt
	}
	var rows []DiscountTemplateUser
	if err := DB.Where("template_id IN ?", ids).
		Order("template_id, user_id").Find(&rows).Error; err != nil {
		return err
	}
	previewIds := make(map[int][]int, len(templates))
	allIds := make([]int, 0, len(rows))
	seen := make(map[int]bool, len(rows))
	for _, r := range rows {
		if len(previewIds[r.TemplateId]) >= appliedUsersPreviewMax {
			continue
		}
		previewIds[r.TemplateId] = append(previewIds[r.TemplateId], r.UserId)
		if !seen[r.UserId] {
			seen[r.UserId] = true
			allIds = append(allIds, r.UserId)
		}
	}
	usernameById := make(map[int]string, len(allIds))
	if len(allIds) > 0 {
		var users []User
		if err := DB.Where("id IN ?", allIds).Find(&users).Error; err != nil {
			return err
		}
		for _, u := range users {
			usernameById[u.Id] = u.Username
		}
	}
	for i := range templates {
		templates[i].AppliedUserCount = countByTemplate[templates[i].Id]
		briefs := make([]AppliedUserBrief, 0, len(previewIds[templates[i].Id]))
		for _, uid := range previewIds[templates[i].Id] {
			if name, ok := usernameById[uid]; ok {
				briefs = append(briefs, AppliedUserBrief{Id: uid, Username: name})
			}
		}
		templates[i].AppliedUsers = briefs
	}
	return nil
}
