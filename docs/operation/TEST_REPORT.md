# 友画运营一期验证报告

2026-12-14，yunb-creative-operation，基线 dac5488ad。全程使用隔离 SQLite、回环原站与模型替身，未启动读取项目 .env 的业务主进程。未操作生产库、调用付费模型或更改连接配置。

## 已验证

| 验证 | 结果与证据 |
|---|---|
| 全仓已有测试 | go test -count=1 ./... 退出 0。含原站登录失败不回退、两步验证、禁用、绑定隔离、重复登录、模型服务及目录、素材归属、视频协议查询及未完成任务恢复 |
| 临时集成程序 | go run -race /tmp/operation.fy2c3Vv7/check.go 退出 0，无竞态报告。程序仅在本机临时目录，不随仓库交付 |
| 建账与幂等 | 连续迁移两次成功。初始余额 0。四路同键发放 100，最终余额 100 且仅一条汇总流水。原始凭证 ID 一致，日志可区分重放 |
| 并发扣减 | 同一账户余额 100，两笔不同键各扣 80，最终余额 20，仅一笔扣减记录 |
| 批次与退回 | 永久 100、限时 50，扣 60 后限时剩余 0。模拟限时批次过期后原单退回 10，余额 100。同键重放不增账，异键二次退回及跨用户退回拒绝 |
| 到期与边界 | 将未用完的 5 分批次到期时间调整到过去，读取后生成 -5 流水。余额达到 int64 上限后追加发放被拒绝 |
| 事务回滚 | SQLite 临时触发器在写 point_flow 时强制失败，查询余额为 0，撤销故障后原键重试成功 |
| 权限 | 匿名 401，普通及未知角色 7 管理查询和发放 403，运营可查不可发，管理员与超管发放成功，管理员降为普通用户后原 Cookie 查账 403。本人查询忽略外部用户参数 |
| HTTP 业务 | 管理扣减 2 后整单退回 2，个人历史可见 refund。临时删除积分账户表后积分返回 503，模拟原站超管首次登录仍为本地普通用户，self 正常，退出签发清理 Cookie |
| 创作回归 | 缺失积分表时，模拟原站取 Key、加密同步、目录查询、指定服务的图片生成通过。项目列表、图片及视频任务列表、导演设置、素材列表正常。素材按原有 assets 数组断言，首轮临时脚本误用 success 已纠正 |
| Apifox | 快捷请求访问本机 127.0.0.1:38761，GET /api/status 返回 200，匿名 GET /api/operation/points/1 返回 401 且 success=false。其余 HTTP 场景通过 Gin httptest 执行 |
| 变更检查 | git diff --check 通过。未新增依赖或改变历史表、创作接口和前端 |

## 验收边界

- MySQL、PostgreSQL 未连接实库，跨实例并发未实测。验收时使用隔离实例重复迁移、并发发放/扣减、退回、回滚与 DATABASE.md 对账，分别设置不同 POINT_NODE_ID。
- 未做浏览器逐页验收。模特穿搭、爆款主图、爆款设计验证共用生成入口，视频工厂验证列表、任务查询与恢复，未完成从提交到成片的完整视频生成。真实原站及付费模型未联调。
- 无常驻清算任务，到期按访问结算。权限初始分配由可信运维处理。本阶段到此停止。

## 二期 2A
永久测试 model/point_ledger_test.go。go test ./model -run TestPoint 在 SQLite 和 MySQL 8 通过。MySQL 使用 tmpfs 独立容器，映射 127.0.0.1:39367，库 yh_operation_test，用户 yhtest，以 YH_TEST_MYSQL_PASSWORD 注入临时口令。验证同键发放、多连接竞争、独立子进程扣减、原路退回、过期、流水失败回滚、余额上限与净额。TestOperationBootstrap 在 SQLite 通过。未验证 PostgreSQL。

## 二期最终验证（2026-12-14，取代一期同项结论）

| 验证 | 实际结果 |
|---|---|
| go test -count=1 ./... | 退出 0，11 个包含测试的包通过 |
| go test -count=1 -race ./model ./router ./controller ./service ./service/director . | 六包通过 |
| go test -race -count=1 ./model -run 'Test(Point\|Activity)' | 设置 YH_TEST_MYSQL_PASSWORD 后通过。ledgerDB 用例使用隔离 MySQL 8，其他独立夹具仍用 SQLite。两进程分别处理两个用户的事件，只生成一份预算资格，四路重放未重复。独立进程扣减、同键重试、审批期间关闭活动、审计失败回滚通过 |
| 规则与权限 | 生命周期、历史用户、新人和回归、业务时区与断签、指定范围、导演任务恢复、开关、风控、结算、过期、调账权限与跨站拦截通过 |
| web/default | bun run typecheck、bun run build、增量 oxlint 通过 |
| Chrome + Playwright | 使用独立 SQLite，模拟原站与模型。真实登录页和管理页操作，用户参与通过测试客户端。首次和重启两轮退出 0 |

### 浏览器复现

从仓库根目录执行，先完成前端构建，准备 Chrome、Playwright。若 Node 无法直接解析 playwright，将 YH_PLAYWRIGHT 设为已安装的 playwright/index.mjs 绝对路径。只用全新临时目录。等待服务监听后在第二个终端运行客户端。第二轮复用同一个目录。

    d=$(mktemp -d /tmp/yh2.XXXXXXXX)
    go test -c -o "$d/operation.test" .
    YH_E2E_DIR="$d" "$d/operation.test" -test.run '^TestOperationHTTP$' -test.timeout 8m

