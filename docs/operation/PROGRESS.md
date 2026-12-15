# 友画运营一期进度

- 审查完成。只读检查 Git、认证、模型服务、路由、任务恢复、数据库和测试。工作区干净，远程与本地 yunb-creative 同为 dac5488ad89029b1e04edbd3193d6c4d401c7175。未修改源码。下一步创建分支。
- 方案与分支完成。远程和本地均无同名目标，从上述基线创建 yunb-creative-operation。新增本目录六份文档。已核对分支切换结果。待实现认证拆分、权限、积分和验证，下一步拆分认证。
- 认证完成。controller/user.go、service/creative_auth.go 分离请求、原站编排与会话，复用 common 原站适配器、绑定及密钥存储。go test ./controller ./model ./common 通过。尚未实现运营权限，下一步增加角色白名单。
- 权限中间件完成。common/constants.go、middleware/auth.go、ARCHITECTURE.md。静态核对 UserAuth 每次回源和显式角色白名单，HTTP 矩阵待路由接入验证。下一步建积分表。
- 模型完成。model/point.go、main.go 独立初始化四张表，发放和其他操作共用 point_record，按批次写 point_flow。核对两份表设计文档、雪花主键与索引；方言与事务待验证。下一步实现结算和查询。
- 结算服务完成。model/point_ledger.go。静态检查同账户写入顺序、到期、重复请求、余额上界和回滚路径。运行验证待完成。下一步接入受限路由。
- HTTP 接入完成。controller/points.go、router/creative_api.go。静态检查本人查询只取会话，管理写入经过两层角色校验。下一步运行测试及并发验证。
- 原有 Go 回归完成。go test ./... 返回 0，含登录、绑定、素材、模型目录、视频任务恢复。现有测试没有覆盖新积分事务，下一步通过临时集成程序验证；不在仓库增加单测。
- 临时 SQLite 集成验证通过。四路重复发放仅一笔、两路扣 80 后余额 20、过期与退回、触发器回滚、溢出、HTTP 权限和积分表故障下登录/个人信息/退出均通过。未改仓库测试文件。下一步补充竞态检测和接口验证。
- 模拟凭证同步、模型目录、图片生成在积分故障下通过，临时程序启用 -race。Apifox 本地快捷请求 GET /api/status 得到 200，匿名 GET /api/operation/points/1 得到 401。已完善 DATABASE.md、API.md。下一步复核审计日志、认证边界并复测。
- 复核完成。common/utoken.go 分离口令校验与取 Key；model/point_ledger.go 避免首次幂等查询产生预期外的 not found 日志，显式记录 replayed；controller/points.go 拆开请求映射。git diff --check 通过。下一步最终复测。
- 最终复测完成。临时程序 go run -race 及 go test -count=1 ./... 均返回 0。素材列表测试按 controller/source_asset.go 原有 assets 响应修正临时断言；未修改业务接口。详情见 TEST_REPORT.md。已关闭 Apifox 回环服务。
- 一期交付待人工验收。已在 docs/operation 下完成六份文档，工作区保留未提交变更。剩余验收项为双数据库实测、跨实例、页面及完整视频链路。未进入活动规则引擎，不提交、推送、合并或部署。

## 二期（以下各条均为 yunb-creative-operation，基线 dac5488ad）
- 2A 审查完成。git status -sb -uall、git rev-parse HEAD 确认一期 6 个已跟踪变更和 10 个新增文件均保留。已复核六份文档、实际认证/积分/前端白名单。原有 root 不具备原站登录绑定，需显式初始化；临时 MySQL 8 容器 yh2-D04KSvyy 已启动。仅本文件变更，无接口或迁移。下一步永久测试和首个超管。

- 2A 账本验证完成。新增 model/point_ledger_test.go，无正式表和接口变化。go test ./model -run TestPoint 在 SQLite 与临时 MySQL 8 均通过，MySQL 另起两个进程并发扣减，20 分仅扣一次 15。下一步超管初始化。

- 2A 权限完成。model/operation_audit.go、cmd/operation-root/main.go、model/point_ledger_test.go。operation_audit_log 将在 2B 迁移，无公网入口。go test ./model ./cmd/operation-root -run TestOperation 通过。PostgreSQL 未实测。下一步 2B。

