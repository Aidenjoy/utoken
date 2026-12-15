package controller

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/gin-gonic/gin"
)

// billingResponse 只允许白名单错误穿过凭证边界，严禁透传上游响应体。
func billingResponse(c *gin.Context, v any, err error) {
	c.Header("Cache-Control", "no-store")
	if err == nil {
		common.ApiSuccess(c, v)
		return
	}
	for _, known := range []error{model.ErrBilling, model.ErrQuote, model.ErrCapacity, model.ErrPointBalance, model.ErrPointConflict, model.ErrOperation, model.ErrRevision} {
		if errors.Is(err, known) {
			common.ApiError(c, known)
			return
		}
	}
	common.ApiErrorMsg(c, "操作未完成，请刷新核对订单")
}

// BillingWrite 定价预览、配置变更、可信报价和人工处理均由固定路由决定权限及动作。
func BillingWrite(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		actor := &model.User{Id: c.GetInt("id"), Role: c.GetInt("role")}
		var data any
		var err error
		switch action {
		case "service", "policy", "price":
			var in model.BillingChange
			if common.DecodeJson(c.Request.Body, &in) != nil {
				common.ApiError(c, model.ErrOperation)
				return
			}
			err = model.SaveBilling(ctx, actor, action, in)
			data = err == nil
		case "preview":
			var in struct {
				Price    model.ModelPrice
				Quantity int64
			}
			if common.DecodeJson(c.Request.Body, &in) != nil {
				common.ApiError(c, model.ErrOperation)
				return
			}
			var amount, cost int64
			amount, cost, err = in.Price.Calculate(in.Quantity)
			data = struct{ Points, Cost int64 }{amount, cost}
		case "verify":
			var in model.OrderDecision
			if common.DecodeJson(c.Request.Body, &in) != nil || !in.Confirm || in.ID <= 0 {
				common.ApiError(c, model.ErrOperation)
				return
			}
			var s model.PlatformService
			if err = model.DB.WithContext(ctx).First(&s, in.ID).Error; err == nil {
				var cfg modelclient.Config
				cfg, err = s.PlatformConfig()
				if err == nil {
					timeout, stop := context.WithTimeout(ctx, 10*time.Second)
					defer stop()
					var models []modelclient.Model
					models, err = modelclient.ListModels(timeout, cfg)
					ids := []string{}
					for _, m := range models {
						if !strings.Contains(m.ID, cfg.APIKey) && len(m.ID) <= 120 {
							ids = append(ids, m.ID)
						}
					}
					data = ids
				}
			}
		case "submit", "quote":
			var in model.ConsumeRequest
			if common.DecodeJson(c.Request.Body, &in) != nil {
				common.ApiError(c, model.ErrOperation)
				return
			}
			var offer model.BillingOffer
			var order model.ConsumeOrder
			offer, order, err = model.ReserveConsumption(ctx, actor.Id, in, action == "submit")
			data = offer
			if action == "submit" {
				data = struct {
					ID     int64 `json:",string"`
					Status string
				}{order.ID, order.Status}
			}
		case "cancel", "query", "settle", "refund", "cost":
			var d model.OrderDecision
			if common.DecodeJson(c.Request.Body, &d) != nil || d.ID <= 0 {
				common.ApiError(c, model.ErrOperation)
				return
			}
			err = model.DecideOrder(ctx, actor, action, d)
			data = err == nil
		default:
			err = model.ErrOperation
		}
		billingResponse(c, data, err)
	}
}

// personalOrder 不输出采购成本、内部凭证、上游编号或其他用户数据。
type personalOrder struct {
	Business, CanvasMode                                 string
	Free, Promotion                                      bool
	Revision, InputTokens, OutputTokens, InputPrice      int64
	ID                                                   int64 `json:",string"`
	Model, Capability, Spec, Unit, Status, Issue         string
	Points, Settled, Returned, Quantity, Price, Deadline int64
	Results                                              []string
	Created                                              time.Time
}

