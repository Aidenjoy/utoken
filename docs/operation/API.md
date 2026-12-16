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
- POST checkin 推荐使用 `{"ID":"活动ID"}`。服务端按优先级从高到低、同级按活动 ID 从小到大推进。同类奖励只有双方都允许叠加时才能叠加。所点活动必须新增有效进度或奖励资格，否则本次签到整体回滚并返回失败。旧客户端空请求或 `{}` 保留统一签到行为。POST join 使用 {"ID":"活动ID","request_key":"业务请求号"}，仅参与指定福利和限时福利。POST claim 使用 {"ID":"资格ID"}。返回资格或进度，limited 表示未获得奖励。自动奖励异步入账，必须检查奖励状态和 /api/points。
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
| benefits | 按优先级返回本人可见规则和 Runtime、Reason、Today、Calendar、Streak、Progress、Last。总开关或分类关闭时移除对应卡片，单活动关闭保留状态。budget 为预算不足，limit 为次数或个人上限，checked 为今日已签到，exclusive 为当前可见的同类签到互斥，ineligible 为不符合资格，expired 为奖励过期。Last 是当前周期最后一次参与对应资格，其他资格见历史 |
| ledger | Rows、Total。action 可选 grant、debit、refund、expire。batches=1 仅发放，包含该批剩余。Name 按原活动快照取，人工调整无活动名 |
| participations | Rows、Total。本人参与及奖励历史，含原名、进度、资格 ID、状态、金额及两个截止时间。历史可领取项沿用既有 claim 接口 |

后两项 page 从 1 开始，每页 20 条，from 和 until 为 Unix 秒，左闭右开，0 不限制。日期范围以客户端本地午夜换算。未新增写接口，指定签到目标也会校验全部命中活动的互斥规则，专题与福利列表使用同一提交接口。领取检查原资格归属、状态、名单、截止时间及积分过期时间。运营开关不追溯取消已有资格。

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
| /api/operation/shop/ | GET | settings、products、versions、orders、members、grants、refunds、notices | 运营及以上 |
| /api/operation/shop/finance | GET | 财务汇总 | 管理员及超级管理员 |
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

## 第七阶段增量

- [桌面授权协议](CLIENT_AUTH.md) 包含申请、网页确认、换票、短会话、撤销、个人信息、余额、会员及授权管理。客户端没有运营角色。
- [画布工作流协议与示例](CANVAS_INTEGRATION.md) 包含 `/api/canvas` 的目录、报价、确认、历史、取消及受保护音频。旧 `/api/billing` 不提供画布下单。
- [价格与核账](MODEL_PRICING.md) 和 [活动条件](CANVAS_ACTIVITIES.md) 沿用原有管理 API、版本和鉴权，新增参数随当前策略与价格版本返回。

## 第八阶段 · 8A 现状与实施计划

基于 yunb-creative-operation f59ee4606，保留原 72 项。首页复用 /director/drama，工作区 SidebarInset 挂共享内容位，福利中心区分会员标签，campaign 独立鉴权。原素材依赖个人归属与对象存储，新增受控运营图片。现有通知以交互提示为主。复用 ActivityList、Benefits、SettleReward 和运营角色、审计，投放与积分资格分开。

- 数据与兼容性　计划共享配置、内容、快照、图片、事件，分群定义与名单、消息任务和收件箱独立迁移。开关默认关闭。
- 接口与页面　计划 /api/operation/{content,segments,messages}、/api/{reach,messages}，接入 /operation、/messages、/campaign/:slug 及八个业务页面。
- 验证与限制　静态核对原路由、素材、工作台、活动生命周期与历史测试文档。旧 claim 未拦截暂停，8C 补充。未运行服务。
- 续做　8B 内容审批与频控，8C 专题，8D 分群，8E 持久消息，8F 统计与控制台，8G 隔离回归和差异检查。禁止触碰真实连接与独立画布仓。

## 第八阶段 · 8B 内容与频控

model/reach*.go、controller/reach.go、router/reach.go 和 features/reach 共同实现可版本化投放、图片校验、置顶已读、互斥与跨刷新限频。详见 CONTENT_MANAGEMENT.md。

