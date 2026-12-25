package controller

import (
	"errors"
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// operationResponse 只返回已知业务错误，内部报错写服务日志。
func operationResponse(c *gin.Context, data any, err error) {
	if err == nil {
		common.ApiSuccess(c, data)
		return
	}
	if errors.Is(err, model.ErrCheckInUnavailable) || errors.Is(err, model.ErrCheckInLimit) || errors.Is(err, model.ErrRewardSettlement) ||
		errors.Is(err, model.ErrOperation) || errors.Is(err, model.ErrRevision) || errors.Is(err, model.ErrBudget) || errors.Is(err, model.ErrPointConflict) {
		common.ApiError(c, err)
		return
	}
	common.SysError(fmt.Sprintf("operation %s actor=%d: %v", c.FullPath(), c.GetInt("id"), err))
	common.ApiErrorMsg(c, "处理失败，请检查配置或刷新后重试")
}

// OperationWrite 仅由固定的管理路由指定命令，客户端不能切换操作类型。
func OperationWrite(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		actor := &model.User{Id: c.GetInt("id")}
		ctx := c.Request.Context()
		var data any
		var err error
		switch action {
		case "site":
			var in model.SiteNameChange
			if common.DecodeJson(c.Request.Body, &in) != nil {
				common.ApiError(c, model.ErrOperation)
				return
			}
			data, err = model.SaveSiteName(ctx, actor, in)
		case "settings", "risk", "role":
			var in model.PolicyChange
			if common.DecodeJson(c.Request.Body, &in) != nil {
				common.ApiError(c, model.ErrOperation)
				return
			}
			if action == "role" && in.UserID > 0 {
				c.Set(common.KeyOperationObject, fmt.Sprint("user/", in.UserID))
			}
			err = model.ChangePolicy(ctx, actor, action, in)
		case "approve", "cancel", "retry", "event":
			var in model.RewardDecision
			if common.DecodeJson(c.Request.Body, &in) != nil {
				common.ApiError(c, model.ErrOperation)
				return
			}
			in.Action = action
			if action == "event" {
				c.Set(common.KeyOperationObject, fmt.Sprint("event/", in.ID))
				err = model.RetryEvent(ctx, actor, in)
			} else {
				c.Set(common.KeyOperationObject, fmt.Sprint("reward/", in.ID))
				data, err = model.SettleReward(ctx, actor, in)
			}
		default:
			var in model.ActivityChange
			if common.DecodeJson(c.Request.Body, &in) != nil {
				common.ApiError(c, model.ErrOperation)
				return
			}
			in.Action = action
			if in.ID > 0 {
				c.Set(common.KeyOperationObject, fmt.Sprint("activity/", in.ID))
			}
			data, err = model.ChangeActivity(ctx, actor, in)
		}
		operationResponse(c, data, err)
	}
}

// JoinActivity 用户只可签到、参与福利或领取本人已有资格，身份与事件类型均来自服务端。
func JoinActivity(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetInt("id")
		ctx := c.Request.Context()
		if err := model.CheckRisk(ctx, id, c.ClientIP()); err != nil {
			operationResponse(c, nil, err)
			return
		}
		var req struct {
			ID         *int64 `json:",string"`
			RequestKey string `json:"request_key"`
		}
		// 旧客户端允许空请求或 {}，福利中心活动卡片发送目标 ID。
		if (action != "checkin" || c.Request.ContentLength != 0) && common.DecodeJson(c.Request.Body, &req) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		if (req.ID != nil && *req.ID <= 0) || (req.ID == nil && action != "checkin") {
			common.ApiError(c, model.ErrOperation)
			return
		}
		if action == "checkin" && req.ID != nil {
			rows, err := model.CheckInActivity(ctx, id, *req.ID)
			operationResponse(c, rows, err)
			return
		}
		if action == "claim" {
			w, err := model.SettleReward(ctx, &model.User{Id: id}, model.RewardDecision{ID: *req.ID, Action: "claim"})
			operationResponse(c, w, err)
			return
		}
		now := time.Now()
		f := model.ActivityFact{UserID: id, Source: "user", Kind: "USER_CHECK_IN", Object: fmt.Sprint(now.UnixNano()), At: now}
		if action == "join" {
			if len(req.RequestKey) < 1 || len(req.RequestKey) > 64 {
				common.ApiError(c, model.ErrOperation)
				return
			}
			f.Object = fmt.Sprintf("%d:%s", *req.ID, req.RequestKey)
			f.ActivityID = *req.ID
			f.Kind = "ACTIVITY_MANUAL_CLAIM"
		}
		event, err := model.CaptureActivity(ctx, f)
		if err == nil && event.Status == "pending" {
			err = model.ProcessActivityEvent(ctx, event.ID)
		}
		var rows []model.Participation
		if err == nil {
			err = model.DB.Where("event_id=? AND user_id=?", event.ID, id).Find(&rows).Error
		}
		if err == nil && len(rows) == 0 {
			err = model.ErrOperation
		}
		operationResponse(c, rows, err)
	}
}

// userSummary 排除原站绑定、密码和偏好设置。
type userSummary struct {
	ID, Role, Status      int
	Username, DisplayName string
	LastLoginAt           int64
}

// operationPage 对固定表分页，只接收参数化查询条件。
func operationPage[T any](q *gorm.DB, page int) (any, error) {
	var rows []T
	var count int64
	if err := q.Count(&count).Error; err != nil {
		return nil, err
	}
	if err := q.Order("id DESC").Offset((page - 1) * 50).Limit(50).Find(&rows).Error; err != nil {
		return nil, err
	}
	return struct {
		Rows  []T
		Total int64
	}{rows, count}, nil
}

