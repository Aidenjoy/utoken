# 积分 HTTP 接口

沿用本地 session Cookie 和 success、message、data 响应。用户 ID 均为本地 users.id。旧登录、退出、注册和 self 不增加积分字段。

| 方法与路径 | 权限 | 说明 |
|---|---|---|
| GET /api/points | 登录 | 本人余额，首次访问自动建账 |
| GET /api/points/history | 登录 | 本人汇总流水 |
| GET /api/operation/points/:user | 运营、管理员、超管 | 指定用户余额 |
| GET /api/operation/points/:user/history | 同上 | 指定用户汇总流水 |
| POST /api/operation/points/:user/grant | 管理员、超管 | 发放 |
| POST /api/operation/points/:user/debit | 管理员、超管 | 基础扣减，未接模型调用 |
| POST /api/operation/points/:user/refund | 管理员、超管 | 按扣减单一次退回 |

请求为 application/json，示例依次为发放、扣减、退回。退回使用扣减响应中的 entry.id。

```json
{"request_key":"grant_01","amount":"100","expires_at":0}
```
```json
{"request_key":"debit_01","amount":"30"}
```
```json
{"request_key":"refund_01","debit_record_id":"390815835893006337"}
```

- request_key 在目标用户内跨动作唯一，1 至 64 位小写字母、数字、下划线或短横线。重试保持同键同参，返回原始 entry 和当前 balance。异参冲突、余额不足、重复退回、无效参数均返回 HTTP 200 且 success=false。未登录 401，禁用或权限不足 403，积分存储故障 503。
- amount 为正整数十进制字符串。expires_at 仅发放支持，省略或 0 为永久，否则必须为未来 Unix 秒。先扣最近到期批次，同期按 ID 升序，永久最后。整单原路退回，过期部分不恢复，全部过期时实际退回 0。无部分退回。
- data.balance 为当前余额。写入返回 data.entry，历史返回 data.history，空历史时该字段省略。每条包含 id、action、delta、balance、expires_at、create_time。雪花 ID、积分值均为十进制字符串。history 按 ID 降序每页最多 50 条，下一页传 ?before=末条ID。

## 二期补充（优先于一期示例）
所有运营 POST 必须携带同源的 Session、Content-Type application/json、X-Operation: 1。拒绝跨站浏览器写入，不开放额外 CORS。管理命令用 RequestID（1 至 60 位字母数字、下划线或短横线）、Reason，活动编辑和状态操作带 ID（字符串）、Revision（整数）。管理端重复请求号将回滚，冲突先重新读取。人工调账保留一期字段，但必须再提供 reason 和 confirm=true，例如 {"request_key":"give_01","amount":"20","reason":"客服核实补发","confirm":true}。完全相同的调账重试复用原键。旧调用方必须升级。业务响应继续使用 success/message/data。

### /api/operation/user
- GET activities 或 tasks 返回本人范围内的展示活动及任务规则，?activity=活动ID 查询单项。查看 Runtime 判断实际可用性，未开始和已结束的活动可能仍展示。
- GET progress 和 rewards 返回本人历次任务进度与资格，支持 activity、status、page。GET checkin 返回每项展示签到的 Today 和 Streak（当前周期进度）。
- POST checkin 使用 {}，仅推动当天未记过的签到。POST join 使用 {"ID":"活动ID","request_key":"业务请求号"}，仅参与指定福利和限时福利。POST claim 使用 {"ID":"资格ID"}。返回资格或进度，limited 表示未获得奖励。自动奖励异步入账，必须检查奖励状态和 /api/points。
- 不提供前端任意事件上报接口，不接受客户端用户身份。

### /api/operation/admin
| 权限 | GET 资源 | POST 动作 |
|---|---|---|
| 运营及以上 | overview、settings、activities、tasks、users、versions、progress、rewards、batches、records、account | create、copy、edit、submit、propose |
| 管理员及以上 | events、risk、sweeps | publish、accept、decline、reject、pause、resume、end、archive、enable、disable、approve、cancel、retry、event、risk |
| 仅超管 | audit | settings、role |