- 数据与兼容性　新增 reach_config、reach_content_info、reach_content_snapshot、reach_image_info、reach_event_record。独立迁移，发布和审计同事务。
- 接口与页面　/api/operation/content 及 lifecycle、policy、image；/api/reach、image/:digest 和 open、close、read。工作区共享 top/bottom。
- 验证与限制　model 编译通过。控制台联调、完整浏览器和并发验证归入 8G，审批未强制不同管理员。
- 续做　8C 复用福利接口，明确暂停与旧资格语义。

## 第八阶段 · 8C 动态专题与真实资格

features/reach/Campaign.tsx、routes/_authenticated/campaign.$slug.tsx、creative/pages.json、model/reach_delivery.go 与 activity_reward.go 联动。布局组件只发起正式活动请求，专题命中不等于活动命中，旧资格保留原时限。

- 数据与兼容性　不增加表。专题与内容共用快照。Benefit 新增 Remaining，读最新 ActivityView。
- 接口与页面　/campaign/:slug，GET /api/reach/campaign/:slug；复用 /api/operation/user/{checkin,join,claim} 和会员商品接口。
- 验证与限制　静态核查资格、个人进度、余额与暂停事务；主动领取在活动 paused 期间拒绝，恢复后按原资格重新校验。专题暂停只撤展示。待 8G 验证。
- 续做　8D 发布分群、快照和名单复用，8F 集成编辑器和预览。

## 第八阶段 · 8D 分群与活动复用

model/segment*.go、operation_query.go、rewards.go、controller 与 router/segment.go、features/operation/Segments.tsx 提供组合条件、预览、审批与动态或固定名单。活动通过管理员导出 ID 白名单复用，独立复核活动规则。

- 数据与兼容性　新增 user_segment_info、user_segment_snapshot、user_segment_rel。固定名单首发冻结；暂停不会变为全量。
- 接口与页面　GET /api/operation/segments，POST /preview、/create、/edit、/submit、/publish、/reject、/pause、/resume、/archive、/users。
- 验证与限制　内存 SQLite 驱动验证重复迁移、余额到期、创作去重、会员与模型、活动预算、动态和固定、权限及停用账号。客户端授权不等于可信安装。
- 续做　8E 消息与偏好复用分群；8G 运行 tests/segment-browser.mjs。

## 第八阶段 · 8E 站内消息与恢复

model/notification*.go、service、controller、router/notification.go、features/notifications 和 routes/_authenticated/messages.tsx 已接线。模板、手动和定时任务、后台事实扫描独立运行，不侵入主交易。

- 数据与兼容性　新增 notification_config、notification_preference_config、notification_task、notification_record；任务断点与去重投递同事务。
- 接口与页面　/api/messages 的 list、unread、read、read-all、preference；/api/operation/messages 的 settings、templates、tasks、deliveries、save、submit、publish、reject、pause、archive、retry。
- 验证与限制　SQLite 隔离驱动覆盖 17 类自动模板配置、13 条事实投递、重扫、退订与越权拒绝。未接邮件和推送。
- 续做　8F 汇总控制台与统计，8G 验证批次、定时与重启。

## 第八阶段 · 8F 控制台与效果统计

features/operation/index.tsx、ReachAnalytics.tsx、model/reach_analytics.go 接入十个菜单和真实统计。入口复用 app-header、authenticated-layout 与原福利中心，使用中英词条。

- 数据与兼容性　复用 reach_event_record 及版本快照，关联现有参与记录、积分流水、有效成功任务及已履约订单，不新增资产表。
- 接口与页面　GET /api/operation/content/analytics，按 from、to、page、position、activity、segment 查询。口径详见 OPERATION_ANALYTICS.md。
- 验证与限制　首次全仓 Go、竞态、前端构建及类型检查通过，oxlint 3 条模板字符串提示已修复。测试订单不计真实付费。
- 续做　8G 先跑 3–7 历史套件和第八阶段新脚本，再核查差异、敏感信息和临时目录。

## 第八阶段 · 8G 隔离验证与交付

