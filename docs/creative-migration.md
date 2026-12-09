# utoken 创作平台迁移

## 第三阶段

### 剪辑导出与任务恢复

- 提交接口继续返回剪辑工程 ID，工程状态继续使用 `rendering`、`done`、`failed`。创作实例以工程表的 `progress=-1/-2` 区分待领与已领，客户端仍看到 0–100。重复提交中的同一工程返回原 ID。获得 Redis 租约后，接管进程把已领任务重新入队。Linux 下创作进程被强杀会结束正在编码的 FFmpeg 子进程。已有成片上传成功但数据库写回失败时，可凭确定的对象键恢复。
- 无剪辑效果的单片段先经 FFprobe 校验完整时长、画幅、尺寸、24 fps、方形像素、H.264/yuv420p、AAC、无旋转和 MP4 fast start。满足条件时复用原始媒体字节。已归属用户的站内成片可直接返回原地址。在 TOS 模式下，外部或本地源文件会流式转存为稳定的私有成片。时间轴含裁剪、变速、字幕、贴纸、转场、原声调整、配乐或滤镜时调用 FFmpeg，所需滤镜缺失会返回失败。
- 缓存键覆盖工程 ID、原始时间轴、各素材的 SHA-256、有效输出尺寸与渲染规则版本。同一 URL 的素材字节发生变化时会产生新键。重复提交仍读取素材校验版本，命中现有成片后跳过编码及上传。缓存与源素材、目标对象生命周期相关；调整编码和滤镜语义时同步升级 `edit-v1`。工程终态、分集状态和素材登记在一个事务中更新。成片 URL 和实际时长存于现有剪辑工程和素材记录，分集继续使用原有字段。
- TOS 成片默认显式私有 ACL，键为 `creative/edits/<用户ID>/<剪辑工程ID>/<内容指纹>.mp4`。浏览器通过站内地址按会话校验账号及工程归属，再获取 5 分钟签名的 TOS 重定向；下载入口加上附件响应参数。任务生成的视频内容经原有归属校验读取。素材下载、上传和产物落盘使用流式 IO，未知长度的上传先暂存磁盘。

### 上游视频人工对账

1. Redis 哈希 `creative:video-submissions:v1` 按公开任务 ID 记录 `dispatching`、`accepted`、`persisted`、`persist_failed` 或 `settle_failed`。发送请求前写入 `dispatching`，Redis 写失败则结束提交。字段包含请求 ID、画布或导演生成记录及批次下标、渠道和模型、用户和资金来源、预扣金额，以及已取得的上游任务 ID。仅在任务入库、结算成功且生成记录完成关联后自动移除正常记录。
2. 监听日志 `creative video reconciliation required` 和 `creative video journal update failed`。执行器接管时扫描未结对账记录，发现初始任务 ID 缺失会将生成记录标记为待人工核对。已关联的任务继续正常轮询。多件批处理有已关联子任务时，按记录的批次下标核对剩余项目。跨过发送边界后，超时、解析失败或进程退出均不会自动重发。
3. 运营使用受控 Redis 客户端对该哈希执行 `HSCAN`，按公开任务 ID 联查 MySQL 的任务、生成、消费和退款记录，再以请求时间、渠道和已有上游 ID 查询供应商。崩溃时预扣可能尚未退回，活进程遇到请求失败时现有计费链路可能发起退款。处理前核对资金实扣、日志及供应商状态。明确上游已执行时，由维护人补关联现有任务或处理计费差异。确认未执行时按资金来源走退款或撤销流程。状态未明时保留记录，禁止直接补发。将对账结论及依据写入运维工单，再删除对应 Redis 字段。保持 Redis 持久化、保留策略和监控覆盖此哈希与执行器租约。

### 部署前置条件和回滚