- 2B 模型与生命周期完成。model/activity.go、model/point.go，新增设置、活动、版本、事件、进度、奖励、风控、审计、清算九表定义，暂未启用迁移。go test ./model -run TestPoint 通过。下一步设置与生命周期测试。

- 2B 完成。model/activity.go、activity_test.go、docs/operation/{DATABASE,DEPLOYMENT,ARCHITECTURE}.md。go test ./model -run TestActivity 及回环 MySQL Test(Point|Activity) 通过。九表可迁移，无新 HTTP。下一步 2C 事件和预算。
- 2C 事件与任务实现。model/activity_engine.go、activity_test.go。使用 2B 表，无 HTTP 变更。SQLite go test ./model -run TestActivity 通过，验证并发预算与重复事件。下一步核对 MySQL 和奖励发放。

- 2C MySQL 验证完成。go test -count=1 ./model -run TestActivity 在 MySQL 8 通过，docs/operation/{ACTIVITY_RULES,EVENT_CONTRACT}.md 已记录。下一步 2D 事务内复用账本。

- 2D 账本接入完成。model/point_ledger.go、activity_reward.go。发放、审批、人工调整、清算与账本共事务，无新增表和 HTTP。go test ./model -run TestActivity 等通过，尚需发放故障重试测试。下一步登录与创作事件恢复。

- 2D 完成。main.go、controller/user.go、service/operation.go、model/activity_engine.go、activity.go、activity_test.go。补充事件业务对象索引，登录限时落库，导演成功记录补采。go test ./model ./controller ./service -run TestLogin 等通过，三种发放与清算验证通过。图片工作台无稳定任务 ID 暂不发奖。下一步 2E。

- 2E 统计与写保护完成。model/operation_query.go、middleware/auth.go、controller/points.go、router/creative_api.go。人工写入要求 reason、confirm 和 X-Operation，数据库无变化。go test ./model ./middleware -run TestActivity 通过。下一步接入用户和管理路由。

- 2E 完成。controller/operation.go、router/creative_api.go、model/point.go、operation_http_test.go。新增 /api/operation/admin 和 user 读写接口。go test . -run TestOperationHTTP、MySQL Test(Point|Activity) 通过，覆盖降权、跨站拒绝、故障下创作登录。下一步 2F。

- 2F 路由、表单和控制台首轮完成。web/default/creative/pages.json、src/components/profile-dropdown.tsx、routes/_authenticated/operation.tsx、routeTree.gen.ts、features/operation 下五文件。无库表与接口变化。bun run build 和 typecheck 通过，lint 存在花括号问题，下一步修复和中文文案。

- 2F 首轮构建完成。src/i18n/locales/{zh,en}.json 与 features/operation。bun run typecheck、bun run build 通过，oxlint 无 error，剩 4 项模板字符串 warning。无表和接口变化。下一步 2G Chrome 和服务重启验收。

- 2G 首轮验收。新增 tests/operation-browser.mjs。go test -count=1 ./...、go test -race -count=1 ./model ./router . 均通过。Chrome 在独立测试服务完成登录、20/7签到、改50、单活动/分类/全局切换、预算、审计、普通用户和运营权限测试。首轮下拉选择器定位已修正。无 DB/API 变化。下一步重启验证与补充用例。

- 2G 复核修正。model/activity.go、activity_engine.go、service/operation.go、controller/operation.go。新增 Opened 分类开启时间、上次登录和角色事实，登录只做限时追加，延迟事件按发生时刻查版本，福利 join 要求 request_key。SQLite TestActivity 和路由注册通过。下一步专项补测和重启。

- 2G 新增 model/activity_test.go 首次/历史/回归、断签、时区、指定福利、导演成功恢复用例，go test ./model -run TestActivity 通过。operation_http_test.go、tests/operation-browser.mjs 扩展异常注入与模拟视频，仅测试库新增样例分镜。下一步同库重启。