operation_http_test.go 与 tests/operation-browser.mjs 接入 tests/{reach,reach-ui,segment,notification}-browser.mjs。第 3–8 阶段分别用全新 SQLite 运行浏览器首次与重启流程，保留本地两阶段工作区。

- 数据与兼容性　复核 12 张新增表、35 份内容快照、消息无重复、3 条完成审计与唯一 17 分到账。SQLite integrity_check 返回 ok。未执行 MySQL、PostgreSQL 或生产迁移。
- 接口与页面　匿名内容、分群、统计和消息接口返回 401；普通用户读管理端及运营发布返回 403。有效曝光、专题联动、暂停领奖、抢占、去重、退订和跨用户已读验证通过。
- 验证与限制　Go 全仓及竞态各 11 包通过，48 个增量 TS/TSX 文件 Lint 无输出，类型检查及生产构建通过。git diff --check 通过，敏感匹配仅为第七阶段文档占位符。详见 TEST_REPORT.md。
- 续做　第八阶段停止。等待第九阶段指令；保持开关关闭、未暂存且不提交，不自动进行跨仓适配。

### 第八阶段接口速查

接口沿用登录 Cookie 和本地账户，管理端拒绝普通用户。写入要求同源、`Content-Type: application/json` 和 `X-Operation: 1`。普通错误也需检查 `success`，越权看 HTTP 401/403。雪花 ID 用十进制字符串，未关联使用 `"0"`。编辑、审核必须提交当前 Revision，RequestID 为唯一请求号，Reason 为非空操作原因。内容与分群另要求 Confirm=true，图片只需 RequestID 和 Image。角色 5 可以管理草稿和送审，10/100 负责审批和上下架，策略与必要站内公告的发布只允许 100。内容的维护、故障展示与站内信的必要系统公告独立。

| 根路径 | GET | POST |
|---|---|---|
| `/api/operation/content` | 根、`/analytics` | `/create /edit /copy /submit /publish /reject /pause /resume /archive /policy /image` |
| `/api/reach` | 根、`/campaign/:slug /image/:digest` | `/open /view /click /close /read` |
| `/api/operation/segments` | 根，支持 `?published=1` | `/preview /create /edit /submit /publish /reject /pause /resume /archive /users` |
| `/api/operation/messages` | `/settings /tasks /templates /deliveries` | `/settings /save /submit /publish /reject /pause /archive /retry` |
| `/api/messages` | `/list /unread` | `/read /read-all /preference` |

- 内容管理 GET 返回策略版本 Revision、Policy、Rows。Policy 含 Enabled、Banner、Popup、Notice、Service、Campaign、Analytics 和 WindowHours。草稿提交 Kind、Slug 和 Spec，完整字段见 `model/reach.go` 与 `features/reach/types.ts`。审核类提交 ID 与 Revision。复制另给新 Slug。上传 Image 为 PNG/JPEG 的 data URL，返回受保护的站内路径。
- GET `/api/reach?page=rewards&visit=<随机导航号>` 返回 Rows。专题以同一 visit 参数获取单条记录。弹窗列表不提供正文，触发时 POST open 传 Page、Visit、Trigger，无匹配时 data 为空。后续动作传 ID、Revision、Page、Visit、Ticket。行为接口不接受客户端提交的参与、转化或奖励。匿名访问受保护图片被拒绝，未命中引用内容时返回 404。
- 专题命中时可附带 Benefit 和当前 Remaining。没有 Benefit 仅展示静态部分。签到、主动参与、领取继续走原 user 接口，活动处于 paused 时 claim 拒绝，原有领取期限不延长。仅暂停专题不会暂停活动。
- 统计查询参数与归因见 [统计口径](OPERATION_ANALYTICS.md)。分群规则和名单接口见 [用户分群](USER_SEGMENTATION.md)，消息参数、分页和自动事件见 [站内消息](NOTIFICATION.md)。

## 第九阶段 · 9A 源码与方案

核实 yunb-creative-operation f59ee4606 暂存区空，保留第七、第八阶段全部 120 项。已梳理画布 CanvasRun/Node、消费订单与导演生成记录、素材 TOS 私有归属、用户角色、会员、活动引擎、投放与站内信。方案见 COMMUNITY.md。