| 配置或依赖 | 要求 |
| --- | --- |
| 启动形态 | 使用 [创作 Compose](../docker-compose.creative.yml) 或等价部署。创作组件只有一个活动实例，`APP_MODE=creative`。保留 Redis DB 的租约，接管前等租约结束。两站的 HTTPS 域名、共享 MySQL、Redis、日志库和密钥遵从下面的第二阶段契约。 |
| 原站 | 在与原站版本对应的发布准备环境审查并应用 [最小兼容补丁](creative-yunb-compat.patch)。补丁以 `origin/yunb` 的 `22f54b73a` 为基线，仅调整五处扫描。确保原站 `BATCH_UPDATE_ENABLED=false`。先使原站扫描规则生效，再放开创作写流量。切换创作版本前先排空旧渲染任务，遗留的非负进度渲染行需确认归属并人工处置。 |
| FFmpeg | 镜像包含 FFmpeg、FFprobe、libx264、AAC 和 Noto CJK 字体。生产环境验证 `ass`、`xfade`、`colortemperature` 及中文字体。可通过 `FFMPEG_BIN` 固定程序，FFprobe 从同目录或 PATH 查找。 |
| 渲染资源 | `CREATIVE_FFMPEG_THREADS` 默认 2，`CREATIVE_RENDER_CONCURRENCY` 默认 1，`CREATIVE_RENDER_TIMEOUT_SECONDS` 默认 900。Compose 的 `CREATIVE_CONTAINER_CPUS` 默认 2 核，限制整个容器（含 API 与 FFmpeg）；裸机部署用进程管理器或 cgroup 配等价限额。预留 `/data/upload/edit-work`、临时目录和本地素材目录的磁盘容量，监控队列、磁盘与失败率。 |
| TOS 和网关 | Compose 强制 `CREATIVE_RENDER_REQUIRE_TOS=true`。使用获准的桶、正确的 Endpoint/Region 与最低必要的对象写入、读取、查询权限，确保桶策略未公开成片前缀。验收站内会话、匿名和其他用户拒绝访问、对象签名直下、Range 播放与签名过期。反代须转发 `/api/director/edit/file/` 和现有视频内容路径。保留仍被工程或素材引用的成片。 |
| OAuth | 原站回调地址继续指向原站。创作密码登录使用两套域隔离的 Cookie 和账号代理；创作域 OAuth 登录交接仍依赖一次性授权码兑换方案，不能启用当前隐藏的入口来交付统一登录。 |
| 发布前检查 | 必须用最终提交源码构建固定基础镜像并在预发执行真实 TOS、HTTPS 和 OAuth 回归。工作区若仍有前两阶段的未跟踪源文件，打包发布前要将它们纳入提交；排除历史 `web/classic` 构建产物和依赖。 |

回滚先暂停新生成和导出提交，等待队列排空并留存未决视频对账列表。停掉创作实例后保留 MySQL 数据、Redis 记录和 TOS 成片。回退镜像前核对旧版本对站内私有下载路由的支持；没有该路由的版本无法解析新成片 URL，下载恢复要由支持该路由的版本提供。旧站五处排除继续生效，避免重启后接管创作任务。若强制回退到不识别新队列的版本，先在维护窗口核对 `rendering` 记录，完成或处置遗留任务再切换。没有新增表或列，无需执行回滚迁移。

### 第三阶段验收记录

