# 本站积分余额、消费入口与充值

## 余额与账单

- Web 本人通过 `GET /api/points` 查询可用与冻结积分，`GET /api/points/history` 查询历史。画布积分批次与消费明细使用 `GET /api/canvas/points` 和 `GET /api/canvas/points/details`。不同来源的抵扣范围见[运营手册](../../operation/ADMIN_GUIDE.md)。
- `POST /api/desktop-auth/token` 换码成功后，`points`、`frozen_points` 与 `access_token` 同级。积分读取失败时均为 `null`，不影响已完成的换码。数值 0 表示余额为零。
- `GET /api/desktop-auth/balance` 接受本站 Cookie 或有效的本站登录 Bearer，只返回本人积分。查询失败返回 HTTP 500。可用积分已扣除冻结、清算到期批次。`wallet_balance` 和 `wallet_quota` 都是同一可用积分数，不应相加。
- `GET /wallet` 跳转至 `/rewards`，携带 `show_history=true` 或 `1` 时进入积分账本。兼容授权派生的 Cookie 默认进入账本。`GET /usage-logs` 跳转至 `/rewards?tab=orders`。

余额响应示例

```json
{
  "success": true,
  "message": "",
  "data": {
    "user_id": 42,
    "points": 120,
    "frozen_points": 10,
    "wallet_balance": 120,
    "wallet_quota": 120,
    "quota_display_type": "TOKENS",
    "subscriptions": []
  }
}
```

## 兼容充值接口

以下前三个入口只接受本站签发的登录 Bearer。网页 Cookie 和模型 Key 均无充值权限。充值发放至普通积分钱包，不会生成画布积分包。

| 请求 | 行为 |
| --- | --- |
| `GET /api/desktop-auth/topup/info` | 读取当前可用渠道与档位。`prices_fen` 的键为积分数量，值为人民币分。 |
| `POST /api/desktop-auth/pay` | JSON 只传积分数量 `amount`、支付方式 `payment_method`。成功返回 `message=success`、表单 `data` 及提交地址 `url`。金额、用户和通知地址由服务端决定。 |
| `GET /api/desktop-auth/topup/:tradeNo` | 只读本人订单，`money` 为人民币元，状态为 `pending` 或 `success`。他人订单或未知单号返回 404，不触发补单。 |
| `GET`、`POST /api/user/epay/notify` | 仅供网关通知，核验签名、付款状态、商户、订单、方式和实付金额，入账事务成功后才返回 `success`。 |

- `model/compat_wallet.go` 与 `model/main.go` 增量创建两张只追加表，复用 PointAudit 雪花 ID 和标准审计字段。原表不变。多实例沿用每实例不同 `POINT_NODE_ID` 的要求。
  - `point_topup_record` 存 user_id、request_key 摘要、trade_no、merchant、method、amount、money_fen。用户和请求键联合唯一，商户单号全局唯一。
  - `point_topup_receipt_record` 存 order_id、merchant、provider_trade_no、paid_fen、point_record_id。每个订单、每笔商户网关流水和每条充值积分记录只能绑定一张凭据。
- 客户可提供最长 128 字节的 `Idempotency-Key`，同一用户复用同键时禁止变更订单。原协议无此头，同用户同档位、同商户、同金额和渠道按自然分钟复用订单，跨分钟重试无法推断是否同一次意图。确认到账始终以商户单及网关流水去重。多次独立购买请使用不同的稳定请求键。
- 仅合并同进程内并发且验签成功的同一笔付款事实。跨进程依赖订单行锁、数据库唯一约束和账本幂等。付款凭据与既有 `PointLedger` 的 `grant`（批次来源 `topup`，无到期日）同事务提交，失败返回 `fail` 供网关重试。账本内部成功日志可能先于外层事务提交，准确对账应核查凭据和积分记录。路由访问日志已移除查询串，网关侧也应避免记录完整签名。

## 充值配置和切换

首次保存前读取服务进程配置。超管在 Web 运营工作台的「系统管理 → 易支付配置」保存后，以数据库内加密配置为准。签名密钥留空保留旧值，更换商户或网关必须重新输入。

| 变量 | 要求 |
| --- | --- |
| POINTS_EPAY_ENABLED、POINTS_EPAY_COMPLIANCE | 仅在已完成合规确认后设为 `true` 和 `v1`。缺省关闭。 |
| POINTS_EPAY_PID、POINTS_EPAY_KEY | 商户号和由密钥管理系统注入的网关签名密钥，至少 16 字节。不得在仓库记录密钥。 |
| POINTS_EPAY_ADDRESS、POINTS_EPAY_PUBLIC_URL | 分别为易支付 HTTPS 服务根地址和本站 HTTPS 根地址。回调地址应能从公网访问。 |
| POINTS_EPAY_METHODS | 易支付已启用的渠道代码，英文逗号分隔。 |
| POINTS_EPAY_PRICES | JSON 对象，键为积分数量、值为人民币分，均为正整数。只接受已配置档位，不推算任何汇率或折扣。 |

- 未配置时下单返回 403 `payment_unavailable`，充值信息给出关闭状态。网关通知同时需要有效开关、合规和商户凭据。已有订单按原快照核验，切换密钥或回滚前先撤下档位，保留原商户、开关及回调地址，待旧单核对完成再关闭。若数据库回滚，必须同时保全充值记录、凭据与积分账本，不得只恢复其中一组。
