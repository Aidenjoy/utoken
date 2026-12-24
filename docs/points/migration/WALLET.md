# 桌面余额、消费入口与充值

## 桌面登录与刷新

- `POST /api/desktop-auth/token` 换码成功后，以下字段和 `user`、`access_token` 同级。先完成换码，再独立查询积分和原站余额，任一查询失败都不影响签发。
- `GET /api/desktop-auth/balance` 使用 `Authorization: Bearer <access_token>` 刷新，在 `data` 读取同名字段。无需传用户 ID 或模型密钥。本站积分查询失败仍返回 HTTP 500。

| 字段 | 含义 |
| --- | --- |
| `points` | 本站可用积分，已清算到期批次，不含冻结。换码时查询失败为 `null`。 |
| `frozen_points` | 本站冻结积分。换码时查询失败为 `null`。 |
| `utoken_balance` | 原站钱包的实时展示值。数字 `0` 表示确实为零，`null` 表示不适用或查询不可用。 |
| `utoken_quota_display_type` | 仅原站余额可用时返回，取值为 `USD`、`CNY`、`TOKENS` 或 `CUSTOM`，无需再次换算。 |

已授权本人原站通用 Key 的桌面会话及其派生 Cookie 可查原站钱包。独立本地账号、普通网页 Cookie 和旧授权仅查本站积分。原站账号如使用旧授权，需重新登录并授权。两种余额分开使用，不相加。刷新接口保留旧版 `wallet_balance`、`wallet_quota` 的积分含义，`quota_display_type` 固定为 `TOKENS`。

原站账号刷新示例

```json
{
  "success": true,
  "message": "",
  "data": {
    "user_id": 42,
    "points": 120,
    "frozen_points": 10,
    "utoken_balance": 36.5,
    "utoken_quota_display_type": "CNY",
    "wallet_balance": 120,
    "wallet_quota": 120,
    "quota_display_type": "TOKENS",
    "subscriptions": []
  }
}
```

### 两站配置

先发布原站 `yunb` 的只读接口 `GET /api/creative/balance`，再发布创作站 `yunb-creative-points`。两站服务端使用相同的独立环境变量 `UTOKEN_BALANCE_SECRET`，至少 32 字节，可用 `openssl rand -hex 32` 生成。不要复用会话或加密密钥，不得将该值下发给客户端。两站时钟偏差需在 30 秒内。

创作站使用本人 `PLAVO Creative` 通用 Key 和服务端签名查询。原站按 Key 确定归属，创作站再核对返回的原站用户编号。查询不读取订阅，不保存原站登录 Cookie。未配置、超时（1.5 秒）、限流、身份不符或原站响应异常时，`utoken_balance` 返回 `null`，不以积分或上次查询结果代替。

## 迁移时的接口对照

以 `yunb@2bad3fb80` 对照 `yunb-creative-points@c5686e5b0`。已完成六个指定入口和配套网关通知的服务端接入及模块隔离验证。