- 2G 重启验收通过。tests/operation-browser.mjs 已修正多标签定位。YH_RESTART=1 运行返回 0，验证配置和历史余额、异常重试、二次重试拦截、关闭全局时视频提交/轮询成功及七个页面加载。模拟视频转存 404 走保留原链接分支，无真实转存。下一步补充已发布变更申请、单用户汇总。

- 2G 补强服务端。model/activity.go、operation_query.go、point.go、activity_test.go、controller/operation.go、router/creative_api.go。activity_info 增加 proposal，新增 propose/accept/decline/account。SQLite TestActivityProposal 等通过，审批保留最新开关。下一步接入页面。

- 2G 页面补强完成。features/operation/{Editor,Records,index}.tsx、lib/api.ts、i18n/locales/{en,zh}.json。新增申请差异、审批及单用户余额/获得/扣减/过期/退款汇总。bun run typecheck、build、增量 oxlint 和 MySQL go test -race 均通过。下一步全新库最终复测。

- 2G 最终版独立测试库两轮 Chrome 验收通过，首次与重启脚本退出 0。tests/operation-browser.mjs 增加个人积分汇总验证，API.md、ADMIN_GUIDE.md 记录接口和操作步骤。无额外表变动。下一步审计与风控回滚复核。

- 2G 审计、开关和跨进程验证完成。model/activity_test.go 增加审计失败回滚、风控、双进程抢占同一预算。隔离 MySQL 8 go test -race -count=1 ./model -run Test(Point|Activity) 通过，go test -count=1 ./... 11 包通过，六包 -race 全通过。未改表或接口。下一步清理测试容器并汇总文档。

- 2G 交付完成。yunb-creative-operation，基线 dac5488ad89029b1e04edbd3193d6c4d401c7175。更新 ARCHITECTURE.md、DATABASE.md、EVENT_CONTRACT.md、DEVELOPMENT_PLAN.md、TEST_REPORT.md、PROGRESS.md，新增 DELIVERY.md。无额外数据库或接口变更。git diff --check 通过。已停止临时服务和隔离容器。未验证 PostgreSQL、真实媒体转存与逐页全流程，未提交、推送、合并或部署。停止开发，等待人工验收。

## 三期 2026-12-15 · yunb-creative-operation · dac5488ad
- 3A 审查。git status -sb、git rev-parse HEAD、rg 调用方及文档复核完成，44 个既有文件均属于前两期。Records.tsx 已带 reason、confirm、操作请求头。登录失败无重试，展示独立于执行，既有资格不随关闭失效。未变更表或接口。下一步补登录重试和受众校验。

- 3A 完成。service/operation.go、model/activity_engine.go、model/operation_query.go。登录失败最多三次后台原键补写，历史用户不可见新人见面礼。go test ./model ./service -run TestActivity|TestLogin 退出 0，service 无匹配测试。无表或接口变化。进程退出前未落库事实仍可能丢失。下一步 3B。

- 3B 完成。model/rewards.go、controller/operation.go、router/creative_api.go 新增本人 GET wallet，拒绝跨用户 user 参数。web/default/creative/pages.json、src 下 app-header、profile-dropdown、routeTree.gen、routes/_authenticated/rewards、features/rewards/{api,WalletLink,index} 接入余额与导航。无表变化。bun run build、bun run typecheck 通过。下一步签到与资格状态。

- 3C 查询完成。GET /api/operation/user/benefits 返回业务日、进度、日历、最近资格和具体限制。model/{activity_engine,rewards}.go、controller/operation.go、router/creative_api.go。共用 rewardLimit，表不变。go test ./model -run TestActivity 通过。下一步接用户页面。

- 3C 页面完成。features/rewards 下 Actions、Activities、api、index 已接入真实签到、业务日七日历、任务进度、指定福利、领取和导演跳转。bun run typecheck 通过。未新增表或写接口。下一步历史查询及详情。

- 3D 查询完成。model/rewards.go、controller/operation.go、router/creative_api.go 新增 ledger、participations，按快照取来源。operation_http_test.go 增加四接口跨用户拒绝、统计与批次断言。沙箱阻止回环监听，授权后 go test . -run TestOperationHTTP 通过。未改表。下一步明细及规则 UI。