另一终端执行 node tests/operation-browser.mjs。完成后用对应临时目录创建 stop 空文件，等待服务退出。将 stop 改名后重跑上一条服务命令，客户端改为 YH_RESTART=1 node tests/operation-browser.mjs。再次创建 stop 结束。MySQL 用例会重建测试表，只允许一次性空容器，严禁指向业务库。实际测试服务和容器已关闭。

### 验收证据与边界

- 超管用现有登录流程建每日签到，保存草稿、发布和开启。奖励 20 分有效 7 天，重复签到仍为 20。改为 50 后新用户得 50，旧余额仍 20。关闭 A 后 B 仍能发放，预算耗尽停止。分类和全局开关、恢复后配置保留、审计、普通用户页面跳转与接口 403、运营调账拒绝均通过。
- 同库重启后保留配置和余额。测试回调注入首次发放失败，管理页重试到账 50，再次重试被拒，余额仍为 50。
- 登录、退出、个人信息、模型目录、素材、项目和生成列表、模拟图片请求、视频提交及异步轮询验证通过。积分表故障时积分服务返回 503，登录仍可用。模拟视频转存返回 404，走保留上游链接分支，未验证真实媒体转存和转码。
- 视频工厂、模特穿搭、爆款主图、爆款设计、素材、设置和个人页验证页面加载，不代表每个页面全部交互均已覆盖。未对接真实原站、生产数据库或付费模型。未实测 PostgreSQL、MySQL 5.7 或高负载集群。

## 三期最终验证 · 2026-12-15

沿用二期复现命令，必须在全新的临时目录完成首次运行，再复用该目录重启。tests/operation-browser.mjs 已包含福利中心场景。仅测试夹具提供过期批次和发放故障。开启外部资源拦截以隔离 Chrome，模拟上游只监听回环。测试完成后服务已停止。

| 项目 | 结果 |
|---|---|
| go test -count=1 ./... | 通过，11 个包含测试的包 |
| go test -race -count=1 ./model ./router ./controller ./service ./service/director . | 六包通过 |
| TestActivityBenefits、TestOperationHTTP、TestActivityDirectorRecovery | 通过。原快照、指定展示分区、日预算、历史资格、四条新查询跨用户 403、批次和导演去重 |
| bun run typecheck、bun run build | 通过，构建总量 11929.7 kB |
| bun run lint | 未通过，32 个未修改文件共 44 个错误，含 src/main.tsx、scripts/sync-i18n.mjs、src/context/search-provider.tsx 等。未调整无关代码或关闭检查 |
| 增量 oxlint | 运营与福利功能目录、两个路由、头像及顶栏通过。福利功能和路由 oxfmt --check 通过 |
| Apifox 快捷请求 | GET /api/status 200。首次请求 wallet 时测试服务已自动退出，重新启动后 GET /api/operation/user/wallet 返回 401、success=false，符合匿名预期 |
| Chrome + SQLite | 初次、同库重启两个进程均通过，脚本退出 0 |

- 需求 1–11。超管通过现有登录页创建、发布、开启签到。390×844 普通用户经登录重定向进入福利中心，显示 +20，点击后顶栏显示 20，积分流水剩余 20，接口断言有效期七日。签到按钮消失，重复 POST 未增加余额。
- 需求 12–19。控制台改 50，新用户实领 50，原用户仍为 20。隐藏后卡片消失，恢复展示可见。关闭活动显示已关闭，直接签到不产生资格。分类关闭不展示，全部关闭仍可查看原积分。恢复后继续运行。
- 需求 20–25。管理员接口发布指定本人福利，其他用户看不到。移动端参与后显示 1/1，手动领取 12，历史已发放。日签到预算耗尽前后显示限制。过期批次产生 -8 流水和已过期提示。篡改 user 返回 403。重启轮注入首笔发放失败，用户看到失败提示，管理端重试一次到账 50，再次重试被拒。
- 需求 26–27。重启保留配置和历史余额。原登录、退出、个人信息、素材、模型目录、图片模拟响应、视频提交及轮询通过，七个原有页面验证加载。模拟视频链接转存走回退，未测试真实媒体上传或转码。
- 边界。三期未重跑 MySQL、未实测 PostgreSQL、真实原站、付费模型和压力场景。未逐一跑完所有类型与时区组合、完整创作交互或管理员表单字段。首次开发验收发现的移动端溢出和受限后提示覆盖已修复并复测。

## 四期隔离验收

|验证|结果与边界|
|---|---|
|go test -count=1 -timeout 120s ./...|11 个有测试的包通过|
|go test -race -count=1 ./model ./router ./controller ./service ./service/director ./pkg/modelclient .|七包通过|
|临时 MySQL 8，go test -race -count=1 ./model -run 'Test(Point\|Activity\|Billing)'|通过，独立进程竞争积分及预算、同用户双报价、重复结算、退款、过期、人工成本登记。仅测试密码指向 127.0.0.1:39367/yh_operation_test，容器已停止|
|回环模拟上游|504、422、部分图片、模拟完成后以 DeadlineExceeded 原因取消客户端均符合预期。未等待真实供应商超时|
|前端|web/default 下 bun run typecheck、运营/福利/相关导演与路由增量 oxlint、bun run build 通过。无全仓 Lint 通过声明|
|Chrome 积分首次及重启|SQLite 独立测试程序，真实路由和 Cookie。后台配置、签到、图片、退款、冻结、越权 403、旧图像接口不扣分、改价及关停、旧凭证恢复视频、零重复提交通过。资产明细见 POINT_FREEZE.md|
|Chrome 三期首次及重启|登录、移动签到、活动审核与领取、失败重试、原异步视频通过。视频工厂、模特穿搭、爆款主图、爆款设计、素材库、模型设置、个人资料均验证页面加载|
|Apifox 本机匿名 GET|/api/status 200，/api/billing/orders 及 /api/operation/billing/services 均 401|