- 数据与兼容性　作品、媒体、创作者资料、治理、模板版本和参赛结果独立。历史创作不回填。所有新总开关关闭，默认人工先审。
- 接口与页面　计划 /community、/templates、/contests，复用 /operation、/rewards 与第八阶段站内跳转。
- 验证与限制　静态核对。旧工作台透传、素材库源文件、缺少真实媒体的订单不能作为发布依据。外部 yunCanvas 未操作。
- 续做　9B 独立作品快照，9C 互动和治理，9D 安全模板，9E 竞赛，9F 奖励与后台，9G 隔离验证。

## 第九阶段 · 9B 作品广场与创作者资料

model/community*.go、service/community.go、controller/community.go、router/community.go 接入本人成功结果、私有草稿、确认公开、撤回删除、分页广场和独立资料。前端 features/community 正在联调。

- 数据与兼容性　新增 community_config、creator_profile_info、community_work_info、community_media_info，不回填。原图和封面分开保存。
- 接口与页面　/community，GET /api/community/{config,sources,source,works,work,creator,cover/:id,media/:id,avatar/:id}，POST profile/save/submit/withdraw/delete。
- 验证与限制　Go 五包空测试编译通过。仅支持可验证的导演记录、结算订单与安全媒体，未验收浏览器。
- 续做　接入治理、屏蔽、消息并验证跨用户访问。

## 第九阶段 · 9C 互动与内容治理

model/community_write.go、community_query.go、notification*.go 和 features/community 实现审批、双向屏蔽、关系唯一键、评论回复、工单、站内提醒和超管策略。

- 数据与兼容性　community_rel、community_comment_info、community_case_record、community_log，管理操作并写 operation_audit_log。
- 接口与页面　/api/community/{like,follow,savepoint,block,comment,remove,report,appeal}；/api/operation/community/{policy,work,comment,creator,resolve,config,works,comments,cases,creators,stats}。
- 验证与限制　Go 全仓和竞态首轮通过。隔离 HTTP 已验证越权拒绝、两用户审核、首次各 9 分。浏览器发布入口出现 500 边界页面，跟踪中。
- 续做　继续核对模板市场和浏览器，消息需发布 community 自动模板。

## 第九阶段 · 9D 免费模板与会员限制

model/market*.go、service/market.go、controller/market.go、router/market.go 和 features/market 已实现可信来源、版本审核、独立副本、报价执行、有效使用核实。

- 数据与兼容性　market_template_info、market_template_snapshot、market_favorite_rel、market_project_info、market_execution_record、market_usage_record。复用画布订单。
- 接口与页面　/templates；GET /api/market、sources、projects；POST save/submit/withdraw/archive/favorite/copy/update/quote/run；/api/operation/market 下 approve/reject/hide/restore/quality/access。
- 验证与限制　隔离 Chrome 通过模板清理、会员限制、改价、复制、执行结算、版本与有效使用。移动端发布时间格式错误已修复，稿件审核、下架恢复、点赞评论、申诉入口及屏蔽回归中，类型检查、增量 Lint 与构建复跑通过。
- 续做　核对比赛与重启。未修改独立 yunCanvas，不支持任意第三方工作流导入。

## 第九阶段 · 9E 比赛与排行榜

model/contest*.go、controller/contest.go、router/contest.go、features/contest、tests/contest-browser.mjs 和 CREATIVE_CONTEST.md 落地投稿、投票、加权评审、锁榜和发奖重试。

- 数据与兼容性　contest_info、contest_snapshot、contest_entry_record、contest_vote_record、contest_score_record、contest_result_snapshot、contest_prize_record。
- 接口与页面　/contests；GET /api/contests[/:id] 和 /api/operation/contests[/:id]；用户 POST enter/vote/score；运营 POST create/edit/submit/reject/publish/pause/resume/cancel/settle/award。
- 验证与限制　隔离 Chrome 验证跨用户投稿拒绝、同票并发、重复评分拒绝、两件作品 9920/5200、预算降至 30 待发、恢复 37 后只发一次且沿用原 5 天规则，重启后记录一致。
- 续做　补原活动时间复核及联动规则复核，执行旧阶段回归。