| 范围 | 结果 |
| --- | --- |
| 原 yunb 独立兼容校验 | 将原 `22f54b73a` 源码与加五处最小补丁的副本分开构建并测试。未补丁版本会选到创作任务；补丁后现有站点任务继续被扫描，创作任务在 LIMIT 前被排除。原站分支本身未修改。 |
| 双服务 | 原 yunb 与创作站使用隔离 MySQL 8.2 和 Redis 通过 HTTP 联调。最小补丁构建验证两站钱包单价一致、创作托管的订阅扣退、MySQL 退款故障回放、权限与配置同步、会话隔离、任务断点与接管。模拟供应商收到第二次独立提交后挂起响应，进程强杀后有日志与 Redis 审计、无上游补发，订单表保持为空。 |
| 真实 FFmpeg | 第三阶段集成构建已在 Linux arm64 容器内以 FFmpeg 5.1 编码，并以 FFprobe 验证 H.264/AAC、854×480、24 fps 与转场后时长。覆盖字幕、转场、裁切、翻转、贴纸、调色、混音、并发、缓存、权限失败和导出恢复。强杀时已观察到真实编码子进程，接管前拒绝第二实例，租约到期后恢复原工程。最终源码追加的生成视频代理和并发 Mock 图片生成场景待重跑，宿主 Docker 守护进程探活超时。 |
| 对象存储与授权 | 用隔离回环 TOS 协议夹具验证 SDK 上传、私有 ACL 请求、签名重定向、拒绝无签名与其他用户、比对下载字节。**未执行真实 TOS**，需要授权的非生产桶验证服务端验签、桶策略、Range 和到期行为。 |
| OAuth 与跨域 | 原站用回环 OAuth 提供商真实交换授权码、读取用户资料并建立登录会话。验证非法 state、创作域隐藏回调、不同主机的 Cookie 隔离、账号代理及跨域写请求拒绝。**第三方生产 OAuth、真实 HTTPS 域名及创作域 OAuth 登录交接未验收**。 |
| 构建与接口 | 前端生产构建与类型检查、改动文件 Oxlint/Oxfmt、123 项工作台测试、Go 构建与全仓短模式测试通过。Apifox 状态 200、未登录剪辑进度 401、创作管理路由 404。 |
| Docker 部署 | Compose 配置校验通过。真实 FFmpeg 回归使用无外网、2 CPU 的本地测试容器。**生产 Dockerfile 构建未通过**。首次拉取固定基础镜像时 Docker Hub 鉴权令牌请求超时，重试期间本机 Docker 守护进程探活也超时。 |
| 未覆盖的外部范围 | 未调用真实模型、支付、短信及邮件服务。前端工作台自动化、页面 HTTP 检查及模拟生成已覆盖主要路径，浏览器逐项操作、原站公网反代、生产存储和线上负载仍待预发验收。 |

### 同素材性能对比

以第二阶段后端和第三阶段后端分别在同一个 Linux arm64 Docker 环境运行，限额 2 CPU。素材是同一个符合规格的 12 秒 H.264/AAC 视频，原版走实际重编码，两版存储均为回环 TOS 夹具。耗时为 HTTP 提交至工程完成，CPU 与内存为采样到的 Go 服务及其子进程峰值。CPU 按一个逻辑核为 100%，短采样可能高于容器的长期配额。以下是单轮观测值，包含队列和本地上传耗时。

| 导出 | 耗时 | CPU 峰值 | RSS 峰值 |
| --- | ---: | ---: | ---: |
| 第二阶段首次 | 4.395 s | 348.0% | 224.6 MiB |
| 第三阶段首次 | 3.274 s | 94.5% | 103.2 MiB |
| 第二阶段重复 | 4.233 s | 343.6% | 228.5 MiB |
| 第三阶段重复 | 0.075 s | 116.3% | 54.1 MiB |

复杂编辑的真实导出生成了约 17.5 秒成片，并发任务执行时画布与导演共用接口正常响应。同一复杂工程重复提交复用已有对象，单轮耗时 0.064 秒。CPU 数据受采样粒度及并发影响，生产容量以预发持续负载测试为准。

### 复验入口

```sh
(cd web/default && bun run build:check && bun test src/features/workbench)
go build -o /tmp/utoken-creative-it .
go test -short ./...
python3 tests/creative_split.py /tmp/utoken-creative-it --origin-binary /path/to/patched-yunb
# 在有 FFmpeg、FFprobe、中文字体和 Redis 的 Linux 测试容器执行
python3 tests/creative_render.py /path/to/stage-two-binary --baseline
python3 tests/creative_render.py /path/to/stage-three-binary
```

