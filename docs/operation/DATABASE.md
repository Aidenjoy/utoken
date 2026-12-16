# 积分数据字典

main.InitResources 在原有 InitDB、CheckSetup 后单独调用 model.InitPoints。使用现有 GORM 连接，不修改连接参数和历史表，不回填历史用户。迁移失败记录错误并使积分调用返回 503，修复后重启重试。上线前在副本核对 DDL 和角色。

| 表 | 内容 | 约束 |
|---|---|---|
| point_account_info | user_id 为本地用户，balance 为已结算余额 | 每用户唯一 |
| point_batch_info | point_record_id 对应发放记录，remaining 为剩余，expires_at 为 Unix 秒，0 永久 | 一次发放一个批次，按用户和到期索引 |
| point_record | action 为 grant、debit、refund、expire，amount 为请求数量，delta 为实际变化，balance 为完成后余额 | user_id + request_key 唯一，debit_record_id 可空且唯一，限制一单一次退回 |
| point_flow | point_record_id、point_batch_id、delta | 逐批次明细，按记录与批次分别索引 |

- 数量为有符号 int64，余额范围 0 至 9223372036854775807。时间字段 create_time、update_time 由 GORM 映射为方言日期时间类型。create_by、update_by 保存本地操作人 ID 字符串或 system。deleted 默认由代码写 0，使用方言兼容的小整数，无删除接口。
- 主键 id 禁止自增。雪花纪元为 UTC 2024-01-01，41 位毫秒、10 位节点、12 位序号。单实例 POINT_NODE_ID 默认 0，多进程必须分配不同的 0 至 1023 节点号，保持时钟同步。回拨保护仅限进程内，重启撞主键时依靠数据库约束，失败需使用原键重试。
- 同一事务先尝试建账，再用 lockForUpdate 锁账户。SQLite 依靠首条写语句串行写入，MySQL/PostgreSQL 使用行锁。持锁后按秒处理到期，再判断幂等与分配批次。失败整体回滚，包括本次到期处理。空闲用户在下次成功访问时清算，直接查询表中余额可能包含尚未清算的过期部分。
- 对账按 user_id 核验账户余额 = 批次剩余之和 = 操作 delta 之和。每笔操作 delta = 对应明细 delta 之和，完全过期的退回为 0，无批次变动。单批次 remaining 等于该批次明细净额。发放原始数量从关联 grant 记录取得。流水保留，不物理删除。
- 回退应用时保留四表和审计数据。旧版本不会读写积分，无需回滚用户或创作表。

## 二期
独立 InitOperations 迁移 operation_config（单例 global，含开关、策略、历史 ID 上界）、activity_info（唯一编码）、activity_snapshot（活动和版本唯一）、activity_event_record（唯一事件键）、activity_progress_record（每活动每事件唯一）、activity_reward_record（每参与记录一个资格）、operation_risk_record、operation_audit_log（请求唯一）、operation_sweep_log。沿用雪花 ID 和五个审计字段。配置由 common JSON 包序列化至 TEXT，结构见 model/activity.go。业务状态变化与快照、审计或对应奖励事务同步。原有积分四表和用户归属不变。

activity_info 的 proposal 保存待批变更。审批校验 Revision 并保留最新启停决定。operation_config 的 Opened 记录分类最近开启时刻，防止延迟采集把停用期事件当成新资格。历史用户边界只初始化一次。登录事实保存当时角色与上次登录时间。按配置可启用过期扫描，按访问清算继续保留。回退前先关闭活动，核对未结资格和流水，停止新版工作进程，保留全部表与备份，避免删表导致审计或历史边界丢失。

## 四期增量迁移

启动 InitPoints 成功后 StartBilling 执行 InitBilling。即使积分消费关闭也会建表。默认策略仅开放原轨，不自动创建服务、价格和活动。迁移前备份并在副本检查建表和索引权限。

