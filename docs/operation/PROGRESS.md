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