- 3D 完成。新增 Statement.tsx、Rules.tsx、use-participation.ts，调整 features/rewards、en/zh 文案。积分批次与四类流水可按日期分页筛选，历史资格可领取。无新接口或迁移。修复首轮组件导出和花括号 lint 问题，增量 oxlint、bun run typecheck、build 通过。下一步 3E 联动验证。

- 3E 服务端联动完成。model/activity_test.go 新增 TestActivityBenefits，go test ./model -run TestActivityBenefits 通过。验证指定展示位置、日预算、本人签到日与领取、隐藏、总开关关闭后历史资格及原名对账。无表/API 变化。浏览器联动留 3G。下一步创作结果复核。

- 3F 完成。model/activity_engine.go 对导演成功采集与首次判断统一排除空白链接。docs/operation/EVENT_CONTRACT.md 记录未接入业务的确认依据与方案。go test ./model -run TestActivityDirectorRecovery 通过。无新增表、生产调用或协议变化。下一步 3G。

- 3G 首轮。operation_http_test.go、tests/operation-browser.mjs 增加过期批次和移动端真实用户场景。go test -count=1 ./... 11 包通过，六包 -race 通过。全量 bun run lint 命中 32 个既有文件的 44 个错误，改动范围未命中。Chrome 首轮受外部资源阻塞，已限制测试浏览器只访问本机。第二轮发现 390px 横向溢出，app-header.tsx 已适配，bun run build 通过。下一步重跑。无表或接口变化。

- 3G 移动端验收通过签到、20 改 50、批次、隐藏、开关、指定名单、领取、失败重试。修复 model/rewards.go 当日受限被签到标记遮挡，连续天数与任务里程碑分离，model/activity_engine.go 复用单次页面全局统计。go test ./model -run TestActivity、前端增量 lint/typecheck 通过。重启脚本曾误引用首轮页面，已在 tests/operation-browser.mjs 修复。新增 USER_REWARDS_GUIDE.md、FRONTEND_DESIGN.md，补 API.md。下一步全新库两轮复测。

- 3G 验收完成。隔离 SQLite 两轮 Chrome 验收退出 0，包括移动端用户、配置热更新、同库重启、模拟异步视频、异常重试和七个旧页面。最终 go test -count=1 ./... 和六包 -race 通过。Apifox 本地 status 200，测试服务自动停止后重启补验匿名 wallet 401。服务已关闭。全量 Lint 既有错误待专项处理。下一步文档和一次本地提交。

- 3G 交付。docs/operation/TEST_REPORT.md、DELIVERY.md 已写入 27 项场景、复现方式和范围。增量 oxlint 与新增页面格式检查通过，全量 lint 仍有 44 项既有错误。git diff --check 通过，无新增迁移。按最新授权将三期累计的 57 个相关文件仅提交本地一次，随后停止等待验收。

## 四期 2026-12-15 · yunb-creative-operation · 6dd97c3b5
- 4A 完成。检查分支、源码、已有文档和两份表规范，新增 MODEL_BILLING.md。model/activity_test.go 修复三期测试共享 MySQL 的残留活动与固定版本假设。临时 MySQL 8 go test -race -count=1 ./model -run Test(Point|Activity|Billing) 通过。无表或接口变更。下一步 4B。

- 4B。model/billing.go、billing_test.go 定义 model_billing_config、platform_service_snapshot、model_price_snapshot（未启迁移），权限、加密指纹、价格版本、整数规格校验。controller/creative_image.go、service/director/relay.go 新增原轨开关，pkg/modelclient/client.go 固定已校验 DNS 地址。go test ./model ./controller ./service/director ./pkg/modelclient -run TestBillingUnits 通过，后三包仅编译。无 HTTP 变更。下一步 4C。

- 4C 完成。model/{consume,billing,billing_test,point_ledger,activity_reward,rewards,operation_query}.go。新增 consume_order_info、consume_order_log 定义，复用 point_flow 冻结，settle 零余额变动，release 原路退回，禁止人工退款引用冻结。SQLite go test ./model -run TestBilling 和隔离 MySQL -race 同组通过，两进程仅一个预算预留。无 HTTP 变更。下一步 4D。