| 请求 | 分类 | 来源与差异 | 处理方式 |
| --- | --- | --- | --- |
| GET /api/desktop-auth/balance | B、E | router/api-router.go → middleware.DesktopBalanceAuth → controller.DesktopBalance。原站按用户 quota、订阅和展示汇率折算。 | Cookie 或有效桌面凭证解析本地用户，复用 model.ApplyPoints 清算到期积分。wallet_balance、wallet_quota 均映射可用积分，quota_display_type 用 TOKENS，无订阅返回空数组。 |
| GET /wallet | B | web/default/src/routes/_authenticated/wallet/index.tsx 是认证页面，接受 show_history。 | 服务端 302 到现有 /rewards，受限桌面 Cookie 或 show_history=true 时跳到 /rewards?tab=ledger。 |
| GET /usage-logs | B | web/default/src/routes/_authenticated/usage-logs/index.tsx 是页面入口，另有未要求迁移的 /api/desktop/usage-logs。 | 302 到 /rewards?tab=orders，复用本人消费订单及退回记录。 |
| GET /api/desktop-auth/topup/info | C、E | controller.DesktopPaymentAuth → GetTopUpInfo。原站依赖企业钱包、合规、分组及多渠道配置。 | 仅桌面 Bearer，保留客户端响应字段。仅显式配置的易支付渠道可用。 |
| POST /api/desktop-auth/pay | C、E | DesktopPaymentAuth → CriticalRateLimit → 匿名请求体限制 → DesktopRequestEpay → RequestEpay。源请求 amount、payment_method，返回 message、data、url。 | 桌面 Bearer 下单，使用服务端档位、金额和支付渠道，订单保存不可变快照。 |
| GET /api/desktop-auth/topup/:tradeNo | C、E | DesktopPaymentAuth → DesktopTopUpStatus 按用户和订单号读取本地 TopUp，其他用户与不存在均 404。 | 查本人本地订单和已入账凭据，查询不触发支付或补单。 |
| GET、POST /api/user/epay/notify | 付款必要依赖 | 原站 EpayNotify 使用 go-epay v0.0.4，验签后在事务之前回成功，未校验实付金额，记录完整签名参数。 | 只接收支付网关通知，核实签名、状态、商户、订单、方式与实付分，一笔事务内写支付凭据和已有积分账本，再返回 success。 |

创作站只通过签名接口读取原站个人钱包展示值，不代理原站订阅、商城、企业钱包或充值。禁止使用旧 quota 写入或为未配置的充值自行定价。桌面凭据由统一中间件校验，支付无需登录 Cookie、缓存或轮询网关。支付数据与原站 top_ups 分开，不自动迁移历史订单。

## 模块交付与边界

- `router/compat.go` 挂载六个指定入口及易支付必需的同一通知地址。个人余额接受 Cookie 或有效桌面 Bearer。充值信息、下单和查单只接受桌面 Bearer。支付通知单独校验网关签名，不使用用户会话。页面入口是站内定向跳转，目标站现有登录与用户接口负责权限。
- `controller/compat_wallet.go` 复用 `common.ApiSuccess` 和原站特有的下单响应。本站积分由 `model.ApplyPoints(balance)` 返回，原站钱包通过 `common.ReadUtokenBalance` 单独查询。订单状态由支付凭据派生为 `pending` 或 `success`。本地订单查询不依赖网关、原站和 Redis。顶层页面对应现有积分明细与消耗订单，未复制原站商城、订阅页面或中转站调用日志。
- `service/compat_wallet.go` 按原站 `go-epay v0.0.4` 的 `submit.php` 表单和 MD5 签名协议处理，只生成支付材料，不主动发起外部请求。服务端显式配置价格，`amount` 表示本地积分数量，`money` 对外为人民币元，`prices_fen` 是附加的档位分值表。拒绝未知档位、重复回调参数、错签名、非成功状态、错商户、渠道或金额。不接受客户端自报的金额、用户归属或通知地址。
- `model/compat_wallet.go` 与 `model/main.go` 增量创建两张只追加表，复用 PointAudit 雪花 ID 和标准审计字段。原表不变。多实例沿用每实例不同 `POINT_NODE_ID` 的要求。
  - `point_topup_record` 存 user_id、request_key 摘要、trade_no、merchant、method、amount、money_fen。用户和请求键联合唯一，商户单号全局唯一。
  - `point_topup_receipt_record` 存 order_id、merchant、provider_trade_no、paid_fen、point_record_id。每个订单、每笔商户网关流水和每条充值积分记录只能绑定一张凭据。