## 第九阶段 · 9F 创作者激励和推广联动

model/activity_creator.go、activity*.go、controller/operation.go 和 features/operation 复用已有活动、风控、奖励与账本。十类创作者规则以审核、荣誉、有效模板使用与比赛为依据。累计目标按多条可叠加规则配置。未到账资格支持管理员撤销，已到账按原人工调账审批和审计处理。

- 数据与兼容性　复用活动版本、进度、奖励、审计及积分表，没有独立积分账户。
- 接口与页面　/operation 增加九个社区菜单。现有运营投放和消息目标支持 /community?work=w<ID>、/templates?template=t<ID>、/contests?contest=c<ID>。
- 验证与限制　浏览器验证两笔首次作品各 9 分、比赛 37 分、社区统计累计实发 55 分及站内提醒。未逐项验证十类奖励。
- 续做　按用户指令暂停后续开发；续做时复核比赛原活动有效期和多作品参赛资格。

## 第九阶段 · 9G 暂停交付检查点

暂停时已将第七至九阶段现状保存为本地提交 `d86af5b5a`。用户随后指定自行处理远程提交。起点 f59ee4606，保留前两阶段所有 120 个改动路径。此处记录暂停时的验证范围。

- 数据与兼容性　本轮新增社区 8 表、模板 6 表、比赛 7 表。只使用隔离 SQLite，未执行真实 MySQL/PostgreSQL 迁移。
- 接口与页面　operation_http_test.go、tests/{operation,community,social,market,contest}-browser.mjs，使用回环模拟服务。
- 验证与限制　Go 全仓和 race 首轮通过，前端类型、增量 Lint、生产构建通过。第 3–9 阶段浏览器套件均退出 0，覆盖账户、旧创作、积分、会员、画布、触达、社区、模板和比赛，重启验证通过。未跑独立 yunCanvas、真实模型、真实支付或邮件。
- 续做　暂停点尚未完成最终安全复核、全部修改后的全套重跑、Apifox 复核与正式验收。恢复时先核对分支和未提交状态，不进入第十阶段。

## 第九阶段路由与权限索引

以下均基于 `/api`。用户身份来自登录会话，未登录不能读取。管理路由另经 `OperationAuth`。写请求使用同源 JSON 及 `X-Operation: 1`，幂等请求复用同一个 `RequestID`。雪花编号使用十进制字符串，修订号跟随最近读到的版本。读取和写入失败时检查 HTTP 状态及响应中的 `success`。

| 路由前缀 | GET | POST |
| --- | --- | --- |
| `/community` | `config, sources, source, creator, works, work, leaders, blocks, comments, cases` 和 `{avatar,cover,media}/:id` | `profile, save, submit, withdraw, delete, comment, remove, like, savepoint, follow, block, report, appeal` |
| `/operation/community` | `config, works, creators, comments, cases, stats` 及独立的 `{avatar,cover,media}/:id` | 管理员及以上 `work, comment, creator, resolve`，超管 `policy` |
| `/market` | 根路径、`sources, projects` | `save, submit, withdraw, archive, favorite, copy, update, quote, run` |
| `/operation/market` | 根路径 | 管理员及以上 `approve, reject, hide, restore, quality, access` |
| `/contests` | 根路径、`:id` | `enter, vote, score` |
| `/operation/contests` | 根路径、`:id` | 运营及以上 `create, edit, submit`，管理员及以上 `reject, publish, pause, resume, cancel, settle, award` |