// BillingRead 用户侧从 Session 固定归属，管理查询支持精确过滤与分页。
func BillingRead(resource string, self bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		db := model.DB.WithContext(ctx)
		uid := c.GetInt("id")
		if self && c.Query("user") != "" && c.Query("user") != strconv.Itoa(uid) {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		var data any
		var err error
		switch resource {
		case "catalog":
			var cfg model.BillingConfig
			if err = db.First(&cfg).Error; err == nil {
				var rows []model.BillingOffer
				rows, err = model.BillingOffers(ctx, uid)
				rows = slices.DeleteFunc(rows, func(offer model.BillingOffer) bool { return offer.Business == "canvas" })
				p := cfg.Policy.Data
				data = struct {
					Offers  []model.BillingOffer
					Default string
					Legacy  bool
				}{rows, p.Default, p.Legacy}
			}
		case "settings":
			var cfg model.BillingConfig
			err = db.First(&cfg).Error
			data = cfg
		case "services":
			var rows []model.PlatformService
			err = db.Order("id DESC").Find(&rows).Error
			if c.GetInt("role") != 100 {
				for i := range rows {
					rows[i].Account = ""
					rows[i].BaseURL = ""
					rows[i].Hint = ""
				}
			}
			data = rows
		case "prices":
			var rows []model.ModelPrice
			err = db.Order("id DESC").Find(&rows).Error
			data = rows
		case "costs":
			type totals struct {
				Day, Service, Model                                             string
				Orders, Calls, Settled, Estimated, Reserved, Completed, Missing int64
				Actual                                                          *int64
			}
			var rows []totals
			err = db.Model(&model.ConsumeOrder{}).Select("day,service,model,COUNT(*) AS orders,COUNT(CASE WHEN EXISTS (SELECT 1 FROM consume_order_log l WHERE l.consume_order_id=consume_order_info.id AND l.status='submitting') THEN 1 END) AS calls,SUM(settled) AS settled,SUM(estimated) AS estimated,SUM(CASE WHEN status NOT IN ('settled','refunded') THEN estimated ELSE 0 END) AS reserved,SUM(CASE WHEN status='settled' THEN estimated ELSE 0 END) AS completed,SUM(actual) AS actual,COUNT(*)-COUNT(actual) AS missing").Group("day,service,model").Order("day DESC,service,model").Limit(500).Scan(&rows).Error
			data = rows
		case "orders":
			page, x := strconv.Atoi(c.DefaultQuery("page", "1"))
			if x != nil || page < 1 || page > 1000000 {
				common.ApiError(c, model.ErrOperation)
				return
			}
			q := db.Model(&model.ConsumeOrder{})
			if self {
				q = q.Where("user_id=?", uid)
			}
			for _, k := range []string{"model", "service", "status", "upstream"} {
				if v := c.Query(k); v != "" {
					q = q.Where(k+"=?", v)
				}
			}
			for _, k := range []string{"user", "id", "task", "from", "until"} {
				if v := c.Query(k); v != "" {
					n, e := strconv.ParseInt(v, 10, 64)
					if e != nil || n <= 0 {
						common.ApiError(c, model.ErrOperation)
						return
					}
					switch k {
					case "user":
						q = q.Where("user_id=?", n)
					case "from":
						q = q.Where("create_time>=?", time.Unix(n, 0).UTC())
					case "until":
						q = q.Where("create_time<?", time.Unix(n, 0).UTC())
					default:
						q = q.Where("id=?", n)
					}
				}
			}
			if c.Query("mode") != "" && c.Query("mode") != "points" {
				q = q.Where("1=0")
			}
			switch c.Query("business") {
			case "":
			case "canvas":
				q = q.Where("business = ?", "canvas")
			case "director", "workbench":
				// 新列为空的历史订单仍按原工作台快照区分。
				op := "IN"
				if c.Query("business") == "director" {
					op = "NOT IN"
				}
				q = q.Where("(business IS NULL OR business<>?) AND id "+op+" (?)", "canvas", db.Model(&model.ImageInput{}).Select("consume_order_id"))
			default:
				q = q.Where("1=0")
			}
			var total int64
			var rows []model.ConsumeOrder
			if err = q.Count(&total).Error; err == nil {
				err = q.Order("id DESC").Offset((page - 1) * 30).Limit(30).Find(&rows).Error
			}
			if self {
				personal := []personalOrder{}
				for _, o := range rows {
					p := o.Terms.Data
					if o.Status != "settled" {
						o.Results.Data = nil
					}
					if o.Promotion {
						p.Price, p.InputPrice = p.PromoPrice, p.PromoInputPrice
					}
					personal = append(personal, personalOrder{ID: o.ID, Model: o.Model, Capability: o.Capability, Spec: p.Spec, Unit: p.Unit, Status: o.Status, Issue: o.Issue, Points: o.Points, Settled: o.Settled, Returned: o.Returned, Quantity: o.Quantity, Price: p.Price, Deadline: o.Deadline, Results: o.Results.Data, Created: o.CreateTime,
						Business: p.Business, CanvasMode: p.CanvasMode, Free: o.Free, Promotion: o.Promotion, Revision: p.Revision, InputTokens: o.InputTokens, OutputTokens: o.OutputTokens, InputPrice: p.InputPrice})
				}
				data = struct {
					Rows  []personalOrder
					Total int64
				}{personal, total}
			} else {
				for i := range rows {
					if rows[i].Terms.Data.Business == "canvas" {
						rows[i].Results.Data = nil
					}
				}
				var logs []model.ConsumeLog
				var audit []model.OperationAudit
				if err == nil && len(rows) == 1 {
					err = db.Where("consume_order_id=?", rows[0].ID).Order("id").Find(&logs).Error
					if err == nil {
						err = db.Where("object=?", "order/"+strconv.FormatInt(rows[0].ID, 10)).Order("id").Find(&audit).Error
					}
				}
				data = struct {
					Rows  []model.ConsumeOrder
					Total int64
					Logs  []model.ConsumeLog
					Audit []model.OperationAudit
				}{rows, total, logs, audit}
			}
		default:
			err = model.ErrOperation
		}
		billingResponse(c, data, err)
	}
}
