package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

// DiscountTemplate 是可复用的按模型折扣方案；套用覆盖 users.model_discounts 并经 DiscountTemplateUser 记录关联。
type DiscountTemplate struct {
	Id        int    `json:"id"`
	Name      string `json:"name" gorm:"type:varchar(64);uniqueIndex"`
	Discounts string `json:"discounts" gorm:"type:text"` // JSON：{"模型名":0.8}，与 users.model_discounts 同构
	Remark    string `json:"remark" gorm:"type:varchar(255);default:''"`
	CreatedBy int    `json:"created_by"`
	CreatedAt int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt int64  `json:"updated_at" gorm:"bigint"`
	// 应用用户计数与悬停名单由关联表聚合填充，不落库。
	AppliedUserCount int64              `json:"applied_user_count" gorm:"-"`
	AppliedUsers     []AppliedUserBrief `json:"applied_users" gorm:"-"`
}

func (t *DiscountTemplate) BeforeCreate(tx *gorm.DB) error {
	now := common.GetTimestamp()
	t.CreatedAt = now
	t.UpdatedAt = now
	return nil
}

func (t *DiscountTemplate) BeforeUpdate(tx *gorm.DB) error {
	t.UpdatedAt = common.GetTimestamp()
	return nil
}

func GetDiscountTemplateById(id int) (*DiscountTemplate, error) {
	if id <= 0 {
		return nil, errors.New("invalid discount template id")
	}
	var template DiscountTemplate
	if err := DB.Where("id = ?", id).First(&template).Error; err != nil {
		return nil, err
	}
	return &template, nil
}

func ListDiscountTemplates(keyword string, pageInfo *common.PageInfo) error {
	query := DB.Model(&DiscountTemplate{})
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		query = query.Where("name LIKE ?", "%"+keyword+"%")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return err
	}
	var templates []DiscountTemplate
	if err := query.Order("id desc").
		Offset(pageInfo.GetStartIdx()).Limit(pageInfo.PageSize).
		Find(&templates).Error; err != nil {
		return err
	}
	pageInfo.Total = int(total)
	for i := range templates {
		templates[i].Discounts = FilterDiscountsJSONToOnlineModels(templates[i].Discounts)
	}
	if err := attachAppliedUsers(templates); err != nil {
		return err
	}
	pageInfo.Items = templates
	return nil
}

// GetAllDiscountTemplates 供用户折扣编辑器的模板下拉使用，按名称排序便于查找。
func GetAllDiscountTemplates() ([]DiscountTemplate, error) {
	var templates []DiscountTemplate
	err := DB.Order("name asc").Find(&templates).Error
	for i := range templates {
		templates[i].Discounts = FilterDiscountsJSONToOnlineModels(templates[i].Discounts)
	}
	return templates, err
}

func CreateDiscountTemplate(template *DiscountTemplate) error {
	template.Name = strings.TrimSpace(template.Name)
	if template.Name == "" {
		return errors.New("折扣模板名称不能为空")
	}
	exists, err := DiscountTemplateNameExists(template.Name, 0)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("折扣模板名称已存在")
	}
	return DB.Create(template).Error
}

func UpdateDiscountTemplate(id int, name string, discounts string, remark string) error {
	if id <= 0 {
		return errors.New("invalid discount template id")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("折扣模板名称不能为空")
	}
	exists, err := DiscountTemplateNameExists(name, id)
	if err != nil {
		return err
	}
	if exists {
		return errors.New("折扣模板名称已存在")
	}
	var linkedUserIds []int
	if err := DB.Transaction(func(tx *gorm.DB) error {
		var current DiscountTemplate
		if err := lockForUpdate(tx).Where("id = ?", id).First(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("折扣模板不存在")
			}
			return err
		}
		res := tx.Model(&DiscountTemplate{}).Where("id = ?", id).
			Updates(map[string]interface{}{
				"name":       name,
				"discounts":  discounts,
				"remark":     remark,
				"updated_at": common.GetTimestamp(),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("折扣模板不存在")
		}
		if discounts != current.Discounts {
			if err := tx.Model(&DiscountTemplateUser{}).
				Where("template_id = ?", id).
				Pluck("user_id", &linkedUserIds).Error; err != nil {
				return err
			}
			if len(linkedUserIds) > 0 {
				if err := tx.Model(&User{}).Where("id IN ?", linkedUserIds).
					Update("model_discounts", discounts).Error; err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	refreshModelDiscountsCacheForUsers(linkedUserIds, discounts)
	return nil
}

func DeleteDiscountTemplate(id int) error {
	if id <= 0 {
		return errors.New("invalid discount template id")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("template_id = ?", id).Delete(&DiscountTemplateUser{}).Error; err != nil {
			return err
		}
		res := tx.Where("id = ?", id).Delete(&DiscountTemplate{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("折扣模板不存在")
		}
		return nil
	})
}

func DiscountTemplateNameExists(name string, excludeId int) (bool, error) {
	query := DB.Model(&DiscountTemplate{}).Where("name = ?", name)
	if excludeId > 0 {
		query = query.Where("id <> ?", excludeId)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}
