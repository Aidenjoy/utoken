# 桌面端充值接入

仅用于 UToken 桌面授权用户的余额充值。所有新增接口要求 `Authorization: Bearer <desktop_token>`（授权换取的 `access_token`），不接受网页 Cookie、用户管理 API Token 或模型 sk-key。无须 `New-Api-User`。用户 ID 从桌面会话解析，传入 `user_id` 无效。

## 新增接口

| 方法 | 路径 | 请求 |
| --- | --- | --- |
| GET | `/api/desktop-auth/topup/info` | 无 |
| POST | `/api/desktop-auth/pay` | JSON：`amount` int64，`payment_method` string |
| GET | `/api/desktop-auth/topup/{trade_no}` | 路径订单号 |
| GET | `/api/desktop-auth/topup` | `p` 页码（从 1 开始）、`page_size`（1–100）、可选 `keyword` |

以上接口均校验当前用户的企业钱包充值权限；权限查询异常返回 500。企业管理员仍遵循原有企业钱包策略，下单的 `org_id` 快照决定到账目标。配置和记录复用网页端原响应；配置中其他渠道的启用标志不代表本次开放了相应桌面下单接口。

### 配置

响应为 `{"success":true,"message":"","data":{...}}`。关键字段示例（这里只列出接入所需字段，实际保留 GetTopUpInfo 全部字段）：

```json
{"success":true,"message":"","data":{"enable_online_topup":true,"payment_compliance_confirmed":true,"pay_methods":[{"name":"支付宝","type":"alipay"}],"min_topup":1,"amount_options":[10,50,100],"discount":{}}}
```

金额沿用站点配额展示配置，USD/CNY 时 `amount` 为展示金额整数；TOKENS 时为 token 数量，最低量相应换算。实际应付金额由原有分组倍率、Price、档位折扣计算，以返回的 `data.money` 为准，不要在云大师自行换算或签名。

### 易支付下单

```json
{"amount":10,"payment_method":"alipay"}
```

成功 HTTP 200（示例签名不可用于付款）：

```json
{
  "message":"success",
  "url":"https://mock-pay.invalid/submit.php",
  "data":{
    "pid":"mock-merchant",
    "type":"alipay",
    "out_trade_no":"USR1NOexample123",
    "notify_url":"https://utoken.example/api/user/epay/notify",
    "return_url":"https://utoken.example/console/log",
    "name":"充值10元",
    "money":"20.00",
    "device":"pc",
    "sign_type":"MD5",
    "sign":"MOCK_SIGNATURE"
  }
}
```

`data.out_trade_no` 是商户订单号。云大师保存它，将 `data` 原样通过表单提交到 `url` 拉起收银台，或按网关规范构造查询参数；不得更改金额、签名或回调地址。不要仅凭浏览器跳转判断支付成功，应轮询本地订单状态。不要对下单 POST 自动重试：沿用原有行为，每次成功请求创建新订单；本次保留的是回调/到账幂等，并未增加客户端请求幂等键。

### 订单状态

```json
{"success":true,"message":"","data":{"id":1,"user_id":1,"amount":10,"money":20,"trade_no":"USR1NOexample123","payment_method":"alipay","payment_provider":"epay","org_id":0,"create_time":1796170000,"complete_time":0,"status":"pending"}}
```

这是本地订单状态，不触发网关查询或补单。`pending` 等待支付，`success` 已到账，其他状态原样沿用业务定义。订单状态查询可读取本人的既有充值订单，不只限本次创建的易支付订单。他人和不存在订单均返回 404。

### 充值记录

```json
{"success":true,"message":"","data":{"page":1,"page_size":10,"total":1,"items":[{"id":1,"user_id":1,"amount":10,"money":20,"trade_no":"USR1NOexample123","payment_method":"alipay","payment_provider":"epay","org_id":0,"create_time":1796170000,"complete_time":1796170010,"status":"success"}]}}
```

列表沿用 `GetUserTopUps`，涵盖本人的所有渠道充值，keyword 也始终限定当前用户。

## 错误与响应判断

| HTTP | 响应/错误码 | 含义 |
| --- | --- | --- |
| 401 | `{"error":"invalid_token"}` | 缺失、错误、过期、已撤销桌面 Token，或账号禁用 |
| 403 | `{"error":"payment_forbidden"}` | 企业钱包策略不允许充值 |
| 403 | `{"error":"payment_unavailable"}` | 易支付未配置、合规确认未完成或无支付方式 |
| 404 | `{"error":"order_not_found"}` | 订单不存在或不属于当前用户 |
| 500 | `{"error":"server_error"}` | 桌面鉴权、权限或状态查询数据库异常 |
| 200 | `{"message":"error","data":"参数错误"}` | 下单请求格式或类型错误 |
| 200 | `{"message":"error","data":"充值数量不能小于 N"}` | 低于原有最低数量 |
| 200 | `{"message":"error","data":"充值金额过低"}` | 原计价结果低于 0.01 |
| 200 | `{"message":"error","data":"支付方式不存在"}` | 支付类型未配置 |
| 200 | `message=error`，data 为错误文案 | 原有分组查询、企业钱包守卫、支付配置、网关参数生成或订单写入失败 |
| 200 | `{"success":false,"message":"..."}` | 复用配置/记录接口的业务错误响应 |
| 429 | 现有限流器响应 | 请求过快，沿用站点现有响应 |