- 管理读取允许运营及以上。社区治理写入要有 `Confirm=true` 和 `Reason`，修改创作者状态带 `PreviousRestricted`、`PreviousHonor` 防止旧表单覆盖。删除、撤回及提交公开内容需显式确认。作品失效关联可传 `RemoveTemplate=true` 清除。媒体访问失败可返回 404。
- 模板复制的请求号与原模板及目标版本绑定。副本修改、报价、运行不传原作者凭证。执行前重查模板版本、作者可见性、会员及模型权限。参见 [模板市场](TEMPLATE_MARKET.md)。
- `Rule.WithdrawOnJudgeBlock` 是仅适用于指定评委的可选布尔值，缺省关闭。比赛发布后不可更改。开关启用时，作者主动屏蔽触发同事务退赛条件，普通结果不公开评委身份或审计编号。参见 [比赛说明](CREATIVE_CONTEST.md)。
- 继续使用 `/operation` 下的原活动、消息及推广编辑器。详情链接固定为 `/community?work=w<ID>`、`/templates?template=t<ID>`、`/contests?contest=c<ID>`。可跳转不代表具备读取、参赛或领奖资格。

## 第九阶段 · 9G 收口完成 · 2026-12-15

从 `d86af5b5a` 继续，替代上面的暂停状态。`controller/community.go`、`router/community.go`、`model/{community*,market*,contest*,activity_creator,activity_reward}.go`、前端 `features/{community,contest}`、导航和语言文件及 `tests/{community,social,market,contest}-browser.mjs` 已完成权限、幂等、旧版凭证、模板、比赛和奖励复核。

- 数据与兼容性　第九阶段共 21 张表。暂停后仅增量增加可空的 `contest_entry_record.withdrawal_log_id`，原行保持空值。规则开关沿用审批 JSON，默认关闭。未新建积分或用户体系。
- 接口与页面　审核预览分离至 `/api/operation/community/{avatar,cover,media}/:id`。新增创作者状态原值校验、明确移除模板关联，以及指定评委赛的可选 `WithdrawOnJudgeBlock` 退赛条款。公示、投稿与屏蔽确认同步更新。
- 验证与限制　Go 全仓和 race、前端类型、76 份 TS/TSX 增量 Lint 和构建、第三至第九阶段隔离浏览器首轮及重启通过。Apifox 一项 200、八项 401。SQLite 升级前后 21 张表原列数据一致。见 [测试报告](TEST_REPORT.md)。未做真实模型、邮件、支付、外部画布及 MySQL/PostgreSQL 验证。
- 续做　已停回环服务并清理本轮临时文件。`yunb-creative-operation` 上保留 47 个未暂存文件，未新增提交、推送、合并或部署。后续先核对当前 HEAD 与本地差异，保留此次未提交修改。等待第十阶段指令。

## 第十阶段 · 10A 基线核对

核实四段提交和 47 项差异，见 FEATURE_MATRIX.md。审查 router、model、controller、service、web/default 与历史资料。

- 数据与兼容性　沿用现有表与配置 JSON。
- 接口与页面　复用 /operation 和活动、计费、投放路由。
- 验证与限制　静态核对，跨库验证待完成。
- 续做　10B 补只读聚合，保留分群、缺评及兼容性复核。

## 第十阶段 · 10B 数据中心

新增 model/insights.go、operation/Insights.tsx、路由、控制器、菜单和中英文词条。详见 OPERATION_DASHBOARD.md。

- 数据与兼容性　只读业务表，无迁移。
- 接口与页面　GET /api/operation/admin/insights，用户、创作、活动及社区四组报表。
- 验证与限制　静态核对字段与角色；三种外部隔离库原版 HTTP 空库通过，新增报表待联测。
- 续做　10C 扩展经营、账本、采购预算。

## 第十阶段 · 10C 经营与成本

model/insights_finance.go、billing.go、consume.go 及 Billing、Insights 页面补充交易、资产、冻结核对和预算。

- 数据与兼容性　原 Policy JSON 新增零值关闭的月度、业务、非会员及预警字段。
- 接口与页面　insights 支持 sales/points/audit/costs/health，复用原超管计费策略写入。
- 验证与限制　Go 编译与 MySQL 8 model 通过（15.139 秒）。报表口径见 COST_MANAGEMENT.md，未联调真实账单。
- 续做　10D 查询计划、跨库并发与历史缺口。

## 第十阶段 · 10D 并发与可靠性

新增三处经查询计划验证的索引和报表并行限制。活动接入分群，比赛最低评分数采用赛前规则。详见 PERFORMANCE_REPORT.md。