复测浏览器先构建前端，再 go test -c 编译根测试程序。设全新 /tmp/yh2. 前缀目录为 YH_E2E_DIR，运行 TestOperationHTTP。服务与脚本均设 YH_BILLING_E2E=1，YH_PLAYWRIGHT 指向本机 Playwright 入口，执行 node tests/operation-browser.mjs。创建目录内 stop 文件退出，移走标记后同目录两端增加 YH_RESTART=1 再跑。三期另用新目录且不设积分标志。仅限回环环境。

未验证真实付费模型、真实采购账单、生产配置、MySQL 5.7 或 PostgreSQL。页面加载未覆盖全部创作工作流。未运行生产主程序。

## 五期隔离验收

|验证方式|实测结果|
|---|---|
|go test -count=1 -timeout 120s ./...|有测试的 11 个包全部通过|
|go test -race -count=1 ./...|有测试的 11 个包全部通过。首次与前端重建并行时根包缺少 go:embed 输入，构建后按顺序重跑通过|
|MySQL 8 临时容器，go test -race -count=1 ./model -run 'Test(Point\|Activity\|Billing\|Growth)'|两轮通过，末轮 51.435 秒。YH_TEST_MYSQL_PASSWORD 只供本机 127.0.0.1:39367/yh_operation_test。子进程竞争同一兑换码与单份预算，仅一人成功，另覆盖积分、活动及模型成本预留。已停止容器|
|model/growth_test.go|首登、历史用户、重复/反向/自邀、首创事件、阶梯、客户端拒绝、单码禁用、过期、事务回滚、重放、暂停与失败重试、参考图报价变化、结算及清除输入均通过|
|前端|web/default 下 29 个变更的 TS/TSX 文件增量 oxlint、bun --no-env-file run typecheck、bun --no-env-file run build 均通过|
|Chrome 五期|首次空邀请记录触发渲染错误，修复后首次和重启通过。登录后邀请码保留并主动确认，邀请人 10+3、好友 4、兑换 10、定向发放 10、会员读后台 403、后台脱敏、重启后统计不变。使用浏览器请求上下文向平台下单并在订单页核实 2K 参考图结果，余额 14 到 4|
|Chrome 四期|两轮通过。原站图像不扣积分、平台图像、拒绝退款、504、冻结、价格历史、关闭、轮换、视频恢复和订单隔离|
|Chrome 三期|两轮通过。移动签到、福利、活动编辑、预算、权限、重试一次、原视频异步、视频工厂/穿搭/主图/设计/素材/设置/个人资料页面加载|

复现沿用四期 TestOperationHTTP 步骤。五期使用全新隔离目录，服务及浏览器均设 YH_GROWTH_E2E=1，取消 YH_BILLING_E2E，第二轮同目录增加 YH_RESTART=1。测试入口 tests/operation-browser.mjs 调用 tests/growth-browser.mjs。使用固定回环服务和模拟身份，不启动业务主程序。

五期未执行 Apifox 补测。自动审批因额度耗尽未能执行启动临时回环测试服务的命令。浏览器和 HTTP 测试独立通过。未逐个实操每种工作台模板、手动审核邀请、全部时间过滤组合、单次下载文件及供应商真实媒体。未验证 PostgreSQL、MySQL 5.7、生产负载或真实付费服务。没有以页面打开代替完整创作验证。

## 第六阶段 · 2026-12-15

开发分支 yunb-creative-operation，HEAD 6dd97c3b5。使用显式临时 SQLite、仅回环开放的 MySQL 8.0 临时内存盘、原站和模型回环替身、测试邮件接收器、进程内签名支付替身。没有使用 .env 数据库，没有真实发信、扣款或付费模型调用。

### 最终检查

| 验证 | 结果 |
| --- | --- |
| go test -count=1 -timeout 120s ./... | 11 个有测试的包通过 |
| go test -race -count=1 ./... | 11 个有测试的包通过，未报告数据竞争 |
| go test -race -v -count=1 ./model -run 'Test(Point\|Activity\|Billing\|Growth\|Commerce\|Member\|Account)' | 独立 MySQL 8.0，39 项通过，45.787 秒。账户 3、活动 11、模型计费 4、商城 7、增长 5、会员 7、积分 2 |
| bun --no-env-file run typecheck | web/default 通过 |
| oxlint | 当前工作区 42 个增量 TS/TSX 文件通过，含前期未提交文件 |
| bun --no-env-file run build | 生产构建成功。先完成前端构建，再执行根包 go:embed 相关测试 |
| git diff --check、gofmt -l | 无空白错误，六期后端文件无待格式化项 |

