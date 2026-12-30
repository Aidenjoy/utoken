package controller

import (
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

const identityTagMaxBatchUsers = 100

// UpdateUsersIdentityTag 批量设置用户身份标签（仅管理员），空串表示取消分类。
// 标签只决定资金看板里测试额度的成本口径，不改动任何额度。
func UpdateUsersIdentityTag(c *gin.Context) {
	var req struct {
		UserIds     []int  `json:"user_ids"`
		IdentityTag string `json:"identity_tag"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	tag := strings.TrimSpace(req.IdentityTag)
	if tag != "" && !model.IsIdentityTag(tag) {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}

	seen := make(map[int]bool, len(req.UserIds))
	userIds := make([]int, 0, len(req.UserIds))
	for _, id := range req.UserIds {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		userIds = append(userIds, id)
	}
	if len(userIds) == 0 || len(userIds) > identityTagMaxBatchUsers {
		common.ApiErrorMsg(c, fmt.Sprintf("用户数量须在 1-%d 之间", identityTagMaxBatchUsers))
		return
	}

	// 软删除用户的测试额度同样计入资金看板（GetAllUserWalletPools 走 Unscoped），
	// 因此这里必须一并查到已删账号，否则离职员工的额度会永远停在「未分类」。
	var targets []model.User
	if err := model.DB.Unscoped().Select("id, role").Where("id IN ?", userIds).Find(&targets).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	if len(targets) != len(userIds) {
		common.ApiErrorI18n(c, i18n.MsgUserNotExists)
		return
	}
	myRole := c.GetInt("role")
	for _, target := range targets {
		if !canManageTargetRole(myRole, target.Role) {
			common.ApiErrorI18n(c, i18n.MsgUserNoPermissionHigherLevel)
			return
		}
	}

	if err := model.SetUserIdentityTags(userIds, tag); err != nil {
		common.ApiError(c, err)
		return
	}
	identityLabel := tag
	if identityLabel == "" {
		identityLabel = "unclassified"
	}
	recordManageAuditFor(c, 0, "user.identity_tag", map[string]interface{}{
		"count":              len(userIds),
		"user_ids":           userIds,
		"identity_tag":       tag,
		"identity_tag_label": identityLabel,
	})
	common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, gin.H{"user_ids": userIds, "identity_tag": tag})
}
