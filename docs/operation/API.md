# 积分 HTTP 接口

沿用本地 session Cookie 和 success、message、data 响应。用户 ID 均为本地 users.id。登录和注册仅接受本站账号，provider 可省略或传 local。升级前的 Web 会话失效。登录、退出、注册和 self 不增加积分字段。

| 方法与路径 | 权限 | 说明 |
|---|---|---|
| GET /api/points | 登录 | 本人余额，首次访问自动建账 |
| GET /api/points/history | 登录 | 本人汇总流水 |
| GET /api/operation/points/:user | 运营、管理员、超管 | 指定用户余额 |
| GET /api/operation/points/:user/history | 同上 | 指定用户汇总流水 |
| POST /api/operation/points/:user/grant | 管理员、超管 | 发放人工积分，画布按免费单价扣费，默认最后使用 |
| POST /api/operation/points/:user/debit | 管理员、超管 | 扣减人工发放等原账本可扣批次，不扣注册、登录、会员和积分超市批次 |
| POST /api/operation/points/:user/refund | 管理员、超管 | 按扣减单一次退回 |

请求为 application/json，示例依次为发放、扣减、退回。退回使用扣减响应中的 entry.id。

```json
{"confirm":true,"request_key":"grant_01","amount":"100","expires_at":0}
```
```json
{"confirm":true,"request_key":"debit_01","amount":"30"}
```
```json
{"confirm":true,"request_key":"refund_01","debit_record_id":"390815835893006337"}
```

- request_key 在目标用户内跨动作唯一，1 至 64 位小写字母、数字、下划线或短横线。重试保持同键同参，返回原始 entry 和当前 balance。异参冲突、余额不足、重复退回、无效参数均返回 HTTP 200 且 success=false。未登录 401，禁用或权限不足 403，积分存储故障 503。
- amount 为正整数十进制字符串。expires_at 仅发放支持，省略或 0 为永久，否则必须为未来 Unix 秒。先扣最近到期批次，同期按 ID 升序，永久最后。整单原路退回，过期部分不恢复，全部过期时实际退回 0。无部分退回。
- data.balance 为当前余额。写入返回 data.entry，历史返回 data.history，空历史时该字段省略。每条包含 id、action、delta、balance、expires_at、create_time。雪花 ID、积分值均为十进制字符串。history 按 ID 降序每页最多 50 条，下一页传 ?before=末条ID。

## 二期补充（优先于一期示例）
运营写请求必须携带同源 Session、Content-Type application/json、X-Operation: 1。管理命令用 RequestID（1 至 60 位字母数字、下划线或短横线）。活动编辑和状态操作带 ID（字符串）、Revision（整数）。管理端重复请求号将回滚，冲突先重新读取。人工调账必须提供 confirm=true，同一次调账重试复用原 request_key。旧客户端仍可传 Reason（人工调账为 reason，最多 500 字节）。省略原因不影响权限、确认、版本及核账凭证校验。

### 画布积分调账

- 启用画布后，以上发放和扣减接口仅限具备积分余额管理权限的超管。请求须指定 `source` 为 `register`（注册礼）或 `login`（每日登录礼）。发放必须提供未来的 `expires_at`，扣减不传到期时间。两项操作均只针对该赠礼的测试额度。
- `GET /api/operation/canvas/accounts?with_sources=true&page=1&page_size=20` 在每条账户记录中返回 `test_grants.register`、`test_grants.login`，均为十进制整数字符串。它们是当前可扣数，已包含在 `test_balance.free` 中。批次与流水保留原 `point_source` 编码，余额管理界面将 `test` 显示为测试额度，将 `gift`、`user` 显示为正式额度。
- 扣减时以锁定后的有效批次为准，余额不足时返回 `success=false`，`message` 提示所选赠礼和实际可扣数。整笔回滚，不跨来源扣减。
- `GET /api/operation/canvas/accounts/:id/flows` 的 `action` 返回值和筛选项为 `grant`（发放）、`debit`（扣减）、`earned`（到账）、`spent`（消耗）、`expired`（已过期）。人工发放含测试注册礼、测试每日登录礼和已核验的历史人工批次。调账扣减为 `action=debit&source=adjustment`，生成消耗为 `action=spent&source=debit`。流水 CSV 使用相同分类。
- 积分流水可传 `batch_id` 精确查询当前用户同一批次的全部流水，可与用户名、操作类型、来源和时间范围组合筛选。按列表中的完整十进制批次号传值，省略时不限批次。流水 CSV 导出沿用该条件。