- 4D 核心完成。main.go、service/billing.go、model/consume_task.go、model/billing_test.go。启用五表初始化、提交权和查询租约、独立视频轮询、成功导演结果同事务写入、未知转人工核账。SQLite go test ./model -run TestBilling 通过，覆盖变价、取消、冻结中到期与异常重复退款。当前只支持返回 HTTPS URL 的平台。下一步 API 与管理入口。

- 4E 接口。controller/billing.go、router/creative_api.go 新增 /api/billing 与 /api/operation/billing 目录、报价、提交、订单、核账、服务、价格、验证、成本及策略入口，model/rewards.go 的 wallet 增加 Frozen。无额外迁移。go test ./controller ./router ./model -run TestBilling 通过（前两包编译）。下一步控制台。

- 4E 完成。web/default/src/features/operation/{Billing,BillingOrders,index}.tsx、i18n/locales/{en,zh}.json 增加五个菜单、预览、验证、编辑与历史、筛选、核账审计和成本分列。bun run typecheck、增量 oxlint 通过。无额外表和接口变化。下一步 4F。

- 4F 完成。web/default/src/features/director/{director-list-page,PointStudio}.tsx、features/rewards/{Consumption,Statement,index}.tsx、api.ts、routes/_authenticated/rewards.tsx、en/zh 语言包。视频工厂独立积分入口，报价确认、消费记录及资产刷新。bun run typecheck、增量 oxlint、build 通过。未接工作台直出或项目内部批量调用。下一步 4G。

- 4G 首轮浏览器。billing_http_test.go、operation_http_test.go、tests/{operation-browser,billing-browser}.mjs。GO 测试服务 SQLite + 双回环，Chrome 首次和重启脚本均退出 0。300 签到、20 正常、422 退回、504 未知冻结 20、视频冻结 250、关停轮换后原凭证结算、无重复提交。无生产调用。下一步补超时与并发覆盖。

- 4G 并发。model/billing_test.go 增加同用户双报价抢 30 分、手工结算与实付成本重复登记。临时 MySQL 8 执行 go test -race -count=1 ./model -run 'Test(Point|Activity|Billing)' 通过（11.266s）。服务限频、成本登记和奖励风险提示更新，前端增量检查与构建通过。下一步核对网络超时。

- 4G 网络与回归。service/billing_test.go 新增回环上游完成后触发客户端取消（DeadlineExceeded 原因）及部分结果测试。全仓 go test -count=1 -timeout 120s ./... 有测试的 11 包通过，相关七包 -race 通过。tests/billing-browser.mjs 最新两轮 Chrome 通过。下一步复核三期回归并写交付报告。

- 4G 兼容回归。三期 tests/operation-browser.mjs 首次与重启均通过，覆盖活动、登录、异步视频及七页。Apifox 对 127.0.0.1:38762 的 status 为 200，匿名 billing/orders、operation/billing/services 均 401。已停止临时 MySQL 容器。下一步归档。

- 4G 运维文档。新增 MODEL_PRICE_RULES、CONSUME_ORDER、POINT_FREEZE、COST_CONTROL、BILLING_ADMIN_GUIDE、BILLING_RECOVERY 六份说明。核对价格单位、状态、权限及恢复边界。下一步汇总交付清单。

- 4G 完成。同步 docs/operation 下 API、DATABASE、TEST_REPORT、ARCHITECTURE、DEVELOPMENT_PLAN、EVENT_CONTRACT、ACTIVITY_RULES、FRONTEND_DESIGN、USER_REWARDS_GUIDE、ADMIN_GUIDE、DEPLOYMENT 和 DELIVERY。交付报告列出 24 项与 53 个变更文件。git diff --check 通过，暂存区为空。风险为真实上游主体、协议、账单和未测数据库版本。停止等待人工验收。

## 五期 2026-12-15 · yunb-creative-operation · 6dd97c3b5