- create 传 Code、Rule，copy 传来源 ID、Revision、新 Code。edit 与 propose 传完整 Rule。活动详情 Rule.Data 为规则，Proposal.Data 为待审变更。审批申请用 accept 或 decline。版本不符提示刷新。任务管理与活动共用同一组写操作。
- settings 和 risk 传当前 Revision 与 Settings，读取响应取 Settings.Data；risk 仅允许改 UserRate、IPRate、Blacklist。role 传 UserID、Role。approve/cancel/retry 传资格 ID，event 传失败事件 ID。
- 分页列表以 page 从 1 开始、固定 50 行，返回 Rows、Total。users 支持 q 或 user，account 必填 user，records、batches 可按 user 查询，versions 可按 activity，progress 和 rewards 可按 user、activity、status，events 可按 status。活动列表使用客户端筛选分页。
- 字段定义与约束见 model/activity.go 中 ActivityRule、OperationSettings。示例为用户验收场景，无预置奖励。
```json
{"Code":"daily_demo","RequestID":"example_001","Reason":"验收","Rule":{"Name":"每日签到","Category":"login","Kind":"checkin","Audience":"all","Zone":"Asia/Shanghai","Period":"daily","Target":1,"Amount":20,"Expiry":"days","Days":7,"Budget":1000,"Mode":"auto","Visible":true,"Repeat":true,"Enabled":false}}
```

## 三期本人查询

新增以下 GET，前缀均为 /api/operation/user/，需要原登录 Cookie。本组本人查询对非零且不等于会话 ID 的 user 返回 403，其他身份参数不参与查询。金额累计值和雪花 ID 均按十进制字符串传递，活动奖励金额在安全整数范围内。

| 路径 | 返回和约束 |
|---|---|
| wallet | Balance、Today、Granted、Consumed、Expired、Refunded、Soon、Next、Claims、Open。今日按系统业务时区，Soon 为未来七日剩余积分，Next 为最近到期 Unix 秒，0 无到期批次 |
| benefits | 按优先级返回本人可见规则和 Runtime、Reason、Today、Calendar、Streak、Progress、Last。总开关或分类关闭时移除对应卡片，单活动关闭保留状态。budget 为预算不足，limit 为次数或个人上限，checked 为今日已签到，ineligible 为不符合资格，expired 为奖励过期。Last 是当前周期最后一次参与对应资格，其他资格见历史 |
| ledger | Rows、Total。action 可选 grant、debit、refund、expire。batches=1 仅发放，包含该批剩余。Name 按原活动快照取，人工调整无活动名 |
| participations | Rows、Total。本人参与及奖励历史，含原名、进度、资格 ID、状态、金额及两个截止时间。历史可领取项沿用既有 claim 接口 |

后两项 page 从 1 开始，每页 20 条，from 和 until 为 Unix 秒，左闭右开，0 不限制。日期范围以客户端本地午夜换算。未新增写接口，签到仍按所有符合条件的活动同时处理。领取检查原资格归属、状态、名单、截止时间及积分过期时间。运营开关不追溯取消已有资格。

## 四期模型积分接口

沿用 Session、本地用户、同源写保护和 X-Operation 头。响应检查 success、message、data。雪花 ID 传十进制字符串。订单每页 30 个，page 从 1 起，支持 id、task、user、service、model、status、upstream、business、mode、from、until，时间为 Unix 秒左闭右开。个人查询强制本人范围。

|前缀|权限|GET|POST|
|---|---|---|---|
|/api/billing|登录用户|catalog、orders|quote、submit、cancel|
|/api/operation/billing|运营及以上|services、prices、orders、costs|无|
|/api/operation/billing|管理员及以上|同上|price、preview、refund、settle、query|
|/api/operation/billing|超管额外能力|settings|service、policy、verify、cost|

先读 catalog.Offers，quote 传 Code、Quantity、Prompt、RequestID。确认后原样附 Quote 提交 submit，返回 ID 和 Status。重复请求请保持全部字段相同。cancel 传 ID、RequestID、Confirm、Reason。管理核账另需 Evidence，cost 另传 Actual（分）。preview 传 Price 与 Quantity，verify 传服务快照 ID 与 Confirm。配置写入传 Revision、RequestID、Reason、Confirm 及对应 Service、Policy 或 Price，密钥仅在写服务时通过顶层 Key 传入。原 /api/operation/user/wallet 增加 Frozen 字符串。

## 五期接口

沿用 Session 和 X-Operation 写保护。ID 为十进制字符串。列表 page 从 1 开始，每页 50 条，activity 指定活动，status 过滤关系、单码或任务，管理端 user 过滤好友、兑换用户或收件人。未登录 401，普通访问管理端 403。

|前缀|角色|GET|POST|
|---|---|---|---|
|/api/operation/user|本人|growth、invites、redeemed|bind、check、redeem|
|/api/operation/admin|运营以上|growth、invites、vouchers、redeemed、deliveries|沿用原活动编辑、版本、审批和开关|
|/api/operation/admin/growth|管理员以上|无|issue、block、allow、preview、queue、retry|

