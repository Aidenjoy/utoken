# R8 回归记录 · 2026-12-16

基线 yunb-creative-operation 6e85006e4 加本地未提交代码。测试使用回环模拟服务、空白临时库和无项目环境文件的构建副本。没有连接现有验收库和生产库，没有调用真实模型、支付、邮件或云存储。下面记录自动化结果，人工验收仍待执行。

## 命令与证据

|检查|实际结果|
|---|---|
|`go test -count=1 -timeout=180s ./...`|11 个有测试的包通过，model 4.145s。没有用例的包不算覆盖|
|`go test -race -count=1 -timeout=240s ./...`|同 11 包通过，model 26.846s，未报告数据竞争|
|`go test ./tests -run TestOperationBoundaries` 对应架构测试|包含在以上两次全仓运行，范围见 MODULE_BOUNDARIES|
|`go test -tags migrationcheck -count=1 ./model -run '^TestUATMigration$'`|独立 SQLite 1.058s。空库执行初始化，创建原站绑定并入账 37 分，再次初始化，验证 ID、余额 37 和运营总开关仍关闭|
|MySQL 8.0.46|回环临时容器。model 普通及 race 测试、两轮迁移通过|
|MySQL 5.7.44|回环 amd64 容器。镜像原始字符集下 TestDirectorCompletion 报 1366，无法写入中文名称。用 utf8mb4 / utf8mb4_unicode_ci 新建临时实例后 model 全包及重复迁移通过。存量非 Unicode 库须单独检查库、表、列的字符集，不可直接按通过处理|
|PostgreSQL 17|9 项定向验证通过。临时 Go overlay 仅让 ledgerDB 指向回环 39369 的新 schema。PointLedger、ActivitySnapshotQueries、MemberExclusiveActivity、CommerceSnapshotsAndRefund、BillingRecovery、AccountUpgrade、MemberGrantsAndRenewal、DirectorCompletion、UATMigration。首次共享 schema 时上一个测试的 8 个活动干扰会员断言，改为每例一个 schema 后通过。未跑 PG 全仓或旧版 PG|
|web/default|`bun run typecheck`、`bun run lint`、`bun run build` 退出 0。全量 Lint 初次 44 错误，最终 0 错误、15 警告。生产构建输出合计 12434.3 kB，未测首屏耗时|

MySQL 夹具仅使用 YH_TEST_MYSQL_PASSWORD，专用用户 yhtest，库 yh_operation_test，回环端口 39367。仅可在确认端口为空后创建一次性实例，禁止转发至现有库。分别运行上面的迁移测试和 `go test -count=1 -v ./model`，8.0 另用 `-race`。TestPointCompetition、TestBillingCompetition、TestCommerceRace、TestGrowthRedemption、TestActivityReservation 覆盖独立进程争抢余额、领取订单、回调与退款、兑换和活动预算。没有做跨主机网络分区测试。

## 浏览器与服务重启

独立构建副本中用 `go test -c` 生成测试服务，运行 TestOperationHTTP 和 `node tests/operation-browser.mjs`。127.0.0.1 的 38762 及 38763 仅用于自动化。每组新建 YH_E2E_DIR，第二次启动保留该组数据库并设置 YH_RESTART=1。除 BASE 外按组设置 YH_组名_E2E=1。每组两次均检查脚本退出状态及测试服务结果。以下为去敏摘要。

|组|首次 / 重启退出码|实际断言摘录|
|---|---|---|
|BASE|0 / 0|登录、控制台角色、活动发布、移动签到、定向福利、预算、过期、重试、异步视频。重启后检查持久化，打开导演、穿搭、主图、设计、素材、设置及个人页|
|BILLING|0 / 0|图像成功和失败、504 保留冻结、视频冻结、停用和密钥轮换，重启后仍用旧价与原凭证且不重提|
|SHOP|0 / 0|旧 Cookie 提示、原站账号恢复、独立邮箱、桌面授权、模拟支付重放、折扣及退款，重启后查订单、周期积分及到期|
|CANVAS|0 / 0|S256、重放、撤销、未验证客户端限制、多节点并行及部分失败、价格变化、文本用量、音频、识别、遮罩、取消，重启后视频继续轮询，未知受理不再发起|
|GROWTH|0 / 0|工作台参考图结算、邀请、分级、兑换、批量福利及权限，重启后金额校验|
|REACH|0 / 0|分群、审批、弹窗、富文本、专题、暂停、曝光点击、消息退订，重启后计划任务不重发|
|COMMUNITY|0 / 0|私有素材、审核、互动、模板复制与可信使用、比赛投票评审及创作者奖励，重启后奖项唯一、归属及统计校验|

## 边界

TestPrivateReferenceOwnership 校验未认证、本人和他人引用。TestDirectorCompletion 注入素材写失败，验证图片与视频回滚、错任务号、错人和重放。TestBoundedModelResponse 与 TestModelQueryReuse 覆盖响应大小、连接和凭证隔离。前端未逐个模拟独立取消事件。浏览器打开旧页面不等同每一种批量生成、成片导出及真实供应商协议均已验证。未验证外部 yunCanvas 客户端安装证明、真实支付回调、SMTP、正式对象存储、生产规模负载或真实历史库升级。

## 最终复测

收紧注册建账后重新执行全仓普通与竞态测试、MySQL 8 model 竞态（57.120s）、MySQL 5.7 model（23.565s）、PostgreSQL 的账本、账户升级和导演结果用例、四个数据库版本的迁移及 SHOP、BASE 启动和重启。均通过。其他五组浏览器结果取自同轮严格插入调整前的运行。迁移测试保存在 model/migration_regression_test.go，独立构建标签避免其他测试的开关污染基线。PostgreSQL 临时连接适配未写入项目，复现需给 ledgerDB 添加回环测试连接并隔离 schema。未保存包含测试身份和请求信息的原始服务日志。