- 客户可提供最长 128 字节的 `Idempotency-Key`，同一用户复用同键时禁止变更订单。原协议无此头，同用户同档位、同商户、同金额和渠道按自然分钟复用订单，跨分钟重试无法推断是否同一次意图。确认到账始终以商户单及网关流水去重。多次独立购买请使用不同的稳定请求键。
- 仅合并同进程内并发且验签成功的同一笔付款事实。跨进程依赖订单行锁、数据库唯一约束和账本幂等。付款凭据与既有 `PointLedger` 的 `grant`（批次来源 `topup`，无到期日）同事务提交，失败返回 `fail` 供网关重试。账本内部成功日志可能先于外层事务提交，准确对账应核查凭据和积分记录。路由访问日志已移除查询串，网关侧也应避免记录完整签名。

## 充值配置和切换

在受信任的服务进程环境显式配置。这里没有设置任何真实商户或变更现有环境。

| 变量 | 要求 |
| --- | --- |
| POINTS_EPAY_ENABLED、POINTS_EPAY_COMPLIANCE | 仅在已完成合规确认后设为 `true` 和 `v1`。缺省关闭。 |
| POINTS_EPAY_PID、POINTS_EPAY_KEY | 商户号和由密钥管理系统注入的网关签名密钥，至少 16 字节。不得在仓库记录密钥。 |
| POINTS_EPAY_ADDRESS、POINTS_EPAY_PUBLIC_URL | 分别为易支付 HTTPS 服务根地址和本站 HTTPS 根地址。后者部署时对应 `https://canvas.uyaogui.com`。不可使用原业务域名。 |
| POINTS_EPAY_METHODS | 易支付已启用的渠道代码，英文逗号分隔。 |
| POINTS_EPAY_PRICES | JSON 对象，键为积分数量、值为人民币分，均为正整数。只接受已配置档位，不推算任何汇率或折扣。 |

- 未配置时下单返回 403 `payment_unavailable`，充值信息给出关闭状态。网关通知同时需要有效开关、合规和商户凭据。已有订单按原快照核验，切换密钥或回滚前先撤下档位，保留原商户、开关及回调地址，待旧单核对完成再关闭。若数据库回滚，必须同时保全充值记录、凭据与积分账本，不得只恢复其中一组。
- 本站充值仅增加个人积分，未迁移旧站企业钱包策略、订阅、旧订单或余额。涉及原站企业成员时须先确认可独立使用本地个人钱包及充值资格，未确认前保持关闭。实际支付商户通知字段及网关联调仍需独立授权。本次没有替换生产域名或开放真实付款。

## 隔离验证记录

2026-12-17 在目标工作树离线构建临时验证程序，使用 Gin、httptest、两名本地测试用户、独立 SQLite 文件和随机模拟密钥，未启动主服务。第一轮验证由测试夹具注入本地身份。最终一轮按真实桌面中间件与受限 Cookie 重新挂载同组处理器并重跑以下场景，全部通过。完整主路由验证另见总报告。

- 通过两个不同原站 ID 的本地绑定、导入临时桌面凭证、创建受限 Cookie、Cookie 查余额、Cookie 或匿名访问充值被拒绝、凭证过期后 Bearer 和 Cookie 同时失效。
- 通过三种页面跳转、本人余额、默认关闭、按档位定价、表单签名、错误支付方式和越界数量拒绝、同键改参拒绝、跨用户查单 404。
- 通过同一请求键 8 并发仅一张订单。首次压测时 SQLite 同单 8 个通知有 6 个需要重试，入账始终一笔。合并已验签的相同付款后，最终 8 路 GET 通知全部确认，重复 POST 仍仅一个凭据、一笔发放。
- 通过错误签名、重复字段、商户错误、实付金额不符、超过两位小数、渠道不符及非付款成功状态拒绝。同一网关流水不能支付另一订单。
- 通过注入凭据写入失败后核对余额和记录全部回滚。重开数据库后重放不重复到账，调整当前价格后历史待付订单按原价确认。
- 模块独立验收采用 SQLite。另在 MySQL 8.0.46 通过主路由重测 8 路同键下单、8 路混合 GET 与 POST 回调、金额与签名校验、跨用户拒绝及一次入账。未验证真实外部支付、历史数据迁移、真实客户端、跨进程数据库并发及 PostgreSQL 实库。
