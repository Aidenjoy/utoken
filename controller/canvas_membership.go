package controller

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// CanvasAccess 在身份校验后拒绝指定他人账号的查询，迁移未完成时只关闭新增入口。
func CanvasAccess(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	q := c.Request.URL.Query()
	if q.Has("user") || q.Has("user_id") {
		canvasError(c, model.ErrPointInput)
		return
	}
	if !model.CanvasMembershipReady() {
		canvasError(c, model.ErrDatabase)
		return
	}
	c.Next()
}

// canvasError 只对外输出业务白名单，避免将数据库、支付和模型服务错误透传给前端。
func canvasError(c *gin.Context, err error) {
	c.Set(common.KeyAPIError, err)
	status, code, message := http.StatusServiceUnavailable, "UNAVAILABLE", "服务暂不可用"
	switch {
	case errors.Is(err, model.ErrPointInput), errors.Is(err, model.ErrOperation):
		status, code, message = 400, "INVALID_ARGUMENT", "参数无效"
	case errors.Is(err, model.ErrCanvasForbidden):
		status, code, message = 403, "", "需要管理员权限"
	case errors.Is(err, model.ErrCanvasModelAccess):
		status, code, message = 403, "MODEL_FORBIDDEN", model.ErrCanvasModelAccess.Error()
	case errors.Is(err, model.ErrCanvasNotFound):
		status, code, message = 404, "NOT_FOUND", "记录不存在"
	case errors.Is(err, model.ErrPointConflict), errors.Is(err, model.ErrRevision):
		status, code, message = 409, "CONFLICT", "版本或请求冲突，请刷新核对"
	case errors.Is(err, model.ErrCanvasPending):
		status, code, message = 422, "RULE_PENDING", "业务规则待确认"
	case errors.Is(err, model.ErrCanvasPurchase):
		status, code, message = 422, "PURCHASE_FORBIDDEN", "当前档位不可购买"
	case errors.Is(err, model.ErrPointBalance):
		status, code, message = 422, "INSUFFICIENT_POINTS", "可用积分不足"
	case errors.Is(err, model.ErrCanvasPrice):
		status, code, message = 422, "PRICE_UNAVAILABLE", "模型价格未配置"
	case errors.Is(err, model.ErrCanvasPayment):
		code, message = "PAYMENT_UNAVAILABLE", "支付渠道未开通"
	default:
		common.SysError(fmt.Sprintf("canvas request failed path=%s uid=%d error=%T", c.FullPath(), c.GetInt("id"), err))
	}
	c.AbortWithStatusJSON(status, struct {
		Success bool   `json:"success"`
		Code    string `json:"code,omitempty"`
		Message string `json:"message"`
	}{false, code, message})
}

// canvasDecode 限制 JSON 大小和主体，配置必须回传版本 0 或最新读到的版本。
func canvasDecode(c *gin.Context, v any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	var fields map[string]json.RawMessage
	if err != nil || common.Unmarshal(raw, &fields) != nil || fields == nil ||
		fields["user"] != nil || fields["user_id"] != nil || common.Unmarshal(raw, v) != nil {
		canvasError(c, model.ErrPointInput)
		return false
	}
	if strings.HasPrefix(c.FullPath(), "/api/operation/canvas/") && c.FullPath() != "/api/operation/canvas/users" && !strings.HasSuffix(c.FullPath(), "/orders/:id/cancel") {
		if rev := fields["revision"]; rev == nil || bytes.Equal(rev, []byte("null")) {
			canvasError(c, model.ErrPointInput)
			return false
		}
	}
	return true
}

// CanvasPanel 汇总本人四类可用积分、消费顺序、订阅权益及当前公开客服信息。
func CanvasPanel(c *gin.Context) {
	ctx, uid := c.Request.Context(), c.GetInt("id")
	membership, err := model.ReadCanvasMembership(ctx, uid)
	if err != nil {
		canvasError(c, err)
		return
	}
	balance, order, err := model.CanvasBalanceFor(ctx, uid)
	if err != nil {
		canvasError(c, err)
		return
	}
	cfg, err := model.ReadCanvasBenefits(model.DB.WithContext(ctx))
	if err != nil {
		canvasError(c, err)
		return
	}
	common.ApiSuccess(c, struct {
		Balance    model.CanvasBalance    `json:"balance"`
		Membership model.CanvasMembership `json:"membership"`
		Support    model.CanvasSupport    `json:"support"`
		Order      []string               `json:"order"`
		Zone       string                 `json:"zone"`
		ServerTime int64                  `json:"server_time"`
	}{balance, membership, cfg.Support, order, "Asia/Shanghai", time.Now().Unix()})
}

