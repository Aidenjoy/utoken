package controller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/web/default/creative"
	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// CompatDashboardPage 按服务端复核后的桌面身份选择创作首页或历史钱包，失效授权需重新登录。
func CompatDashboardPage(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	if sessions.Default(c).Get("compat_credential_id") != nil {
		if c.GetInt64("compat_credential_id") <= 0 {
			c.Redirect(http.StatusFound, "/sign-in")
			return
		}
		if c.GetInt("id") > 0 {
			c.Redirect(http.StatusFound, creative.Home())
			return
		}
	}
	CompatWalletPage(c)
}

// CompatWalletPage 将旧钱包页面映射到登录用户的福利中心或积分明细，忽略身份和外部跳转参数。
func CompatWalletPage(c *gin.Context) {
	target := "/rewards"
	// 钱包入口和旧授权的落地页继续默认打开账本。
	if history := c.Query("show_history"); history == "true" || history == "1" {
		target += "?tab=ledger&from=wallet"
	} else if sessions.Default(c).Get("compat_credential_id") != nil {
		target += "?tab=ledger"
	}
	c.Redirect(http.StatusFound, target)
}

// CompatUsagePage 保留原消费页面入口，账单内容由目标站本人订单接口读取。
func CompatUsagePage(c *gin.Context) {
	c.Redirect(http.StatusFound, "/rewards?tab=orders")
}

// desktopBalances 分开表示本站可用积分和原站钱包。查询不可用时返回 null，真实零余额仍为数字 0。
type desktopBalances struct {
	Points                 *int64   `json:"points"`
	FrozenPoints           *int64   `json:"frozen_points"`
	UtokenBalance          *float64 `json:"utoken_balance"`
	UtokenQuotaDisplayType string   `json:"utoken_quota_display_type,omitempty"`
}

// desktopWalletView 保留旧版桌面按 TOKENS 读取本站积分的字段和空订阅列表。
type desktopWalletView struct {
	desktopBalances
	UserID           int        `json:"user_id"`
	WalletBalance    int64      `json:"wallet_balance"`
	WalletQuota      int64      `json:"wallet_quota"`
	QuotaDisplayType string     `json:"quota_display_type"`
	Subscriptions    []struct{} `json:"subscriptions"`
}

// readDesktopBalances 在授权事务外读取两种余额。换码使用刚签发的凭据，刷新时按原授权复核当前密钥。
func readDesktopBalances(ctx context.Context, uid int, upstreamID int64, key string) desktopBalances {
	// 步骤1。清算本站到期积分，查询失败不能使已核销的桌面授权码丢失登录结果。
	var view desktopBalances
	local, err := model.ApplyPoints(ctx, uid, uid, model.PointCommand{Action: "balance"})
	if err != nil {
		common.SysError(fmt.Sprintf("desktop points balance unavailable user=%d", uid))
	} else {
		view.Points, view.FrozenPoints = &local.Balance, &local.Frozen
	}
	if upstreamID <= 0 {
		return view
	}

	// 步骤2。原站钱包独立读取，不用积分或模型令牌额度代替查询失败的余额。
	if key == "" {
		key, err = model.DesktopWalletKey(ctx, uid, upstreamID)
		if err != nil {
			common.SysLog(fmt.Sprintf("desktop wallet credential unavailable user=%d", uid))
			return view
		}
	}
	amount, unit, err := common.ReadUtokenBalance(ctx, key, upstreamID)
	if err != nil {
		common.SysLog(fmt.Sprintf("desktop upstream balance unavailable user=%d reason=%v", uid, err))
		return view
	}
	view.UtokenBalance, view.UtokenQuotaDisplayType = &amount, unit
	return view
}

// CompatDesktopBalance 刷新本人积分。仅已授权原站通用 Key 的桌面会话同时查询原站钱包。
func CompatDesktopBalance(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	uid := c.GetInt("id")
	balances := readDesktopBalances(c.Request.Context(), uid, c.GetInt64("desktop_utoken_user_id"), "")
	if balances.Points == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "error": "server_error"})
		return
	}
	common.ApiSuccess(c, desktopWalletView{
		desktopBalances: balances, UserID: uid, WalletBalance: *balances.Points, WalletQuota: *balances.Points,
		QuotaDisplayType: "TOKENS", Subscriptions: []struct{}{},
	})
}

// GetOperationEpay 仅返回超管配置视图，不返回签名密钥。
func GetOperationEpay(c *gin.Context) {
	cfg, _, err := model.ReadEpay(c.Request.Context())
	billingResponse(c, cfg, err)
}

func UpdateOperationEpay(c *gin.Context) {
	var in model.EpayChange
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10))
	if err != nil || common.Unmarshal(body, &in) != nil {
		billingResponse(c, nil, model.ErrOperation)
		return
	}
	for _, raw := range []*string{&in.Address, &in.PublicURL, &in.CallbackURL} {
		*raw = strings.TrimRight(strings.TrimSpace(*raw), "/")
	}
	actor := &model.User{Id: c.GetInt("id"), Role: c.GetInt("role")}
	cfg, err := model.SaveEpay(c.Request.Context(), actor, in)
	billingResponse(c, cfg, err)
}

