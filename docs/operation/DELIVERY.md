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