// CanvasOrderPreference 以完整排列覆盖本人偏好，恢复默认也使用相同写入路径。
func CanvasOrderPreference(c *gin.Context) {
	var in struct {
		Order []string `json:"order"`
	}
	if !canvasDecode(c, &in) {
		return
	}
	if err := model.SetCanvasOrder(c.Request.Context(), c.GetInt("id"), in.Order); err != nil {
		canvasError(c, err)
		return
	}
	common.ApiSuccess(c, in)
}

// CanvasBenefits 读取或保存赠送开关、积分数量及客服。省略布尔值不得静默关闭赠送。
func CanvasBenefits(c *gin.Context) {
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodGet {
		cfg, err := model.ReadCanvasBenefits(model.DB.WithContext(ctx))
		if err != nil {
			canvasError(c, err)
			return
		}
		common.ApiSuccess(c, cfg)
		return
	}
	var in struct {
		Revision             int64  `json:"revision"`
		NonMemberStorageGB   *int64 `json:"non_member_storage_gb"`
		NonMemberConcurrency *int64 `json:"non_member_concurrency"`
		RegisterEnabled      *bool  `json:"register_enabled"`
		RegisterPoints       int64  `json:"register_points,string"`
		RegisterDays         int    `json:"register_days"`
		LoginEnabled         *bool  `json:"login_enabled"`
		LoginPoints          int64  `json:"login_points,string"`
		Support              struct {
			Email *string `json:"email"`
			QRURL *string `json:"qr_url"`
		} `json:"support"`
	}
	if !canvasDecode(c, &in) {
		return
	}
	if in.RegisterEnabled == nil || in.LoginEnabled == nil || in.Support.Email == nil || in.Support.QRURL == nil {
		canvasError(c, model.ErrPointInput)
		return
	}
	cfg := model.CanvasBenefits{Revision: in.Revision, RegisterEnabled: *in.RegisterEnabled, RegisterPoints: in.RegisterPoints, RegisterDays: in.RegisterDays,
		LoginEnabled: *in.LoginEnabled, LoginPoints: in.LoginPoints, Support: model.CanvasSupport{QRURL: *in.Support.QRURL, Email: *in.Support.Email}}
	// 保留旧管理端提交时未携带的并发配置，原有版本校验仍会拦截并发覆盖。
	if in.NonMemberStorageGB != nil {
		cfg.NonMemberStorageGB = *in.NonMemberStorageGB
	} else {
		current, err := model.ReadCanvasBenefits(model.DB.WithContext(ctx))
		if err != nil {
			canvasError(c, err)
			return
		}
		cfg.NonMemberStorageGB = current.NonMemberStorageGB
	}
	if in.NonMemberConcurrency != nil {
		cfg.NonMemberConcurrency = *in.NonMemberConcurrency
	} else {
		current, err := model.ReadCanvasBenefits(model.DB.WithContext(ctx))
		if err != nil {
			canvasError(c, err)
			return
		}
		cfg.NonMemberConcurrency = current.NonMemberConcurrency
	}
	if err := model.SaveCanvasBenefits(ctx, c.GetInt("id"), cfg); err != nil {
		canvasError(c, err)
		return
	}
	cfg.Revision++
	common.ApiSuccess(c, cfg)
}