五处扫描可在两个独立原站源码目录复验。复制 `tests/creative_yunb_scope_test.go` 到各目录的 `tests/`，原版运行 `YUNB_COMPAT_EXPECT_UNPATCHED=true go test ./tests -run TestYunbCreativeTaskScope`，最小补丁版运行 `go test ./tests -run TestYunbCreativeTaskScope`。双站联调脚本不会读取项目环境或接收外部数据源与模型凭据。基线时间轴使用原版支持的文件路径，优化版使用站内归属地址。


## 第二阶段部署契约

以下保留第二阶段部署契约及历史测试。第三阶段新增的部署和验收要求见上文。

### 两站职责

| 请求或数据 | 执行位置 |
| --- | --- |
| 登录、密码注册、TOTP 登录、验证、重置密码、个人信息、余额、订阅信息、模型与个人 Key 列表 | 浏览器请求创作域同源接口，创作后端按固定 HTTP 方法和路径代理到 `UTOKEN_BASE_URL`。白名单见 `router/creative_api.go`。 |
| 钱包、会员购买、资料安全设置、Key 管理 | 浏览器整页跳转原站。两个域各自持有会话，原站尚未登录时需要在原站登录。 |
| 画布、导演、剪辑、三类图片工作台 | 创作域公开业务路由。图片工作台走本地 `/pg/images/generations`；画布和导演用当前用户绑定的 Key，通过仅限进程用户访问的 Unix socket 调用本地 relay；视频产物读取另行校验任务归属。 |
| 上游请求、预扣、结算及退款 | 创作进程从共享配置选择渠道并请求模型，复用现有余额、订阅、令牌和消费日志链路。 |
| 全局配置、渠道管理、建表迁移、支付订单与回调 | 由原站维护。创作进程未注册相应的公网路由。Redis 失效广播和定期重读负责刷新本地选项、定价、渠道与权限。 |
| 创作配置和数据 | 继续使用既有项目、分集、画布、素材、用户模型设定与绑定表。历史记录原地可读，应用启动不执行数据搬迁。 |

### 配置与认证

- 创作部署使用 `APP_MODE=creative`，必须提供 `UTOKEN_BASE_URL` 和 `CREATIVE_BASE_URL` 两个独立的 HTTPS origin。回环测试允许 HTTP。生产反向代理须把前端页面、`/api`、`/account`、`/pg` 及视频内容路径交给同一个创作服务。`LISTEN_HOST` 可选。
- 两站使用同一 `SQL_DSN`、日志库配置、`REDIS_CONN_STRING`（含 DB 编号）、`SESSION_SECRET` 和有效的 `CRYPTO_SECRET`。先由原站完成 schema 初始化。创作进程即使以 master 的环境配置启动，也会跳过数据库迁移、权限种子、历史回填及渠道修复。
- 可用 `CREATIVE_SITE_NAME`、`CREATIVE_LOGO_URL` 覆盖创作站公开状态中的名称和 Logo。它们随实例启动配置生效。导演的模型选择和 Key 绑定继续按用户保存；两个服务访问同一用户的既有创作记录时看到相同设定。
- 浏览器只持有创作域 HttpOnly 的随机票据。原站签名会话保存在 Redis，HTTPS 下票据启用 Secure。创作接口验证票据、签名、当前用户状态、角色和分组，并继续执行现有的项目与素材归属检查。`New-Api-User` 只用于核对已认证身份。登出先撤销 Redis 票据，再调用原站登出，即使原站离线，旧票据也无法继续访问创作业务。
- 密码和二次验证可在创作域登录。创作状态响应隐藏绑定原站回调域和 RP 的 OAuth、Passkey 入口。需要这些方式在创作域实现统一登录时，原站须增加校验回跳域、一次性授权码及服务端兑换的登录交接，或另行配置受支持的 RP/回调。当前部署不应把父域 Cookie 扩散给两个站点。
- `DIRECTOR_RELAY_BASE` 仅在 full 模式生效。公网不注册通用模型协议或支付处理接口。渠道地址由原站管理员维护。选择渠道、后台视频轮询及通用 relay 的重定向会拒绝指向已配置原站主机和端口的请求。别名、其他代理和供应商端的二次转发需要由部署侧核对。