- 5A 审查。git status 显示四期 53 文件，git diff --check 通过。检查 20 份运营文档、表规范与工作台共用 generateImageBatch、导演 relay、平台 RunConsumption。计划按逐张订单接入本地上传图，拒绝无可信规格或结果的任务。未读取 .env。

- 5A。model/{billing,consume,consume_task,image_input}.go、service/billing.go、router/creative_api.go、controller/billing.go、前端 workbench 模型选择与 api、PointStudio、Billing。新增 image_input_snapshot，报价与提交扩展 Business、Size、Images，逐张确认，仅支持本地 PNG/JPEG，终态清空输入。go test ./model ./controller ./router -run TestBilling 通过（后两包仅编译）。套图后续远程锚图暂不支持。下一步邀请。

- 5B 核心。model/{activity,activity_engine,growth}.go、service/operation.go 新增 invitation_rel、签名邀请码、首登与创作/任务事实、双边和阶梯奖励、恢复扫描。复用 advanceTask。go test ./model -run 'TestActivity|TestBilling' 通过，专项与 HTTP 待 5F/5G。下一步兑换。

- 5C。model/voucher.go、activity.go 迁移 voucher_info、redemption_record。批次复用 voucher 活动。128 位随机、仅留摘要尾号，预检不占用、确认锁内复核并同步记账。go test ./model -run TestActivity 通过。下一步批量任务。

- 5D。model/{activity,growth,benefit_task,voucher}.go 新增 benefit_task。注册/活跃/作品/角色及用户筛选、范围预览、摘要复核、按用户短事务与重试、暂停复查。go test ./model -run TestActivity 通过。下一步推广与增长接口。

- 5E。model/activity.go、activity_engine.go、growth.go、前端 Editor、schema、Activities。连续创作按日去重，指定任务白名单，复用累计任务、阶梯多活动、模型版本排期与召回。缺少可信客户端证明，禁发 client。静态核对用户主动入口不可构造创作事件，联调待 5G。

- 5F 接口。controller/growth.go、router/creative_api.go、model/growth.go 接入本人 growth、invites、redeemed、bind、check、redeem，后台查询与 growth 动作，复用风控和审计。go test ./model ./controller ./router -run TestActivity 通过，后两包编译。下一步界面。

- 5F 页面。operation/{Growth,Editor,index,Billing}、lib/schema、rewards/{Growth,Activities,index}、sign-in 路由和中英文资源。配置、一次下载、预览确认、历史、邀请码跨跳转、兑换及统计。bun run typecheck、主要组件 oxlint、build 通过。下一步浏览器和跨进程验证。

- 5G 首轮。tests/{growth-browser,operation-browser}.mjs、model/growth_test.go。SQLite TestGrowth 通过。Chrome 首轮发现空邀请记录为 null 导致渲染失败，controller/growth.go 改为空数组。复测邀请跨登录绑定、13+4 奖励、兑换 10、批量 10、角色与重启均通过。下一步 MySQL 和高级场景。

- 5G 补充。隔离 MySQL 8 go test -race -count=1 ./model -run 'Test(Point|Activity|Billing|Growth)' 首轮 15.760s 通过。model/growth_test.go 验证暂停/失败重试、竞争与回滚、图片签名和清空。修正工作台使用真实 2K/4K 尺寸（原页面无 1K），套图锚点只允许本人同服务已结算订单，模型失效不回落。tests/growth-browser.mjs 及回环夹具验证 2K PNG 订单从 14 结算到 4，重启通过。四期回归两轮通过。

- 5G 复测。增加历史首登拒绝、客户端拒绝、首次创作与失效兑换测试。MySQL 8 -race 同组复跑通过（51.435s），29 个 TS/TSX 增量 oxlint、bun --no-env-file run typecheck 和 build 通过。全仓普通测试 11 包通过，首次全仓竞态与前端重建同时执行，根包 go:embed 找不到尚未写出的 dist/index.html，待构建完成后按序复跑。

- 5G 复核。构建完成后 go test -count=1 -timeout 120s ./...、go test -race -count=1 ./... 各 11 包通过。三期移动端、异步视频、七页回归和重启通过，已清理临时 MySQL 容器。新增 GROWTH.md、更新 API 和 DATABASE。下一步 Apifox 验证与最终清单。