MySQL 使用 ledgerDB 的固定测试库 yh_operation_test、127.0.0.1:39367 及临时 YH_TEST_MYSQL_PASSWORD。禁止连接线上库。TestCommerceRace 启动不同进程、连接池及 POINT 节点并发确认同一支付通知，再并发执行模型冻结与退款审批，3.22 秒通过。断言只入账一次，退款全额回收与已冻结转人工审核只能发生其一。TestPointCompetition、TestActivityReservation、TestBillingCompetition 和 TestGrowthRedemption 同组通过。全部本次临时容器已停止并自动删除。

首次复用上轮测试库时，两个会员报价用例遗留待派发任务，TestBillingRecovery、TestBillingConcurrentFreeze、TestGrowthWorkbench 领取了其他用例的订单。现已在断言后通过正式取消流程释放测试任务，换干净库复测通过。新增用途、到期及部分退款保护后再次全新建库，以上表最终结果为准。浏览器自动化适配了原站登录查询参数和绑定成功后的立即跳转，财务汇总改用无损字符串后重新验证了接口与页面金额。

### 核心自动化

- 账户用例覆盖注册开关、未配置邮件、验证码错误次数与到期、邀请失败回滚、邮箱及用户名登录、密码变更、找回、限流、身份冲突、历史身份重验、管理员防锁定和旧会话撤销。原站测试使用本机替身。
- 商城用例覆盖订单快照、幂等建单、服务端范围与库存、伪造签名、错误商户/币种/金额/交易、失败与乱序通知、超时关闭、赠分出错时本金回滚、重新初始化补偿、已关渠道查单、退款冻结、重复退款、会员退款、人工授权及撤销、过期批次和部分退款阻断。
- 会员用例覆盖月末与闰年、补发去重、续期与跨等级冲突、专属模型/活动、并发限制、报价重算、消费历史快照和首充奖励叠加。支付与活动资格在退款时串行核对。

### Chrome 端到端

根包测试程序以独立临时目录中的 browser.sqlite 启动 TestOperationHTTP。每套脚本在首次执行后停止进程，重启时重用对应测试库。四组各两轮通过。浏览器使用真实 Chrome 无头模式，拦截非回环请求。

1. YH_SHOP_E2E 配合 tests/operation-browser.mjs、account-browser.mjs、shop-browser.mjs。原站管理员进入运营台开启模拟注册。独立邮箱注册与登录成功。原站用户重验绑定前后本地 ID 均为 3，余额均为 37，旧会话失效。通过 /pg/source-assets 核对绑定前后的模拟素材 ID、引用与所属用户一致，新用户无法看到该素材。独立普通用户访问订单管理被拒绝 403。
2. 管理员上架充值商品，模拟支付 999 分，到账本金 100 与赠分 20，通过 /api/shop/notify 重放，签名后篡改金额被拒绝 400，合法重复通知后仍为 120。模拟图片结算 20。再购 2500 分的测试会员，开通发 30，第二次图片原价 20、实扣 10。第二笔充值整单退回 999 分并回收 120 积分。下架后拒绝新单。财务净收款显示 ¥34.99，接口返回字符串 3499。
3. 六期重启后核对两笔完成、一笔已退款、余额 120 和有效会员。仅测试夹具调整应发时间，真实调度方法补充 30 至 150，推进到期后显示失效。没有等待真实自然月或实际支付供应商通知。
4. 三期默认回归通过移动端签到、账本、预算与全局开关、越权、失败重试一次、异步视频，以及视频工厂、模特穿搭、爆款主图、爆款设计、素材库、模型设置和个人资料页面访问。
5. 四期 YH_BILLING_E2E 通过 300 分发放、20 分图片、失败退回、504 未决、250 分视频冻结、停用、凭证轮换及历史价格恢复，无重复提交。五期 YH_GROWTH_E2E 通过邀请、阶梯奖励、兑换、批量福利、角色和脱敏历史、工作台 2K 参考图模拟结算及重启。

### Apifox

针对未注入支付与邮件替身的独立回环服务，通过 Apifox 快捷请求验证。GET /api/status 返回 200。GET /api/account/config 返回 200，Legacy 为 true，Local 和 Register 为 false。匿名 GET /api/shop/orders、/api/operation/shop/finance、/api/operation/billing/services 均为 401。恢复原快捷请求地址后关闭测试进程。真实登录后的写流程由 Chrome 和 Go 用例验证。

### 未验证

未连接正式库、真实 SMTP、支付渠道、付费模型、供应商结算文件和真实采购账单。PostgreSQL 与 MySQL 5.7 未实测。未逐一执行每个工作台模板完整生成，页面导航通过不代表所有生产创作任务验收。历史资产以同本地用户 ID、余额、权限及既有业务接口回归验证，未对生产素材做迁移或比对。

## 第六阶段收口复测 · 2026-12-15

最终结果和未验证清单见 [收口报告第七节](RELEASE_READINESS.md)。复用上文的隔离命令，先构建前端再执行根包测试。未启动自动读取 .env 的主程序。