### 任务归属与原站最小兼容改动

1. 新提交的创作视频使用 `task_creative-` 前缀。既有任务 ID 保留。创作端对普通轮询、超时清扫、导演恢复和画布恢复按前缀筛选，先筛选再分页。画布和导演直接读取归属用户的任务快照，只有异步 worker 向上游查询。恢复已有任务不重新发单。
2. 每个共享 Redis DB 允许一个活动创作执行实例。启动认领 `creative:executor:v1`，每 10 秒校验所有者并续租，TTL 为 60 秒。其他实例启动失败；进程崩溃后由进程管理器在租约到期后重启。Redis 不可用或所有权丢失时执行进程退出。部署必须保持 Redis 会话、幂等键和租约可用，避免主动清理这些键。
3. **旧版 yunb 原站接入前必须排除创作任务。** 在 `GetAllUnFinishSyncTasks`、`GetTimedOutUnfinishedTasks`、`HasUnfinishedSyncTasks`、`ListPendingDirectorVideoGenerations` 和 `ListPendingCanvasVideoGenerations` 的数据库查询中排除该前缀。参考本分支 `model/task.go` 的 `scopedPollQuery`。这保留原站既有任务处理能力。仅设置 `NODE_TYPE=slave` 无法覆盖原站已有的恢复扫描。此改动未应用于 yunb。
4. 两站共享余额时，原站须关闭 `BATCH_UPDATE_ENABLED`，使共享额度的变动即时写入数据库。创作实例始终关闭进程内批量扣款和信任额度跳过预扣的分支。原站如继续使用内存排队扣款，另一进程无法看到其待写减量。
5. 生成提交、导演实体图／分镜和渲染提交支持 `Idempotency-Key`（UUID）。前端为新请求生成键；调用方重发同一操作时应沿用该键。认证后按用户保留回执 24 小时，同一原始请求重放返回原回执；占用中或键被用于不同请求时返回 409。无键的旧客户端仍保留原提交语义。同步图片工作台的每个独立 POST 都是一次生成。
6. 画布会记录已提交的视频子任务，再发送下一条。重启后只恢复已取得并持久化的 ID。供应商已受理但尚未返回 ID 时，不能凭本地记录判定供应商是否执行。此类中断需要核对上游记录，不能盲目重发。创作视频的钱包和订阅退款在主库同一事务内认领额度、入账及回补有限令牌。进程恢复后扫描仍有待退额度的失败／取消任务。企业池和券沿用原站原有机制。分库部署的消费日志与主库资金变动仍需按任务 ID 对账。

### 本地复验

```sh
(cd web/default && bun run build:check)
go build -o /tmp/utoken-creative-it .
python3 tests/creative_split.py /tmp/utoken-creative-it
```

脚本在新建临时目录内初始化 MySQL，启动仅使用 Unix socket 的数据库、回环 Redis、测试原站、创作服务及 Mock 图片／视频供应商。它不读取项目的 `.env`，不接收外部 DSN，订阅额度由测试夹具授予。需要本机可执行的 MySQL 服务端及客户端、Redis 服务端及客户端和 Python 3。`--sqlite` 可用于较轻量的回归。

### 第二阶段验证记录

