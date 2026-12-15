package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strconv"
)

// GrowthWrite 固定动作和身份来源。请求正文内的邀请码与兑换码不进入日志。
func GrowthWrite(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		ctx := c.Request.Context()
		uid := c.GetInt("id")
		var in model.GrowthCommand
		if common.DecodeJson(c.Request.Body, &in) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		var data any
		var err error
		actor := &model.User{Id: uid}
		switch action {
		case "bind", "check", "redeem":
			if err = model.CheckRisk(ctx, uid, c.ClientIP()); err != nil {
				operationResponse(c, nil, err)
				return
			}
			if action == "bind" {
				err = model.BindInvite(ctx, uid, in.Code)
				data = err == nil
			} else {
				data, err = model.Redeem(ctx, uid, in, action == "check")
			}
			if err != nil {
				reason := action + "_rejected"
				if e := model.DB.WithContext(ctx).Create(&model.OperationRisk{PointAudit: model.NewGrowthAudit(), UserID: uid, Reason: reason}).Error; e != nil {
					common.SysError("growth risk write failed")
				}
				err = model.ErrOperation
			}
		case "issue", "block", "allow":
			data, err = model.ManageVouchers(ctx, actor, action, in)
		case "preview", "queue", "retry":
			data, err = model.ManageBenefits(ctx, actor, action, in)
		}
		operationResponse(c, data, err)
	}
}

// GrowthRead 本人记录不能指定其他身份，管理端按批次、用户、状态分页。
func GrowthRead(resource string, self bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		ctx := c.Request.Context()
		db := model.DB.WithContext(ctx)
		uid := c.GetInt("id")
		page, e := strconv.Atoi(c.DefaultQuery("page", "1"))
		if e != nil || page < 1 || page > 1000000 {
			common.ApiError(c, model.ErrOperation)
			return
		}
		if self && c.Query("user") != "" {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		var data any
		var err error
		q := db.Session(&gorm.Session{})
		if id := c.Query("activity"); id != "" {
			q = q.Where("activity_id=?", id)
		}
		if status := c.Query("status"); status != "" && resource != "redeemed" {
			q = q.Where("status=?", status)
		}
		if who := c.Query("user"); who != "" && resource != "vouchers" {
			q = q.Where("user_id=?", who)
		}
		switch resource {
		case "growth":
			data, err = model.GrowthSummary(ctx, uid, self)
		case "invites":
			if self {
				q = q.Where("inviter_id=?", uid)
			}
			type entry struct {
				model.Invitation
				Paid         int64
				RewardStatus string
			}
			rows := []entry{}
			var total int64
			q = q.Table("invitation_rel")
			if err = q.Count(&total).Error; err == nil {
				err = q.Select("invitation_rel.*,COALESCE((SELECT amount FROM activity_reward_record w WHERE w.id=invitation_rel.inviter_reward_id AND w.status='paid'),0) AS paid,(SELECT status FROM activity_reward_record w WHERE w.id=invitation_rel.inviter_reward_id) AS reward_status").Order("id DESC").Offset((page - 1) * 50).Limit(50).Scan(&rows).Error
				data = gin.H{"Rows": rows, "Total": total}
			}
		case "vouchers":
			data, err = operationPage[model.Voucher](q.Model(&model.Voucher{}), page)
		case "redeemed":
			if self {
				q = q.Where("user_id=?", uid)
			}
			data, err = operationPage[model.Redemption](q.Model(&model.Redemption{}), page)
		case "deliveries":
			data, err = operationPage[model.BenefitTask](q.Model(&model.BenefitTask{}), page)
		}
		operationResponse(c, data, err)
	}
}
