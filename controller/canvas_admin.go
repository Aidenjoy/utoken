package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"slices"
	"strconv"
	"strings"
	"time"
)

// CanvasUsageLogs 仅允许后台读取生成日志，金额和批次均来自同一终态快照。
func CanvasUsageLogs(c *gin.Context) {
	var q model.CanvasAdminFilter
	if c.ShouldBindQuery(&q) != nil || !q.Valid() {
		canvasError(c, model.ErrPointInput)
		return
	}
	page, err := model.ListCanvasUsageReport(c.Request.Context(), q)
	if err != nil {
		canvasError(c, err)
		return
	}
	common.ApiSuccess(c, page)
}

// CanvasLegacyScope 旧运营入口也可查看同一账户和用户。启用画布后必须遵循相同的撤权结果。
// 调账仍由超级管理员操作，账本只允许调整选定的测试赠礼。
func CanvasLegacyScope(key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !model.CanvasMembershipReady() {
			c.Next()
			return
		}
		perm, err := model.EffectiveCanvasPermissions(model.DB.WithContext(c.Request.Context()), c.GetInt("id"), c.GetInt("role"))
		if err != nil {
			canvasError(c, err)
			return
		}
		if !slices.Contains(perm.Permissions, key) || (c.Request.Method != "GET" && c.GetInt("role") != common.RoleRootUser) {
			canvasError(c, model.ErrCanvasForbidden)
			return
		}
		c.Next()
	}
}

// CanvasAdminScope 按服务端注册的功能和读写动作校验权限。代购还须在解析商品后核对类型。
func CanvasAdminScope(c *gin.Context) {
	permissions, err := model.EffectiveCanvasPermissions(model.DB.WithContext(c.Request.Context()), c.GetInt("id"), c.GetInt("role"))
	if err != nil {
		canvasError(c, err)
		return
	}
	key, _, _ := strings.Cut(strings.TrimPrefix(c.FullPath(), "/api/operation/canvas/"), "/")
	if key == "customers" {
		key = "shop"
	}
	write := c.Request.Method != "GET"
	allows := func(name string) bool {
		return slices.Contains(permissions.Permissions, name) && (!write || slices.Contains(permissions.Permissions, name+".write"))
	}
	allowed := allows(key)
	if key == "users" && c.Param("user") != "" {
		allowed = allows("shop") || allows("members")
		c.Set("canvas.shop.write", allows("shop"))
		c.Set("canvas.members.write", allows("members"))
	}
	if !allowed {
		canvasError(c, model.ErrCanvasForbidden)
		return
	}
	c.Next()
}

// CanvasAccessSettings 分离本人有效权限、管理员配置和用户管理三个视图。
func CanvasAccessSettings(c *gin.Context) {
	ctx, uid := c.Request.Context(), c.GetInt("id")
	var value any
	var err error
	switch c.FullPath() {
	case "/api/canvas/permissions":
		value, err = model.EffectiveCanvasPermissions(model.DB.WithContext(ctx), uid, c.GetInt("role"))
	case "/api/operation/canvas/access":
		if c.Request.Method == "GET" {
			value, err = model.ReadCanvasAccess(model.DB.WithContext(ctx))
		} else {
			var in model.CanvasAccessConfig
			if !canvasDecode(c, &in) {
				return
			}
			err = model.SaveCanvasAccess(ctx, uid, in)
			in.Revision++
			value = in
		}
	case "/api/operation/canvas/users":
		if c.Request.Method == "GET" {
			var q model.CanvasAdminFilter
			if c.ShouldBindQuery(&q) != nil || !q.Valid() {
				canvasError(c, model.ErrPointInput)
				return
			}
			value, err = model.CanvasDirectory(ctx, q)
		} else {
			var in model.CanvasUserAction
			if !canvasDecode(c, &in) {
				return
			}
			if in.Action == "create" || in.Action == "edit" {
				pass := in.Password
				if in.Action == "edit" && pass == "" {
					pass = "unchanged"
				}
				if !service.ValidLocalCredentials(in.Username, pass) {
					canvasError(c, model.ErrPointInput)
					return
				}
			}
			err = model.ManageCanvasUsers(ctx, uid, in)
			value = struct {
				Changed bool `json:"changed"`
			}{err == nil}
		}
	default:
		err = model.ErrPointInput
	}
	if err != nil {
		canvasError(c, err)
		return
	}
	common.ApiSuccess(c, value)
}

// CanvasAccountRead 账户、批次、流水均为只读投影，没有人工增减或覆盖余额入口。
func CanvasAccountRead(c *gin.Context) {
	var q model.CanvasAdminFilter
	if c.ShouldBindQuery(&q) != nil || !q.Valid() {
		canvasError(c, model.ErrPointInput)
		return
	}
	ctx := c.Request.Context()
	var result any
	var err error
	if raw := c.Param("id"); raw != "" {
		uid, e := strconv.Atoi(raw)
		if e != nil || uid <= 0 {
			canvasError(c, model.ErrPointInput)
			return
		}
		result, err = model.CanvasAccountEntries(ctx, uid, strings.HasSuffix(c.FullPath(), "/flows"), q)
	} else {
		result, err = model.CanvasAccounts(ctx, q)
	}
	if err != nil {
		canvasError(c, err)
		return
	}
	common.ApiSuccess(c, result)
}

// canvasConfigAuditRow 仅提供配置操作人、时间、动作和已脱敏的变更快照，复用运营审计详情展示。
type canvasConfigAuditRow struct {
	ID                 int64 `json:",string"`
	CreateTime         time.Time
	ActorID, ActorRole int
	Action, Object     string
	Previous, Current  string
	Result             string
	RequestID          string
}

// CanvasConfigAudit 在当前功能的读取权限下分页查看配置历史，不开放超管的全站审计查询。
func CanvasConfigAudit(c *gin.Context) {
	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 || page > 1000000 {
		canvasError(c, model.ErrPointInput)
		return
	}

	// 步骤1：按已鉴权的路由限定实际生效的变更。失败记录和整组价目快照仍由超管查询。
	db := model.DB.WithContext(c.Request.Context())
	query := db.Model(&model.OperationAudit{}).Where("deleted = 0 AND result = ?", "success")
	switch c.FullPath() {
	case "/api/operation/canvas/benefits/audit":
		query = query.Where("action = ? AND object = ?", "canvas.benefits", "canvas/benefits")
	case "/api/operation/canvas/products/audit":
		kind := c.Query("kind")
		if kind != "pack" && kind != "plan" {
			canvasError(c, model.ErrPointInput)
			return
		}
		actions := []string{"canvas.products.add", "canvas.products.edit", "canvas.products.remove", "canvas.products.list", "canvas.products.unlist"}
		query = query.Where("action IN ? AND object LIKE ?", actions, "canvas/"+kind+"/%")
	default:
		canvasError(c, model.ErrCanvasForbidden)
		return
	}

	// 步骤2：仅批量解析本页操作者，已注销账号不再返回用户名。
	data, err := operationPage[canvasConfigAuditRow](query, page, db)
	if err != nil {
		canvasError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}