- 全仓 `go test -count=1 -timeout 120s ./...` 与 `go test -race -count=1 ./...` 均通过，各 11 包。临时 MySQL 8.0 使用新内存盘实例复测两次，最终 39 项、39.058 秒。TestCommerceRace 通过，3.34 秒。仍仅使用测试专用回环账号，凭证不入库。额外在临时库用运营权限按已上架商品同编码建草稿，原版本、名称、价格及状态均未改变。
- 前端类型、43 文件增量 oxlint 和生产构建通过。复现 Chrome 三至六期时，按上文为每套使用单独空目录，首轮和重启都要向测试进程与 Node 同时传递同一 YH_E2E_DIR。六期同时设置 YH_SHOP_E2E=1，旧签名 Cookie 由服务夹具写入该临时目录。首轮因两个 main 及两个搜索按钮定位不唯一中断，改用余额文本和限定兑换码表单后，三至六期各两轮均通过。最后调整空库初始化后六期又复跑两轮通过。
- 浏览器新增实测签名旧 Cookie、真实 401、升级提示和原站重登。五期改为通过控制台生成一个兑换码、读取下载文件、核销并筛选，核对次数和脱敏展示。Apifox 在无支付适配器的回环服务复测两个公开 200 和五个匿名 401。临时测试服务均已退出。
- 额外的一次性集成程序仅在临时目录运行。SQLite 验证父版本批次迁移、重复初始化、冻结和释放，以及空库 root 占位阻断问题修复前后的差异。模型替身验证未派发超时、提交中断、串号视频与错误结果链接。此次没有验证真实商户、SMTP、付费模型、生产库、完整模板矩阵、MySQL 5.7 或 PostgreSQL。

## 2026-12-15 · 7G 画布与客户端

基线 `yunb-creative-operation@f59ee460642318187e67a8de525b074e69ad7c36`。未读取 .env 的连接做测试。Go 回环夹具用独立临时 SQLite，模拟原站登录、独立邮箱收件箱、模拟支付和无计费上游。前端命令使用 Bun 的 `--no-env-file`。测试凭证仅用于本机回环替身。测试数据不能用于推算真实价格、模型质量、真实吞吐或客户端安装量。

| 检查 | 结果及证据 |
| --- | --- |
| Go 全仓与竞态 | `go test -count=1 -timeout 120s ./...` 和 `go test -race -count=1 ./...` 都通过，各 11 个有测试的包。新增工作流依赖后再次通过 |
| MySQL 8.0.46 | 仅 127.0.0.1:39367/yh_operation_test，临时内存盘容器。`go test -race -count=1 ./model -run 'Test(Point\|Activity\|Billing\|Growth\|Commerce\|Member\|Account)'` 共 39 项通过，35.608 秒。包括跨进程 TestPointCompetition、TestActivityReservation、TestBillingCompetition、TestGrowthRedemption 和 TestCommerceRace |
| 新画布跨进程 | SQLite 两进程同键一笔冻结，重复回调一笔实扣，竞争单并发位一胜一拒。MySQL 追加 11 项，父子阻塞、父文本只拼接一次、失败撤销未派发后代，总实扣 90，2000→1910。详见 [复现与证据](MODEL_PRICING.md)。独立临时程序未加入仓库 |
| 额度与价格 | 31 项临时 SQLite 检查通过，包括促销、最低消费、免费次数与预算、等级、批次来源、超量待核、会员专属和历史空字段。冻结 75 后改价，真实用量按旧价实扣 8、退 67。管理端浏览器验证 Token 表单、预览与发布 |
| 活动与客户端 | SQLite 校验 6 类画布活动，9 轮重复扫描得到 4 个可信节点、1 个成功工作流、8 笔奖励共 72 分。人工核销不发奖。3 类客户端推广仅草稿，服务端拒绝发布、启用、提交审核和伪造事件。授权临时集成另测来源会话过期、策略撤销、重复兑换和用户去重 |
| 前端 | `web/default` 执行 `bun --no-env-file run build`、`bun --no-env-file run typecheck` 通过，末次 Rsbuild 7.97 秒。新增与修改 TS/TSX 共 26 项增量 oxlint 零输出。首轮 Lint 发现嵌套三元和非空断言等，已修复 |
| Apifox 回环匿名请求 | GET `/api/status` 200。`/api/canvas/catalog`、`/api/canvas/runs`、`/api/desktop-auth/me`、`/api/operation/clients`、`/api/operation/billing/services` 均 401，未写入在线接口定义 |
| 原业务 Chrome 回归 | 3–6 组隔离场景各首次及重启通过。原站与独立登录、旧 Cookie 升级、原 ID 及素材保留、会员折扣与周期发放、模拟支付重放与退款、增长、福利、权限、预算、失败重试、2K 工作台参考图、历史价格和旧凭证视频恢复，以及导演、穿搭、主图、设计、素材、模型设置和个人页 |

### 画布浏览器测试

`tests/operation-browser.mjs` 通过 `YH_CANVAS_E2E=1` 运行 `client-browser.mjs`、`canvas-activity-browser.mjs`、`canvas-browser.mjs`。使用 `go test -c` 生成临时测试可执行文件，传 `YH_E2E_DIR` 为新建的 `/tmp/yh2.XXXXXXXX` 目录，运行 `-test.run '^TestOperationHTTP$'`。仅监听 127.0.0.1 的 38762、38763。将 `YH_PLAYWRIGHT` 指向本机 Playwright 的 index.mjs，使用 Chrome，禁止浏览器加载非回环资源。首轮完成后在该目录写 stop，等待服务退出，移走 stop，服务和脚本都设 `YH_RESTART=1` 复用同一临时库。其他套件每组使用不同的空目录，3、4、5、6 分别为默认、YH_BILLING_E2E、YH_GROWTH_E2E、YH_SHOP_E2E。不得指向长期服务或生产库。

