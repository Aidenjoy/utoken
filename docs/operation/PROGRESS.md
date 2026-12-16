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

### R1 · 2026-12-16
已记录基线、738 份源码及脚本扫描、调用链和风险，见 docs/refactor/{ARCHITECTURE_REVIEW,REFACTOR_PLAN,DEFECT_REGISTER}.md。尚未运行回归。下一步按风险隔离领域入口和修复文件访问。

### R2 · 2026-12-16
controller/billing.go 采购聚合移入 model/billing_query.go，model/consume_task.go 统一候选集，service/billing.go 改为单行探测。计费与画布筛选测试通过，controller 该筛选无用例。提前修复导演参考图归属，临时文件验证通过。R7 基线测到 8 次版本查询。下一步收口注册、积分和活动事件。

### R3 · 2026-12-16
已收口 PointLedger、Subject、EventV1、注册登录事件与导演证据，沿用历史事件键、积分批次和保存点。活动批量读取修复了首轮联测暴露的会员编码和定向注册 ID 遗漏。go test -count=1 -v ./model 通过，版本查询由 8 降到 1。详见 SERVICE_CONTRACTS。下一步核对表归属和多数据库结果。

### R4 · 2026-12-16
DATA_OWNERSHIP 列出 99 个表名和关联、责任、拆分依赖，未改库。下载路径复用受保护 HTTP 客户端。MySQL 8.0.46 独立临时库 model 包通过。PostgreSQL 第一次会员用例混入上一用例的 8 个活动，改为一例一 schema 后 7 项通过；无业务条件放宽。下一步统一生成回写。

### R5 · 2026-12-16
model/director_completion.go 与 service/director 图片、视频回写改为同事务，登记失败回滚。对齐页面单次 1–8 个视频，0 仍默认 1，排队及轮询检查状态，校验首尾本地帧归属。pkg/modelclient 限长读取，查询复用连接。导演、归属、模型客户端、视频恢复筛选通过；controller 筛选无测试。网络调用与存储非数据库事务，仍需关注孤立文件与受理未知。下一步前端隔离请求。

### R6 · 2026-12-16
web/default/src/lib/operation-client.ts 统一运营读写，用户侧支付、比赛和模板等移除对后台写客户端的依赖。修正取消信号串用、目录按账号缓存和登出清理，解除命令菜单依赖环。全量 Lint 首轮 44 个错误，在临时副本检查后逐项修正，未改规则。最终类型检查、全量 Lint（15 条警告）、生产构建通过。下一步复核性能与七套浏览器流程。

### R7 · 2026-12-16
性能对照记录在 PERFORMANCE_REPORT。活动版本 SQL 8→1，连续目录查询 TCP 连接 2→1，独立鉴权头验证通过。未测线上延迟。下一步跑完整 Go、竞态、依赖门禁和浏览器重启套件。

### R8 · 2026-12-16
tests/module_boundaries_test.go 增加依赖检查。model/point_ledger.go 恢复注册严格插入，防止与已有积分账户冲突时继续注册。model/migration_regression_test.go 保留重复迁移验证。全仓 Go 和 race 各 11 个测试包通过，MySQL 8 多进程及竞态、5.7 utf8mb4、SQLite、PG17 定向迁移和业务回归通过。七组浏览器首次和重启通过，建账调整后复跑 BASE、SHOP。原始 MySQL 5.7 字符集不能保存中文，见 REGRESSION_REPORT。下一步输出 R9 拆分条件和最终交付。

### R9 · 2026-12-16
EXTRACTION_PLAN.md 列明未来提取批次、身份映射、接口替换、事务边界、投递补偿、影子读取与回退门槛。实际代码仍为同库模块化单体，未实施远程服务、租户或物理分库。验收范围与限制见 REGRESSION_REPORT.md、REFACTOR_DELIVERY.md。下一步统一人工验收，本轮停止开发。