|新表|约束和用途|
|---|---|
|model_billing_config|scope 唯一，platform 行保存策略版本并串行化预留|
|platform_service_snapshot|code + revision 唯一，密文与历史服务配置只追加|
|model_price_snapshot|code + revision 唯一，规格、版本、成本和生效秒|
|consume_order_info|user_id + request_key 唯一，任务引用唯一，价格、凭证引用、冻结和终态流水、结果及租约|
|consume_order_log|按 consume_order_id 索引，状态变迁与审计时间|

复用原账本、活动审计和导演结果表，不重写历史用户、原站余额或旧订单。关闭积分开关后仍须完成在途结算，回退时保留表、索引与密钥。生产库未执行迁移。

## 五期新增五张表

沿用雪花主键和 PointAudit。InitOperations 创建 invitation_rel（好友 user_id 唯一）、voucher_info（digest 唯一）、redemption_record（用户与请求键唯一）、benefit_task（活动与用户唯一）。InitBilling 增加 image_input_snapshot（消费订单唯一，二进制输入终态置空）。原 JSON 规则增加邀请、兑换、目标筛选字段，计费策略新增 Workbench，默认关闭。无历史用户重编号，无原站表迁移。上线前用副本复核，回退先停新增，再处理待发、待核账和已冻结订单，保留表及凭证。

## 第六阶段增量结构

新增 14 张运营表。共用 PointAudit 的 bigint 雪花 ID、create_time、update_time、create_by、update_by、deleted。字段与索引由 GORM 负责跨库生成。布尔列采用 is_ 前缀并使用方言映射，配置和不可变条款用 TEXT，金额单位分，积分、金额与业务时间戳为整数。不会根据邮箱回写历史绑定或迁移用户 ID。

| 表 | 关键约束与归属 |
| --- | --- |
| account_policy_config | scope 唯一，开关与 Revision |
| account_credential_info | user_id、login_name、email 分别唯一，密码哈希与协议版本 |
| account_code_record | target 唯一，验证码摘要、有效秒和剩余尝试 |
| account_session_info | digest 唯一，按用户管理设备、有效期和撤销 |
| account_security_log | 登录与安全事件，来源和主体只存摘要 |
| commerce_config | scope 唯一，商业化策略、版本和跨进程锁 |
| product_info | code 唯一，当前状态、版本和规则 |
| product_snapshot | product_id 与 revision 唯一，每次编辑或启停追加 |
| payment_order_info | user_id 与 request_key 唯一，记录商品快照、支付和补偿状态 |
| payment_order_log | 订单及退款状态变更同事务追加，关联 payment_order_id |
| payment_notice_record | event 唯一，非空 reference 唯一，重复成功交易不能跨订单使用 |
| payment_refund_record | payment_order_id 唯一，申请、金额、冻结数量、部分退款标记和处理状态 |
| user_membership_info | payment_order_id 唯一，按 user_id、ends_at 及 next_grant 检索 |
| membership_grant_record | user_membership_id 与 due 唯一，关联订单和积分操作记录 |

原有 point_batch_info 增加 source、scope、payment_order_id 及订单索引，空值按历史通用批次处理。model_price_snapshot 增加 is_member_only，consume_order_info 增加 member 文本快照，历史空值不限制免费用户。活动的 PointScope、MemberOnly 和 Threshold 存在配置快照内。管理审计继续使用 operation_audit_log，资产只走原有 point_account_info、point_record、point_batch_info 和 point_flow。

测试仅在全新 SQLite 与回环 MySQL 8 实例执行。PostgreSQL、MySQL 5.7 和正式数据量迁移耗时未实测。上线前备份主库、在隔离副本检查 DDL、唯一约束与耗时，核对雪花节点唯一。回退时先关销售、处理在途交易与权益、保留账户认证和全部新增记录，禁止通过删表或改用户 ID 回退。

## 第七阶段增量与回退