- 真实浏览器登录、S256、错误 verifier 和回调、并发换票一成一拒、跨用户及越权、短会话、余额权益及撤销均通过。网页与桌面同请求号返回同一运行。客户端不能用令牌打开运营后台。
- 首单成功 10 分。改价后未确认的旧报价被拒。三节点组一笔上游 422、一笔未派发后代、一笔成功文本，只有两次上游调用，实扣 2、释放 142。编辑、扩图、图生图、语音及 WAV 转写共 50 分，其他用户下载语音返回 404。工作流与单节点重跑回填、前置文本传递、六项待领奖励和 390×844 页面通过。
- 3 笔超限、缺失或矛盾用量各冻结 120，图片超时保留 12。取消排队节点只退一次。图生视频再冻结 50，重启后仅查询上游并结算 50，未重复提交，剩余待核冻结 372。模拟上游不提供真实账单，未验证供应商实际扣费。
- 首轮脚本误将其他价格版本套到编辑模式，核对 5 个独立快照后修正预期 56→50。即时切换视口时出现一次页面宽度断言失败，改为按目标视口重新加载后检查，未覆盖所有动态旋转瞬间。一次断言完成后浏览器进程未及时退出，单独核验重启后改为关闭整个测试上下文，随后首次与重启连续通过。

### 未覆盖

独立 yunCanvas 工程、真实安装资格、原生超分、第三方插件协议、真实账单、SMTP、支付与生产迁移未联调。未运行 PostgreSQL 实例。移动端只做指定视口回归。浏览器验证使用模拟协议响应，不涵盖真实音视频的解码与效果验收。

### 最终补测及资源清理

- 6、7 组增加验证后再次按新库首轮、原库重启连续通过。独立邮箱用户购买模拟会员后，用该用户的网页会话授权桌面，换票结果、本地用户 ID、有效会员等级和可用积分与网页一致，随后撤销。原站用户的授权流程另有独立验证。
- 超管在模型价格表单创建画布 Token 价格，预览 120 与后续真实冻结一致。普通用户读运营价目、运营人员写价目和查看授权用户均返回 403。拒绝把非文本节点作为 UseParentText 的来源。允许可信文本接入图片节点，整组实扣 14，历史保留用户原提示词和依赖选择。
- 已停止本轮回环服务，移除本轮临时 MySQL 容器、内存盘、SQLite、日志、测试可执行文件、临时口令与中间文件。保留仓库源文件、测试脚本、文档、路由生成文件及项目正常构建产物，未加入测试库或凭证。

## 第八阶段隔离验收 · 2026-12-15

### 环境与证据

- 分支 `yunb-creative-operation`，基线 `f59ee460642318187e67a8de525b074e69ad7c36`。隔离测试明确清空 SQL_DSN、LOG_SQL_DSN、MySQL 测试口令及邮件口令，Bun 使用 `--no-env-file`。没有改动 .env，没有加载其数据库连接。Go HTTP 夹具只用不同临时目录里的 SQLite 和回环模拟服务。Chrome 无头模式拦截非回环资源，各身份独立存储。未发真实邮件、调用付费模型、真实扣款或操作生产数据库。
- `go test -count=1 -timeout 120s ./...` 和 `go test -race -count=1 -timeout 180s ./...` 均退出 0，各 11 个含测试的包通过。无测试的包只做编译。禁用了外部 MySQL 条件测试。
- web/default 执行 `bun --no-env-file run build`、`bun --no-env-file run typecheck` 和以 .oxlintrc.json 检查 Git 变更中的 48 个 TS/TSX 文件，全部退出 0，最终 oxlint 无诊断。未将增量检查记为全仓 Lint。
- Apifox 快捷请求使用 `127.0.0.1:38762`。`GET /api/status` 为 200。匿名 GET `/api/reach?page=home`、`/api/operation/content`、`/api/operation/content/analytics`、`/api/operation/segments`、`/api/messages/unread`、`/api/operation/messages/tasks` 均为 401。已登录普通用户访问管理接口为 403，运营角色审批及修改内容策略为 403，缺少同源写标记为 403。

### 浏览器及接口集成

测试入口 `operation_http_test.go` 的 `TestOperationHTTP`、`tests/operation-browser.mjs`。每套独立创建 `/tmp/yh2.XXXXXXXX` 测试目录，设置 YH_E2E_DIR，先生产构建再编译测试二进制；服务和浏览器使用相同的阶段变量。初次和 YH_RESTART=1 复跑之间停止 HTTP 进程并保留该套 SQLite，重启进程重新迁移与读库。第八阶段入口为 YH_REACH_E2E=1。首次与重启的服务端均输出 PASS，浏览器均退出 0。