- 5G 交付。自动审批额度用尽，额外启动 Apifox 专用回环夹具的命令未执行，未绕过审批。已同步 TEST_REPORT、DELIVERY、GROWTH、API、DATABASE 和已有架构、计划、规则、事件、操作与部署说明。git diff --check 通过，工作区四五期共 83 项，未暂存。详见 DELIVERY 第五阶段 22 项。剩余 Apifox、真实供应商和其他数据库验证不计通过。停在人工验收。

## 六期 2026-12-15 · yunb-creative-operation · 6dd97c3b5

- 6A 核对 83 项未提交改动、21 份运营文档、两份数据库规范、认证与绑定、积分及模型订单、活动与管理权限。git diff --check 通过。原站凭证按绑定同步，不能拿 users.email 自动认领；原批次无来源/用途/支付归属，必须新增元数据并按来源原批次回收。模拟渠道仅测试程序注入。新隔离 MySQL8 容器已启动，仅回环，未读 .env。下一步 6B 认证和供后续联调的模型契约。

- 6B/6C 接线中。model/account.go 已落地凭据、验证码与会话基础。model/commerce.go 增加商品、不可变版本、全局配置及交易数据结构，model/point.go、point_ledger.go、activity_reward.go 为现有批次添加来源、用途和支付订单，禁止人工调账使用内部键。完成 gofmt 和调用点检查，尚待接入签名支付和测试。

- 6C/6D 商城、支付、退款和对账主体已接线。model/{commerce,commerce_query,payment}.go、internal/payment、internal/paytest、service/commerce.go、controller/commerce.go、router/commerce.go、main.go 新增商品与快照、订单与状态日志、通知、退款记录，复用 operation_audit_log。通过 go test ./model ./controller ./router -run '^TestPointLedger$'。6E 会员 SQLite 5 个用例首次 -race 通过，6F 在原 /operation、/rewards 接好账户和商城标签。待跑签名异常、MySQL 竞争和浏览器。

- 6B 已接入账户策略、原站重验绑定、独立密码、密码重置、会话和权限查询。model/account*.go、controller/account*.go、router/account.go、middleware/auth.go、controller/user.go、前端 Account/Accounts、ACCOUNT_AUTH 与 ACCOUNT_MIGRATION。隔离账户及原站回归通过。6E model/membership*.go、member_events.go、consume.go 和活动/定价编辑器、MEMBERSHIP 与 ENTITLEMENT，7 项会员 SQLite -race 通过。6F 新增 Commerce/ProductEditor、shop/、Shop、COMMERCIAL_ADMIN_GUIDE；类型检查、构建通过。浏览器已跑到模拟全额退款和财务页，净收款 3499 分，已将汇总字段切到整数字符串避免 JS 精度损失，补充退款冻结显示，正复测重启。

- 6G 第一轮。六期 Chrome 登录升级、充值/赠分、重复通知、20→10 模拟图片、会员、全额退款及重启到期均通过，三四五期 Chrome 两轮均通过。Go 全仓普通及 -race 各 11 包通过；SQLite TestCommerce 五项 -race 通过。回环 MySQL 8 TestCommerceRace 通过，初次合跑 TestBillingRecovery、TestBillingConcurrentFreeze、TestGrowthWorkbench 被上轮会员报价测试的排队订单干扰。已将 model/membership_test.go 改为验证后走 DecideOrder 正常取消，准备在全新内存盘重新跑整组。

- 6G 补充。全新隔离 MySQL 8 七组共 37 项通过（38.464s）。Apifox 回环 /api/status、/api/account/config 200，原站开启、独立与注册关闭，/api/shop/orders、/api/operation/shop/finance、/api/operation/billing/services 匿名访问均 401，服务已关闭。补齐商品 BonusScope、活动 PointScope、人工 grant scope、部分退款只审核、账户布尔列规范，新增商品库存/分用途/到期与部分退款测试。再次全新 MySQL 共 39 项 -race 通过（45.787s），TestCommerceRace 3.22s。最终 tsgo、42 个文件增量 oxlint、build、全仓 Go 与 -race 各 11 包、六期 Chrome 首轮和重启均通过。下一步旧功能最终回归与文档交付。

