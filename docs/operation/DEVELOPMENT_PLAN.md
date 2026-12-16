# 一期开发计划

1. 核对基线和工作区，审查登录、权限、模型与数据迁移边界。
2. 独立分支记录方案。保持现有用户、绑定、凭证版本与创作数据不变。
3. 提取原站登录编排，保留 Session 和错误契约。
4. 增加本地运营角色和服务端鉴权。
5. 独立迁移积分表，完成账户、发放、扣减、退回、到期、查询、审计和 HTTP 入口。
6. 使用隔离数据库和模拟服务验证，记录证据与缺口。停止等待验收，不提交、不推送、不部署。

续做前检查 git status、PROGRESS.md 和 TEST_REPORT.md。不得运行生产配置或调用真实模型。规则引擎、营销活动、新登录方式和生产扣费均待后续单独授权。

## 二期
依次执行 2A MySQL 与永久测试、首个超管 → 2B 配置版本及审计 → 2C 持久事件与任务预算 → 2D 奖励及清算 → 2E HTTP 权限 → 2F React 控制台 → 2G 集成验收。全部沿用当前工作区，禁止清理一期改动。未通过的验证在 TEST_REPORT.md 单列。

二期 2A–2G 已执行，实测范围见 TEST_REPORT.md，交付及缺口见 DELIVERY.md。停止开发等待人工验收。后续先补齐数据库矩阵、负载和媒体存储验证，新增业务另行授权。

## 四期更新

4A 至 4G 已进行源码审查、凭证定价、冻结、模型接入、控制台、用户端和隔离验收。停在人工验收，剩余范围见 DELIVERY.md。

## 五期更新

5A–5G 已完成本次开发和隔离验证，待人工验收。未验证范围详见 TEST_REPORT.md。 详见 [增长与创作操作指南](GROWTH.md)。

## 第六阶段 · 交付待验收

6A 既有资产和权限链审查，6B 独立凭证、绑定和安全会话，6C 版本商品与积分来源，6D 支付状态、验签、退款和恢复，6E 固定期限会员与可信事件，6F 运营后台和用户页，6G 隔离自动化与浏览器验证。核验入口见 DELIVERY、TEST_REPORT、PROGRESS。外部真实服务、付费资产政策和上线审批另列，本次不部署或进入后续开发。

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