// CompatTopUpInfo 保留源站渠道和合规字段，仅公布当前可购买的服务端积分档位。
func CompatTopUpInfo(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	gateway := service.LoadCompatEpay(c.Request.Context())
	methods := []gin.H{}
	amounts := []int64{}
	prices := map[int64]int64{}
	var minimum int64
	if gateway != nil {
		amounts, prices = gateway.Amounts, gateway.Prices
		minimum = amounts[0]
		for _, method := range gateway.Methods {
			methods = append(methods, gin.H{"name": method, "type": method})
		}
	}
	common.ApiSuccess(c, gin.H{
		"enable_online_topup": gateway != nil, "payment_compliance_confirmed": gateway != nil, "payment_compliance_terms_version": "v1",
		"pay_methods": methods, "min_topup": minimum, "amount_options": amounts, "prices_fen": prices, "discount": gin.H{}, "topup_link": "",
		"enable_stripe_topup": false, "enable_creem_topup": false, "enable_waffo_topup": false, "enable_waffo_pancake_topup": false,
		"enable_redemption": false, "waffo_pay_methods": nil, "creem_products": "[]", "stripe_min_topup": 0,
		"waffo_min_topup": 0, "waffo_pancake_min_topup": 0,
	})
}

// CompatRequestEpay 校验已授权桌面用户的充值请求，返回原易支付表单外壳，禁止客户端选择实付金额。
func CompatRequestEpay(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	gateway := service.LoadCompatEpay(c.Request.Context())
	if gateway == nil {
		c.JSON(http.StatusForbidden, gin.H{"error": "payment_unavailable"})
		return
	}
	var request struct {
		Amount int64  `json:"amount"`
		Method string `json:"payment_method"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	if err != nil || common.Unmarshal(body, &request) != nil || len(c.Request.Header.Values("Idempotency-Key")) > 1 {
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": "参数错误"})
		return
	}
	uid := c.GetInt("id")
	target, fields, err := gateway.Purchase(c.Request.Context(), uid, request.Amount, request.Method, c.GetHeader("Idempotency-Key"))
	if err != nil {
		message := "创建订单失败"
		switch {
		case errors.Is(err, model.ErrPointInput):
			message = "充值档位、支付方式或请求键无效"
		case errors.Is(err, model.ErrPointConflict):
			message = "同一请求键不可变更订单"
		default:
			common.SysError(fmt.Sprintf("desktop topup creation failed user=%d", uid))
		}
		c.JSON(http.StatusOK, gin.H{"message": "error", "data": message})
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": fields, "url": target})
}

// CompatTopUpStatus 从本人本地订单和真实入账凭据派生源站状态，不查询支付网关或触发补单。
func CompatTopUpStatus(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	uid := c.GetInt("id")
	order, paidAt, err := model.CompatWalletStatus(c.Request.Context(), uid, c.Param("tradeNo"))
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "order_not_found"})
		return
	}
	if err != nil {
		common.SysError(fmt.Sprintf("desktop topup status unavailable user=%d", uid))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	status := "pending"
	if paidAt != 0 {
		status = "success"
	}
	common.ApiSuccess(c, gin.H{
		"id": order.ID, "user_id": order.UserID, "trade_no": order.TradeNo, "amount": order.Amount, "money": json.Number(service.CompatYuan(order.MoneyFen)),
		"payment_method": order.Method, "payment_provider": "epay", "org_id": 0, "create_time": order.CreateTime.Unix(),
		"complete_time": paidAt, "status": status,
	})
}

// CompatEpayNotify 只接受单一来源的网关通知，验签、核单和账本事务全部成功后才确认到账。
func CompatEpayNotify(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	const limit = 16 << 10
	var values url.Values
	var err error
	switch {
	case c.Request.Method == http.MethodGet && len(c.Request.URL.RawQuery) <= limit:
		values, err = url.ParseQuery(c.Request.URL.RawQuery)
	case c.Request.Method == http.MethodPost && c.Request.URL.RawQuery == "" && c.ContentType() == "application/x-www-form-urlencoded":
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		err = c.Request.ParseForm()
		values = c.Request.PostForm
	default:
		c.String(http.StatusOK, "fail")
		return
	}
	if err == nil {
		err = service.ConfirmCompatEpay(c.Request.Context(), values)
	}
	if err != nil {
		if errors.Is(err, model.ErrPointConflict) || errors.Is(err, gorm.ErrRecordNotFound) {
			common.SysError("epay notification conflicts with order or receipt")
		} else if !errors.Is(err, model.ErrPointInput) {
			common.SysError("epay notification failed")
		}
		c.String(http.StatusOK, "fail")
		return
	}
	c.String(http.StatusOK, "success")
}
