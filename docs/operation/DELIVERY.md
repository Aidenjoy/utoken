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