| 验证 | 结果和断言 |
|---|---|
| 内容管理 | `reach-ui-browser.mjs` 完成 Banner 创建、桌面与移动预览、送审、发布、暂停、恢复、归档及版本回读。复制稿默认禁用，旧 Revision 与越过送审被拒绝。置顶、优先级、未来开始、按页展示及总开关符合预期。 |
| 安全与限频 | 拒绝 HTML、脚本、伪 PNG、SVG、外链、协议相对和编码跳转。受控图片命中用户 200，未命中 404。并行同一访问只获一窗，关闭互斥、刷新间隔及人群隔离通过。会员页真实打开弹窗、关闭后刷新无重复。 |
| 专题 | 控制台添加、调整、删除组件并回读顺序，未发布专题被拒绝。同页可见但非活动受众无 Benefit。真实规则 12 改 17 后立即更新，暂停期间即使直接调用 claim 也被拒绝，恢复后仅到账 17，再次领取失败。 |
| 分群 | `segment-browser.mjs` 验证组合条件预览、提交审核、过期版本、指定一人、首发固定、导出活动名单及暂停恢复。隔离内存驱动另验动态重算、过期余额、创作去重、客户端换码、活动预算、账户停用。 |
| 统计 | 打开页面不直接产生有效曝光。提前点击、改访问号或版本、跨用户重放失败。同一 Banner 两次有效访问、两次点击，独立曝光和独立点击各一人。关联活动参与、完成、领奖各一人，发放和占用均 17。普通访问的创作、充值及会员转化全为零。重启夹具构造仅存在于 SQLite 的多条成功图片与已履约订单事实，同一用户三类转化各为一。未调用支付渠道或用真实交易验证。 |
| 站内信 | `notification-browser.mjs` 验证投放审批、手工指定与分群、拒绝冒充资产消息、退订、重复到账通知去重、可配临期提醒、分类、跨用户已读拒绝、单条与全部已读、已读统计、定时批次在重启后投递两人。移动页无横向溢出。 |
| 消息重试 | 另用临时内存 SQLite 驱动演练 17 类自动模板、手动消息和重扫，19 条无重复。88 人故障注入首批 40 条，第二批连续五次回滚，人工重试与重新初始化后 88 人各一条，失败与完成都有审计。该临时驱动未作为单元测试入库。 |
| 库内复核 | 最终 SQLite `PRAGMA integrity_check` 为 ok，12 张新表，35 份内容快照。事件 open 3、close 2、read 1、view 3、click 2。消息 6 条，按收件人、事件和来源分组重复数 0，3 条完成审计。仅一笔活动奖励 paid 17。 |
| 历史回归 | 第三阶段默认套件及 YH_BILLING_E2E、YH_GROWTH_E2E、YH_SHOP_E2E、YH_CANVAS_E2E 逐套首次与重启通过。覆盖签到、预算和重试、普通用户重定向、工作台及素材、图片与异步视频、凭证轮换、邀请码和兑换、邮箱与原站登录、旧 Cookie、模拟支付退款与会员、客户端授权防重放、画布节点部分失败及异常冻结恢复。 |

首轮投放记录按钮与任务卡同名造成自动化定位冲突，已限定导航范围。增量检查提示字符串写法和条件括号，已修复后重跑。最终不保留本次临时库、构建的测试可执行文件、脚本中间文件或原始日志。没有进行 MySQL、PostgreSQL 实库、多实例压力、真实渠道、真实邮件、外部画布或可信安装验证。浏览器没有穷举每个版位、所有主题和设备组合。服务端签名可以拒绝无效访问重放，无法证明真人注视。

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

## 第九阶段最终隔离验收 · 2026-12-15

基线 `d86af5b5a` 加本地修改。未调整 `.env` 或读取其数据源。`TestOperationHTTP` 显式连接每轮新建的临时 SQLite，清空 SQL、日志数据库等外部连接变量，模拟原站登录、模型、邮件和支付。Chrome 只访问回环服务。浏览器脚本通过 `tests/operation-browser.mjs` 调度，不向真实业务服务发送请求。

| 检查 | 结果及证据 |
| --- | --- |
| Go | `go test -count=1 -timeout 120s ./...` 与 `go test -race -count=1 -timeout 180s ./...` 退出码均为 0，各有 11 个含测试包通过，另 17 个无测试文件。该结果不代表执行了外部数据库可选套件 |
| 前端 | `web/default` 下 `bun --no-env-file run typecheck`、`bun --no-env-file run build` 和按 `f59ee4606` 以来 76 份变更 TS/TSX 执行的 oxlint 均返回 0 |
| 作品与治理 | `community-browser.mjs`、`social-browser.mjs` 验证私有来源、提示词及凭证保护、媒体审核权限、同请求重放、管理员自处理与旧表单拒绝、移动端编辑提交、审核下架恢复、撤回删除、点赞收藏关注、评论回复、举报、申诉、屏蔽及消息。关闭社区后直连受限，媒体返回 404 |
| 模板 | `market-browser.mjs` 验证来源、非法节点及参数拒绝、独立复制、跨版请求冲突、后审驳回后再发版、会员门槛、价格变化、旧报价拒绝、真实本地账本结算与有效使用去重。上游由模拟服务代替 |
| 比赛 | `contest-browser.mjs` 覆盖投稿所有权、重复和自投限制、投票并发、双维度评分、九组奖励容量组合、锁榜并发、原活动限额变化和恢复重试。两条历史总分 9920、5200 未变。同一奖励只到账 37 分一次。另验证反向屏蔽不退赛、暂停时作者屏蔽未评分评委后解除仍退赛、已评分不受影响。锁榜仅保留 8700 分的有效作品，退赛行能关联唯一屏蔽日志 |
| 创作者激励 | 十类均触发资格路径。两笔首次发布各 9 分、比赛获奖 37 分，共 3 笔到账 55 分。其余 8 条资格走撤销或失效复核，未按十类均实际到账计算。首个参赛凭证撤回不能用其他投稿替代，原奖励期限已过时延长当前活动也不能补发 |
| 重启和回归 | 第 3、4、5、6、7、8、9 阶段均以同一后端构建分别完成首轮和重启，7 组退出码均为 0。覆盖原站与邮箱账户、旧 Cookie 提示、福利签到、定向领取、预算和一次重试、图片与异步视频、工作台参考图、邀请兑换、模拟支付回调与退款、会员周期、桌面授权、画布部分失败与冻结恢复、分群投放、触达及退订。访问视频工厂、穿搭、主图、设计、素材、设置及个人页。重启后举报处理、模板副本、用量、排名、发奖和 55 分统计仍一致 |
| Apifox | 本机快捷请求 GET `/api/status` 返回 200。无登录 GET `/api/community/works`、`/api/operation/community/config`、`/api/operation/community/media/1`、`/api/market`、`/api/operation/market`、`/api/contests`、`/api/operation/contests`、`/api/operation/billing/services` 均返回 401 和 `success=false`。普通用户访问后台 403 由浏览器套件另行验证 |
| 迁移 | 复制本轮新增退赛列前已完成验证的 SQLite 库，以当前构建启动。对 21 张社区相关表按主键比较所有旧列及全部行，21 张一致。旧 4 条投稿新列均为空，保留 3 条锁榜结果与 1 条奖励关联。迁移库与新库 `integrity_check` 均为 `ok`，新库 `foreign_key_check` 无异常 |