- 独立 MySQL 8.2、Redis、两个 Go 服务和 Mock 图片／视频上游完成真实 HTTP 联调。验证密码注册、登录、个人信息、余额代理、用户间项目隔离、伪造用户头被拒、跨域写请求被拒及退出后旧票据失效。
- 测试原站停机后，创作平台仍从本地执行图片工作台、画布图片及异步视频调用。另建一个指向 `UTOKEN_BASE_URL` 的测试渠道，请求该渠道返回 503，错误信息指明原站不能作为创作上游。并发图片生成后按单笔费用逐笔核对了钱包总扣款，订阅生成后核对了点数。Mock 图片请求失败后两种资金来源均恢复原值。
- 同一幂等键重试得到相同生成回执，更改请求内容返回 409。视频提交并预扣后强杀创作进程，第二实例在租约有效时拒绝启动，到期后接替并恢复任务。Mock 收到一次视频提交、一次终态查询。
- 通过 MySQL 触发器拒绝第一次钱包退款入账，确认退款额度认领也回滚；解除故障后自动补退，余额与提交前完全一致。测试结束查询充值和订阅订单表，均为零。
- 前端类型检查与生产构建、变更文件 Oxlint、工作台 123 项测试及 Go 短模式回归通过。
- Apifox 对临时创作站抽测：状态接口 200 且 `app_mode=creative`，原站管理选项接口 404，未登录访问导演模型设定 401。
- 本轮外部服务为 Mock。FFmpeg 实际成片、TOS 远端存储、真实 OAuth 回调及真实支付不在上述实测范围。
- 联调中的原站使用本分支的 full 模式，测试环境关闭原站通用任务轮询。重启接管与退款故障注入覆盖创作侧执行器；旧版 yunb 的五处排除条件仍需在原站发布时单独验收。

## 第一阶段历史基线

下列内容记录第一阶段当时的路由与验证结果。当前部署遵循上方第二阶段契约。

本次迁移基于 `yunb-creative`。同一构建产物通过服务端环境变量 `APP_MODE` 选择运行模式，配置修改后重启服务。

| 模式 | 入口与功能范围 |
| --- | --- |
| `creative`（默认） | `/` 进入智能画布。保留四项创作工作台及必要的共用入口。 |
| `full` | 恢复完整站点的首页、菜单、页面与接口，供维护既有系统配置或对照验证。 |

## 保留功能

| 功能 | 页面 | 已保留的能力 |
| --- | --- | --- |
| 视频工厂 · 智能画布 | `/canvas`、`/canvas/:id` | 项目新建、编辑、复制、回收与恢复，画布节点和连接、撤销与重做、Agent 草案、提示词优化、脚本拆解、参考素材、生成和任务历史。 |
| 视频工厂 · 云导演 | `/director/{drama,ecommerce,ad,daily}`、项目详情与分集工作台 | 短剧、电商、广告、日常，项目与分集、剧本改写与提取、角色／场景／道具、镜头与分镜、提示词、图像与视频生成、任务轮询。 |
| 视频工厂 · 剪辑和导出 | 导演分集工作台内的剪辑步骤 | 时间轴、片段、字幕与纠错、音轨、贴纸、工程草稿、云端渲染、进度和结果下载。 |
| 模特穿搭 | `/try-on/{model-studio,free,multi,duo}` | 专属模特、自由换装、多件换装、双人换装。 |
| 爆款主图 | `/viral-hero/{hero-design,hero-set,detail-page,detail-images}` | 主图设计、主图套图、详情页、细节图。 |
| 爆款设计 | `/viral-design/{fashion,merchandise,food,packaging}` | 服装设计、商品设计、餐饮设计、包装设计。各页内部模式、参数和批量生成复用原实现。 |
| 创作支持 | `/director/assets`、`/director/settings`、`/keys`、`/wallet`、`/profile` | 公用素材库与分类、上传、图像历史引用、模型及 Key 配置、余额充值、账户与登录安全配置。保留旧支付返回页 `/console/topup` 到钱包的跳转。 |

保留初始化、登录、注册、找回密码、二次验证、OAuth 回调和协议页面。体验中心、独立 Playground、独立虚拟人像库页面、聊天、提示词通用库、模型广场、运营和后台管理等入口仅在 `full` 模式下可用。创作页内的提示词与角色素材继续使用原有工作流。

## 前后端执行链路

