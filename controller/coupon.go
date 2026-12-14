package controller

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// GetCouponSelf 返回当前用户的全部代金券（钱包页展示，前端按状态分区）。
func GetCouponSelf(c *gin.Context) {
	coupons, err := model.GetUserCoupons(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, coupons)
}

func AdminListCoupons(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	userId, _ := strconv.Atoi(c.Query("user_id"))
	status := c.Query("status")
	if err := model.ListCoupons(userId, status, pageInfo); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, pageInfo)
}

type AdminCreateCouponRequest struct {
	UserIds   []int    `json:"user_ids"`
	Amount    int64    `json:"amount"` // quota 单位（前端按美元换算后传入）
	Models    []string `json:"models"` // 空=全部模型
	ValidDays int      `json:"valid_days"`
	ExpiresAt int64    `json:"expires_at"` // Unix 秒，与 valid_days 二选一
	Remark    string   `json:"remark"`
}

const (
	couponMaxBatchUsers = 100
	couponMaxModels     = 200
	couponMaxValidDays  = 3650
)

func AdminCreateCoupons(c *gin.Context) {
	var req AdminCreateCouponRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "参数错误")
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
	if len(userIds) == 0 || len(userIds) > couponMaxBatchUsers {
		common.ApiErrorMsg(c, fmt.Sprintf("用户数量须在 1-%d 之间", couponMaxBatchUsers))
		return
	}
	// 额度列是 32 位整数，面额与钱包同界，杜绝溢出回绕。
	if req.Amount <= 0 || req.Amount > math.MaxInt32 {
		common.ApiErrorMsg(c, "面额无效")
		return
	}

	modelSeen := make(map[string]bool, len(req.Models))
	models := make([]string, 0, len(req.Models))
	for _, m := range req.Models {
		m = strings.TrimSpace(m)
		if m == "" || modelSeen[m] {
			continue
		}
		modelSeen[m] = true
		models = append(models, m)
	}
	if len(models) > couponMaxModels {
		common.ApiErrorMsg(c, fmt.Sprintf("适用模型最多 %d 个", couponMaxModels))
		return
	}
	modelsJson := ""
	if len(models) > 0 {
		data, err := common.Marshal(models)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		modelsJson = string(data)
	}

	now := common.GetTimestamp()
	var expiresAt int64
	switch {
	case req.ValidDays > 0 && req.ExpiresAt > 0:
		common.ApiErrorMsg(c, "有效期天数与到期时间只能二选一")
		return
	case req.ValidDays > 0:
		if req.ValidDays > couponMaxValidDays {
			common.ApiErrorMsg(c, fmt.Sprintf("有效期最长 %d 天", couponMaxValidDays))
			return
		}
		expiresAt = now + int64(req.ValidDays)*86400
	case req.ExpiresAt > 0:
		expiresAt = req.ExpiresAt
	default:
		common.ApiErrorMsg(c, "请设置有效期")
		return
	}
	if expiresAt <= now || expiresAt > now+int64(couponMaxValidDays)*86400 {
		common.ApiErrorMsg(c, "到期时间须在未来且不超过 10 年")
		return
	}
	if utf8.RuneCountInString(req.Remark) > 255 {
		common.ApiErrorMsg(c, "备注最长 255 字符")
		return
	}

	operatorId := c.GetInt("id")
	created := make([]model.Coupon, 0, len(userIds))
	failed := make([]gin.H, 0)
	for _, userId := range userIds {
		if _, err := model.GetUserById(userId, false); err != nil {
			failed = append(failed, gin.H{"user_id": userId, "error": "用户不存在"})
			continue
		}
		coupon := model.Coupon{
			UserId:      userId,
			AmountTotal: req.Amount,
			Models:      modelsJson,
			ExpiresAt:   expiresAt,
			Remark:      req.Remark,
			CreatedBy:   operatorId,
		}
		if err := model.CreateCoupon(&coupon); err != nil {
			failed = append(failed, gin.H{"user_id": userId, "error": err.Error()})
			continue
		}
		created = append(created, coupon)
	}

	recordManageAuditFor(c, 0, "coupon.create", map[string]interface{}{
		"count":      len(created),
		"user_ids":   userIds,
		"amount":     req.Amount,
		"models":     models,
		"expires_at": expiresAt,
		"remark":     req.Remark,
		"failed":     len(failed),
	})
	common.ApiSuccess(c, gin.H{"created": created, "failed": failed})
}

func AdminRevokeCoupon(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		common.ApiErrorMsg(c, "无效的ID")
		return
	}
	coupon, err := model.GetCouponById(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.RevokeCoupon(id); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	recordManageAuditFor(c, coupon.UserId, "coupon.revoke", map[string]interface{}{
		"id":           id,
		"amount_total": coupon.AmountTotal,
		"amount_used":  coupon.AmountUsed,
	})
	common.ApiSuccess(c, nil)
}

func AdminListCouponRecords(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if id <= 0 {
		common.ApiErrorMsg(c, "无效的ID")
		return
	}
	pageInfo := common.GetPageQuery(c)
	if err := model.ListCouponRecords(id, pageInfo); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, pageInfo)
}