bind 传 Code。check 传 Code 与 RequestID，redeem 原样附预检的 Revision。管理写入用 ID、Revision、Confirm、Reason、RequestID。issue 附 Count、Prefix，只返回一次码列表。block、allow 用单码 ID。preview 传活动 ID 与 Revision，返回 Users、Amount、Total、Budget、Snapshot。queue 附 Snapshot，retry 只处理该活动失败项。

/api/billing/catalog 新增 Offers.Business。工作台 quote、submit 增加 Business=workbench、Size、Images，Quantity 必须为 1，套图最后一项可为 order://本人同服务工作台订单号。命令参数及图片摘要参与校验，服务端按原定价计算。

## 第六阶段 · 独立账户和商城

所有新增账户路径、请求字段及验证条件详见 [账户接口表](ACCOUNT_AUTH.md#接口)。用户侧使用 /api/account，管理侧使用 /api/operation/accounts。旧 /api/user/login、/api/user/logout、/api/user/self 与原站身份绑定仍可用。登录后使用签名 Cookie 及可撤销令牌，旧会话升级后需要重新登录。

| 路由前缀 | 方法 | 后缀 | 权限 |
| --- | --- | --- | --- |
| /api/shop/ | GET | settings、products、orders、members、grants、refunds | 登录用户，个人范围 |
| /api/shop/ | POST | buy、pay、query、refund | 本人购买、发起、查单、申请全额退款 |
| /api/shop/ | POST | notify | 渠道签名。无渠道时 403，校验失败 400 |
| /api/operation/shop/ | GET | settings、products、versions、orders、members、grants、refunds、notices、finance | 运营及以上 |
| /api/operation/shop/ | POST | save | 运营仅草稿，管理员可编辑正式商品 |
| /api/operation/shop/ | POST | on、off、query、retry、approve、reject、grant、revoke | 管理员及以上 |
| /api/operation/shop/ | POST | policy | 超级管理员 |

- 统一 JSON 回执 success、data、message。未登录 401，越权或跨站请求 403，业务拒绝需检查 success。除 notify 外新增 POST 使用同源 JSON 和 X-Operation 值 1。商城写入包含 Confirm 为 true、Reason 及 1–60 位字母数字下划线或连字符 RequestID。雪花 ID 用十进制字符串，本地 UserID 用整数。个人写入忽略客户端传入的用户身份。
- GET settings 返回 Revision、Policy、Sandbox。policy 传 Revision 和完整 Policy，含 Visible、Recharge、Membership、Channel、Categories 及 Timeout 分钟。类别取 recharge、member。正式程序拒绝打开未接入的渠道或销售。
- 列表返回 Rows、Total。page 从 1 开始，每页 30。商品按 kind 筛选，versions 必填 product。订单支持 user、order、kind、product、amount 分、status。通知支持 order、status。退款、会员与发放支持 user、order、product、kind、status。个人 user 参数始终由本地会话覆盖。
- save 创建传 Code、Rule，编辑另传 ID 与 Revision。on、off 和 buy 传商品 ID 与 Revision。Rule 为完整配置对象，响应快照在 Rule.Data 或 Terms.Data。基础字段 Kind、Name、Description、Currency、Price、Points、Bonus、Scope、BonusScope、PointDays、BonusDays、Visible、First、Start、End、Stock、Limit、Sort、Users。会员另传 Level、Badge、Cycle、Days、Grant、Interval、Jobs、Rate、Models、Activities。
- pay、query、refund、approve、reject、retry、revoke 使用支付订单 ID。grant 传会员商品 ID、Revision 及 UserID。refund 留空金额时按存档全额，指定较小 Amount 时只登记人工审核。回执含 ID、ProductID、Revision、Amount、Status、Issue，按命令返回适用字段，详情以服务端记录为准。notify 只接受渠道 Signed，交易参数和校验见 [支付安全](PAYMENT_SECURITY.md)。
- finance 的 Sandbox 为布尔值，Orders、Received、Refunded、Net、Purchased、Bonus、Buyers、Active、Expired、Consumed、Estimated、Missing、Review、Unused 返回十进制字符串，Actual 为字符串或 null。统计口径见 [支付与对账](PAYMENT.md)。
- 原人工 grant 增加可选 scope，活动规则新增 PointScope、MemberOnly、Threshold。账本查询新增 Source、Scope、OrderID 和 refund_hold 类型。模型价格新增 MemberOnly，报价包含 Original、Rate、Points。旧客户端不传新增字段时保持通用范围和免费用户原价。
