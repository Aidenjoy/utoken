package middleware

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// AuditOperationFailures 只挂在运营管理路由。成功变更在业务事务内审计，拒绝或回滚的写入单独留痕。
func AuditOperationFailures(c *gin.Context) {
	if c.Request.Method != http.MethodPost && c.Request.Method != http.MethodPut {
		c.Next()
		return
	}
	route := strings.TrimPrefix(c.FullPath(), "/api/operation/")
	if route == "billing/preview" || route == "billing/verify" {
		c.Next()
		return
	}
	// 仍由最外层的恢复中间件处理异常响应，审计不读取异常内容。
	defer func() {
		if failure := recover(); failure != nil {
			recordFailedWrite(c, route, http.StatusInternalServerError, nil)
			panic(failure)
		}
	}()
	c.Next()
	// 步骤1：兼容 HTTP 200 的业务失败。发奖失败已随重试状态写入审计，避免重复。
	status := c.Writer.Status()
	value, _ := c.Get(common.KeyAPIError)
	err, _ := value.(error)
	if (status < 400 && err == nil) || errors.Is(err, model.ErrRewardSettlement) {
		return
	}
	recordFailedWrite(c, route, status, err)
}

// recordFailedWrite 按照已提交操作使用的业务动作归类，确保失败和成功记录可一起检索。
func recordFailedWrite(c *gin.Context, route string, status int, err error) {
	// 步骤2：只保留固定路由、已解析的对象 ID 和白名单错误。不复制请求、凭据、响应或底层错误。
	action := path.Base(route)
	switch {
	case strings.HasPrefix(route, "canvas/"):
		action = "canvas." + action
	case strings.HasPrefix(route, "billing/") && action != "epay":
		action = "billing_" + action
	case route == "admin/channel":
		action = "channel.save"
	case route == "admin/channel/models":
		action = "channel.sync"
	case route == "admin/channel/clear":
		action = "channel.clear"
	case route == "admin/event":
		action = "retry"
	}
	object := c.GetString(common.KeyOperationObject)
	if object == "" {
		object = route
	}
	if id, e := strconv.Atoi(c.Param("user")); e == nil && id > 0 {
		object = fmt.Sprintf("user/%d", id)
	}
	reason := "操作未完成"
	if status >= 400 {
		reason = fmt.Sprintf("HTTP %d", status)
	}
	for _, known := range []error{
		model.ErrOperation, model.ErrRevision, model.ErrBudget, model.ErrPointBalance, model.ErrPointConflict,
		model.ErrPointInput, model.ErrBilling, model.ErrQuote, model.ErrCapacity, model.ErrCanvasForbidden,
		model.ErrChannelConfig, model.ErrChannelCatalog, model.ErrChannelMapping, model.ErrChannelSize, model.ErrChannelOnly,
	} {
		if errors.Is(err, known) {
			reason = known.Error()
			break
		}
	}
	// 步骤3：失败记录使用独立请求号，不占用可重试的业务键，也不因浏览器断开而丢失。
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 2*time.Second)
	defer cancel()
	request := c.GetString(common.RequestIdKey)
	if request == "" {
		request = common.NewRequestId()
	}
	actor := model.User{Id: c.GetInt("id"), Role: c.GetInt("role")}
	if err := model.RecordOperationFailure(ctx, &actor, action, object, reason, request); err != nil {
		common.SysError(fmt.Sprintf("operation failure audit unavailable actor=%d route=%s request=%s error=%T", actor.Id, route, request, err))
	}
}
