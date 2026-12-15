package controller

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// ClientAuthorize 由桌面桥发起浏览器跳转，只把签名申请带到受保护的个人页，不自动登录或同意。
func ClientAuthorize(c *gin.Context) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	request, err := model.NewClientPrompt(c.Request.Context(), query)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request", "message": "客户端授权未开放或申请参数无效"})
		return
	}
	c.Redirect(http.StatusFound, "/profile?desktop="+url.QueryEscape(request))
}

// ClientApprove 仅接受当前用户主动确认的同源请求。响应中只包含带一次性码的回环地址。
func ClientApprove(c *gin.Context) {
	var in struct {
		Request string
		Confirm bool
	}
	if common.DecodeJson(c.Request.Body, &in) != nil || !in.Confirm {
		common.ApiErrorMsg(c, "需要确认授权")
		return
	}
	session, _ := sessions.Default(c).Get("account_token").(string)
	target, err := model.ApproveClient(c.Request.Context(), c.GetInt("id"), session, in.Request)
	if err != nil {
		common.ApiErrorMsg(c, "授权申请无效、已使用或已过期，请从桌面端重新发起")
		return
	}
	common.ApiSuccess(c, struct{ Redirect string }{target})
}

// ClientToken 仅从表单正文读取桌面端授权码和 verifier，拒绝通过 URL 携带密钥。
func ClientToken(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4096)
	if c.Request.URL.RawQuery != "" || c.ContentType() != "application/x-www-form-urlencoded" || c.Request.ParseForm() != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	result, err := model.ExchangeClientCode(c.Request.Context(), c.Request.PostForm)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant"})
		return
	}
	c.JSON(http.StatusOK, result)
}

// ClientSelf 只从已验证的令牌获取本地用户，个人信息、积分、会员、短会话和退出都限定本人。
func ClientSelf(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		identity := c.MustGet("canvas_identity").(model.ClientIdentity)
		if target := c.Query("user"); target != "" && target != strconv.Itoa(identity.ID) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "只能查询本人信息"})
			return
		}
		ctx := c.Request.Context()
		switch action {
		case "me":
			common.ApiSuccess(c, identity.ClientUser)
		case "balance":
			points, err := model.ApplyPoints(ctx, identity.ID, identity.ID, model.PointCommand{Action: "balance"})
			if err != nil {
				common.ApiErrorMsg(c, "暂时无法查询积分")
				return
			}
			common.ApiSuccess(c, struct {
				Balance int64 `json:"balance,string"`
			}{points.Balance})
		case "membership":
			member, err := model.CurrentClientMembership(ctx, identity.ID)
			if err != nil {
				common.ApiErrorMsg(c, "暂时无法查询会员权益")
				return
			}
			common.ApiSuccess(c, member)
		case "session":
			value, ttl := identity.CanvasCookie()
			if ttl <= 0 {
				c.AbortWithStatus(http.StatusUnauthorized)
				return
			}
			c.SetSameSite(http.SameSiteStrictMode)
			c.SetCookie("yh_canvas", value, ttl, "/api/canvas", "", common.SessionCookieSecure || c.Request.TLS != nil, true)
			common.ApiSuccess(c, struct {
				ExpiresIn int `json:"expires_in"`
			}{ttl})
		case "revoke":
			if err := model.ManageClient(ctx, identity.ID, "disconnect", model.ClientCommand{ID: identity.GrantID}); err != nil {
				common.ApiErrorMsg(c, "撤销失败")
				return
			}
			common.ApiSuccess(c, nil)
		default:
			c.AbortWithStatus(http.StatusNotFound)
		}
	}
}

// ClientAuthorizations 分离本人设备和管理端权限。只有管理路由可按本地 ID 查其他用户。
func ClientAuthorizations(management bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		uid := c.GetInt("id")
		if management {
			var err error
			uid, err = strconv.Atoi(c.DefaultQuery("user", "0"))
			if err != nil || uid < 0 {
				common.ApiErrorMsg(c, "查询参数无效")
				return
			}
		} else if target := c.Query("user"); target != "" && target != strconv.Itoa(uid) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "只能查询本人授权"})
			return
		}
		page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
		days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
		result, err := model.ClientGrants(c.Request.Context(), uid, page, days, management)
		if err != nil {
			common.ApiErrorMsg(c, "暂时无法查询客户端授权")
			return
		}
		common.ApiSuccess(c, result)
	}
}

// ClientManagement 动作由路由决定，策略变更和管理员强制撤销需要二次确认和审计。
func ClientManagement(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in model.ClientCommand
		if common.DecodeJson(c.Request.Body, &in) != nil || model.ManageClient(c.Request.Context(), c.GetInt("id"), action, in) != nil {
			common.ApiErrorMsg(c, "客户端策略或授权记录无效，请刷新后重试")
			return
		}
		common.ApiSuccess(c, nil)
	}
}
