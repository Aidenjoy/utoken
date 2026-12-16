> 当前进度见 [第八阶段交付总览](#第八阶段交付总览) 和 [隔离验证](TEST_REPORT.md)。前一阶段见 [第七阶段交付总览](#第七阶段交付总览--2026-12-15) 和 [画布接入矩阵](CANVAS_INTEGRATION.md)。下列早期记录按交付日期保留。

# 友画运营二期交付 · 2026-12-14

## 1–4 范围和状态

开发分支 `yunb-creative-operation`，基线 `yunb-creative` 的 `dac5488ad89029b1e04edbd3193d6c4d401c7175`。沿用一期未提交工作区。2A–2G 已执行，等待人工验收。

已实现永久账本测试、首次授权、同库规则版本、活动生命周期和开关、持久事件、任务进度、预算预留、自动/领取/审核发奖、异常重试、定时清算、风控、权限审计、用户与管理 API、运营控制台。每个活动共用一个任务，不支持多任务编排。未开发用户福利中心、独立账号、支付或模型积分扣费。未启用真实活动。

## 5–6 文件清单

以下按二期开始时的工作区划分。Git 仍将一期未提交的新文件显示为未跟踪。

**新增**
- cmd/operation-root/main.go
- controller/operation.go
- docs/operation/ACTIVITY_RULES.md
- docs/operation/ADMIN_GUIDE.md
- docs/operation/DELIVERY.md
- docs/operation/DEPLOYMENT.md
- docs/operation/EVENT_CONTRACT.md
- model/activity.go
- model/activity_engine.go
- model/activity_reward.go
- model/activity_test.go
- model/operation_audit.go
- model/operation_query.go
- model/point_ledger_test.go
- operation_http_test.go
- service/operation.go
- tests/operation-browser.mjs
- web/default/src/features/operation/Editor.tsx
- web/default/src/features/operation/Records.tsx
- web/default/src/features/operation/index.tsx
- web/default/src/features/operation/lib/api.ts
- web/default/src/features/operation/lib/schema.ts
- web/default/src/routes/_authenticated/operation.tsx

**修改**

- controller/user.go、controller/points.go、main.go、middleware/auth.go、router/creative_api.go
- model/point.go、model/point_ledger.go
- web/default/creative/pages.json、web/default/src/components/profile-dropdown.tsx、web/default/src/routeTree.gen.ts、web/default/src/i18n/locales/en.json、web/default/src/i18n/locales/zh.json
- docs/operation/ARCHITECTURE.md、DEVELOPMENT_PLAN.md、PROGRESS.md、DATABASE.md、API.md、TEST_REPORT.md

一期已有的 common/constants.go、common/utoken.go、service/creative_auth.go 仍在工作区。

## 7–8 数据和接口

新增 operation_config、activity_info、activity_snapshot、activity_event_record、activity_progress_record、activity_reward_record、operation_risk_record、operation_audit_log、operation_sweep_log。沿用一期积分四表。见 [数据库](DATABASE.md)。

[接口逐项清单和参数](API.md) 覆盖 /api/operation/user 下的活动、任务、进度、奖励、签到、参与和领取，以及 /api/operation/admin 下的概览、配置、版本、发布审批、奖项、事件、用户、权限、账务、风控、清算与审计。原人工调账 POST 增加同源保护、X-Operation 请求头、原因和确认字段，调用方需同步升级。

## 9–13 入口与操作

1. 使用原站账号登录友画，在头像菜单进入同源 /operation。验收地址为 http://127.0.0.1:38762/operation，仅临时测试服务运行时有效，现已停止。未部署线上地址。
2. 首位超管先正常登录。运维确认绑定双方 ID，在已迁移环境明确指定目标库，按 [授权说明](DEPLOYMENT.md) 执行 go run ./cmd/operation-root -local-user 23 -utoken-user 505，数字为示例。未向真实用户授权。
3. 超管在系统设置配置预算、时区、分类及总开关。活动管理新建每日签到，填名称、编码、日期、受众、每日目标 1、可重复、次数、奖励、有效期、预算、展示和原因。保存草稿后提交，管理员发布并开启。
4. 卡片可独立关闭、暂停和恢复。系统设置可关闭分类或全局。关闭阻止新资格，已预留资格仍可按原规则结算。编辑并确认生成新版本，不改历史到账。
5. 在积分管理核对本地用户和流水，选择发放、扣减或退回，填写数量或原扣减单 ID、原因并确认。失败重试保持原请求号。详见 [操作手册](ADMIN_GUIDE.md)。

## 14–16 类型和迁移

- 已接入新人见面礼、每日登录、每日签到、连续签到、限时福利、指定用户福利、老用户回归。
- 首次图片、首次视频、每日图片、每日视频、累计创作、指定模型体验仅覆盖导演持久化成功结果。穿搭、主图、设计等直接图片调用缺少可恢复的成功事实，未接奖励。邀请、会员、充值、作品等后续类型缺少相应业务闭环，未开放发布。见 [事件契约](EVENT_CONTRACT.md) 和 [规则](ACTIVITY_RULES.md)。
- 备份后先在副本演练。为各进程分配唯一 POINT_NODE_ID。启动时 InitPoints 后 InitOperations 建表，首次迁移冻结历史用户边界，先完成初始化再放流量。默认总开关关闭。回退保留数据和审计。

## 17–21 实测

[测试报告和复现方式](TEST_REPORT.md) 记录全量 Go 测试、六包竞态检测、前端类型检查、构建及增量 lint 均通过。隔离 MySQL 8 两个进程竞争一份预算仅一份资格。Chrome 首轮和同库重启复测均通过，含 20 分改 50 分、历史余额、开关、权限、预算、失败重试与审计。原登录、个人信息、素材与模型接口、模拟图片及异步视频链路通过。七个原页面验证加载。

## 22–24 风险、建议和交付边界

- 登录追加事件前遇到数据库故障可能漏记，日志可查，无自动补录。管理成功写入事务审计，未覆盖所有被拒请求。集中配置锁、预算聚合和导演轮询未做容量压测。
- 未验证 PostgreSQL、MySQL 5.7、真实原站和付费模型。模拟视频转存 404，验证了保留上游链接的回退，未覆盖真实媒体转存。未逐页执行所有创作流程。控制台本期补齐中英文，其他语言沿用回退。
- 建议人工验收后先补数据库矩阵、压测、媒体存储和漏记告警，再决定其他来源接入。未提交、推送、合并或部署。未操作生产数据库。停在二期。

# 友画运营三期交付 · 2026-12-15

## 1–4 工作区和入口

- 继续在 yunb-creative-operation、原始基线 dac5488ad89029b1e04edbd3193d6c4d401c7175 开发。前两期 44 个未提交文件与本期改动按用户最后指示合并为一次本地提交。无推送、合并分支、部署或生产库操作。
- 现有登录后访问 /rewards、/rewards?tab=ledger、/rewards?tab=history。管理入口仍是 /operation。未部署公网地址。
- 新增顶栏余额、活动及奖励提示、头像明细入口、资产卡、签到七日历、连续天数、活动与任务卡、规则详情、手动领取、个人参与历史、批次与可筛选分页流水。
- 支持新人见面礼、每日登录、回归、每日签到、连续签到、指定与限时福利。导演首次图/视频、每日图/视频、累计创作及指定模型任务仅限持久化成功结果。

## 5–6 联动与资产

实际管理页创建每日签到 20 分 7 天，修改后新用户得 50 分，历史不变。单活动关闭、展示、分类和总开关、预算、指定福利 12 分手动领取、奖励重试、过期清算与跨用户隔离通过。展示只控制可见性，已成立资格仍可按原版本结算。参考 [用户手册](USER_REWARDS_GUIDE.md) 和 [前端设计](FRONTEND_DESIGN.md)。

## 7 文件清单（相对二期结束时）

- 新增 model/rewards.go、docs/operation/{FRONTEND_DESIGN,USER_REWARDS_GUIDE}.md、web/default/src/routes/_authenticated/rewards.tsx、web/default/src/features/rewards/{Actions,Activities,Rules,Statement,WalletLink,index}.tsx 和该目录的 api.ts、use-participation.ts。
- 修改 service/operation.go、controller/operation.go、router/creative_api.go、model/{activity_engine,activity_test,operation_query}.go、operation_http_test.go、tests/operation-browser.mjs。
- 修改 web/default/creative/pages.json、web/default/src 下 components/layout/components/app-header.tsx、components/profile-dropdown.tsx、routeTree.gen.ts、i18n/locales/{en,zh}.json。
- 更新 docs/operation/{API,PROGRESS,TEST_REPORT,DELIVERY,EVENT_CONTRACT}.md。前两阶段清单见上文，完整提交可用 git show --stat HEAD 查询。

## 8–10 接口与创作边界

- 新增 GET /api/operation/user/ 下 wallet、benefits、ledger、participations。本人查询显式拒绝非本人 user 参数。复用原 checkin、join、claim，管理调账调用方已提供确认、原因和同源头。见 [API](API.md)。
- 本期无新增表、字段或迁移，首次从原始基线上线仍需一期四表和二期九表。原站额度、用户 ID 和模型调用协议未变。正式活动默认关闭。
- 同一登录事实失败时有限补写，未持久化且进程退出无法恢复。导演成功判断排除空白链接。直接图片工作台缺乏稳定幂等号，未开启奖励。见 [事件契约](EVENT_CONTRACT.md)。

## 11–15 验证、风险与建议

[测试报告](TEST_REPORT.md) 列出各场景与复现步骤。全仓 Go、六包竞态、前端类型、改动范围 Lint、生产构建、两轮 Chrome 通过。全量 Lint 有 44 个既有错误。旧创作页面仅覆盖加载和部分接口。未验证真实媒体存储和付费服务。活动卡仍有按活动查询预算的开销，需在扩量前压测。建议优先完成数据库矩阵、登录漏记告警和可靠创作凭据建设。活动积分暂不能抵扣模型费用。停在第三阶段，等待人工验收。

## 第四阶段交付与验收边界

1. 分支 yunb-creative-operation，基线 6dd97c3b5c765bd1b5c89702359da9cfd65db7cd，原始 dac5488ad。
2. 已实现平台专属凭证、动态定价、报价确认、冻结、持久任务、结算退款、人工核账、审计及成本统计。
3. 原站用户凭证和协议沿用，默认仍走原业务，由上游定价，积分不足不会切换付费方。未获取原站实时价格。
4. 已接入视频工厂项目列表独立文生图、文生视频，成功记录交给现有活动扫描。
5. 原工作台直出、分镜批量、图生视频、文本等仍走原轨，缺少逐项报价确认或可靠用量和恢复依据。当前价格仅适用 director，未提供跨业务定价。Token 为后续扩展方向。
6. /operation → 模型服务管理。
7. /operation → 模型价格管理，支持预览和历史版本。
8. /operation → 消费订单管理，配合消费风控、模型成本统计。
9. 超管核实上游主体并配置绑定、服务，管理员发布价格，超管配置预算和灰度。见 [开通手册](BILLING_ADMIN_GUIDE.md)。
10. /director/drama 选积分、获取报价、确认，/rewards?tab=orders 跟踪。见 [用户说明](USER_REWARDS_GUIDE.md)。
11. 本次文件清单见下方，M 为修改，?? 为新增未跟踪。
12. [数据库](DATABASE.md) 说明启动时新增五表。未修改连接配置或执行生产迁移。
13. [接口清单](API.md) 列出用户与后台权限、参数及路径。
14. [冻结核对](POINT_FREEZE.md) 说明按批次冻结、零余额变动结算和到期处理。
15. [价格规则](MODEL_PRICE_RULES.md) 说明按版本重算、签名及快照。
16. [订单](CONSUME_ORDER.md) 与 [恢复流程](BILLING_RECOVERY.md) 说明超时、未知、重启和人工核账。
17. [风控](COST_CONTROL.md) 说明并发、预算、服务频率、成本与奖励风险。
18. 临时 MySQL 8 积分与预算跨进程测试通过，容器已停止。
19. 全仓 Go 及相关七包竞态通过，同账户 30 分只能冻结一笔 20 分。
20. Chrome 模拟上游首次和重启通过，最终 300 分中结算 270、冻结 20、可用 10。
21. 三期回归、七页加载、前端类型检查、增量 Lint、生产构建通过。详见 [测试报告](TEST_REPORT.md)。
22. 仅按协议验证 HTTPS 结果链接，未验证媒体字节。独立计费主体依赖运维审核。真实上游、账单、MySQL 5.7、PostgreSQL 未验证。无自动账单导入、部分扣费或未知单自动重发。
23. 上线前验证迁移、密钥备份、节点 ID、上游计费归属、失败码、结果链接寿命、成本硬限额、奖励叠加和负载。小范围白名单验收后再决定开放。
24. 本阶段未提交、推送、合并或部署。默认不开启积分消费或正式活动，停止等待验收。

### 第四阶段文件

```text
 M controller/creative_image.go
 M docs/operation/ACTIVITY_RULES.md
 M docs/operation/ADMIN_GUIDE.md
 M docs/operation/API.md
 M docs/operation/ARCHITECTURE.md
 M docs/operation/DATABASE.md
 M docs/operation/DELIVERY.md
 M docs/operation/DEPLOYMENT.md
 M docs/operation/DEVELOPMENT_PLAN.md
 M docs/operation/EVENT_CONTRACT.md
 M docs/operation/FRONTEND_DESIGN.md
 M docs/operation/PROGRESS.md
 M docs/operation/TEST_REPORT.md
 M docs/operation/USER_REWARDS_GUIDE.md
 M main.go
 M model/activity_reward.go
 M model/activity_test.go
 M model/operation_query.go
 M model/point_ledger.go
 M model/rewards.go
 M operation_http_test.go
 M pkg/modelclient/client.go
 M router/creative_api.go
 M service/director/relay.go
 M tests/operation-browser.mjs
 M web/default/src/features/director/director-list-page.tsx
 M web/default/src/features/operation/index.tsx
 M web/default/src/features/rewards/Statement.tsx
 M web/default/src/features/rewards/api.ts
 M web/default/src/features/rewards/index.tsx
 M web/default/src/i18n/locales/en.json
 M web/default/src/i18n/locales/zh.json
 M web/default/src/routes/_authenticated/rewards.tsx
?? billing_http_test.go
?? controller/billing.go
?? docs/operation/BILLING_ADMIN_GUIDE.md
?? docs/operation/BILLING_RECOVERY.md
?? docs/operation/CONSUME_ORDER.md
?? docs/operation/COST_CONTROL.md
?? docs/operation/MODEL_BILLING.md
?? docs/operation/MODEL_PRICE_RULES.md
?? docs/operation/POINT_FREEZE.md
?? model/billing.go
?? model/billing_test.go
?? model/consume.go
?? model/consume_task.go
?? service/billing.go
?? service/billing_test.go
?? tests/billing-browser.mjs
?? web/default/src/features/director/PointStudio.tsx
?? web/default/src/features/operation/Billing.tsx
?? web/default/src/features/operation/BillingOrders.tsx
?? web/default/src/features/rewards/Consumption.tsx
```

## 第五阶段交付与验收

1. 当前 yunb-creative-operation，HEAD 6dd97c3b5c765bd1b5c89702359da9cfd65db7cd。开始时四期 53 项未提交，交付时四、五期共 83 项，暂存区空。
2. 见 [覆盖矩阵](GROWTH.md)。工作台逐张报价、参考图和套图首张关联复用四期订单。原站业务保持独立。
3. 个人签名邀请码、链接跨登录、本人确认、首登限制、防重防环、到期、首创或任务判定、双边及阶梯奖励、自动/手领/审核与查询。
4. 活动即批次，单次生成并下载、摘要存储、启停、权限、校验、核销、限次、历史、同步入账及回滚。
5. 目标预览、名单与版本复核、按人持久化、审计、暂停、恢复和失败重试。定时领取沿用原福利。
6. 客户端推广在控制台说明保留状态，缺可信来源时禁止发布，未实现客户端奖励。
7. 原有欢迎、登录、签到、连续签到、福利、指定用户、回归、首次图片/视频、图片/视频、累计创作、模型推广，新增好友邀请、兑换码批次、批量发放、连续创作。阶梯创作和限时模型价格采用已有活动叠加与版本排期。
8. /operation 新增用户增长统计、邀请管理、兑换码管理、兑换流水、批量福利管理、客户端推广，配置走活动管理，异常请求见风控管理。
9. /rewards 展示已开放的邀请链接、绑定、阶梯和进度、兑换确认、历史及既有福利。/rewards?tab=orders 查看消费结果。
10. 本期变更清单见下。四期同一文件继续修改，Git 不能直接区分两期差异。
11. [数据库](DATABASE.md) 新增五表，启动按原初始化顺序增量迁移。未改数据库连接或历史账户。
12. [接口](API.md) 新增本人六项、管理查询五项、管理动作六项，复用活动与模型接口。
13. [管理员操作](GROWTH.md) 说明条件、范围、预算及审核。
14. [用户操作](GROWTH.md) 说明邀请、兑换和逐张消费。
15. [风险与统计口径](GROWTH.md) 说明身份、次数、账户、预算与成本。
16. [测试报告](TEST_REPORT.md) 全仓 Go、全仓竞态、前端类型、增量 Lint、构建通过。
17. 临时 MySQL 8 实库子进程竞争测试通过，已停止。
18. Chrome 五期首次及重启均通过。工作台采用 HTTP 下单和浏览器订单页核对。
19. 三、四期 Chrome 首次与重启均通过。原站用户 Key、原协议与原账户余额不接入新积分轨。
20. 未接入无可信计量的文本、音频和复合编排，未找到本仓独立智能画布生成接口。工作台暂不参与导演奖励。Apifox 因审批额度未执行。真实付费主体、账单、全部模板和其他数据库版本尚未验证。
21. 上线前副本验证迁移、权限、代理与频控、名单和奖励套利测试，校验凭证、媒体、存储留存、时区及价格恢复计划。先灰度，禁止未核实客户端奖励。
22. 未读取或修改项目 .env 数据库配置，未操作生产库，未调用真实付费模型，未提交、推送、合并或部署。停止等待人工验收。

### 第五阶段文件清单

- 新增后端 controller/growth.go、model/benefit_task.go、model/growth.go、model/growth_test.go、model/image_input.go、model/voucher.go。
- 修改后端 controller/billing.go、model/activity.go、model/activity_engine.go、model/billing.go、model/consume.go、model/consume_task.go、router/creative_api.go、service/billing.go、service/operation.go。
- 验收新增 tests/growth-browser.mjs，更新 tests/operation-browser.mjs、billing_http_test.go、operation_http_test.go。
- 前端以 web/default/src 为根，新增 features/operation/Growth.tsx、features/rewards/Growth.tsx、features/workbench/use-workbench-models.ts。更新 features/director/PointStudio.tsx、features/operation/{Billing,Editor,index}.tsx、features/operation/lib/schema.ts、features/rewards/{Activities,index}.tsx、routes/(auth)/sign-in.tsx、i18n/locales/{en,zh}.json。
- 工作台 features/workbench 更新 api.ts、hooks/use-design-generation.ts 和 closeup-image-page、detail-page-page、duo-try-on-page、fashion-design-page、hero-image-page、hero-set-page、model-studio-page、multi-try-on-page、product-design-page、try-on-page 的 TSX 文件。
- docs/operation 新增 GROWTH.md，更新 PROGRESS、API、DATABASE、DELIVERY、TEST_REPORT、ADMIN_GUIDE、USER_REWARDS_GUIDE、ACTIVITY_RULES、ARCHITECTURE、DEVELOPMENT_PLAN、EVENT_CONTRACT、FRONTEND_DESIGN、DEPLOYMENT、MODEL_BILLING、MODEL_PRICE_RULES。

## 第六阶段 · 2026-12-15 · 人工验收版

1. **工作区**　yunb-creative-operation，HEAD 为 6dd97c3b5c765bd1b5c89702359da9cfd65db7cd。延续第四、第五阶段原有 83 项工作区修改。没有切换或修改其他分支。
2. **独立账户**　实现邮箱验证码、注册协议、邀请注册、用户名或邮箱密码登录、限流、改密、找回、会话撤销及安全事件。/sign-in、/sign-up 和 /profile 共用现有身份与权限。邮箱验证为强制项，短信和第三方登录未接入。
3. **原站兼容**　默认开启原站登录，保留现有模型凭证同步和身份绑定。独立用户不向原站取 Key。付费模型只走已开放的积分轨。不能使用原站凭证的旧路径给出提示。
4. **历史迁移**　原站用户登录后重验原站身份、验证新邮箱并绑定独立凭证。沿用 users.id，不合并冲突账号，不发第二份新人奖励。首次升级旧 Cookie 和敏感操作后的旧会话需要重新登录。详见 [迁移步骤](ACCOUNT_MIGRATION.md)。
5. **登录注册设置**　/operation → 账户管理。管理员可查询，超级管理员管理开关和安全操作。关闭任一登录方式检查在用管理员的剩余凭证。
6. **充值商品**　/operation → 充值商品。支持创建、复制、编辑、上下架、销售记录、版本、库存、首购、定向、时间段、用途和期限。运营人员可创建和编辑草稿。
7. **支付订单**　/operation → 支付订单、支付渠道、财务统计。可查询通知、退款、异常，核对金额和主动查单。渠道与销售总开关限超级管理员。
8. **会员管理**　/operation → 会员套餐、会员记录。管理员可发布、授权及按规则撤销，授权与收款分开记录。
9. **个人入口**　/rewards?tab=recharge、/rewards?tab=membership、/rewards?tab=payments 分别为充值、会员及支付订单。原积分批次见 /rewards?tab=ledger，模型订单仍在 /rewards?tab=orders。
10. **生效权益**　固定月、季、年或自定义日数，续期、到期、一次/按日间隔/按月积分、会员标识、模型优惠、并发上限及专属模型/活动。可信支付事件接入原奖励引擎，详见 [权益与事件](ENTITLEMENT.md)。
11. **未开放权益**　自动续费、自动升降级、补差价、存储扩容、画布配额和优先生成队列未实现。跨等级购买受限。
12. **支付验证**　模拟商户已覆盖发起、验签、确认、查单、超时、重复与乱序、失败补偿、重启、退款及对账。仅测试程序具备模拟支付能力，普通应用无可用收款渠道。
13. **真实渠道**　需正式商户、证书及密钥管理、供应商适配、原始报文验签、回调域名、对账文件、退款联调及验收。尚未创建商户、接入或测试真实渠道。
14. **安全**　登录密码使用哈希，验证码与令牌仅存摘要。权限、同源、幂等、版本、二次确认、原因与事务审计由服务端校验。积分分批按来源和用途分配。支付退款与模型退款分开，已消费、冻结、过期及关联权益转人工审核。详见 [支付安全](PAYMENT_SECURITY.md)。
15. **数据库**　14 张新表，既有批次、模型价格及消费单补充元数据。复用本地用户、活动及账本。没有改动 .env 或原站余额。详见 [数据库](DATABASE.md)。
16. **HTTP**　账户、安全、商品、交易、会员及统计接口详见 [API 清单](API.md) 和 [账户接口](ACCOUNT_AUTH.md)。Apifox 已核对公开配置和匿名保护。
17. **文件**　见下方六期文件分组。交付前 git status --porcelain -uall 共 131 个路径，含前期改动，63 个已跟踪改动、68 个未跟踪文件。
18. **自动化**　全仓 Go 和竞态各 11 包通过，前端类型检查、42 个增量文件 Lint、生产构建和 git diff --check 通过。用例及初次失败处理见 [测试报告](TEST_REPORT.md)。
19. **MySQL 跨进程**　隔离 MySQL 8.0 最终 39 项通过。包括独立进程重复支付确认、退款与消费冻结竞争及原有积分、活动、计费、兑换并发验证。已清理临时容器。
20. **浏览器**　六期 Chrome 首轮和重启通过。历史 ID 3、37 积分及素材归属保留，测试用户充值 100+20、重复通知不增发、模拟图片原价 20 和会员价 10、会员周期发放、到期、退款及下架校验通过。
21. **原功能**　三到五期 Chrome 各两轮通过，含运营控制台、福利中心、邀请、兑换、批量福利、图片、视频、工作台和既有七个页面。未逐模板生成或验证付费供应商。
22. **正式开放前**　需受控 SMTP 真实投递验证、应用共享密钥、唯一雪花节点、备份与迁移演练、真实支付与模型采购成本核验，并人工确认有效期、退款与叠加规则。详见 [商业化手册](COMMERCIAL_ADMIN_GUIDE.md)。
23. **遗留风险**　暂停收款时仍要保留在途交易处理。部分退款、已使用权益、矛盾通知、长期停机跨到期需人工核查。模拟渠道查询状态不跨进程持久化。未验证 PostgreSQL 和 MySQL 5.7。文本、音频和复杂编排未接入本地积分。财务指标不能视作利润。
24. **交付边界**　没有暂存、提交、推送、合并、部署或进入下一阶段。保留当前工作区待人工验收。

### 六期涉及文件

- 后端入口与身份涉及 main.go、common/utoken.go、middleware/auth.go、controller/{user,account,account_mail}.go、model/{account,account_admin,creative_model_service}.go、router/{creative_api,account}.go。
- 商业化涉及 internal/payment/channel.go、internal/paytest/mock.go、router/commerce.go、controller/commerce.go、service/commerce.go、model/{commerce,commerce_query,payment,membership,member_events}.go。
- 账本与业务联动涉及 controller/points.go、model/{point,point_ledger,rewards,activity,activity_engine,activity_reward,operation_query,growth,billing,consume}.go。
- Web 以 web/default/src 为根。认证与账户涉及 features/auth/{Account,sign-in/index,sign-up/index}.tsx、features/profile/index.tsx。管理和用户端涉及 features/operation/{Accounts,Commerce,ProductEditor,Editor,Billing,Records,index}.tsx、features/operation/lib/schema.ts、features/shop/{History,Offer}.tsx、features/shop/api.ts、features/rewards/{Shop,Activities,Statement,index}.tsx、features/rewards/api.ts、features/director/PointStudio.tsx、routes/_authenticated/rewards.tsx、i18n/locales/{en,zh}.json。
- 自动化涉及 model/{account,commerce,membership}_test.go、operation_http_test.go、commerce_http_test.go、tests/{operation,account,shop}-browser.mjs。
- docs/operation 新增 ACCOUNT_AUTH、ACCOUNT_MIGRATION、RECHARGE、PAYMENT、PAYMENT_SECURITY、MEMBERSHIP、ENTITLEMENT、COMMERCIAL_ADMIN_GUIDE 八份文档。更新架构、开发计划、进度、数据库、API、事件与规则、使用说明、前端设计、部署、测试及交付记录。

## 第六阶段收口交付 · 2026-12-15

以 [上线准备与回滚报告](RELEASE_READINESS.md) 为本次验收入口。此前“未提交”描述保留为各阶段当时状态。本轮按授权将四至六期和收口修复汇入一次本地提交，父节点 6dd97c3b5。查本地完整哈希及父提交请执行 `git log -1 --diff-filter=A --format='%H %P %s' -- docs/operation/RELEASE_READINESS.md`。

- 保留原有 131 个文件，加上空库占位用户修复、前端 401 提示传递和本次报告，总计 134 项。收口修复覆盖权限与会话复核、旧 Cookie 提示、管理员切换、商业化插入冲突、重试和资产幂等、模型任务和结果验证、会员目录价、活动优先级及兑换码表单。
- Go 普通及竞态各 11 包，独立 MySQL 8 验收组 39 项，前端 43 文件增量 Lint、类型和构建，Chrome 三至六期各两轮与 Apifox 七接口通过。专项演练和证据边界见 [测试报告](TEST_REPORT.md)。
- 未修改 .env，未用其数据库，未操作正式库、付费模型、真实邮件或真实资金。未开启正式注册、活动或销售。真实商户接入和生产环境验证仍是阻塞项。仅交付本地回滚节点，停止等待人工验收。

### 7A · 架构核实 · 2026-12-15

- 完成与决策　核对 f59ee4606 干净基线、六份运营文档和关联仓 yun @ af57a778。已有用户凭证链和平台消费链严格分开。
- 文件与接口　CANVAS_INTEGRATION.md 含矩阵、接口分工和 7B–7G 计划。
- 数据库　本步无变更。
- 验证　只读源码及本地分支核对完成。
- 遗留、续做及注意事项　继续实施 7B–7F，授权、计价、活动按接口契约并行。关联仓只读，真实客户端无可信安装证明。

### 7B · 统一客户端认证 · 2026-12-15

- 完成与决策　原站与独立邮箱复用本地会话，网页明确同意后绑定 S256 回环授权、一次性换票和有限期令牌，校验授权版本、来源会话、用户状态与撤销。桌面不继承运营角色，默认关闭。
- 文件与接口　main.go、router/creative_api.go、router/client_auth.go、controller/client_auth.go、middleware/client_auth.go、model/client_auth*.go、个人授权页、Accounts 管理与 tests/client-browser.mjs，接口见 CLIENT_AUTH.md。
- 数据库　InitClientAuth 增量建立 client_auth_config 与 client_auth_record，不迁移用户、积分及素材。
- 验证　Go 相关包编译、账户生命周期与限频过期回归通过。脚本语法检查通过，Chrome 全链路留待 7G。
- 遗留、续做及注意事项　继续 7C，画布本人路由复用 CanvasAuth，客户端安装资格仍不可证明。yun 客户端未改。

### 7C · 工作流报价、冻结与结算 · 2026-12-15

- 完成与决策　报价与确认绑定整组输入、顺序、用户和版本。每次 1–12 节点，按前置成功调度，独立节点可并行。父节点失败释放未派发后代，未知不重投。文本按次或可信 Token、音频和 WAV 按次，图片与视频走原平台任务租约。
- 文件与接口　model/canvas.go、canvas_query.go、controller/canvas.go、router/canvas.go、service/canvas.go、service/billing.go 和原订单服务。新增 /api/canvas 下 catalog、quote、submit、runs、cancel、audio/:id。
- 数据库　InitBilling 增量建立 canvas_run_record、canvas_node_record。终态清空上传素材，合成语音仅本人结算后可取。
- 验证　Go 主包、模型、控制器、路由和服务编译通过。静态复查修正请求号摘要过长。完整计费恢复及跨进程验证排在 7G。
- 遗留、续做及注意事项　继续 7D。After 为成功前置条件，未做节点媒体跨供应商转发。yun 原生超分要求独立素材 StorageKey，未开放放大价格。

### 7D · 模型定价与权益 · 2026-12-15

- 完成与决策　管理员按服务、规格、能力和生效版本配置画布定价，支持最低/最高积分、日限、免费、促销、等级优惠、专属模型、批次来源和任务并发。用量不足以结算时走人工审核，采购估算与实核分开。
- 文件与接口　model/billing.go、canvas_pricing.go、consume*.go、point_ledger.go，controller/billing.go 及 operation/Billing*.tsx。复用 /api/operation/billing 与会员配置。
- 数据库　扩展价格快照、消费订单和策略 JSON，旧业务不切换计费主体。
- 验证　原账本、会员、计费 SQLite 回归通过，定价页局部 Lint 通过。新用量与额度组合待 7G 验证。
- 遗留、续做及注意事项　继续 7E。保留历史快照、旧密钥绑定与原有消费开关，真实采购成本需人工账单。

### 7E · 服务端成功事件与活动 · 2026-12-15

- 完成与决策　画布首次、首次工作流、每日、连续阶梯、累计、指定模型活动复用活动版本、预算、风控和领取。只采集服务端已结算且有结果的成功节点，剔除人工核销。客户端三项推广缺可信安装证明，服务端禁止发布。
- 文件与接口　model/activity_canvas.go、activity*.go、growth.go、运营 Editor、Growth、福利中心及 tests/canvas-activity-browser.mjs，沿用活动配置与记录接口。
- 数据库　复用事件、活动版本与参与表，无独立奖励账本。
- 验证　原活动与增长 16 项 SQLite 竞态回归通过。新活动及客户端草稿限制由 7G 继续验证。
- 遗留、续做及注意事项　继续 7F。客户端授权统计只表示有效授权与凭据使用，不作为发奖依据。

### 7F · 工作流页面与运营控制台 · 2026-12-15

- 完成与决策　个人菜单和福利中心可进入 /canvas。支持模型规格、参考素材、前置成功条件、整单预估与确认、节点实扣、取消和重新报价，关联消费明细、充值、会员及福利。运营管理补充授权、活跃统计、活动、权益、价格及消费核账。
- 文件与接口　web/default/creative/pages.json、routes/_authenticated/canvas.tsx、features/canvas/、profile-dropdown.tsx、rewards/Consumption.tsx、operation/、profile/、auth/ 和 en、zh 翻译。
- 数据库　沿用 7B–7E 表，无新增。
- 验证　Bun 生产构建、类型检查通过。首轮 Lint 发现嵌套表达式等问题，修复后二次增量检查 25 文件无输出。
- 遗留、续做及注意事项　继续 7G。终态已清除上传正文，含附件的重跑需要重新选取本地文件。浏览器验证以最终记录为准。

### 7G · 隔离验收与工作区交付 · 2026-12-15

- 完成与决策　已完成发布范围内的自动化和回归。补齐工作流前置文本引用与原提示词重跑、创作侧栏入口，独立邮箱和原站登录均验证桌面授权及本人资产。新业务开关保持默认关闭。
- 文件与接口　billing_http_test.go、operation_http_test.go、tests/{operation,canvas,canvas-activity,client}-browser.mjs，model/canvas*.go、features/canvas、use-sidebar-data.ts、API.md、DATABASE.md、TEST_REPORT.md 及四份专题文档。
- 数据库　实测全新 SQLite、重启迁移及 MySQL 8.0.46；新增两张客户端表、两张运行表，扩展计费字段与活动配置。所有临时测试库及本次测试资源已清理。
- 验证　Go 全仓及 -race 各 11 包，MySQL 原有 39 项与画布补测 11 项、SQLite 跨进程、Chrome 3–7 组首次与重启、Apifox 访问控制、前端类型、26 文件增量 Lint、生产构建通过。详见 TEST_REPORT.md。
- 遗留、续做及注意事项　在本仓停止等待验收，不提交。跨仓未改，未验证独立桌面程序、原生超分、PostgreSQL 或生产服务。授权统计不是安装证明，客户端三类推广禁止上线。

## 第七阶段交付总览 · 2026-12-15

**验收范围为友画本仓服务端、网页工作流和运营控制台。** 基线 `yunb-creative-operation@f59ee460642318187e67a8de525b074e69ad7c36`。本轮共 72 个变更文件，48 个已跟踪文件修改、24 个新增，暂存区为空，未提交、推送、合并或部署。旧阶段报告均保留，历史计划按其对应阶段阅读。

1. 先查看 [接入矩阵、调用样例和跨仓边界](CANVAS_INTEGRATION.md)，以及 [桌面授权](CLIENT_AUTH.md)。既有原站及邮箱用户共享原本地 ID。仅新增受限授权，不复用平台 Key 充当客户端凭证。
2. 通过 `/operation` 的账户管理、模型服务、模型价格、消费风控、订单、成本、画布活动和增长统计配置与核账。详见 [模型定价](MODEL_PRICING.md)、[活动管理](CANVAS_ACTIVITIES.md)。先核实独立模型主体与精确协议，再在测试白名单按能力开启。真实价格、采购成本、奖励与会员比例均须运营核验。
3. `/canvas` 支持文本、图像、视频、MP3 合成及 WAV 转写，工作流最多 12 节点，支持独立执行、单前置约束及前置文本传递。整单报价与冻结，分节点结算，异常核账、重启恢复及用户重跑。素材重跑需重新上传。普通客户端不能回传成功触发结算或发奖。
4. 迁移、回退和测试证据见 [数据库变更](DATABASE.md) 与 [7G 测试报告](TEST_REPORT.md)。临时环境验证通过不等于生产联调，真实采购账单未经核验不得展示为实际利润。
5. **未交付的边界**　未改动 `Aidenjoy/yunCanvas`。其 `yun` 分支需经授权适配桌面桥、模型目录、生成执行器及工作流状态展示。原生超分、任意第三方插件、本地离线推理、多父节点合流和跨节点文件自动转发未接入。缺少可信安装及使用证明，三类客户端推广仅可存草稿。未运行 PostgreSQL、真实付费模型、真实支付、SMTP 或生产升级。后续从人工验收开始，不自动推进第八阶段。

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

## 第八阶段交付总览

2026-12-15 · `yunb-creative-operation` · HEAD `f59ee460642318187e67a8de525b074e69ad7c36`。第七阶段 72 项全部保留。第八阶段另涉及 48 个此前未变更的文件。按文件展开，当前共 120 个变更，52 项已跟踪文件修改、68 项未跟踪，暂存区为空。没有提交、推送、合并或部署。

| 子阶段 | 实际交付 |
|---|---|
| 8A | 复用原站与独立账户、角色、账本、活动资格及福利中心。新建一套内容生命周期与分群，不改变用户 ID、模型价格、支付协议或资产规则。 |
| 8B | [内容管理](CONTENT_MANAGEMENT.md) 覆盖八个业务区域的 Banner、弹窗、服务及推广公告，含审批、审计、定时、预览、图片校验、优先级、已读、限频和互斥。 |
| 8C | [活动专题](CAMPAIGN_MANAGEMENT.md) 支持独立登录态路径、14 类组件、主题和布局。用正式活动规则、预算和个人状态。活动暂停后服务端拒绝主动领取，不删除旧资格。 |
| 8D | [用户分群](USER_SEGMENTATION.md) 支持 10 项预设、条件组合、预览、动态匹配和固定快照。管理员可取得已有活动白名单。 |
| 8E | [站内消息](NOTIFICATION.md) 提供个人收件箱、分类和退订、手工和定时批量投放、模板、17 类自动业务提醒、投递审计和恢复。 |
| 8F | 控制台新增内容管理、Banner 管理、弹窗管理、公告管理、活动专题、用户分群、消息中心、消息模板、投放记录、运营效果统计。工作区增加消息入口与内容位。[运营统计](OPERATION_ANALYTICS.md) 按曝光日、活动、位置和分群查询转化。 |
| 8G | [测试证据](TEST_REPORT.md) 包括全仓 Go 测试和竞态、增量 Lint、类型、生产构建、六套隔离浏览器初次与重启、Apifox 与临时数据库复核。 |

**启用和回退**　新内容、营销和消息策略默认关闭。先备份并在副本验证 [12 张增量表与回滚](DATABASE.md)，检查节点 ID 与签名配置。创建分群、配置正式活动及预算、审批专题及各入口。先小范围开启内容和统计，核对结果后再启用必要提醒，营销需另开并尊重用户退订。关闭内容不会撤销已经发放的奖励。接口、权限及字段见 [API](API.md)。本次未启用正式投放。

**交付边界**

- 一个专题关联一个真实活动。任务组件展示该活动进度。兑换和邀请跳转已有福利流程。指定模型入口保留人工选模与报价确认，不代用户发起任务。活动白名单为生成时快照，未自动同步动态变化。
- 分群最多手填 500 个 ID、快照或提取 2,000 人，活动资格预检候选最多 200 人。同步报表最多 31 天、10 万条行为（含后续点击）。曝光可见性以浏览器观察为依据，禁止用于发奖。未做多触点归因和生产规模压力验证。
- 仅站内消息。没有接入邮件、系统推送或第三方营销。没有持久化结果的原站直连任务不推断成功。真实支付、真实模型、生产迁移及 MySQL、PostgreSQL 实库未验证。
- [第七阶段跨仓边界](CANVAS_INTEGRATION.md) 继续有效。独立 yunCanvas 的 yun 分支未修改或联调，授权会话和运行记录不能证明客户端真实安装。桌面桥接、外部节点映射与可信安装证明仍缺失，相关推广奖励保持不可发布。
- 差异检查未发现覆盖原有变更、测试库、日志、缓存或真实密钥。停止在 8G，等待第九阶段指令。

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

## 第九阶段 · 9G 收口完成 · 2026-12-15

从 `d86af5b5a` 继续，替代上面的暂停状态。`controller/community.go`、`router/community.go`、`model/{community*,market*,contest*,activity_creator,activity_reward}.go`、前端 `features/{community,contest}`、导航和语言文件及 `tests/{community,social,market,contest}-browser.mjs` 已完成权限、幂等、旧版凭证、模板、比赛和奖励复核。

- 数据与兼容性　第九阶段共 21 张表。暂停后仅增量增加可空的 `contest_entry_record.withdrawal_log_id`，原行保持空值。规则开关沿用审批 JSON，默认关闭。未新建积分或用户体系。
- 接口与页面　审核预览分离至 `/api/operation/community/{avatar,cover,media}/:id`。新增创作者状态原值校验、明确移除模板关联，以及指定评委赛的可选 `WithdrawOnJudgeBlock` 退赛条款。公示、投稿与屏蔽确认同步更新。
- 验证与限制　Go 全仓和 race、前端类型、76 份 TS/TSX 增量 Lint 和构建、第三至第九阶段隔离浏览器首轮及重启通过。Apifox 一项 200、八项 401。SQLite 升级前后 21 张表原列数据一致。见 [测试报告](TEST_REPORT.md)。未做真实模型、邮件、支付、外部画布及 MySQL/PostgreSQL 验证。
- 续做　已停回环服务并清理本轮临时文件。`yunb-creative-operation` 上保留 47 个未暂存文件，未新增提交、推送、合并或部署。后续先核对当前 HEAD 与本地差异，保留此次未提交修改。等待第十阶段指令。

## 第九阶段交付总览

**当前结论**　9A–9G 本仓开发和隔离验收已完成。可在测试环境按开关逐项体验。真实环境适配和生产上线尚未验收。

| 阶段 | 实际交付 | 入口与说明 |
| --- | --- | --- |
| 9A 架构 | 私有项目、独立作品媒体、模板版本、参赛引用、运营审核各自保存。复用登录、画布订单、活动、积分、运营投放和消息 | [社区架构](COMMUNITY.md) |
| 9B 发布 | 本人成功结果选取，草稿、显式公开、审核、撤回、删除、个人主页、搜索、分类标签、分页、推荐、精选、图片及视频展示 | `/community`、[创作者说明](CREATOR_GUIDE.md) |
| 9C 治理 | 点赞、关注、收藏、回复、举报、双向屏蔽、申诉、消息、管理限制与荣誉。先审、后审、免审、频率和榜单开关。独立审核预览、禁止自审、并发编辑防覆盖 | `/operation`、[治理手册](COMMUNITY_MODERATION.md) |
| 9D 模板 | 安全投影、版本审核、收藏、免费及会员限定、独立项目、当前试算、画布报价与结算、有效使用。旧版副本在新版发布后仍需证明原版获批 | `/templates`、[模板市场](TEMPLATE_MARKET.md) |
| 9E 比赛 | 六种赛制、时间窗口、分群、投票、评委多维评分、排名与结果快照、预算不足恢复、重复发奖保护。作品热门、周月、创作者、模板使用及比赛榜 | `/contests`、[比赛规则](CREATIVE_CONTEST.md) |
| 9F 激励 | 首发、优质、精选、累计、模板首发、模板优质、有效复用、参赛、获奖、荣誉共十种活动。原引擎负责预算、风控、权益资格、重试及账本。新增九项社区管理入口，推广支持站内详情链接 | `/operation`、`/rewards`、`/messages`、[接口索引](API.md) |
| 9G 验收 | 登录和对象权限、媒体隔离、模板版本、奖励撤销、比赛并发与历史快照、重启和历史功能回归。旧 SQLite 库增量升级核对 | [验证证据](TEST_REPORT.md)、[迁移回滚](DATABASE.md) |

### 已知边界与上线前事项

- **来源受限**　视频工厂使用成功且有结果的图片、视频记录。画布和工作台使用可核验的已结算媒体订单。穿搭、主图、设计共用工作台来源，不承诺区分每个子功能。模板只重建支持的参数和节点，不复原外部工程或私有文件。原站纯透传、客户端本地项目未接入。独立 yunCanvas 未修改，跨仓格式、真实安装证明和客户端推广资格仍未打通。
- **审核与治理**　默认关闭，开启后优先先审后发。仅有服务端内容规则和人工审核。未接入付费审核或视频转码，未验证所有编码、音画隐私和版权。申诉结案不自动恢复内容。风控可阻断已知关系和重复行为，不能覆盖所有协同刷奖。投放链接校验通过不代表已逐个完成所有入口组合的浏览器验收。
- **计数与权益**　累计进度按活动内历史有效发布事件，后续撤回早期稿件不回减旧进度。阶梯按多条活动配置，成长由运营授予荣誉触发。已到账资产不随下架或退赛自动冲销，需原账本审批及审计。社区转化只统计有效使用模板的独立用户。无付费模板交易、现金分成、提现或税务结算。
- **比赛风险**　有指定评委且草稿启用退赛条款时，作者主动屏蔽只撤回对方尚未打分的参赛作品，不能用解除屏蔽恢复。评委反向屏蔽不导致作者退赛。评委失联、受限或其他原因导致的有效作品缺评仍会阻止锁榜，必须在截止前核查。旧赛制不自动改写。
- **部署前**　先完成目标 MySQL 或 PostgreSQL 的备份恢复演练、索引和迁移检查、多实例并发测试、媒体容量及大场次锁榜压测。关闭社区时保留原有创作入口。若需要回退，先暂停活动和投放，核对冻结、预留与在途发奖，保留历史表与审计。禁止旧版本继续结算带新退赛条款的比赛。

### 版本和安全复核

本地分支 `yunb-creative-operation`，暂停提交 `d86af5b5a885a89efeb56b48b62045b5101b6d06`。本次恢复执行未作 Git 写操作。相对 `f59ee4606` 共 179 个变更路径，暂停提交涉及的路径均保留。当前相对暂停提交有 47 个修改文件，暂存区为空。全量差异空白检查、未跟踪和临时文件检查、敏感信息模式扫描已执行。命中项为 `CLIENT_AUTH.md` 的一次性令牌说明占位符。没有发现真实密钥、测试库或日志进入交付差异。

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

## 第十阶段 · 10G 统一交付

见 FINAL_DELIVERY.md、FEATURE_MATRIX.md、ACCEPTANCE_GUIDE.md 及六册角色用例。开发停止，本地改动待验收。

- 数据与兼容性　四库升级及二启、两引擎备份恢复有证据。无生产写入。
- 接口与页面　数据中心与既有活动、分群、比赛、计费页完成本仓接入。
- 验证与限制　Go 全仓及竞态、MySQL 实库多进程、四库浏览器、前端检查通过。限制详见 KNOWN_ISSUES.md。
- 续做　等待统一人工验收与 Git 指令，不自动发布。
