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

// BillingWrite 在渠道接管后封闭旧模型服务和新消费入口，仍允许处理存量订单。
func BillingWrite(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		switch action {
		case "quote", "submit", "service", "policy", "price", "preview", "verify":
			if err := model.RequirePersonalModels(ctx); err != nil {
				common.ApiError(c, err)
				return
			}
		}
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
			var amount int64
			amount, err = in.Price.Calculate(in.Quantity)
			data = struct{ Points int64 }{amount}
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
			// 不允许省略消费主体。未明确选择积分的请求只能走既有个人凭证入口。
			if common.DecodeJson(c.Request.Body, &in) != nil || in.Mode != "points" {
				common.ApiError(c, model.ErrOperation)
				return
			}
			// 仅取已注册的命令路径，忽略正文声称的模块。
			in.WorkbenchModule = c.Param("module")
			if in.WorkbenchModule != "" && (!model.WorkbenchModule(in.WorkbenchModule) || in.Business != "workbench") {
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
		case "cancel", "query", "settle", "refund":
			if !model.BillingReady() {
				common.ApiError(c, model.ErrOperation)
				return
			}
			var d model.OrderDecision
			if common.DecodeJson(c.Request.Body, &d) != nil || d.ID <= 0 {
				common.ApiError(c, model.ErrOperation)
				return
			}
			if action != "cancel" {
				c.Set(common.KeyOperationObject, "order/"+strconv.FormatInt(d.ID, 10))
			}
			err = model.DecideOrder(ctx, actor, action, d)
			data = err == nil
		default:
			err = model.ErrOperation
		}
		billingResponse(c, data, err)
	}
}

// personalOrder 不输出内部凭证、上游编号或其他用户数据。
type personalOrder struct {
	Business, CanvasMode                                 string
	Revision, InputTokens, OutputTokens, InputPrice      int64
	ID                                                   int64 `json:",string"`
	Model, Capability, Spec, Unit, Status, Issue         string
	Points, Settled, Returned, Quantity, Price, Deadline int64
	Results                                              []string
	Created                                              time.Time
}

// BillingRead 按会话确定归属，只有管理查询按结果批量补充用户名，不改变账单快照。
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
		if resource == "settings" || resource == "services" || resource == "prices" {
			if err := model.RequirePersonalModels(ctx); err != nil {
				common.ApiError(c, err)
				return
			}
		}
		switch resource {
		case "catalog":
			if err := model.RequirePersonalModels(ctx); err != nil {
				if errors.Is(err, model.ErrChannelOnly) {
					billingResponse(c, gin.H{"Offers": []model.BillingOffer{}}, nil)
				} else {
					billingResponse(c, nil, err)
				}
				return
			}
			var rows []model.BillingOffer
			rows, err = model.BillingOffers(ctx, uid)
			if rows == nil {
				rows = []model.BillingOffer{}
			}
			data = struct{ Offers []model.BillingOffer }{
				slices.DeleteFunc(rows, func(offer model.BillingOffer) bool { return offer.Business == "canvas" }),
			}
		case "settings":
			var cfg model.BillingConfig
			err = cfg.Load(db)
			data = cfg
		case "services":
			// 服务版本仅补充创建人名称，凭证信息沿用原角色限制。
			type serviceView struct {
				model.PlatformService
				CreatorName string `gorm:"-"`
			}
			var rows []serviceView
			if err = db.Model(&model.PlatformService{}).Order("id DESC").Find(&rows).Error; err != nil {
				break
			}
			ids := operationUserIDs{}
			for i := range rows {
				ids.addCreator(rows[i].CreateBy)
				if c.GetInt("role") != 100 {
					rows[i].Account = ""
					rows[i].BaseURL = ""
					rows[i].Hint = ""
				}
			}
			var names map[int]string
			names, err = ids.usernames(db)
			for i := range rows {
				id, _ := strconv.Atoi(rows[i].CreateBy)
				rows[i].CreatorName = names[id]
			}
			data = rows
		case "prices":
			// 价目仅在管理列表中附加创建人，订单使用的原价格结构不变。
			type priceView struct {
				model.ModelPrice
				CreatorName string `gorm:"-"`
			}
			var rows []priceView
			if err = db.Model(&model.ModelPrice{}).Order("id DESC").Find(&rows).Error; err != nil {
				break
			}
			ids := operationUserIDs{}
			for i := range rows {
				ids.addCreator(rows[i].CreateBy)
			}
			var names map[int]string
			names, err = ids.usernames(db)
			for i := range rows {
				id, _ := strconv.Atoi(rows[i].CreateBy)
				rows[i].CreatorName = names[id]
			}
			data = rows
		case "orders":
			if !model.BillingReady() && !db.Migrator().HasTable(&model.ConsumeOrder{}) {
				billingResponse(c, gin.H{"Rows": []any{}, "Total": 0}, nil)
				return
			}
			page, x := strconv.Atoi(c.DefaultQuery("page", "1"))
			if x != nil || page < 1 || page > 1000000 {
				common.ApiError(c, model.ErrOperation)
				return
			}
			q := db.Model(&model.ConsumeOrder{})
			if self {
				q = q.Where("user_id=?", uid)
			} else {
				// 对账只需消费快照，不查询用户提示词、签名媒体链接或文本产物。
				q = q.Omit("Prompt", "Results")
				if name := strings.TrimSpace(c.Query("username")); name != "" {
					q = q.Where("user_id IN (?)", operationUserFilter(db, name))
				}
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
					personal = append(personal, personalOrder{ID: o.ID, Model: o.Model, Capability: o.Capability, Spec: p.Spec, Unit: p.Unit, Status: o.Status, Issue: o.Issue, Points: o.Points, Settled: o.Settled, Returned: o.Returned, Quantity: o.Quantity, Price: p.Price, Deadline: o.Deadline, Results: o.Results.Data, Created: o.CreateTime,
						Business: p.Business, CanvasMode: p.CanvasMode, Revision: p.Revision, InputTokens: o.InputTokens, OutputTokens: o.OutputTokens, InputPrice: p.InputPrice})
				}
				data = struct {
					Rows  []personalOrder
					Total int64
				}{personal, total}
			} else {
				var logs []model.ConsumeLog
				var audit []model.OperationAudit
				if err == nil && len(rows) == 1 {
					err = db.Where("consume_order_id=?", rows[0].ID).Order("id").Find(&logs).Error
					if err == nil {
						// 订单详情只附已生效的处理记录，拒绝和回滚的请求仅限超管在操作日志查看。
						err = db.Where("object=? AND result=?", "order/"+strconv.FormatInt(rows[0].ID, 10), "success").Order("id").Find(&audit).Error
					}
				}
				if err != nil {
					break
				}
				// 订单归属和处理人可能不同，只解析本页实际出现的账号。
				ids := operationUserIDs{}
				for i := range rows {
					ids.add(rows[i].UserID)
				}
				for i := range audit {
					ids.add(audit[i].ActorID)
				}
				var names map[int]string
				names, err = ids.usernames(db)
				data = struct {
					Rows      []model.ConsumeOrder
					Total     int64
					Logs      []model.ConsumeLog
					Audit     []model.OperationAudit
					Usernames map[int]string
				}{rows, total, logs, audit, names}
			}
		default:
			err = model.ErrOperation
		}
		billingResponse(c, data, err)
	}
}
