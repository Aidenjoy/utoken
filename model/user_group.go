package model

import (
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// UserGroup 是管理员自定义的用户集合，用于批量套用按模型折扣。
// 与倍率分组（users.group）无关：折扣应用是快照语义，整表覆盖成员的
// users.model_discounts，最后一次应用生效；清空分组折扣不追溯清空成员。
type UserGroup struct {
	Id             int    `json:"id"`
	Name           string `json:"name" gorm:"type:varchar(64);uniqueIndex"`
	Remark         string `json:"remark" gorm:"type:varchar(255);default:''"`
	ModelDiscounts string `json:"model_discounts" gorm:"type:text"` // JSON：{"模型名":0.8}，与 users.model_discounts 同构
	CreatedBy      int    `json:"created_by"`
	CreatedAt      int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt      int64  `json:"updated_at" gorm:"bigint"`
	MemberCount    int64  `json:"member_count" gorm:"-"`
}

type UserGroupMember struct {
	Id       int   `json:"id"`
	GroupId  int   `json:"group_id" gorm:"uniqueIndex:idx_user_group_member,priority:1"`
	UserId   int   `json:"user_id" gorm:"uniqueIndex:idx_user_group_member,priority:2;index"`
	JoinedAt int64 `json:"joined_at" gorm:"bigint"`
}

// UserGroupMemberDetail 成员列表行：成员关系 + 用户摘要，不落库。
type UserGroupMemberDetail struct {
	UserId      int    `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Email       string `json:"email"`
	OrgId       int    `json:"org_id"`
	JoinedAt    int64  `json:"joined_at"`
}

func (g *UserGroup) BeforeCreate(tx *gorm.DB) error {
	now := common.GetTimestamp()
	g.CreatedAt = now
	g.UpdatedAt = now
	return nil
}

func (g *UserGroup) BeforeUpdate(tx *gorm.DB) error {
	g.UpdatedAt = common.GetTimestamp()
	return nil
}

func GetUserGroupById(id int) (*UserGroup, error) {
	if id <= 0 {
		return nil, errors.New("invalid user group id")
	}
	var group UserGroup
	if err := DB.Where("id = ?", id).First(&group).Error; err != nil {
		return nil, err
	}
	return &group, nil
}

func UserGroupNameExists(name string, excludeId int) (bool, error) {
	query := DB.Model(&UserGroup{}).Where("name = ?", name)
	if excludeId > 0 {
		query = query.Where("id <> ?", excludeId)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func CreateUserGroup(group *UserGroup, userIds []int) error {
	group.Name = strings.TrimSpace(group.Name)
	if group.Name == "" {
		return errors.New("分组名称不能为空")
	}
	exists, err := UserGroupNameExists(group.Name, 0)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("分组名称已存在")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(group).Error; err != nil {
			return err
		}
		if len(userIds) == 0 {
			return nil
		}
		_, err := addUserGroupMembersTx(tx, group, userIds)
		return err
	})
}

func UpdateUserGroup(id int, name string, remark string) error {
	if id <= 0 {
		return errors.New("invalid user group id")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("分组名称不能为空")
	}
	exists, err := UserGroupNameExists(name, id)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("分组名称已存在")
	}
	res := DB.Model(&UserGroup{}).Where("id = ?", id).
		Updates(map[string]interface{}{
			"name":       name,
			"remark":     remark,
			"updated_at": common.GetTimestamp(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("用户分组不存在")
	}
	return nil
}

// DeleteUserGroup 删除分组并清理成员关系；不回收已应用到成员的折扣。
func DeleteUserGroup(id int) error {
	if id <= 0 {
		return errors.New("invalid user group id")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Where("id = ?", id).Delete(&UserGroup{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("用户分组不存在")
		}
		return tx.Where("group_id = ?", id).Delete(&UserGroupMember{}).Error
	})
}

func ListUserGroups(keyword string, pageInfo *common.PageInfo) error {
	query := DB.Model(&UserGroup{})
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		like := "%" + keyword + "%"
		query = query.Where("name LIKE ? OR remark LIKE ?", like, like)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return err
	}
	var groups []UserGroup
	if err := query.Order("id desc").
		Offset(pageInfo.GetStartIdx()).Limit(pageInfo.PageSize).
		Find(&groups).Error; err != nil {
		return err
	}
	if len(groups) > 0 {
		groupIds := make([]int, 0, len(groups))
		for _, g := range groups {
			groupIds = append(groupIds, g.Id)
		}
		type groupCount struct {
			GroupId int
			Cnt     int64
		}
		var counts []groupCount
		if err := DB.Model(&UserGroupMember{}).
			Select("group_id, COUNT(*) AS cnt").
			Where("group_id IN ?", groupIds).
			Group("group_id").Scan(&counts).Error; err != nil {
			return err
		}
		countByGroup := make(map[int]int64, len(counts))
		for _, c := range counts {
			countByGroup[c.GroupId] = c.Cnt
		}
		for i := range groups {
			groups[i].MemberCount = countByGroup[groups[i].Id]
		}
	}
	for i := range groups {
		groups[i].ModelDiscounts = FilterDiscountsJSONToOnlineModels(groups[i].ModelDiscounts)
	}
	pageInfo.Total = int(total)
	pageInfo.Items = groups
	return nil
}

func ListUserGroupMembers(groupId int, pageInfo *common.PageInfo) error {
	if groupId <= 0 {
		return errors.New("invalid user group id")
	}
	var total int64
	if err := DB.Model(&UserGroupMember{}).Where("group_id = ?", groupId).Count(&total).Error; err != nil {
		return err
	}
	var members []UserGroupMember
	if err := DB.Where("group_id = ?", groupId).
		Order("joined_at desc, id desc").
		Offset(pageInfo.GetStartIdx()).Limit(pageInfo.PageSize).
		Find(&members).Error; err != nil {
		return err
	}
	details := make([]UserGroupMemberDetail, 0, len(members))
	if len(members) > 0 {
		userIds := make([]int, 0, len(members))
		for _, m := range members {
			userIds = append(userIds, m.UserId)
		}
		var users []User
		if err := DB.Where("id IN ?", userIds).Find(&users).Error; err != nil {
			return err
		}
		userById := make(map[int]User, len(users))
		for _, u := range users {
			userById[u.Id] = u
		}
		for _, m := range members {
			u, ok := userById[m.UserId]
			if !ok {
				continue
			}
			details = append(details, UserGroupMemberDetail{
				UserId:      u.Id,
				Username:    u.Username,
				DisplayName: u.DisplayName,
				Email:       u.Email,
				OrgId:       u.OrgId,
				JoinedAt:    m.JoinedAt,
			})
		}
	}
	pageInfo.Total = int(total)
	pageInfo.Items = details
	return nil
}

// SetUserGroupModelDiscounts 把分组折扣整表覆盖到全部成员（快照语义）。
// discountsJSON 为空串时只清分组自身，不追溯清空成员折扣。
func SetUserGroupModelDiscounts(groupId int, discountsJSON string) error {
	if groupId <= 0 {
		return errors.New("invalid user group id")
	}
	var memberIds []int
	if err := DB.Transaction(func(tx *gorm.DB) error {
		var group UserGroup
		if err := lockForUpdate(tx).Where("id = ?", groupId).First(&group).Error; err != nil {
			return err
		}
		if err := tx.Model(&UserGroup{}).Where("id = ?", groupId).
			Update("model_discounts", discountsJSON).Error; err != nil {
			return err
		}
		if discountsJSON == "" {
			return nil
		}
		if err := tx.Model(&UserGroupMember{}).Where("group_id = ?", groupId).
			Pluck("user_id", &memberIds).Error; err != nil {
			return err
		}
		if len(memberIds) == 0 {
			return nil
		}
		return tx.Model(&User{}).Where("id IN ?", memberIds).
			Update("model_discounts", discountsJSON).Error
	}); err != nil {
		return err
	}
	for _, userId := range memberIds {
		if err := updateUserModelDiscountsCache(userId, discountsJSON); err != nil {
			common.SysLog(fmt.Sprintf("failed to refresh model discounts cache (userId=%d): %s", userId, err.Error()))
		}
	}
	return nil
}

// addUserGroupMembersTx 在事务内追加成员：校验用户存在、跳过已有成员（幂等），
// 分组折扣非空时把当前折扣覆盖到新增成员。调用方须已持有分组行（锁）。
func addUserGroupMembersTx(tx *gorm.DB, group *UserGroup, userIds []int) ([]int, error) {
	uniqueIds := make([]int, 0, len(userIds))
	seen := make(map[int]bool, len(userIds))
	for _, id := range userIds {
		if id > 0 && !seen[id] {
			seen[id] = true
			uniqueIds = append(uniqueIds, id)
		}
	}
	if len(uniqueIds) == 0 {
		return nil, nil
	}
	var existingUsers []int
	if err := tx.Model(&User{}).Where("id IN ?", uniqueIds).Pluck("id", &existingUsers).Error; err != nil {
		return nil, err
	}
	if len(existingUsers) != len(uniqueIds) {
		return nil, errors.New("包含不存在的用户")
	}
	var existingMembers []int
	if err := tx.Model(&UserGroupMember{}).
		Where("group_id = ? AND user_id IN ?", group.Id, uniqueIds).
		Pluck("user_id", &existingMembers).Error; err != nil {
		return nil, err
	}
	memberSet := make(map[int]bool, len(existingMembers))
	for _, id := range existingMembers {
		memberSet[id] = true
	}
	now := common.GetTimestamp()
	newIds := make([]int, 0, len(uniqueIds))
	rows := make([]UserGroupMember, 0, len(uniqueIds))
	for _, id := range uniqueIds {
		if memberSet[id] {
			continue
		}
		newIds = append(newIds, id)
		rows = append(rows, UserGroupMember{GroupId: group.Id, UserId: id, JoinedAt: now})
	}
	if len(rows) == 0 {
		return nil, nil
	}
	if err := tx.Create(&rows).Error; err != nil {
		return nil, err
	}
	if group.ModelDiscounts != "" {
		if err := tx.Model(&User{}).Where("id IN ?", newIds).
			Update("model_discounts", group.ModelDiscounts).Error; err != nil {
			return nil, err
		}
	}
	return newIds, nil
}

// AddUserGroupMembers 追加成员并返回实际新增的用户 id；分组已设折扣时
// 自动把当前折扣应用到新增成员（老成员不动）。
func AddUserGroupMembers(groupId int, userIds []int) ([]int, error) {
	if groupId <= 0 {
		return nil, errors.New("invalid user group id")
	}
	var group UserGroup
	var newIds []int
	if err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("id = ?", groupId).First(&group).Error; err != nil {
			return err
		}
		var err error
		newIds, err = addUserGroupMembersTx(tx, &group, userIds)
		return err
	}); err != nil {
		return nil, err
	}
	if group.ModelDiscounts != "" {
		for _, userId := range newIds {
			if err := updateUserModelDiscountsCache(userId, group.ModelDiscounts); err != nil {
				common.SysLog(fmt.Sprintf("failed to refresh model discounts cache (userId=%d): %s", userId, err.Error()))
			}
		}
	}
	return newIds, nil
}

// RemoveUserGroupMembers 仅移除成员关系，不回收已应用的折扣。
func RemoveUserGroupMembers(groupId int, userIds []int) (int64, error) {
	if groupId <= 0 {
		return 0, errors.New("invalid user group id")
	}
	if len(userIds) == 0 {
		return 0, nil
	}
	res := DB.Where("group_id = ? AND user_id IN ?", groupId, userIds).Delete(&UserGroupMember{})
	return res.RowsAffected, res.Error
}