1. 服务启动读取 `APP_MODE`。嵌入式页面通过 HTML 提供模式，独立前端或 Rsbuild 开发服务器从 `GET /api/status` 读取 `app_mode`。模式查询失败时，独立前端使用创作模式。
2. `pages.json` 是 Go 与 TanStack Router 共用的页面白名单。创作模式下，服务端将根路径重定向到 `/canvas`，保留查询参数，拒绝停用页面的直达请求。前端根路由在页面加载前执行同一白名单，未登录用户按原会话守卫进入登录页，登录后返回可用的原目标或智能画布。
3. 侧边栏、快捷搜索、公共导航和账户下拉菜单依照运行模式收敛。现有侧边栏配置、代理和企业用户的菜单规则继续生效。
4. Gin 以已注册的路由模板限制 `/api` 控制台接口和 `/pg` 浏览器接口。停用路由返回 HTTP 404。保留端点继续使用原控制器、鉴权、数据归属、限流和计费逻辑。
5. 画布、云导演从现有控制器进入 `service/director`，经用户绑定的 Key 回环到模型转发。图像工作台使用会话鉴权的 `POST /pg/images/generations`，复用同一计费与转发链。剪辑导出调用现有 FFmpeg 流程。

## 接口依赖清单

| 依赖 | 路径或端点 | 用途与实现 |
| --- | --- | --- |
| 智能画布项目 | `/api/canvas/project`、其 `/list`、`/duplicate`、`/recycle`、`/restore`、`/permanent` | 项目增删改查、复制与回收站。 |
| 智能画布创作 | `/api/canvas/generate`、`/generation`、`/generation/list`、`/generation/cancel`、`/agent/draft`、`/prompt/optimize`、`/script/split`、`/upload`，均在 `/api/canvas` 下 | 节点生成、结果轮询及历史、取消、Agent、脚本和上传。 |
| 云导演项目与分集 | `/api/director/project*`、`/api/director/episode*` | 项目与分集操作、工作流状态、改写、提取、提示词、拆镜、关联角色与场景。 |
| 云导演创作 | `/api/director/{character,scene,prop,storyboard}*`、`/api/director/{imageGeneration,videoGeneration}*` | 实体与分镜操作、生成图像和视频、查询及轮询生成记录。 |
| 剪辑与导出 | `GET/PUT /api/director/edit/project`、`POST /api/director/edit/render`、`GET /api/director/edit/renderProgress`、`POST /api/director/edit/subtitleCorrect` | 草稿保存、渲染提交、实时进度、字幕纠错。结果 URL 由工程查询返回。 |
| 素材、上传和历史 | `/api/director/asset*`、`POST /api/director/upload`、`GET /api/local-file/:name` | 导演素材上传、列表、分类、渠道实体同步、本地读取归属校验。图像工作台的历史选择共用 `GET /api/director/asset/list`。 |
| 图像工作台 | `POST /pg/images/generations` | 模特穿搭、主图和设计的图片生成。保留 `/pg/files/upload` 以及 `/pg/assets`、`/pg/source-assets` 的上传、查询和同步接口。 |
| 模型与 Key | `GET /api/user/models`、`GET /api/user/self/groups`、`GET/PUT /api/director/settings`、`/api/token/*` | 获取可选模型和分组、绑定创作模型及用户 Key、维护 Key。 |
| 模型网关 | `POST /v1/chat/completions`、`POST /v1/images/generations`、`POST/GET /v1/video/generations` 及任务 ID 路径、`POST /v1/audio/speech`、`GET /v1/videos/:task_id/content` | 导演和画布回环调用及视频产物访问。既有网关协议（含原生视频路由）继续沿用原鉴权。 |
| 初始化、登录及账户 | `/healthz`、`/api/setup`、`/api/status`、`/api/notice`、`/api/user/self`、登录／注册／验证／密码重置／OAuth／Passkey／2FA 和账户配置端点 | 服务探活、运行模式、会话、公告、账户和法律协议。 |
| 余额与支付 | `/api/user/self/wallet_summary`、`/api/user/topup*`、钱包支付、订阅、优惠券和企业摘要端点与现有支付回调 | 创作资金补充、支付返回、到账和余额读取。原支付渠道及订阅逻辑沿用已有实现。 |

表中的通配写法用于归纳端点。以 [画布路由](../router/canvas-router.go)、[导演路由](../router/director-router.go)、[API 路由](../router/api-router.go)、[Relay 路由](../router/relay-router.go) 和 [创作模式接口规则](../router/creative.go) 为准。