| 表 | 新增内容 |
| --- | --- |
| client_auth_config | 授权开关、令牌时长、版本，按客户端标识唯一，默认关闭 |
| client_auth_record | 本地用户、来源会话、状态、策略版本、过期与使用时间。state、授权码、令牌摘要分别唯一，未换票的令牌摘要为空 |
| canvas_run_record | 用户与请求号联合唯一，保存整体摘要、预计节点数、授权记录 ID |
| canvas_node_record | 运行与节点键联合唯一，消费订单唯一，前置订单和本地用户索引，保存位置、可选提示词前缀、待处理输入和语音结果 |
| model_price_snapshot | 扩展模式、Token 计量、优惠、体验、最低价与上限、等级、来源及生效版本规则 |
| consume_order_info | 业务标记、免费/促销标记、输入输出用量、差额退回流水 ID；旧记录从原 Terms 快照读取业务 |
| 原配置与活动 JSON | 增加画布、文本、语音与转写开关、活动分类及阶梯条件。授权和计费互不隐含开启 |

初始化沿用 GORM 的 InitBilling → InitCanvas 和 InitAccounts → InitClientAuth。未改历史用户 ID、账户、绑定和创作项目。启动前先按 [收口方案](RELEASE_READINESS.md) 备份数据库、旧程序、配置及加密材料，验证可恢复的副本和大字段大小限制。多实例使用不同 POINT_NODE_ID。先单实例升级，在隔离副本验证历史查询、唯一索引、默认开关和待处理订单，再逐步放行。

回退先关画布新单与活动、客户端授权。保留新版本后台及旧服务绑定直到已受理、未知和待核订单处理完毕，核对差额、活动预算和语音结果。禁止让不了解画布的旧派发器领取画布订单。确认无在途订单后再回退代码，保留新增表和列。若有新资产交易，不可简单恢复旧备份覆盖新增流水。需要灾难恢复时先停写，按备份与增量日志恢复到隔离库，重核真实受理记录与账本后再切换。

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

### 第八阶段迁移和恢复

`main.go` 在积分基础就绪后执行 `InitSegments`、`InitReach`、`StartNotifications`（内部 `InitNotifications`）。增量 AutoMigrate，复用 PointAudit 雪花 ID、时间、操作人和删除字段，策略首次插入关闭默认值，重启不覆盖。生产多实例分配不重复的 POINT_NODE_ID；多实例使用一致的凭据签名配置。没有新增租户字段，无历史用户、积分和模型订单重写。新增表清单如下。

| 表 | 关系与防重 |
|---|---|
| reach_config | scope 唯一，投放版本及策略 |
| reach_content_info | slug 唯一，status 索引，当前版本与配置 |
| reach_content_snapshot | content_id + revision 唯一，保留审批前后版本 |
| reach_image_info | digest 唯一，二进制存放重编码后的图片 |
| reach_event_record | event_key 唯一，按用户与内容、用户与访问号、行为与发生时间索引，保存曝光时间与点击窗口 |
| user_segment_info | 规则、状态、模式和冻结时间 |
| user_segment_snapshot | user_segment_id + revision 唯一 |
| user_segment_rel | user_segment_id + user_id 唯一 |
| notification_config | scope 唯一，策略及启用时刻 |
| notification_preference_config | user_id 唯一，个人营销偏好 |
| notification_task | status + next_run 索引，模板、任务、用户上界及投递断点 |
| notification_record | user_id + event_key + source_id 唯一，未读和任务维度索引 |

内容配置、分群发布和版本写入复用运营事务及 operation_audit_log。弹窗竞争按用户行锁串行，SQLite 先获取写锁。消息独立锁定策略行，投递和进度同事务，失败和完成同事务审计。禁止单独删除投递记录或回退断点。

正式迁移前暂停写入和任务，建立并验证加密的一致性全库备份，包括用户、账本、活动、支付、消息、图片及审计。先在数据库副本双跑迁移，核对历史行数、余额总和、关键索引与默认开关；由单个实例执行后再启动其他实例。回退时关闭内容、消息和营销开关并停止任务，保留新增表与审计，切回兼容版本。若必须还原数据，先隔离增量交易并核账，在独立实例恢复全库同一时点，核对新增交易、发奖和投递去重后再恢复业务。本次仅验证 SQLite 隔离迁移、重启和完整性。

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

## 第九阶段迁移与回滚清单

