package service

import (
	"context"
	"crypto/md5"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"golang.org/x/sync/singleflight"
)

var (
	epayNotifications singleflight.Group
	epayTransaction   = regexp.MustCompile("^[a-zA-Z0-9_-]{1,96}$")
	epayAmount        = regexp.MustCompile("^[0-9]{1,14}([.][0-9]{1,2})?$")
)

// CompatEpay 仅提供已配置的易支付档位。密钥、商户和 URL 不参与对外序列化。
type CompatEpay struct {
	merchant, key, address, publicURL, callbackURL string
	Methods                                        []string
	Amounts                                        []int64
	Prices                                         map[int64]int64
}

// LoadCompatEpay 站点配置优先。缺项、无效配置或读取失败时不下单。
func LoadCompatEpay(ctx context.Context) *CompatEpay {
	cfg, key, err := model.ReadEpay(ctx)
	if err != nil || !cfg.Enabled || !cfg.Valid(key) {
		return nil
	}
	if cfg.CallbackURL == "" {
		cfg.CallbackURL = cfg.PublicURL
	}
	g := &CompatEpay{merchant: cfg.Merchant, key: key, address: cfg.Address,
		publicURL: cfg.PublicURL, callbackURL: cfg.CallbackURL, Methods: cfg.Methods, Prices: cfg.Prices}
	for amount := range g.Prices {
		g.Amounts = append(g.Amounts, amount)
	}
	slices.Sort(g.Amounts)
	return g
}

// CompatYuan 将正整数分格式化为易支付的两位小数元字符串，不经过浮点数。
func CompatYuan(fen int64) string {
	digits := fmt.Sprintf("%03d", fen)
	return digits[:len(digits)-2] + "." + digits[len(digits)-2:]
}

// epaySign 沿用源站 go-epay v0.0.4 签名协议。MD5 仅用于此既有网关的报文兼容。
func epaySign(params map[string]string, key string) string {
	names := make([]string, 0, len(params))
	for name, value := range params {
		if value != "" && name != "sign" && name != "sign_type" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	pairs := make([]string, 0, len(names))
	for _, name := range names {
		pairs = append(pairs, name+"="+params[name])
	}
	return fmt.Sprintf("%x", md5.Sum([]byte(strings.Join(pairs, "&")+key)))
}

// Purchase 根据本地用户、受支持的积分档位和渠道生成可提交表单。用户请求不提供金额及通知地址。
func (g *CompatEpay) Purchase(ctx context.Context, uid int, amount int64, method, requestKey string) (string, map[string]string, error) {
	fen, ok := g.Prices[amount]
	if !ok || !slices.Contains(g.Methods, method) || len(requestKey) > 128 {
		return "", nil, model.ErrPointInput
	}
	// 步骤1：显式键按用户长期去重。原协议无键，相同用户同一分钟重试相同档位和支付方式时复用订单。
	identity := "client:" + requestKey
	if requestKey == "" {
		identity = fmt.Sprintf("legacy:%s:%s:%d:%d:%d", g.merchant, method, amount, fen, time.Now().Unix()/60)
	}
	suffix, err := common.GenerateRandomCharsKey(24)
	if err != nil {
		return "", nil, err
	}
	order, err := model.CreateCompatWalletOrder(ctx, model.CompatWalletOrder{
		UserID: uid, RequestKey: fmt.Sprintf("%x", sha256.Sum256([]byte(identity))), TradeNo: "USR" + suffix,
		Merchant: g.merchant, Method: method, Amount: amount, MoneyFen: fen,
	})
	if err != nil {
		return "", nil, err
	}
	// 步骤2：持久化成功后才返回支付材料。URL 仅取服务端配置，不信任请求 Host。
	fields := g.paymentFields(order.TradeNo, order.Method, fmt.Sprintf("充值%d积分", order.Amount), order.MoneyFen)
	return g.address + "/submit.php", fields, nil
}

// paymentFields 只接受已落库的订单快照。跳转、回调地址和签名均来自当前易支付配置。
func (g *CompatEpay) paymentFields(tradeNo, method, name string, fen int64) map[string]string {
	fields := map[string]string{
		"pid": g.merchant, "type": method, "out_trade_no": tradeNo, "name": name,
		"money": CompatYuan(fen), "device": "pc", "sign_type": "MD5",
		"notify_url": g.callbackURL + "/api/user/epay/notify", "return_url": g.publicURL + "/wallet?show_history=true",
	}
	fields["sign"] = epaySign(fields, g.key)
	return fields
}

// ConfirmCompatEpay 校验网关通知的唯一参数、签名、商户和交易状态，再按订单快照原子入账。
func ConfirmCompatEpay(ctx context.Context, values url.Values) error {
	cfg, key, err := model.ReadEpay(ctx)
	if err != nil {
		return err
	}
	pid := cfg.Merchant
	if !cfg.CanNotify(key) {
		return model.ErrPointInput
	}
	// 步骤1：验签前拒绝重复字段或二义性的签名原文，避免同名参数在不同层取值不一致。
	params := make(map[string]string, len(values))
	for name, list := range values {
		if len(list) != 1 || !model.ValidEpayMethod(name) || strings.ContainsAny(list[0], "&\r\n") {
			return model.ErrPointInput
		}
		params[name] = list[0]
	}
	if params["sign_type"] != "MD5" || subtle.ConstantTimeCompare([]byte(epaySign(params, key)), []byte(params["sign"])) != 1 ||
		params["pid"] != pid || params["trade_status"] != "TRADE_SUCCESS" || !model.ValidEpayMethod(params["type"]) ||
		!epayTransaction.MatchString(params["trade_no"]) || !epayTransaction.MatchString(params["out_trade_no"]) ||
		!epayAmount.MatchString(params["money"]) {
		return model.ErrPointInput
	}
	// 步骤2：只接受最多两位小数的人民币元，按十进制文本转分，拒绝舍入和截断。
	whole, fraction, _ := strings.Cut(params["money"], ".")
	paidFen, err := strconv.ParseInt(whole+(fraction + "00")[:2], 10, 64)
	if err != nil || paidFen <= 0 {
		return model.ErrPointInput
	}
	orderID, canvas := strings.CutPrefix(params["out_trade_no"], model.CanvasEpayTradePrefix)
	if canvas && params["currency"] != "" && params["currency"] != "CNY" {
		return model.ErrPointInput
	}
	// 步骤3：同一进程合并同时到达的相同付款事实，减少 SQLite 写冲突。跨进程仍靠事务和唯一键。
	id := strings.Join([]string{pid, params["out_trade_no"], params["type"], params["trade_no"], strconv.FormatInt(paidFen, 10)}, ":")
	_, err, _ = epayNotifications.Do(id, func() (any, error) {
		// 步骤4：按验签后的商户单号分流。画布只履约新订单，任何错误均不得回退到桌面充值。
		if canvas {
			if !model.CanvasMembershipReady() {
				return nil, model.ErrCanvasPayment
			}
			store := model.CanvasStore{Channel: canvasEpay{gateway: &CompatEpay{merchant: pid}}}
			return nil, store.ConfirmPayment(ctx, model.CanvasPaymentFact{
				OrderID: orderID, Merchant: pid, Method: params["type"], TradeNo: params["trade_no"],
				Currency: "CNY", PaidCents: paidFen, Success: true,
			})
		}
		return nil, model.CreditCompatWallet(ctx, params["out_trade_no"], pid, params["type"], params["trade_no"], paidFen)
	})
	return err
}