- 数据与兼容性　users(created_at)、activity_event_record(kind,occurred_at)、consume_order_info(freeze_id)，无历史数据重写。
- 接口与页面　ActivityRule.SegmentID、分群 ActivitySafe、ContestRule.MinReviews，沿用原审批接口。
- 验证与限制　双进程 8 节点结算、36 条站内消息、4 库社区得分和重启通过。登录首次持久化前整库不可用仍有丢失窗口。
- 续做　10E 安全复核及残余风险分类。

## 第十阶段 · 10E 权限与安全

按账户、账务、模型、社区、营销和支付边界复核，见 SECURITY_REPORT.md。校正促销叠加的会员减免口径，补充创作者已发积分与到期续费。

- 数据与兼容性　复用冻结时价目与付款期记录，不写旧单。
- 接口与页面　数据中心私有响应，分区权限及时间边界验证。
- 验证与限制　四库复查通过。17 处扫描信号均为示例、夹具或文案。真实渠道和历史存储权限仍是门禁。
- 续做　10F 备份恢复、部署及功能开关。

## 第十阶段 · 10F 迁移、部署及回滚

更新 DEPLOYMENT.md，新增 ROLLBACK.md，DATABASE.md 附四库基线至当前及二启实测。

- 数据与兼容性　3 索引，无新业务表。禁止旧二进制忽略新增 JSON 策略继续发奖和消费。
- 接口与页面　手动构建、单实例迁移、健康检查、分批放行。
- 验证与限制　四库升级复跑、SQLite 中断恢复及两份完整备份还原、MySQL 8 逻辑备份还原通过。未接生产或真实媒体。
- 续做　10G 汇总测试、开关、角色验收和剩余风险。

## 第十阶段接口契约

GET `/api/operation/admin/insights?section=creation&business=canvas`。沿用登录态和 OperationAuth。普通用户与运营越权访问返回 403；无效参数返回原有失败信封。成功响应 data 为表数组，每表 Title、Columns、Rows，单元格均为字符串。空值使用横线。数据不含请求正文、凭证、设备令牌或原始失败信息。

|section|角色|有效筛选|
|---|---|---|
|audience、community|运营及以上|from、to|
|creation|运营及以上|from、to、model、business，管理员可加 user|
|activity|运营及以上|from、to、activity|
|sales|管理员及以上|from、to|
|points|管理员及以上|from、to、user、activity。activity 非零时仅返回发放来源|
|costs|管理员及以上|from、to、model、business、user|
|health|管理员及以上|当前快照|
|audit|管理员及以上|page 从 1 开始，每页 100，可按 user 精确查|

沿用原写入权限、版本冲突和审计。活动规则 SegmentID 为十进制字符串，省略或 0 不附加分群。已发布分群列表返回 ActivitySafe；带分群的活动需同时满足原门槛。仅允许固定名单或不依赖活动资格和参与情况的动态规则。暂停、归档或失效时拒绝资格，不能回退全量。投放条件不自动赋予参与资格。比赛规则 MinReviews 为 0 到指定评委数的整数，0 沿用全员，未指定时管理员至少一份，纯投票无评分门槛。平均分仍按实际有效评分数。

原 `POST /api/operation/billing/policy` 的 Policy 新增 MonthlyCost、DirectorCost、CanvasCost、WorkbenchCost（分）、NonMemberPoints（积分）、CallsPerMinute（笔）、FailurePercent（0–100）、WarnOnly（布尔）。沿用 Revision、Reason、RequestID、Confirm，不新增外部回调。

## 第十阶段 · 10G 统一交付

见 FINAL_DELIVERY.md、FEATURE_MATRIX.md、ACCEPTANCE_GUIDE.md 及六册角色用例。开发停止，本地改动待验收。

- 数据与兼容性　四库升级及二启、两引擎备份恢复有证据。无生产写入。
- 接口与页面　数据中心与既有活动、分群、比赛、计费页完成本仓接入。
- 验证与限制　Go 全仓及竞态、MySQL 实库多进程、四库浏览器、前端检查通过。限制详见 KNOWN_ISSUES.md。
- 续做　等待统一人工验收与 Git 指令，不自动发布。