// OperationRead 分开本人和运营查询，任何本人查询都忽略外部用户 ID。
func OperationRead(resource string, self bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx := c.Request.Context()
		db := model.DB.WithContext(ctx)
		page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
		if err != nil || page < 1 || page > 1000000 {
			common.ApiError(c, model.ErrOperation)
			return
		}
		uid, err := strconv.Atoi(c.DefaultQuery("user", "0"))
		if err != nil || uid < 0 {
			common.ApiError(c, model.ErrOperation)
			return
		}
		if self {
			if uid != 0 && uid != c.GetInt("id") {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			uid = c.GetInt("id")
		}
		activity, err := strconv.ParseInt(c.DefaultQuery("activity", "0"), 10, 64)
		if err != nil || activity < 0 {
			common.ApiError(c, model.ErrOperation)
			return
		}
		var data any
		q := db
		if uid > 0 {
			q = q.Where("user_id=?", uid)
		}
		if activity != 0 {
			q = q.Where("activity_id=?", activity)
		}
		if status := c.Query("status"); status != "" {
			q = q.Where("status=?", status)
		}
		switch resource {
		case "ledger", "participations":
			from, x := strconv.ParseInt(c.DefaultQuery("from", "0"), 10, 64)
			until, y := strconv.ParseInt(c.DefaultQuery("until", "0"), 10, 64)
			if x != nil || y != nil || from > 253402300799 || until > 253402300799 {
				common.ApiError(c, model.ErrOperation)
				return
			}
			data, err = model.UserStatement(ctx, uid, page, resource == "participations", c.Query("batches") == "1", c.Query("action"), from, until)
		case "benefits":
			data, err = model.Benefits(ctx, uid)
		case "wallet":
			data, err = model.UserWallet(ctx, uid)
		case "account":
			data, err = model.AccountSummary(ctx, uid, c.GetInt("id"))
		case "overview":
			data, err = model.Overview(ctx)
		case "site":
			data, err = model.ReadSiteName(db)
		case "settings":
			var cfg model.OperationConfig
			err = cfg.Load(db)
			if c.GetInt("role") == 5 {
				cfg.Settings.Data.Blacklist = nil
			}
			data = cfg
		case "activities", "tasks":
			var list []model.ActivityView
			list, err = model.ActivityList(ctx, uid)
			if activity != 0 {
				data = nil
				for _, a := range list {
					if a.ID == activity {
						data = a
						break
					}
				}
				if data == nil {
					err = model.ErrOperation
				}
			} else {
				data = list
			}
		case "users":
			query := db.Model(&model.User{})
			if uid != 0 {
				query = query.Where("id=?", uid)
			}
			if name := c.Query("q"); name != "" {
				query = query.Where("username LIKE ? OR display_name LIKE ?", "%"+name+"%", "%"+name+"%")
			}
			data, err = operationPage[userSummary](query, page)
		case "versions":
			data, err = operationPage[model.ActivityVersion](q.Model(&model.ActivityVersion{}), page)
		case "progress":
			data, err = operationPage[model.Participation](q.Model(&model.Participation{}), page)
		case "rewards":
			data, err = operationPage[model.Reward](q.Model(&model.Reward{}), page)
		case "events":
			data, err = operationPage[model.ActivityEvent](q.Model(&model.ActivityEvent{}), page)
		case "audit":
			// 超管按操作人、动作、对象或请求号跨页查找，不检索含敏感业务信息的快照。
			query := db.Model(&model.OperationAudit{})
			search, result := strings.TrimSpace(c.Query("q")), c.Query("result")
			if len(search) > 512 || (result != "" && result != "success" && result != "failed") {
				common.ApiError(c, model.ErrOperation)
				return
			}
			if result != "" {
				query = query.Where("result = ?", result)
			}
			if search != "" {
				pattern := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(search) + "%"
				filter := db.Where("action LIKE ? ESCAPE '!' OR object LIKE ? ESCAPE '!' OR request_id LIKE ? ESCAPE '!'", pattern, pattern, pattern)
				if actor, e := strconv.ParseInt(search, 10, 32); e == nil && actor >= 0 {
					filter = filter.Or("actor_id = ?", actor)
				}
				query = query.Where(filter)
			}
			data, err = operationPage[model.OperationAudit](query, page)
		case "risk":
			data, err = operationPage[model.OperationRisk](q.Model(&model.OperationRisk{}).Where("reason<>''"), page)
		case "sweeps":
			data, err = operationPage[model.OperationSweep](db.Model(&model.OperationSweep{}), page)
		case "batches":
			data, err = operationPage[model.PointBatch](q.Model(&model.PointBatch{}), page)
		case "records":
			data, err = operationPage[model.PointRecord](q.Model(&model.PointRecord{}), page)
		case "checkin":
			var list []model.ActivityView
			list, err = model.ActivityList(ctx, uid)
			type checkin struct {
				ActivityID int64 `json:",string"`
				Today      bool
				Streak     int
			}
			results := []checkin{}
			for _, a := range list {
				r := a.Rule.Data
				if r.Kind != "checkin" && r.Kind != "streak" {
					continue
				}
				loc, x := time.LoadLocation(r.Zone)
				if x != nil {
					err = x
					break
				}
				today := time.Now().In(loc)
				var p model.Participation
				if x = db.Where("user_id=? AND activity_id=?", uid, a.ID).Order("id DESC").Limit(1).Find(&p).Error; x != nil {
					err = x
					break
				}
				done := p.Day == today.Format("2006-01-02")
				if !done && p.Day != today.AddDate(0, 0, -1).Format("2006-01-02") {
					p.Progress = 0
				}
				results = append(results, checkin{a.ID, done, p.Progress})
			}
			data = results
		default:
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		operationResponse(c, data, err)
	}
}
