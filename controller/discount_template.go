package controller

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

const (
	discountTemplateNameMaxLen      = 64
	discountTemplateRemarkMaxLen    = 255
	discountTemplateUsersMaxPerCall = 500
)

type DiscountTemplateRequest struct {
	Name      string             `json:"name"`
	Discounts map[string]float64 `json:"discounts"`
	Remark    string             `json:"remark"`
}

type DiscountTemplateUsersRequest struct {
	UserIds []int `json:"user_ids"`
}

// AdminListDiscountTemplates 分页列表，keyword 按名称模糊匹配。
func AdminListDiscountTemplates(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	if err := model.ListDiscountTemplates(c.Query("keyword"), pageInfo); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, pageInfo)
}

// AdminListAllDiscountTemplates 供用户折扣编辑器的模板下拉一次性拉全量。
func AdminListAllDiscountTemplates(c *gin.Context) {
	templates, err := model.GetAllDiscountTemplates()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, templates)
}

func AdminCreateDiscountTemplate(c *gin.Context) {
	var req DiscountTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	name, discountsJSON, remark, ok := normalizeDiscountTemplateRequest(c, req)
	if !ok {
		return
	}
	template := model.DiscountTemplate{
		Name:      name,
		Discounts: discountsJSON,
		Remark:    remark,
		CreatedBy: c.GetInt("id"),
	}
	if err := model.CreateDiscountTemplate(&template); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, 0, "discount_template.create", map[string]interface{}{
		"id":     template.Id,
		"name":   template.Name,
		"models": len(req.Discounts),
	})
	common.ApiSuccess(c, template)
}

func AdminUpdateDiscountTemplate(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	var req DiscountTemplateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	name, discountsJSON, remark, ok := normalizeDiscountTemplateRequest(c, req)
	if !ok {
		return
	}
	if err := model.UpdateDiscountTemplate(id, name, discountsJSON, remark); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, 0, "discount_template.update", map[string]interface{}{
		"id":     id,
		"name":   name,
		"models": len(req.Discounts),
	})
	common.ApiSuccess(c, gin.H{"id": id})
}

func AdminDeleteDiscountTemplate(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	template, err := model.GetDiscountTemplateById(id)
	if err != nil {
		common.ApiErrorMsg(c, "折扣模板不存在")
		return
	}
	if err := model.DeleteDiscountTemplate(id); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, 0, "discount_template.delete", map[string]interface{}{
		"id":   id,
		"name": template.Name,
	})
	common.ApiSuccess(c, gin.H{"id": id})
}

// AdminListDiscountTemplateUsers 分页返回模板已应用的用户（关联 + 用户摘要）。
func AdminListDiscountTemplateUsers(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	pageInfo := common.GetPageQuery(c)
	if err := model.ListDiscountTemplateUsers(id, pageInfo); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, pageInfo)
}

// AdminAssignDiscountTemplateUsers 批量套用：覆盖所选用户折扣为模板值并建立关联。
func AdminAssignDiscountTemplateUsers(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	var req DiscountTemplateUsersRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	if len(req.UserIds) == 0 {
		common.ApiErrorMsg(c, "请选择用户")
		return
	}
	if len(req.UserIds) > discountTemplateUsersMaxPerCall {
		common.ApiErrorMsg(c, "单次最多应用 500 个用户")
		return
	}
	if err := model.ApplyDiscountTemplateToUsers(id, req.UserIds); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, 0, "discount_template.users.assign", map[string]interface{}{
		"id":    id,
		"users": len(req.UserIds),
	})
	common.ApiSuccess(c, gin.H{"applied": len(req.UserIds)})
}

// AdminRemoveDiscountTemplateUsers 批量解除：清空所选用户折扣回原价并解除关联。
func AdminRemoveDiscountTemplateUsers(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	var req DiscountTemplateUsersRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	if len(req.UserIds) == 0 {
		common.ApiErrorMsg(c, "请选择用户")
		return
	}
	if len(req.UserIds) > discountTemplateUsersMaxPerCall {
		common.ApiErrorMsg(c, "单次最多移除 500 个用户")
		return
	}
	if err := model.RemoveDiscountTemplateUsers(id, req.UserIds); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, 0, "discount_template.users.remove", map[string]interface{}{
		"id":    id,
		"users": len(req.UserIds),
	})
	common.ApiSuccess(c, gin.H{"removed": len(req.UserIds)})
}

// normalizeDiscountTemplateRequest 复用用户折扣的校验口径，保证模板套用到用户时
// 不会因为模板自身非法而在用户保存那一步才失败。
func normalizeDiscountTemplateRequest(c *gin.Context, req DiscountTemplateRequest) (string, string, string, bool) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		common.ApiErrorMsg(c, "折扣模板名称不能为空")
		return "", "", "", false
	}
	if utf8.RuneCountInString(name) > discountTemplateNameMaxLen {
		common.ApiErrorMsg(c, "折扣模板名称过长")
		return "", "", "", false
	}
	remark := strings.TrimSpace(req.Remark)
	if utf8.RuneCountInString(remark) > discountTemplateRemarkMaxLen {
		common.ApiErrorMsg(c, "备注过长")
		return "", "", "", false
	}
	normalized, err := common.NormalizeModelDiscounts(req.Discounts)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return "", "", "", false
	}
	if len(normalized) == 0 {
		common.ApiErrorMsg(c, "折扣模板至少需要一个模型折扣")
		return "", "", "", false
	}
	payload, err := common.Marshal(normalized)
	if err != nil {
		common.ApiError(c, err)
		return "", "", "", false
	}
	return name, string(payload), remark, true
}