## 修改文件

| 文件 | 作用 |
| --- | --- |
| `.env.example`、`common/app_mode.go`、`main.go`、`controller/misc.go` | 模式声明、启动日志、状态接口字段。 |
| `router/main.go`、`router/web-router.go`、`router/creative.go` | 挂载控制台 API 门禁、限制直达页面、注入前端模式。 |
| `web/default/creative/pages.json`、`web/default/creative/pages.go` | 前后端共用页面规则和创作入口。 |
| `web/default/src/lib/app-mode.ts`、`web/default/src/routes/__root.tsx` | 加载运行模式，限制 SPA 页面访问并处理入口跳转。 |
| `web/default/src/hooks/use-sidebar-data.ts`、`web/default/src/hooks/use-top-nav-links.ts` | 将模式作用到侧边栏、快捷搜索和顶栏菜单数据。 |
| `web/default/src/components/profile-dropdown.tsx`、`web/default/src/components/layout/components/public-header.tsx` | 移除停用的控制台与系统设置入口，关联当前模式首页。 |
| `web/default/src/features/auth/hooks/use-auth-redirect.ts`、`web/default/src/routes/(auth)/{sign-in,sign-up,oauth}.tsx`、`web/default/src/routes/oauth/$provider.tsx` | 接入登录后跳转和 OAuth 返回目标，兼容原有创作深链接。 |
| `docs/creative-migration.md` | 记录迁移范围、依赖和验证。 |

## 测试结果

| 验证项 | 结果 |
| --- | --- |
| 前端类型检查与生产构建 | 通过 `cd web/default && bun run build:check`。 |
| 前端改动文件检查 | Oxlint 通过，TypeScript／TSX 文件经 Oxfmt 格式化。 |
| 前端现有测试 | `bun test src/features/workbench` 通过 123 项，覆盖单张、批量、提示词、构图和套图连续性。 |
| Go 构建与现有测试 | 前端产物嵌入后的 Go 构建通过，`go test ./...` 通过。需要本地监听的测试使用了回环网络权限。 |
| 临时 SQLite 与 HTTP | 185 项断言通过。覆盖 full 与默认 creative、模式切换后读取已有项目、页面和接口门禁、原有鉴权、模型和 Key、上传和素材归属、画布回收与历史、导演分集、剪辑草稿及进度接口、钱包依赖和模拟上游图片生成。 |
| Chrome 生产包回归 | 22 项断言通过。覆盖未登录跳转、登录回到智能画布、邀请参数、侧边栏、三个图像工作台的全部 12 个页面、画布编辑器、导演分集及前后端页面拦截。 |
| Apifox 本地抽测 | `GET /api/status` 返回 200 且 `app_mode=creative`，`GET /api/pricing` 返回 404，未登录访问 `GET /api/director/settings` 返回 401。 |
| 真实供应商、支付、TOS 与 FFmpeg 成片 | 本地仅使用临时 SQLite、本地素材回退与模拟图像上游。未使用真实服务或触发支付。已验证剪辑草稿及渲染入口，当前环境缺少 FFmpeg，未完成真实成片导出。 |

## 第一阶段遗留项（历史）

1. 在带 FFmpeg、TOS 和测试模型 Key 的环境验证画布各模态、导演视频生成、渠道素材同步、完整渲染和成片下载。补充已配置支付回调的测试环境验证。
2. 明确创作实例的后台运维入口。当前渠道、系统级模型、权限和计费配置通过现有 full 模式维护，creative 页面仅提供个人模型、Key、素材和账户配置。
3. 明确对外网关与创作实例的部署边界。现有协议仍由原鉴权处理，后续如需拆分公网网关，逐项梳理导演回环、任务轮询和现有调用方。
4. 同步 `yunb` 时，检查新增的创作路由、深链接和共享 API，在页面白名单或接口规则补充对应条目并复跑两种模式的回归。