### 画布积分导出与配置记录

- 导出路径为 `/api/operation/canvas/exports/:kind`，类型为 `accounts`、`batches`、`flows` 或 `usage`。要求对应列表的读取权限，写请求沿用同源 JSON 和 `X-Operation: 1`。
- `POST` 创建异步 CSV 任务，查询参数沿用列表筛选，导出全部匹配记录。批次、流水须传 `account_id`。同一人同类型同时只允许一个未结束任务。
- `GET` 分页查询本人的同类任务。路径追加 `/:id/download` 后用 `GET` 下载完成后 24 小时内的文件，追加 `/:id/delete` 后用 `POST` 删除已结束任务。服务进程须能写入 `data/canvas-exports`，多实例需共享此目录。
- `GET /api/operation/canvas/benefits/audit` 查询赠送与客服记录。`GET /api/operation/canvas/products/audit` 用 `kind=pack` 查询积分超市商品，`kind=plan` 查询会员套餐。按对应配置读取权限返回成功变更，`page` 从 1 开始。失败及历史整组配置记录由超管在全局审计中查询。

### 审计

- 超管通过 `GET /api/operation/admin/audit` 分页查询，`q` 匹配操作人 ID、动作码、操作对象或请求号，`result` 可选 `success` 或 `failed`。按 ID 倒序，每页 50 条。
- 后台管理命令、积分调账、消费订单处理以及画布赠送、商品、模型计价的变更在同一业务事务内写入 `operation_audit_log`。审计失败回滚业务。记录包含操作人、角色、时间、对象、动作、结果、请求号、前后快照。账本重试不重复记账。画布配置首次保存以出厂配置为基线，客服联系方式只留指纹。
- 已登录用户在管理写入路由被拒绝或写入回滚时单独记录失败，不占用业务请求号。失败记录不复制请求正文或上游错误。发奖失败但已保存重试状态时，只记一次失败及其前后状态。失败日志存储不可用时写服务错误日志。查询、试算、连通性验证不作为修改记录。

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
- settings 和 risk 传当前 Revision 与 Settings，读取响应取 Settings.Data；risk 仅允许改 UserRate、IPRate、Blacklist。approve/cancel/retry 传资格 ID，event 传失败事件 ID。
- role 传 UserID 和单个整数 Role（1 普通用户、5 运营人员、10 管理员），替换原角色。不能修改超管或重复指定当前角色。Web 同时传 PreviousRole，原角色已变化时需刷新后重新确认。兼容未传 PreviousRole 的旧请求。用户管理不提供删除账号的接口。
- 分页列表以 page 从 1 开始、固定 50 行，返回 Rows、Total。users 支持 q 或 user，account 必填 user，records、batches 可按 user 查询，versions 可按 activity，progress 和 rewards 可按 user、activity、status，events 可按 status。活动列表使用客户端筛选分页。
- 字段定义与约束见 model/activity.go 中 ActivityRule、OperationSettings。示例为用户验收场景，无预置奖励。
```json
{"Code":"daily_demo","RequestID":"example_001","Rule":{"Name":"每日签到","Category":"login","Kind":"checkin","Audience":"all","Zone":"Asia/Shanghai","Period":"daily","Target":1,"Amount":20,"Expiry":"days","Days":7,"Budget":1000,"Mode":"auto","Visible":true,"Repeat":true,"Enabled":false}}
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