// CanvasDetails 共用列表和导出筛选条件，导出时区分自动登录礼与人工指定到期时间，并展示调账任务名称。
func CanvasDetails(export bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 步骤1：仅允许明确支持的筛选项，防止导出时静默丢失筛选范围。
		q := model.CanvasDetailQuery{Tab: c.DefaultQuery("tab", "earned"), TaskType: c.Query("task_type"), Model: c.Query("model"), Source: c.Query("source")}
		params := c.Request.URL.Query()
		includeTaskDetail := params.Get("include_task_detail") == "true"
		if q.Tab == "earned" && (params.Has("task_type") || params.Has("model")) ||
			params.Has("source") && (q.Tab != "expired" || q.Source == "") ||
			params.Has("include_task_detail") && (!export || q.Tab != "expired" || !includeTaskDetail && params.Get("include_task_detail") != "false") {
			canvasError(c, model.ErrPointInput)
			return
		}
		for key, values := range params {
			if len(values) != 1 || !slices.Contains([]string{"tab", "from", "until", "task_type", "model", "source", "page", "page_size", "include_task_detail"}, key) {
				canvasError(c, model.ErrPointInput)
				return
			}
		}
		from, e1 := strconv.ParseInt(c.DefaultQuery("from", "0"), 10, 64)
		until, e2 := strconv.ParseInt(c.DefaultQuery("until", "0"), 10, 64)
		if e1 != nil || e2 != nil || from < 0 || until < 0 || from > 253402300799 || until > 253402300799 || c.Request.URL.Query().Has("until") && until <= from {
			canvasError(c, model.ErrPointInput)
			return
		}
		q.From, q.Until = from, until
		if !export {
			page, e1 := strconv.ParseInt(c.DefaultQuery("page", "1"), 10, 32)
			size, e2 := strconv.Atoi(c.DefaultQuery("page_size", "20"))
			if e1 != nil || e2 != nil || page < 1 || size < 1 || size > 100 {
				canvasError(c, model.ErrPointInput)
				return
			}
			q.Page, q.PageSize = int(page), size
		}
		// 步骤2：只用实时会话 ID。先完成查询再写下载头，失败时仍可返回业务错误。
		rows, total, err := model.CanvasDetails(c.Request.Context(), c.GetInt("id"), q)
		if err != nil {
			canvasError(c, err)
			return
		}
		if !export {
			if rows == nil {
				rows = []model.CanvasDetail{}
			}
			common.ApiSuccess(c, common.PageInfo{Page: q.Page, PageSize: q.PageSize, Total: int(total), Items: rows})
			return
		}
		// 步骤3：按页面列输出，保留原批和冲正标识。时间采用与面板相同的业务时区。
		c.Header("Content-Type", "text/csv; charset=utf-8")
		c.Header("Content-Disposition", `attachment; filename="points-`+q.Tab+`.csv"`)
		c.Header("X-Content-Type-Options", "nosniff")
		_, _ = c.Writer.Write([]byte{0xef, 0xbb, 0xbf})
		w := csv.NewWriter(c.Writer)
		w.UseCRLF = true
		switch q.Tab {
		case "earned":
			_ = w.Write([]string{"获取时间", "获取来源", "获取详情", "积分生效时间", "积分到期时间", "积分值"})
		case "expired":
			columns := []string{"过期时间", "积分来源", "获取详情", "原始获取时间", "原始到账积分", "本次过期积分", "批次编号", "任务类型", "项目名称", "任务 ID", "模型"}
			if includeTaskDetail {
				columns = append(columns, "任务详情")
			}
			_ = w.Write(columns)
		case "spent":
			_ = w.Write([]string{"消耗时间", "任务类型", "项目名称", "任务详情", "任务 ID", "消耗积分", "模型", "操作", "流水 ID", "原流水 ID", "批次 ID", "原到期时间"})
		}
		zone, err := time.LoadLocation("Asia/Shanghai")
		if err != nil {
			zone = time.FixedZone("Asia/Shanghai", 8*3600)
		}
		timestamp := func(at int64) string {
			if at == 0 {
				return ""
			}
			return time.Unix(at, 0).In(zone).Format(time.DateTime)
		}
		for _, r := range rows {
			var row []string
			expiry := timestamp(r.ExpiresAt)
			if r.ExpiresAt == 0 {
				expiry = "永久"
			}
			switch q.Tab {
			case "earned":
				if r.Source == "login" && r.PointSource == "gift" && r.ExpiresAt > 0 {
					expiry = timestamp(r.ExpiresAt - 1)
				}
				row = []string{timestamp(r.Time), r.Source, r.Detail, timestamp(r.EffectiveAt), expiry, r.Points}
			case "expired":
				row = []string{timestamp(r.Time), r.Source, r.Detail, timestamp(r.EffectiveAt), r.OriginalPoints, r.Points, r.BatchID, r.TaskType, r.Project, r.TaskID, r.Model}
				if includeTaskDetail {
					row = append(row, r.TaskDetail)
				}
			case "spent":
				if r.TaskType == "adjustment" {
					r.TaskType = "积分调账"
				}
				row = []string{timestamp(r.Time), r.TaskType, r.Project, r.Detail, r.TaskID, r.Points, r.Model, r.Action, r.RecordID, r.OriginalID, r.BatchID, expiry}
			}
			for j, v := range row {
				// 项目名等自由文本不能让电子表格把一行解析成公式。
				if trimmed := strings.TrimSpace(v); trimmed != "" && strings.ContainsAny(trimmed[:1], "=+-@") {
					row[j] = "'" + v
				}
			}
			if err := w.Write(row); err != nil {
				break
			}
		}
		w.Flush()
		if w.Error() != nil {
			common.SysError(fmt.Sprintf("canvas export interrupted uid=%d tab=%s", c.GetInt("id"), q.Tab))
		}
	}
}
