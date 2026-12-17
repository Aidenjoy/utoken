package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupDiscountTemplates(t *testing.T) {
	t.Helper()
	require.NoError(t, DB.AutoMigrate(&DiscountTemplate{}))
	require.NoError(t, DB.Exec("DELETE FROM discount_templates").Error)
	require.NoError(t, DB.Exec("DELETE FROM discount_template_users").Error)
	t.Cleanup(func() {
		DB.Exec("DELETE FROM discount_templates")
		DB.Exec("DELETE FROM discount_template_users")
	})
}

func TestDiscountTemplateNameIsUnique(t *testing.T) {
	setupDiscountTemplates(t)

	vip := &DiscountTemplate{Name: "VIP", Discounts: `{"gpt-4o":0.5}`}
	require.NoError(t, CreateDiscountTemplate(vip))
	assert.Positive(t, vip.Id)
	assert.Positive(t, vip.CreatedAt)

	err := CreateDiscountTemplate(&DiscountTemplate{Name: " VIP ", Discounts: `{"gpt-4o":0.8}`})
	require.Error(t, err, "trimmed duplicate name must be rejected")

	other := &DiscountTemplate{Name: "Standard", Discounts: `{"gpt-4o":0.9}`}
	require.NoError(t, CreateDiscountTemplate(other))

	require.Error(t, UpdateDiscountTemplate(other.Id, "VIP", `{"gpt-4o":0.9}`, ""),
		"renaming onto another template's name must be rejected")
	require.NoError(t, UpdateDiscountTemplate(vip.Id, "VIP", `{"gpt-4o":0.6}`, "keep name"))

	updated, err := GetDiscountTemplateById(vip.Id)
	require.NoError(t, err)
	assert.Equal(t, `{"gpt-4o":0.6}`, updated.Discounts)
	assert.Equal(t, "keep name", updated.Remark)
}

func TestListDiscountTemplatesFiltersAndPaginates(t *testing.T) {
	setupDiscountTemplates(t)

	for _, name := range []string{"VIP gold", "VIP silver", "Trial"} {
		require.NoError(t, CreateDiscountTemplate(&DiscountTemplate{
			Name:      name,
			Discounts: `{"gpt-4o":0.8}`,
		}))
	}

	page := &common.PageInfo{Page: 1, PageSize: 10}
	require.NoError(t, ListDiscountTemplates("vip", page))
	assert.Equal(t, 2, page.Total)
	require.Len(t, page.Items, 2)

	page = &common.PageInfo{Page: 1, PageSize: 2}
	require.NoError(t, ListDiscountTemplates("", page))
	assert.Equal(t, 3, page.Total)
	require.Len(t, page.Items, 2)

	all, err := GetAllDiscountTemplates()
	require.NoError(t, err)
	require.Len(t, all, 3)
	assert.Equal(t, "Trial", all[0].Name, "picker list is ordered by name")
}

func TestUpdateAndDeleteMissingDiscountTemplate(t *testing.T) {
	setupDiscountTemplates(t)

	require.Error(t, UpdateDiscountTemplate(404, "Ghost", `{}`, ""))
	require.Error(t, DeleteDiscountTemplate(404))
	require.Error(t, CreateDiscountTemplate(&DiscountTemplate{Name: "  ", Discounts: `{}`}))
}
