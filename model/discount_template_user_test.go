package model

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seedTemplateUser(t *testing.T, id int, discounts string) {
	t.Helper()
	require.NoError(t, DB.Create(&User{
		Id:             id,
		Username:       fmt.Sprintf("tpl-user-%d", id),
		AffCode:        fmt.Sprintf("tpl-aff-%d", id),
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

func setupDiscountTemplateUsers(t *testing.T) {
	t.Helper()
	truncateTables(t)
	setupDiscountTemplates(t)
}

func createDiscountTemplateForTest(t *testing.T, name, discounts string) *DiscountTemplate {
	t.Helper()
	tpl := &DiscountTemplate{Name: name, Discounts: discounts}
	require.NoError(t, CreateDiscountTemplate(tpl))
	return tpl
}

func templateJoinCount(t *testing.T, templateId int) int64 {
	t.Helper()
	var count int64
	require.NoError(t, DB.Model(&DiscountTemplateUser{}).Where("template_id = ?", templateId).Count(&count).Error)
	return count
}

// TestApplyDiscountTemplateOverwritesAndLinks 套用覆盖用户原折扣并建立关联。
func TestApplyDiscountTemplateOverwritesAndLinks(t *testing.T) {
	setupDiscountTemplateUsers(t)
	seedTemplateUser(t, 1, `{"old-model":0.5}`)
	seedTemplateUser(t, 2, "")
	tpl := createDiscountTemplateForTest(t, "vip", `{"gpt-4o":0.8}`)

	require.NoError(t, ApplyDiscountTemplateToUsers(tpl.Id, []int{1, 2}))
	assert.Equal(t, `{"gpt-4o":0.8}`, userModelDiscounts(t, 1))
	assert.Equal(t, `{"gpt-4o":0.8}`, userModelDiscounts(t, 2))
	assert.Equal(t, int64(2), templateJoinCount(t, tpl.Id))
	id, err := GetUserDiscountTemplateId(1)
	require.NoError(t, err)
	assert.Equal(t, tpl.Id, id)
}

// TestApplyDiscountTemplateUnlinksOtherTemplate 套用新模板解除用户与其他模板的关联。
func TestApplyDiscountTemplateUnlinksOtherTemplate(t *testing.T) {
	setupDiscountTemplateUsers(t)
	seedTemplateUser(t, 1, "")
	a := createDiscountTemplateForTest(t, "a", `{"gpt-4o":0.8}`)
	b := createDiscountTemplateForTest(t, "b", `{"claude":0.7}`)
	require.NoError(t, ApplyDiscountTemplateToUsers(a.Id, []int{1}))

	require.NoError(t, ApplyDiscountTemplateToUsers(b.Id, []int{1}))
	assert.Equal(t, int64(0), templateJoinCount(t, a.Id))
	assert.Equal(t, int64(1), templateJoinCount(t, b.Id))
	assert.Equal(t, `{"claude":0.7}`, userModelDiscounts(t, 1))
	id, err := GetUserDiscountTemplateId(1)
	require.NoError(t, err)
	assert.Equal(t, b.Id, id)
}

// TestApplyDiscountTemplateIdempotentAndValidated 重复套用不产生重复关联；含不存在用户整批拒绝。
func TestApplyDiscountTemplateIdempotentAndValidated(t *testing.T) {
	setupDiscountTemplateUsers(t)
	seedTemplateUser(t, 1, "")
	tpl := createDiscountTemplateForTest(t, "vip", `{"gpt-4o":0.8}`)

	require.NoError(t, ApplyDiscountTemplateToUsers(tpl.Id, []int{1, 1}))
	assert.Equal(t, int64(1), templateJoinCount(t, tpl.Id))

	require.Error(t, ApplyDiscountTemplateToUsers(tpl.Id, []int{1, 999}))
	assert.Equal(t, int64(1), templateJoinCount(t, tpl.Id))
}

// TestRemoveDiscountTemplateUsersResetsToFullPrice 移除关联并清空折扣回原价；未关联者不受影响。
func TestRemoveDiscountTemplateUsersResetsToFullPrice(t *testing.T) {
	setupDiscountTemplateUsers(t)
	seedTemplateUser(t, 1, "")
	seedTemplateUser(t, 2, `{"manual":0.9}`)
	tpl := createDiscountTemplateForTest(t, "vip", `{"gpt-4o":0.8}`)
	require.NoError(t, ApplyDiscountTemplateToUsers(tpl.Id, []int{1}))

	require.NoError(t, RemoveDiscountTemplateUsers(tpl.Id, []int{1, 2}))
	assert.Equal(t, "", userModelDiscounts(t, 1))
	assert.Equal(t, int64(0), templateJoinCount(t, tpl.Id))
	assert.Equal(t, `{"manual":0.9}`, userModelDiscounts(t, 2))
	id, err := GetUserDiscountTemplateId(1)
	require.NoError(t, err)
	assert.Equal(t, 0, id)
}

// TestUpdateDiscountTemplatePropagates 修改模板折扣同步覆盖已关联用户，未关联用户不受影响。
func TestUpdateDiscountTemplatePropagates(t *testing.T) {
	setupDiscountTemplateUsers(t)
	seedTemplateUser(t, 1, "")
	seedTemplateUser(t, 2, "")
	seedTemplateUser(t, 3, `{"manual":0.9}`)
	tpl := createDiscountTemplateForTest(t, "vip", `{"gpt-4o":0.8}`)
	require.NoError(t, ApplyDiscountTemplateToUsers(tpl.Id, []int{1, 2}))

	require.NoError(t, UpdateDiscountTemplate(tpl.Id, "vip", `{"gpt-4o":0.6}`, "r"))
	assert.Equal(t, `{"gpt-4o":0.6}`, userModelDiscounts(t, 1))
	assert.Equal(t, `{"gpt-4o":0.6}`, userModelDiscounts(t, 2))
	assert.Equal(t, `{"manual":0.9}`, userModelDiscounts(t, 3))
}

// TestSetUserModelDiscountsManualUnlinks 手动保存折扣（templateId=0）解除全部关联但保留折扣。
func TestSetUserModelDiscountsManualUnlinks(t *testing.T) {
	setupDiscountTemplateUsers(t)
	seedTemplateUser(t, 1, "")
	tpl := createDiscountTemplateForTest(t, "vip", `{"gpt-4o":0.8}`)
	require.NoError(t, ApplyDiscountTemplateToUsers(tpl.Id, []int{1}))

	require.NoError(t, SetUserModelDiscountsWithTemplate(1, `{"manual":0.9}`, 0))
	assert.Equal(t, `{"manual":0.9}`, userModelDiscounts(t, 1))
	assert.Equal(t, int64(0), templateJoinCount(t, tpl.Id))
	id, err := GetUserDiscountTemplateId(1)
	require.NoError(t, err)
	assert.Equal(t, 0, id)
}

// TestSetUserModelDiscountsWithTemplateLinks 编辑页套模板建立关联；切换模板重置旧关联。
func TestSetUserModelDiscountsWithTemplateLinks(t *testing.T) {
	setupDiscountTemplateUsers(t)
	seedTemplateUser(t, 1, "")
	a := createDiscountTemplateForTest(t, "a", `{"gpt-4o":0.8}`)
	b := createDiscountTemplateForTest(t, "b", `{"claude":0.7}`)

	require.NoError(t, SetUserModelDiscountsWithTemplate(1, a.Discounts, a.Id))
	id, err := GetUserDiscountTemplateId(1)
	require.NoError(t, err)
	assert.Equal(t, a.Id, id)

	require.NoError(t, SetUserModelDiscountsWithTemplate(1, b.Discounts, b.Id))
	assert.Equal(t, int64(0), templateJoinCount(t, a.Id))
	assert.Equal(t, int64(1), templateJoinCount(t, b.Id))
	assert.Equal(t, `{"claude":0.7}`, userModelDiscounts(t, 1))
}

// TestDeleteDiscountTemplateUnlinksKeepsDiscounts 删除模板解除关联但保留用户已存折扣。
func TestDeleteDiscountTemplateUnlinksKeepsDiscounts(t *testing.T) {
	setupDiscountTemplateUsers(t)
	seedTemplateUser(t, 1, "")
	tpl := createDiscountTemplateForTest(t, "vip", `{"gpt-4o":0.8}`)
	require.NoError(t, ApplyDiscountTemplateToUsers(tpl.Id, []int{1}))

	require.NoError(t, DeleteDiscountTemplate(tpl.Id))
	assert.Equal(t, int64(0), templateJoinCount(t, tpl.Id))
	assert.Equal(t, `{"gpt-4o":0.8}`, userModelDiscounts(t, 1))
	_, err := GetDiscountTemplateById(tpl.Id)
	require.Error(t, err)
}

// TestListDiscountTemplatesAttachesAppliedUsers 列表聚合应用用户计数与悬停名单。
func TestListDiscountTemplatesAttachesAppliedUsers(t *testing.T) {
	setupDiscountTemplateUsers(t)
	seedTemplateUser(t, 1, "")
	seedTemplateUser(t, 2, "")
	withUsers := createDiscountTemplateForTest(t, "aaa-with", `{"gpt-4o":0.8}`)
	empty := createDiscountTemplateForTest(t, "bbb-empty", `{"gpt-4o":0.8}`)
	require.NoError(t, ApplyDiscountTemplateToUsers(withUsers.Id, []int{1, 2}))

	page := &common.PageInfo{Page: 1, PageSize: 10}
	require.NoError(t, ListDiscountTemplates("", page))
	require.Len(t, page.Items, 2)
	byId := make(map[int]DiscountTemplate)
	for _, item := range page.Items.([]DiscountTemplate) {
		byId[item.Id] = item
	}
	assert.Equal(t, int64(2), byId[withUsers.Id].AppliedUserCount)
	assert.Len(t, byId[withUsers.Id].AppliedUsers, 2)
	assert.Equal(t, int64(0), byId[empty.Id].AppliedUserCount)
	assert.Empty(t, byId[empty.Id].AppliedUsers)
}

// TestListDiscountTemplateUsersPaginates 分页返回应用用户明细。
func TestListDiscountTemplateUsersPaginates(t *testing.T) {
	setupDiscountTemplateUsers(t)
	seedTemplateUser(t, 1, "")
	seedTemplateUser(t, 2, "")
	seedTemplateUser(t, 3, "")
	tpl := createDiscountTemplateForTest(t, "vip", `{"gpt-4o":0.8}`)
	require.NoError(t, ApplyDiscountTemplateToUsers(tpl.Id, []int{1, 2, 3}))

	page := &common.PageInfo{Page: 1, PageSize: 2}
	require.NoError(t, ListDiscountTemplateUsers(tpl.Id, page))
	assert.Equal(t, 3, page.Total)
	require.Len(t, page.Items, 2)
	details := page.Items.([]DiscountTemplateUserDetail)
	names := []string{details[0].Username, details[1].Username}
	assert.Subset(t, []string{"tpl-user-1", "tpl-user-2", "tpl-user-3"}, names)
	assert.Positive(t, details[0].CreatedAt)
}
