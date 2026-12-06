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
	userGroupNameMaxLen        = 64
	userGroupRemarkMaxLen      = 255
	userGroupMembersMaxPerCall = 500
)

type UserGroupRequest struct {
	Name    string `json:"name"`
	Remark  string `json:"remark"`
	UserIds []int  `json:"user_ids"`
}

type UserGroupMembersRequest struct {
	UserIds []int `json:"user_ids"`
}

type UserGroupDiscountsRequest struct {
	Discounts map[string]float64 `json:"discounts"`
}

func AdminListUserGroups(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	if err := model.ListUserGroups(c.Query("keyword"), pageInfo); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, pageInfo)
}

func AdminCreateUserGroup(c *gin.Context) {
	var req UserGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	name, remark, ok := normalizeUserGroupNameRemark(c, req.Name, req.Remark)
	if !ok {
		return
	}
	if len(req.UserIds) > userGroupMembersMaxPerCall {
		common.ApiErrorMsg(c, "单次最多添加 500 个成员")
		return
	}
	group := model.UserGroup{
		Name:      name,
		Remark:    remark,
		CreatedBy: c.GetInt("id"),
	}
	if err := model.CreateUserGroup(&group, req.UserIds); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, 0, "user_group.create", map[string]interface{}{
		"id":      group.Id,
		"name":    group.Name,
		"members": len(req.UserIds),
	})
	common.ApiSuccess(c, group)
}

func AdminUpdateUserGroup(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	var req UserGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	name, remark, ok := normalizeUserGroupNameRemark(c, req.Name, req.Remark)
	if !ok {
		return
	}
	if err := model.UpdateUserGroup(id, name, remark); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, 0, "user_group.update", map[string]interface{}{
		"id":   id,
		"name": name,
	})
	common.ApiSuccess(c, gin.H{"id": id})
}

func AdminDeleteUserGroup(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	group, err := model.GetUserGroupById(id)
	if err != nil {
		common.ApiErrorMsg(c, "用户分组不存在")
		return
	}
	if err := model.DeleteUserGroup(id); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, 0, "user_group.delete", map[string]interface{}{
		"id":   id,
		"name": group.Name,
	})
	common.ApiSuccess(c, gin.H{"id": id})
}

func AdminListUserGroupMembers(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	pageInfo := common.GetPageQuery(c)
	if err := model.ListUserGroupMembers(id, pageInfo); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, pageInfo)
}

func AdminAddUserGroupMembers(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	var req UserGroupMembersRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	if len(req.UserIds) == 0 {
		common.ApiErrorMsg(c, "请选择用户")
		return
	}
	if len(req.UserIds) > userGroupMembersMaxPerCall {
		common.ApiErrorMsg(c, "单次最多添加 500 个成员")
		return
	}
	newIds, err := model.AddUserGroupMembers(id, req.UserIds)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, 0, "user_group.members.add", map[string]interface{}{
		"id":    id,
		"added": len(newIds),
	})
	common.ApiSuccess(c, gin.H{"added": len(newIds)})
}

func AdminRemoveUserGroupMembers(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	var req UserGroupMembersRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	if len(req.UserIds) == 0 {
		common.ApiErrorMsg(c, "请选择用户")
		return
	}
	if len(req.UserIds) > userGroupMembersMaxPerCall {
		common.ApiErrorMsg(c, "单次最多移除 500 个成员")
		return
	}
	removed, err := model.RemoveUserGroupMembers(id, req.UserIds)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, 0, "user_group.members.remove", map[string]interface{}{
		"id":      id,
		"removed": removed,
	})
	common.ApiSuccess(c, gin.H{"removed": removed})
}

func AdminGetUserGroupModelDiscounts(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	group, err := model.GetUserGroupById(id)
	if err != nil {
		common.ApiErrorMsg(c, "用户分组不存在")
		return
	}
	discounts := model.FilterDiscountsToOnlineModels(common.ParseModelDiscounts(group.ModelDiscounts))
	common.ApiSuccess(c, gin.H{"discounts": discounts})
}

// AdminUpdateUserGroupModelDiscounts 非空折扣整表覆盖全部成员；
// 空对象只清分组自身，不追溯清空成员折扣。
func AdminUpdateUserGroupModelDiscounts(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	var req UserGroupDiscountsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	normalized, err := common.NormalizeModelDiscounts(req.Discounts)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	discountsJSON := ""
	if len(normalized) > 0 {
		payload, err := common.Marshal(normalized)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		discountsJSON = string(payload)
	}
	if err := model.SetUserGroupModelDiscounts(id, discountsJSON); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, 0, "user_group.model_discounts", map[string]interface{}{
		"id":     id,
		"models": len(normalized),
	})
	common.ApiSuccess(c, gin.H{"id": id})
}

func normalizeUserGroupNameRemark(c *gin.Context, rawName, rawRemark string) (string, string, bool) {
	name := strings.TrimSpace(rawName)
	if name == "" {
		common.ApiErrorMsg(c, "分组名称不能为空")
		return "", "", false
	}
	if utf8.RuneCountInString(name) > userGroupNameMaxLen {
		common.ApiErrorMsg(c, "分组名称过长")
		return "", "", false
	}
	remark := strings.TrimSpace(rawRemark)
	if utf8.RuneCountInString(remark) > userGroupRemarkMaxLen {
		common.ApiErrorMsg(c, "备注过长")
		return "", "", false
	}
	return name, remark, true
}