初始化入口在 `main.go` 的 `InitResources`。积分可用后调用 `InitCommunity`，成功后分别调用 `InitMarket` 和 `InitContests`。模型、账本、用户与历史项目都不做批量改写。单独运行 `cmd/creative-migrate` 只覆盖原创作表，不能代替上述运营初始化。主程序仍可在部分初始化失败时启动，必须检查日志及实际表结构再开放社区。

| 分组 | 新表 | 保证 |
| --- | --- | --- |
| 作品与治理 8 张 | `community_config`、`community_work_info`、`community_media_info`、`creator_profile_info`、`community_rel`、`community_comment_info`、`community_case_record`、`community_log` | 用户与摘要、媒体分块、关系自然键、用户与请求号等唯一约束。配置仅首次建默认值 |
| 模板 6 张 | `market_template_info`、`market_template_snapshot`、`market_favorite_rel`、`market_project_info`、`market_execution_record`、`market_usage_record` | 来源、版本、收藏、独立副本、执行与有效使用分离 |
| 比赛 7 张 | `contest_info`、`contest_snapshot`、`contest_entry_record`、`contest_vote_record`、`contest_score_record`、`contest_result_snapshot`、`contest_prize_record` | 同场作品与摘要、票、评分、名次、预留奖励分别去重 |

相对 `d86af5b5a`，只新增可空列 `contest_entry_record.withdrawal_log_id`，引用屏蔽日志主键。历史行留空，无需填充。规则 JSON 中缺失 `WithdrawOnJudgeBlock` 按关闭处理。退赛记录仍占名额，统计参与人次保留历史事实。测得 SQLite 新表共 36 个索引，最长索引名 55 字符。新增列和原有字段逐行比对见 [测试报告](TEST_REPORT.md)。

1. 上线前用目标数据库脱敏副本检查字符集、表锁、索引、可用空间、备份和恢复耗时。对业务库做一致性备份并保存应用版本、策略、活动、订单、冻结、账本、比赛与消息任务基准。多实例先让单个迁移进程完成结构变更，逐项核对日志。需确认原有积分节点 ID 不冲突。
2. 保持新入口关闭。先核对表和列，再核对历史行、索引与权限。所有实例支持新规则后才能启用带退赛条款的比赛。混跑旧实例会忽略新列。监控媒体写入、屏蔽操作涉及的投稿检索、锁榜与活动事务耗时。
3. 回滚时先停发新活动、暂停相关比赛、关闭社区和关联投放，记录在途任务，核对预留、到账与重试状态。保留表、列和审核证据，不删表，不改写历史积分。回退到不认识退赛标记的版本时禁止重新开放受影响场次。涉及数据恢复时先在独立实例演练，逐笔核对备份后新增的订单、积分与消息，禁止直接覆盖发生新交易的业务库。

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

## 十期迁移证据

|隔离引擎|基线初始化 / 第十期升级 / 重启，秒|核查|
|---|---|---|
|SQLite|2.07 / 1.41 / 1.41|原用户 1–10，素材 8001 与图片 9001 仍归用户 3，三个索引完整。人为同名对象引发中途建索引失败，排除合成冲突后成功续迁。|
|MySQL 8.0|2.76 / 3.29 / 2.49|10 用户，6 条原生成记录属 3、4，1 条积分记录及 3 个索引。|
|MySQL 5.7|1.87 / 2.54 / 2.45|同上，amd64 镜像。|
|PostgreSQL 17|2.54 / 5.76 / 5.28|同上。|

使用 6e85006e4 源码与当前版本的 Go 测试入口，包含全部创作与运营模块初始化、模拟用户准备和测试 HTTP 起停。耗时含夹具，不能折算为纯 DDL 或生产停机时间。新索引 idx_users_created_at、idx_activity_event_record_kind_occurred_at、idx_consume_order_info_freeze_id。存量表大时 SQLite 争写、MySQL 元数据锁和 PostgreSQL 普通建索引可阻塞写入。预留覆盖完整备份、最慢副本迁移、验证与恢复的独占维护窗口，时长必须按同规模副本实测决定。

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
