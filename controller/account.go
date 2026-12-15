package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// AccountMailer 仅供启动时装配，未接入邮件服务时禁止开放注册。
var AccountMailer func(email, purpose, code string) error

// AccountConfig 向登录页和控制台返回动态登录策略与邮件就绪状态，禁止缓存。
func AccountConfig(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	p, err := model.AccountSettings()
	if err != nil {
		common.ApiErrorMsg(c, "暂时无法获取登录设置")
		return
	}
	common.ApiSuccess(c, struct {
		Local, Legacy, Register, Public bool
		Terms, Privacy, Welcome         string
		Rate, TTL, Attempts             int
		Revision                        int64
		MailReady, VerifyEmail          bool
	}{p.Local, p.Legacy, p.Register, p.Public, p.Terms, p.Privacy, p.Welcome, p.Rate, p.TTL, p.Attempts, p.Revision, accountMailSender() != nil, true})
}

// AccountCode 从会话读取绑定用户，按请求邮箱和用途发码，响应不包含验证码。
func AccountCode(c *gin.Context) {
	var in struct{ Email, Purpose string }
	if common.DecodeJson(c.Request.Body, &in) != nil || model.IssueAccountCode(c.Request.Context(), c.GetInt("id"), in.Purpose, in.Email, c.ClientIP(), accountMailSender()) != nil {
		common.ApiErrorMsg(c, "暂时无法发送，请检查邮箱或稍后重试")
		return
	}
	common.ApiSuccess(c, nil)
}

// AccountAccess 根据受信路由指定的 action 执行登录或凭证变更，仅登录和注册写入会话 Cookie。
func AccountAccess(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in model.AccountInput
		if common.DecodeJson(c.Request.Body, &in) != nil {
			common.ApiErrorMsg(c, "参数错误")
			return
		}
		// 仅从已签名 Cookie 取当前令牌，原站重验或计算密码哈希后仍需在事务内核对。
		if action == "bind" || action == "change" {
			in.SessionToken, _ = sessions.Default(c).Get("account_token").(string)
			if in.SessionToken == "" {
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请重新登录"})
				return
			}
		}
		var user *model.User
		var token string
		var err error
		if action == "login" {
			user, token, err = model.LoginAccount(c.Request.Context(), in, c.ClientIP(), c.Request.UserAgent())
		} else {
			user, token, err = model.SetAccountPassword(c.Request.Context(), action, c.GetInt("id"), in, c.ClientIP(), c.Request.UserAgent())
		}
		if err != nil {
			common.ApiErrorMsg(c, "验证未通过，请检查输入或稍后重试。身份冲突时请联系管理员人工核实，系统不会自动合并。")
			return
		}
		if action == "login" || action == "register" {
			finishLogin(user, c, token, action == "register")
			return
		}
		common.ApiSuccess(c, nil)
	}
}

// AccountSecurity 查询当前账户安全信息，管理员及以上可按 user 指定其他本地用户。
func AccountSecurity(c *gin.Context) {
	uid := c.GetInt("id")
	if c.Query("user") != "" {
		target, _ := strconv.Atoi(c.Query("user"))
		role := c.GetInt("role")
		if target != uid && role != common.RoleAdminUser && role != common.RoleRootUser {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "无权查询其他账户"})
			return
		}
		uid = target
	}
	result, err := model.LookupAccount(c.Request.Context(), uid)
	if err != nil {
		common.ApiErrorMsg(c, "无法查询账户")
		return
	}
	c.Header("Cache-Control", "no-store")
	common.ApiSuccess(c, result)
}

// AccountManage 从会话取得操作人，解析策略或会话变更请求，返回统一处理结果。
func AccountManage(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in model.AccountChange
		actor := &model.User{Id: c.GetInt("id")}
		if common.DecodeJson(c.Request.Body, &in) != nil || model.ChangeAccount(c.Request.Context(), actor, action, in, accountMailSender() != nil) != nil {
			common.ApiErrorMsg(c, "操作被拒绝，请检查邮件、登录方式、管理员凭证及设置版本")
			return
		}
		common.ApiSuccess(c, nil)
	}
}
