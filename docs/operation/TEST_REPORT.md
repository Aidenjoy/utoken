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
