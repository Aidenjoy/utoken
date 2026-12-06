package model

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedUserGroupUser(t *testing.T, id int, discounts string) {
	t.Helper()
	require.NoError(t, DB.Create(&User{
		Id:             id,
		Username:       fmt.Sprintf("ug-user-%d", id),
		AffCode:        fmt.Sprintf("ug-aff-%d", id),
		Password:       "password123",
		Status:         common.UserStatusEnabled,
		ModelDiscounts: discounts,
	}).Error)
}

func userModelDiscounts(t *testing.T, id int) string {
	t.Helper()
	var user User
	require.NoError(t, DB.First(&user, id).Error)
	return user.ModelDiscounts
}

func createGroupWithMembers(t *testing.T, name string, userIds []int) *UserGroup {
	t.Helper()
	group := &UserGroup{Name: name}
	require.NoError(t, CreateUserGroup(group, userIds))
	return group
}

func groupMemberCount(t *testing.T, groupId int) int64 {
	t.Helper()
	var count int64
	require.NoError(t, DB.Model(&UserGroupMember{}).Where("group_id = ?", groupId).Count(&count).Error)
	return count
}

// TestUserGroupSetDiscountsOverwritesMembers 锁定批量覆盖契约：非空分组折扣
// 整表替换全部成员的 users.model_discounts（含成员原有的其他模型条目）。
func TestUserGroupSetDiscountsOverwritesMembers(t *testing.T) {
	truncateTables(t)
	seedUserGroupUser(t, 1, `{"old-model":0.5}`)
	seedUserGroupUser(t, 2, "")
	group := createGroupWithMembers(t, "vip", []int{1, 2})

	require.NoError(t, SetUserGroupModelDiscounts(group.Id, `{"gpt-4o":0.8}`))
	assert.Equal(t, `{"gpt-4o":0.8}`, userModelDiscounts(t, 1))
	assert.Equal(t, `{"gpt-4o":0.8}`, userModelDiscounts(t, 2))
	saved, err := GetUserGroupById(group.Id)
	require.NoError(t, err)
	assert.Equal(t, `{"gpt-4o":0.8}`, saved.ModelDiscounts)
}

// TestUserGroupClearDiscountsKeepsMembers 锁定清空语义：清空分组折扣只清
// 分组自身，不追溯清空成员已应用的折扣。
func TestUserGroupClearDiscountsKeepsMembers(t *testing.T) {
	truncateTables(t)
	seedUserGroupUser(t, 1, "")
	group := createGroupWithMembers(t, "vip", []int{1})
	require.NoError(t, SetUserGroupModelDiscounts(group.Id, `{"gpt-4o":0.8}`))

	require.NoError(t, SetUserGroupModelDiscounts(group.Id, ""))
	saved, err := GetUserGroupById(group.Id)
	require.NoError(t, err)
	assert.Empty(t, saved.ModelDiscounts)
	assert.Equal(t, `{"gpt-4o":0.8}`, userModelDiscounts(t, 1))
}

// TestUserGroupAddMembersAppliesCurrentDiscounts 锁定新成员自动应用：分组
// 已设折扣时新增成员立即套用，老成员与已有个人折扣不被重刷。
func TestUserGroupAddMembersAppliesCurrentDiscounts(t *testing.T) {
	truncateTables(t)
	seedUserGroupUser(t, 1, "")
	seedUserGroupUser(t, 2, `{"personal":0.6}`)
	seedUserGroupUser(t, 3, "")
	group := createGroupWithMembers(t, "vip", []int{1})
	require.NoError(t, SetUserGroupModelDiscounts(group.Id, `{"gpt-4o":0.8}`))
	require.NoError(t, DB.Model(&User{}).Where("id = ?", 1).Update("model_discounts", `{"manual":0.9}`).Error)

	newIds, err := AddUserGroupMembers(group.Id, []int{1, 2, 3})
	require.NoError(t, err)
	assert.ElementsMatch(t, []int{2, 3}, newIds)
	assert.Equal(t, `{"manual":0.9}`, userModelDiscounts(t, 1))
	assert.Equal(t, `{"gpt-4o":0.8}`, userModelDiscounts(t, 2))
	assert.Equal(t, `{"gpt-4o":0.8}`, userModelDiscounts(t, 3))
	assert.Equal(t, int64(3), groupMemberCount(t, group.Id))
}

// TestUserGroupAddMembersIdempotentAndValidated 重复添加不产生重复成员行；
// 包含不存在的用户时整批拒绝。
func TestUserGroupAddMembersIdempotentAndValidated(t *testing.T) {
	truncateTables(t)
	seedUserGroupUser(t, 1, "")
	group := createGroupWithMembers(t, "vip", []int{1})

	newIds, err := AddUserGroupMembers(group.Id, []int{1, 1})
	require.NoError(t, err)
	assert.Empty(t, newIds)
	assert.Equal(t, int64(1), groupMemberCount(t, group.Id))

	_, err = AddUserGroupMembers(group.Id, []int{999})
	require.Error(t, err)
	assert.Equal(t, int64(1), groupMemberCount(t, group.Id))
}

// TestUserGroupRemoveAndDeleteKeepDiscounts 移除成员与删除分组都不回收
// 已应用的折扣；删除分组同时清理成员关系。
func TestUserGroupRemoveAndDeleteKeepDiscounts(t *testing.T) {
	truncateTables(t)
	seedUserGroupUser(t, 1, "")
	seedUserGroupUser(t, 2, "")
	group := createGroupWithMembers(t, "vip", []int{1, 2})
	require.NoError(t, SetUserGroupModelDiscounts(group.Id, `{"gpt-4o":0.8}`))

	removed, err := RemoveUserGroupMembers(group.Id, []int{1})
	require.NoError(t, err)
	assert.Equal(t, int64(1), removed)
	assert.Equal(t, `{"gpt-4o":0.8}`, userModelDiscounts(t, 1))

	require.NoError(t, DeleteUserGroup(group.Id))
	assert.Equal(t, `{"gpt-4o":0.8}`, userModelDiscounts(t, 2))
	assert.Equal(t, int64(0), groupMemberCount(t, group.Id))
}

// TestUserGroupLastWriteWins 同一用户加入多个分组时，折扣按最后一次应用
// 生效（快照语义）。
func TestUserGroupLastWriteWins(t *testing.T) {
	truncateTables(t)
	seedUserGroupUser(t, 1, "")
	groupA := createGroupWithMembers(t, "a", []int{1})
	groupB := createGroupWithMembers(t, "b", []int{1})

	require.NoError(t, SetUserGroupModelDiscounts(groupA.Id, `{"gpt-4o":0.8}`))
	require.NoError(t, SetUserGroupModelDiscounts(groupB.Id, `{"claude":0.7}`))
	assert.Equal(t, `{"claude":0.7}`, userModelDiscounts(t, 1))
}

// TestUserGroupNameUnique 分组名称全局唯一：创建与改名都不得撞名。
func TestUserGroupNameUnique(t *testing.T) {
	truncateTables(t)
	createGroupWithMembers(t, "vip", nil)

	err := CreateUserGroup(&UserGroup{Name: "vip"}, nil)
	require.Error(t, err)

	other := createGroupWithMembers(t, "svip", nil)
	err = UpdateUserGroup(other.Id, "vip", "")
	require.Error(t, err)
}
