package model

import (
	"context"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// PromptTemplate stores imported templates with mapped local owners. There is
// no trusted organization context in creative, so org rows are never visible.
type PromptTemplate struct {
	PointAudit
	UserID      int    `gorm:"not null;index:idx_prompt_template_visibility_user_id,priority:2"`
	Title       string `gorm:"size:255;not null"`
	Content     string `gorm:"type:text"`
	Description string `gorm:"size:512"`
	Tags        string `gorm:"size:255"`
	Visibility  string `gorm:"size:16;not null;index:idx_prompt_template_visibility_user_id,priority:1"`
	UseCount    int
}

// TableName 使用新表后缀，避免误写旧模板表。
func (PromptTemplate) TableName() string { return "prompt_template" }

// BeforeCreate 离线导入未指定主键时生成新的雪花主键。
func (t *PromptTemplate) BeforeCreate(_ *gorm.DB) error {
	if t.ID == 0 {
		t.ID = pointAudit("prompt-import").ID
		if t.CreateBy == "" {
			t.CreateBy = "prompt-import"
		}
		if t.UpdateBy == "" {
			t.UpdateBy = t.CreateBy
		}
	}
	return nil
}

// GetVisiblePromptTemplates 在用户范围收敛后做计数与分页。
func GetVisiblePromptTemplates(ctx context.Context, userID int, keyword, tag, visibility string, page *common.PageInfo) ([]PromptTemplate, error) {
	q := DB.WithContext(ctx).Model(&PromptTemplate{}).Where("deleted = 0").
		Where("(visibility = ? OR (visibility = ? AND user_id = ?))", "public", "private", userID)
	if visibility == "private" || visibility == "public" || visibility == "org" {
		q = q.Where("visibility = ?", visibility)
	}
	escape := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	if keyword != "" {
		pattern := "%" + escape.Replace(keyword) + "%"
		q = q.Where("(title LIKE ? ESCAPE '!' OR description LIKE ? ESCAPE '!' OR content LIKE ? ESCAPE '!')", pattern, pattern, pattern)
	}
	if tag != "" {
		condition := "(',' || tags || ',') LIKE ? ESCAPE '!'"
		if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
			condition = "CONCAT(',', tags, ',') LIKE ? ESCAPE '!'"
		}
		q = q.Where(condition, "%,"+escape.Replace(tag)+",%")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, err
	}
	page.SetTotal(int(total))
	var rows []PromptTemplate
	err := q.Order("update_time desc, id desc").Offset(page.GetStartIdx()).Limit(page.PageSize).Find(&rows).Error
	return rows, err
}