- 6G 交付核对。补充 commerce_http_test.go、tests/account-browser.mjs、tests/shop-browser.mjs 的历史素材归属、跨用户隔离和回调 HTTP 路由验证，篡改金额 400，合法重复通知无重复入账。六期 Chrome 重跑与重启通过，全仓 go test -count=1 -timeout 120s ./... 和 go test -race -count=1 ./... 最后复核各 11 包通过。三四五期 Chrome 各两轮通过。已新增八份专题说明并更新 API、DATABASE、TEST_REPORT、DELIVERY、ARCHITECTURE、DEVELOPMENT_PLAN、DEPLOYMENT 及相关操作文档。工作区 131 个路径含既有四五期，暂存区空，未提交、推送、合并、部署。没有遗留测试进程或本次临时 MySQL 容器。下一步仅人工验收。正式渠道、真实邮件投递、付费模型及其他数据库未验收，详见 DELIVERY 第六阶段第 22–24 项。

## 第六阶段收口审查 · 2026-12-15

- **基线保护**　已核对 yunb-creative-operation、6dd97c3b5c765bd1b5c89702359da9cfd65db7cd，原暂存区为空。为 63 项跟踪修改、68 个新增文件逐一记录初始校验值。按领域通读收口前全部 29 份运营文档，核对路由、业务、后台任务、迁移与验收脚本。
- **账户**　controller/account.go、middleware/auth.go、model/account*.go、web/default/src/lib/api.ts、登录页及中英文词条补充实时权限、目标与设备复核、验证码更新、旧 Cookie 提示。operation_http_test.go 和 tests/account-browser.mjs 用旧签名验证 401、提示及重登。空库演练复现 root 占位用户阻断管理员切换，model/main.go 移除默认弱口令及日志，model/account_admin.go 只豁免从未使用且无任一登录绑定的其他 root 占位记录。隔离 SQLite 复测切换成功，真实管理员无备用路径时仍拒绝。
- **交易和资产**　model/commerce.go、payment.go、membership.go、point_ledger.go 区分新增与更新，避免雪花主键或商品编码碰撞覆盖，锁内限制重复通知补偿，整段逾期的待交付会员转核对，释放重放核对原冻结。用第三阶段批次结构连续两轮迁移，75 → 50 → 75，异单重放被拒。
- **模型和活动**　model/billing.go、consume*.go、service/billing.go、PointStudio、use-workbench-models 统一目录和报价折扣，处理任务串号、过期排队、密钥及重复链接。model/activity_engine.go 按事实时版本排序并修复注册欢迎匹配。运营 Growth.tsx 修复两个表单提交按钮，tests/growth-browser.mjs 验证真实下载、核销后检索及脱敏。
- **首次验证**　前端类型、43 文件增量 Lint、构建、Go 全仓及竞态、独立 MySQL 8 的 39 项、Chrome 三至六期各两轮已通过。Chrome 初次定位 main 与搜索按钮存在歧义，限定余额文本和兑换码表单后复跑。上述验收早于最后的空库占位修复。下一步在最终代码复跑，复核敏感信息、暂存内容及交付记录，只在通过后创建一次本地提交。
- **最终复测**　空库占位修复后重新执行全仓与全仓竞态，各 11 包通过。重新创建独立 MySQL 8 内存盘，最终 39 项通过，39.058 秒。另核对重复商品编码不会覆盖现有上架商品。六期浏览器两轮复跑通过。Apifox 新一轮 2 个公开 200、5 个匿名 401。回环测试服务和容器已停止。
- **交付范围**　新增 RELEASE_READINESS.md，同步 DELIVERY、TEST_REPORT、账户、冻结和恢复说明。相对父提交共 134 项，原 131 项均在范围内。测试输入及临时数据库、口令、日志与构建缓存不纳入提交。用 `git log -1 --diff-filter=A --format='%H %P' -- docs/operation/RELEASE_READINESS.md` 定位本次节点。下一步为人工验收与生产条件复核，不开展第七阶段。