**证据范围**　未在真实 MySQL 或 PostgreSQL 执行迁移、跨进程并发或大场次压测。没有覆盖真实视频全编码、外部 yunCanvas、硬件安装证明、真实邮件、支付、付费模型或第三方审核。浏览器使用模拟产物，原有创作页可访问不能推导出所有生产模型均已实测。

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

## 第十阶段末版验证记录 · 2026-12-16

基线 6e85006e4，darwin/arm64，Go 1.27.4，Bun 1.4.4。所有服务均为本机测试入口或本轮临时容器，使用回环原站、模拟模型、邮件和支付替身；数据库 DSN 显式隔离。未启动加载工作区 .env 的生产主程序。

|项目|实测结论|
|---|---|
|`go test -count=1 -timeout 120s ./...`，`go test -race -count=1 -timeout 180s ./...`|均退出 0，各 11 个含测试包成功，其余无测试文件。竞态检测限现有用例。|
|MySQL 8.0.46 `go test -count=1 ./model -timeout 200s`|传入本次 YH_TEST_MYSQL_PASSWORD，末次 19.617 秒通过。含 TestPointCompetition、TestActivityReservation、TestBillingCompetition、TestGrowthRedemption、TestCommerceRace 子进程分支。|
|增量前端|web/default 内 bun --no-env-file run typecheck 与 build 退出 0，oxlint 检查 7 个改动 TS/TSX 文件 0 错误警告。初次数组索引 key 报错和拼接告警已修复复跑。|
|SQLite + Chrome|tests/operation-browser.mjs 驱动 TestOperationHTTP。3–9 共七组，首启和重启均成功。含登录及权限、签到、预算、账本、原有七页、工作台 2K、模拟图片失败/未知、异步视频、增长、账户、模拟收款/退款、周期会员、PKCE、音频/ASR、文本、编辑、画布重复和部分失败、投放、营销退订、社区、模板、比赛。|
|跨库浏览器|MySQL 8.0.46、MySQL 5.7.44、PostgreSQL 17.12 分别用独立库跑第八、九阶段初始与重启。三种外部库及 SQLite 共 13 组、26 次服务运行。另四库在最终报表修改后重启复查，活动积分与原社区统计均为 55，模板使用 1，账户核对无差异，9 个报表分区可读，普通角色、运营查资产和明细被拒，超跨度被拒。|
|新规则|新分群绑定第八期活动，余额分群在 1456 → 1455 后移出测试账户。双评委仅一人有效评分，预设每件 1 份可锁榜，重复投票、复评、重启重复发奖被保护。软硬限制及同一请求重复授予见 PERFORMANCE_REPORT.md。|
|跨版本|Go -overlay 使用 git show HEAD 的基线源码，隔离驱动与端口，不切分支。四库均验证初始化、含历史数据升级与二启。SQLite 模拟中断恢复、SQLite 和 MySQL 完整备份还原，见 DATABASE.md 与 ROLLBACK.md。|
|安全与差异|git diff --check、暂存区及新增文件格式检查，阶段增量与此前全量敏感规则检查，结果见 SECURITY_REPORT.md。|

首次 MySQL 8 HTTP 用例复用了竞争测试后的合成用户，固定编号断言失败。改为按用例独立空库后通过。并行启动曾冲突于模拟模型端口，拆分监听后受影响的组均已重跑。回环负载首次被系统代理返回 502，显式限制直连本机后完成。模拟迁移冲突为预期失败，排除合成冲突后升级与重启成功。

未执行真实采购、支付、原站、邮件、对象存储权限、跨机器或实体客户端校验。未遍历每个页面按钮、每个旧模板或所有语言，未做生产容量承诺，未证明任意历史数据均可无停机迁移。

## 第十阶段 · 10G 统一交付

见 FINAL_DELIVERY.md、FEATURE_MATRIX.md、ACCEPTANCE_GUIDE.md 及六册角色用例。开发停止，本地改动待验收。

- 数据与兼容性　四库升级及二启、两引擎备份恢复有证据。无生产写入。
- 接口与页面　数据中心与既有活动、分群、比赛、计费页完成本仓接入。
- 验证与限制　Go 全仓及竞态、MySQL 实库多进程、四库浏览器、前端检查通过。限制详见 KNOWN_ISSUES.md。
- 续做　等待统一人工验收与 Git 指令，不自动发布。