下单成功检查 `message === "success"`；配置、记录、状态成功检查 `success === true`，不可只检查 HTTP 200。所有桌面支付响应设置 `Cache-Control: no-store`。

## Apifox 测试用例

导入同目录 `desktop-payment-openapi.json`，创建隔离本地测试环境，将 bearer token 设为本地生成的桌面凭证。以下用例应在临时数据库、虚构商户密钥和 `https://mock-pay.invalid` 网关配置下运行。禁止导入生产密钥或打开真实网关提交付款。Apifox 的静态 Mock 只用于前端响应联调，不能证明真实到账。

| 用例 | 操作 | 预期 |
| --- | --- | --- |
| 配置 | 正常 Token 请求配置 | 200，success=true，包含支付选项 |
| 无凭证/错误类型 | 不带 Token、Cookie-only、sk-key | 401 invalid_token |
| 已撤销/过期/禁用 | 对应本地测试凭证访问 | 401 invalid_token |
| 权限限制 | 禁用个人钱包的企业普通成员/子账号请求 | 403 payment_forbidden |
| 渠道不可用 | 测试环境清空密钥或合规确认 | 下单 403 payment_unavailable |
| 正常下单 | amount=10，已配置 alipay | message=success；保存 data.out_trade_no；url 为 mock-pay.invalid；sign 非空 |
| 低额/非法类型 | amount=0 或字符串/坏 JSON | message=error；无订单新增 |
| 未知方式 | payment_method=unknown | message=error；无订单新增 |
| 注入用户 ID | 加 user_id=其他用户 | 创建订单仍属于 Bearer 用户 |
| 状态 | 用本人订单号查询 | pending，到账后 success |
| 越权 | 用户 B 查询用户 A 的订单号 | 404，与不存在订单一致 |
| 分页/搜索 | p=1&page_size=10；keyword=本人/他人订单号 | 仅本人订单；他人订单不出现 |
| 错误回调签名 | 本地虚构回调，sign 错误 | 原回调 fail，余额不变 |
| Mock 成功回调 | 用虚构密钥签名 TRADE_SUCCESS，通过原回调入口发送 | success，状态 success，钱包增加一次 |
| 重复回调 | 再次发送同一合法 Mock 回调 | success，钱包不重复增加 |

真实处理器的 Mock 回归由 `controller/desktop_payment_test.go` 执行（进程内 HTTP，无网络访问）。Apifox 可按上述用例执行手工验收，但本次环境没有 Apifox 工具或连接，未声称已在 Apifox 内执行。

## 影响与验证

只新增桌面充值适配与路由、测试和文档，不修改 RequestEpay、GetUserTopUps、网页鉴权、支付回调、会员订阅、钱包/渠道计费和套餐扣减实现。无数据库迁移或历史数据修改；测试仅对临时 SQLite 建表。原有签名、金额校验、订单落库、回调锁单和事务幂等结算保持原样。真实网关与 MySQL/PostgreSQL 实例未做联调。

### 本次回归结果

- 改动前：`go test ./controller ./model ./service -run 'Test.*(TopUp|Topup|Epay|Payment|Wallet|Subscription|Desktop)' -count=1`，三个包全部通过。
- 改动后：`GOCACHE=/tmp/utoken-go-cache go test ./controller ./model ./service -run 'Test.*(TopUp|Topup|Epay|Payment|Wallet|Subscription|Desktop|PayMoney|Discount)' -count=1`，三个包全部通过。包含新 Mock HTTP 用例、桌面授权/用量、充值折扣、支付渠道守卫、企业/个人钱包结算幂等及订阅回归。
- 额外全包测试：model 全部通过；controller 的既有 Ark 协议测试、service 的既有 Webhook 测试因沙箱禁止绑定 localhost 端口而中断，因此不标记全包通过。未修改这些无关测试。
- Mock 使用临时 SQLite、虚构易支付凭证、`.invalid` 网关域名，通过进程内 HTTP 处理器完成验签与到账测试，没有真实支付、外部网关请求或生产数据操作。
- `git diff --check` 通过。Apifox 未实际执行，交付导入文件及测试用例用于接入方验收。
- 路由包编译验证：`GOCACHE=/tmp/utoken-go-cache go test ./router -run '^$'` 通过（只编译，无测试运行）。
