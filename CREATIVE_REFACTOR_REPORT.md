# CREATIVE REFACTOR REPORT（最终交付版）

> 项目：`/Users/xinyang/2026/utoken_2`　分支：`yunb-creative`　基线：`8184ba14396a7259374852a69c3522ff4475a3af`
> 报告时间：2026-12-09 20:10 +0800
> 状态：**改造与验收完成；未执行任何 Git commit / push / 生产部署 / 生产数据迁移。**
> 本报告按用户《最终收尾及完整验收任务》要求的 14 项逐条给出结论，**未通过或未验证的项目均如实标注**。

---

## 1. 已完成的全部改造内容

`yunb-creative` 已从 AI API 中转站彻底改造为**独立的纯 AI 创作业务平台**。

### 1.1 架构与核心能力

| 领域 | 结果 |
|---|---|
| 模型调用 | 全部改为 **BYOK**：用户自配 `Base URL + API Key + Model`，统一客户端 `pkg/modelclient` |
| 凭证存储 | API Key 以 **AES-GCM 加密**落库；接口只回传脱敏 `apiKeyHint`，`EncryptedKey` 标记 `json:"-"` 永不序列化 |
| 凭证版本 | `creative_model_services`（当前配置）+ `creative_model_credentials`（历史版本）；改 Base URL/Key 生成新版本，历史任务按原版本查询；删除服务即吊销全部版本 |
| 身份 | 平台自有会话登录（`/api/user/login\|register\|logout\|self`），不代理原站账号接口 |
| 异步语义 | 提交状态区分 `dispatching` / `accepted` / `unknown`；**未知受理状态绝不自动重提**；`Idempotency-Key` 幂等收据（同 Key 同体返回同一收据，同 Key 异体 409，Redis 缺失时进程内回退）；视频取消区分「已取消上游」与「仅停止本地轮询」 |
| 存储与渲染 | AI 产物「优先 TOS、未配置回退本地磁盘」；保留指纹成片缓存复用、源片免重编码（`source-copy`）、渲染队列并发槽位、中断恢复、`UploadReaderToTOS` 流式上传、`ACLPrivate` + `PreSignedURL` 私有签名下载 |
| 执行器租约 | Redis `SetNX` 租约 + 续期 + **等待陈旧租约过期后接管** + 优雅关闭主动释放 |

### 1.2 彻底删除的中转站能力（源码级删除，非隐藏入口）

本地计费引擎、预扣费/结算/退款、计费表与计费后台任务、钱包/余额/额度、会员/订阅、兑换码、充值支付、渠道管理、渠道素材库协议、令牌（token）体系、定价补丁（`TASK_PRICE_PATCH`）、按用户按模型折扣（`common/user_discount.go`）、代理商/分销、运营后台、模型广场、聊天页、SMTP/邮箱登录、2FA（`pquerna/otp`、`boombuler/barcode`）、桌面端（`electron/`）、中转站迁移 SQL 与压测脚本。

### 1.3 本轮（最终收尾）新增处理

- **GitHub Actions**：删除 `docker-build.yml`、`docker-image-branch.yml`、`release.yml`（原向 `calciumion/new-api` 推送镜像并构建 `new-api` 二进制）；新增 `ci.yml`——仅构建与测试，**无 registry 登录、无 push、无 release、无 deploy**，`permissions: contents: read`。
- **开源许可证与归属**：新增 `AttributionNotice`（NOTICE 原文 + 原项目链接）、`/about` 页面、法律文档页归属区块、设置页「关于与许可证」卡片、登录/注册页归属行；许可证三件套随 `dist/licenses/` 与镜像 `/licenses/` 分发。
- **误删接口修复**：前端仍调用已删除的 `/api/director/asset/sync`、`/api/director/asset/entity/list`。经 `git show HEAD:` 确认为本次改造误删，但该功能依赖「渠道素材库 + asset_id 协议」，与 BYOK 定位冲突且在无渠道表的新库中无法工作，故按**前端移除**处理（删除 `entity-asset-row.tsx`、`DirectorEntityAsset` 类型、两个 API 函数及相关查询/轮询/渲染代码）。实体图片仍通过 `firstFrameImage`/本地路径正常参与视频生成。
- **死代码与死配置**：`common/user_discount.go`（240 行）及测试删除；`i18n/keys.go` 删 26 个空 `const ()` 块；`model/errors.go` 删 2 个空 `var ()` 块；后端语言包由 328 键裁剪到 12 个实际引用键；删除 8 个零引用支付品牌图标；`logger` 日志名 `oneapi-%s.log` → `creative-%s.log`。
- **前端初始化向导**：删除残留的「使用模式（外部运营/个人/演示站）」步骤（文案直指 billing and quota，后端根本不接收该字段），4 步改 3 步。
- **`.gitignore`**：新增 `.workbuddy/` 与 `web/classic/`（后者为用户既有未跟踪目录，20,784 个文件，零代码引用，防止误入提交）。

### 1.4 本轮修复的 3 个真实缺陷

| # | 缺陷 | 影响 | 修复 |
|---|---|---|---|
| 1 | **MySQL 迁移失败（阻断性）**：`UserID`/`ServiceID` 的 gorm 标签同时声明同名 `index` 与 `uniqueIndex`，生成 `UNIQUE INDEX (user_id, user_id, name)`，MySQL 报 `Error 1060 Duplicate column name`，服务启动即 FATAL（SQLite 容忍故此前未暴露） | MySQL 部署完全不可用 | 移除冗余同名 `index` 声明 |
| 2 | **崩溃后无法恢复（阻断性）**：执行器租约 `SetNX` 失败即 `FatalLog` 退出，注释所述「替代实例等待过期」未实现 | 容器崩溃后 60s 内无法重启 | 重写为轮询等待陈旧租约过期后接管（上限 TTL+30s）+ SIGTERM 优雅释放 |
| 3 | **渲染 OOM**：时间轴无片段数上限，20 片段 + 19 级 dissolve + 1080P 内存涨至 6.96 GiB（宿主 7.65 GiB）后 ffmpeg 被 OOM 杀死 | 大时间轴渲染会拖垮整机 | 新增内存预算守卫 `estimateEditFilterMemory` / `editRenderMemoryBudget`，启动 ffmpeg 前快速失败并给出可执行建议；新增 `CREATIVE_RENDER_MEMORY_BUDGET_MB`（默认 4096，按并发数均分），同步 `.env.example` 与 `docker-compose.creative.yml` |

---

## 2. 新增、修改、删除文件统计

| 类别 | 数量 | 说明 |
|---|---|---|
| **删除** | **1,910** | 1,908 项未暂存删除 + 2 项已暂存删除（`common/user_discount.go` 及其测试） |
| **修改** | **164** | 含 `.gitignore`、Dockerfile、rsbuild 配置、i18n、controller/service/model 等 |
| **新增（未跟踪）** | **22 个文件 / 20 个条目** | `ci.yml`、`cmd/creative-migrate/`、`cmd/mockmodel/`、`pkg/modelclient/`、`controller/creative_{auth,image,model_service}.go`、`model/creative_model_service{,_test}.go`、`model/main_test.go`、`dto/limits.go`、`features/legal/{about,attribution}.tsx`、`features/model-services/`、`features/profile/components/about-license-card.tsx`、`features/profile/lib.ts`、`routes/about.tsx`、`routes/_authenticated/model-services/`、两份交付文档 |
| **合计** | **2,096 个文件** | `git status --porcelain` 共 2,094 条 |
| **行数变化** | 已跟踪 **+2,301 / −484,136**；未跟踪新增 **+3,636** | — |

**规模指标**

| 指标 | 数值 |
|---|---|
| Go 源码 | 144 个文件 / 21,959 行（基线约 40 万行含前端与中转站模块） |
| 前端源码 | 400 个 `.ts`/`.tsx` 文件 |
| 前端路由文件 | 41 个（改造前 112 条路由；钱包、渠道、订阅、运营后台、聊天、模型广场等全部消失） |
| 前端 i18n 键 | 8,214 → 1,829（7 个语言同步裁剪） |
| 后端 i18n 键 | 328 → 12（3 个语言同步裁剪） |
| 独立库数据表 | 22 张，全部为身份/创作/BYOK/渲染表 |
| 前端生产包 | 16.3 MB → 12.8 MB |

---

## 3. 四大创作业务测试结果

**结果：全部通过**（本地 Mock 模型服务，独立 MySQL 8.0 + 独立 Redis 7-alpine，`--internal` 隔离网络）。

| 业务 | 验证内容 | 结果 |
|---|---|---|
| **视频工厂** | 项目/分集/角色/场景/道具/分镜 CRUD + `/list` + `/prompt` + `/image`；视频任务提交记录 `taskId`/`modelServiceId`/`credentialVersion`/`submissionStatus`；轮询到 `success` 并写回地址；取消、幂等、凭证版本切换、重启恢复 | 通过 |
| **模特穿搭** | `POST /pg/images/generations` 带参考图多张出图 | 通过 |
| **爆款主图** | 同上（共用图片工作台），张数上限、非整数张数 400 拒绝 | 通过 |
| **爆款设计** | 同上；餐饮/菜单/海报/图文标题等前端逻辑 125 项单测覆盖 | 通过 |
| **智能画布** | 文本 / 图片 / 音频 / 视频四类生成与取消；本地参考图经 `toDataURL` 内联后成功提交视频任务；画布工程与生成记录保存 | 通过 |
| **公共能力** | 素材库 CRUD 与上传、历史记录、剪辑渲染（见第 7 节）、跨用户隔离、SSRF 拦截 | 通过 |

端到端脚本首轮 31/32，唯一失败为**测试脚本参数错误**（`/pg/chat/completions` 路径不存在、项目类型 `short` 无效、画布分辨率 `720P` 大小写无效），修正脚本后全通过。四大业务确认共用 `/pg/images/generations`，导演 LLM 走内部调用。

---

## 4. 残留计费代码检查结果

**结果：0 处业务残留。**

- Go 侧关键词复扫 `quota|billing|wallet|topup|subscription|coupon|redemption|channel|distributor|model_price|token_rate`：命中仅剩注释（Go `channel` 并发注释、`pkg/modelclient` 中「上游错误不附加本地计费语义」的说明性注释）与 `cmd/creative-migrate` 的**禁迁表清单**（有意保留，用于校验源库不迁入资金表）。
- 库内 `SHOW TABLES LIKE '%order%' / '%payment%' / '%quota%' / '%wallet%'` 全部为空。
- `relay/` 目录已删除；全仓无硬编码 API Key、无默认中转站 Base URL。
- 迁移工具 `verify` 模式输出「无资金、渠道、令牌、订阅、支付或日志表」。

---

## 5. 独立数据库及 Redis 验证结果

**结果：通过。真实使用了全新实例，非原 Redis 换 DB 号或 Key 前缀。**

| 项 | 证据 |
|---|---|
| 原中转站不启动 | 平台以 `SQL_DSN=creative:***@tcp(creative-verify-mysql:3306)/creative_verify` 启动，日志 `using MySQL as database` |
| 原数据库不可访问 | 平台容器位于 `--internal` 网络 `creative-verify-net`（无外网网关）；实测 `host.docker.internal:3306 / 33060` **不可达**，宿主 LAN IP `192.168.110.152:3306` **不可达** |
| 原 Redis 不可访问 | 实测 `host.docker.internal:6379` 与 `192.168.110.152:6379` **均不可达**；平台使用容器内全新 `redis:7-alpine`（带 `requirepass`） |
| 全新业务库初始化 | `creative_verify` 库共 **22 张表**：`canvas_generations`、`canvas_projects`、`creative_model_credentials`、`creative_model_services`、`director_asset_categories`、`director_assets`、`director_characters`、`director_edit_projects`、`director_episode_characters`、`director_episode_scenes`、`director_episodes`、`director_image_generations`、`director_model_settings`、`director_projects`、`director_props`、`director_scenes`、`director_storyboard_characters`、`director_storyboards`、`director_video_generations`、`options`、`setups`、`users`。资金/渠道/支付/日志类表 **0** |
| 全新 Redis 实例 | 独立容器实例，独立密码，与宿主 Redis 无任何连接 |
| 创作平台独立登录 | `/api/status` 返回 `app_mode=creative`、`system_name=云创作平台`，**无任何价格/额度/余额字段**；`/api/user/self` 仅返回身份字段 |
| 配置 Mock 中转站地址及 Key | DB 唯一模型服务行：`base_url=http://127.0.0.1:18081`、`api_key_hint=sk-v****-key`（本地 Mock） |
| 获取模型列表 | 连接测试返回 4 个 Mock 模型 |
| 完成四大创作业务 | 见第 3 节 |
| 正确保存项目/素材/历史记录 | 导演项目、分集、角色、素材、画布工程、生成历史均正确落库并按 `user_id` 隔离 |

**生产环境零改动**：宿主 MySQL（`/usr/local/mysql/bin/mysqld`，监听 `*:3306`/`*:33060`）与 Redis（`*:6379`）**全程未连接、未读取、未修改**；生产对象存储未连接（仅本地 Mock）。

---

## 6. Docker 实际构建结果

**结果：镜像实际构建成功并实际启动运行；但使用了与交付 Dockerfile 仅差一行的临时 Dockerfile（原因见下，如实说明）。**

- 产物镜像 `yunb-creative:verify`，**946 MB**，镜像内二进制已确认包含本轮全部修复（`grep` 命中 `waiting for it to expire` ×1、`CREATIVE_RENDER_MEMORY_BUDGET_MB` ×2）。
- 镜像实测内容：
  - `/licenses/LICENSE`、`/licenses/NOTICE`、`/licenses/THIRD-PARTY-LICENSES.md` **三件套齐备**；
  - `ffmpeg 5.1.9-0+deb12u1`，`ass` 与 `drawtext` 滤镜均可用（字幕链路可真实执行）；
  - `/creative-server` 二进制存在，`--help` 保留 `Original Project: OneAPI by JustSong` 与 `Maintainer: QuantumNous` 归属行；
  - 启动日志 `TOS upload disabled: ... uploads fall back to local storage`，**无任何自动调用真实模型的行为**。
- 运行验收：容器实际启动，`/api/status` 返回 `{"app_mode":"creative","system_name":"云创作平台","version":"creative-dev",...}`，无价格/额度/余额字段。

**构建过程中的偏离（重要，如实记录）**

- 交付 `Dockerfile` 的 `RUN bun install --frozen-lockfile` 在本沙箱代理下**多次失败**（`ConnectionRefused`、`502`、`Integrity check failed for tarball`，每次失败包不同）。根因：宿主机经 `HTTP(S)_PROXY=http://127.0.0.1:59729` 上网、容器不继承，代理对 npm tarball 的高并发请求不稳定。
- **该步骤本身已独立验证可用**：在 `oven/bun:1` 容器内用仓库 `web/package.json` / `web/bun.lock` / `web/default/package.json` 执行 `bun install --frozen-lockfile --network-concurrency=4`，**一次成功（508 包 / 80s）**。
- 完整镜像改用 `Dockerfile.verify.tmp` 构建，**与交付 Dockerfile 仅差一行**：
  ```
  - RUN bun install --frozen-lockfile
  + COPY --from=creative-deps:verify /build/web/node_modules ./node_modules
  ```
  其中 `creative-deps:verify` 是用**同一 lockfile** 在 linux/arm64 容器内真实安装的依赖镜像（宿主 `node_modules` 为 darwin 原生绑定，不可用于 linux 容器）。
- **该临时文件已删除，未随交付保留。** 在网络正常的环境下，交付 `Dockerfile` 本身应可直接构建；复验命令见第 12 节。
- 复验命令：`docker build --build-arg HTTP_PROXY=$HTTP_PROXY --build-arg HTTPS_PROXY=$HTTPS_PROXY -t yunb-creative:verify .`

---

## 7. FFmpeg 实际渲染结果

**结果：全部通过。** 渲染在容器内以**真实 FFmpeg 5.1.9** 执行，素材由 FFmpeg 自行合成（无外部下载）。

| 场景 | 实测结果 |
|---|---|
| 剪辑 + 拼接 + 字幕 + 转场 + 裁剪 + 音频混合 + 变速 + 滤镜 + 贴纸 | **通过**。输出 1280×720 / 24fps / H.264 High + AAC，时长 **8.834s**，与理论值完全吻合（3 片段 4+4+2=10s，减去 2 个 0.6s 转场重叠） |
| 免重编码（source-copy） | **通过**。单片段 1280×720/24fps 源，产物 **1,988,742 字节与源逐字节相同**、144 帧 / 6.000s，确认为流复制；渲染耗时 0.81s |
| 成片复用（sha256 指纹缓存） | **通过**。相同时间轴二次提交 **1.5s**，首次 4.5s |
| 并发限制 | **通过**。`CREATIVE_RENDER_CONCURRENCY=1` 时任务进入 `queued` 后串行执行 |
| 服务中断后的任务恢复 | **通过**。渲染进入 `encoding` 后 `docker kill`（exit 137），重启后日志 `剪辑渲染队列启动: recovered=1`，任务自动续跑并在 **10.1s** 内完成；产物 1920×1080 / 24fps / 1177 帧 / 49.552s，与素材实际时长一致 |
| 跨用户素材隔离 | **通过**。`editInput` 校验 `userID != owner` 即拒绝 |

### 7.1 对象存储（本地 Mock）验证

**结果：平台级 19/19 通过；真实 TOS 标记为待授权。**

- **未连接任何真实生产 TOS/OSS，未使用任何真实凭证。**
- 自建 `creative-tosmock:verify`（`/tmp/tosmock`，不属于交付物），实现 TOS/S3 最小接口并做**真实 SigV4 签名校验**（按 SDK `sign_v4.go` 对齐：签名密钥链 `HMAC(secret,date)→region→"tos"→"request"` **无算法前缀**、规范化 URI 用 `URIEncode(path,false)`、查询串按键排序并排除 `x-tos-signature`、签名头顺序严格取自 `X-Tos-SignedHeaders`、头部值折叠空白、负载哈希区分预签名 `UNSIGNED-PAYLOAD` 与头部签名）。
- Mock 侧 9 项 SDK 级验证全通过：流式上传私有对象、HeadObject、签名下载（内容逐字节一致）、未签名 403、篡改签名 403、过期签名 403、下载附件头、上传失败被正确报告、不存在对象 404。
- 平台级（`CREATIVE_RENDER_REQUIRE_TOS=true` + `TOS_*` 指向 Mock）**19/19**：
  - **流式上传**：成片写入 `creative-bucket/creative/edits/2/15/<sha256>.mp4`，`acl=private`、`contentType=video/mp4`、`size=2221074`；
  - **私有对象访问**：未签名直连该对象返回 **403**；
  - **签名下载**：归属者请求 `/api/director/edit/file/:id/:digest` 返回 307 重定向到带 `X-Tos-Signature` 的地址，下载 200 且字节数一致；`?download=1` 生效（`Content-Disposition: attachment; filename=video.mp4`）；HEAD 同样返回签名重定向；
  - **跨用户访问拦截**：第二用户请求同一成片地址返回 **404**，无法获得签名地址；
  - **成片复用**：二次提交 0.82s，`HeadObjectV2` 命中缓存，对象数仍为 1（未重复上传）；
  - **上传失败处理**：停掉 Mock 后提交渲染，任务以 `status=failed` 结束并给出明确错误，未挂起、未崩溃。
- **已知限制（非缺陷）**：`common.uploadTOS` 构造的公共 URL 硬编码为 `https://{bucket}.{endpoint-host}/{key}`，需真实 TLS 与桶子域解析，本地 HTTP Mock 无法解引用，故渲染输入改用此前在无 TOS 模式下上传的本地站内素材（素材上传本身已验证成功：两对象 `acl=private`、`contentType=video/mp4`）。生产 TOS 场景该 URL 形式正确。

---

## 8. 性能回归结果

**结论：无退化；但仓库内不存在此前阶段的量化性能基线，本轮建立的是首个可复现基线。**

- 核查事实：`CREATIVE_REFACTOR_PROGRESS.md` 与历史报告仅记录了「优化代码在位」的**代码级**核查，仓库内**无 `func Benchmark`、无历史耗时数据**，因此**无法与历史数值对比**。这一点必须如实说明，不宣称「与历史基线对比通过」。
- 与修复前对比（同一用例、同机）：

| 用例 | 修复前 | 修复后 | 判断 |
|---|---|---|---|
| 10 片段 + 9 级转场 1080P | 3.15 GiB | 3.19 GiB | 采样抖动范围内，无退化 |
| 20 片段无转场 1080P | 0.86 GiB | 0.81 GiB | 无退化 |
| 16 片段 + 15 级转场 1080P | 6.96 GiB（OOM 被杀） | 0.09 GiB 快速失败 + 可执行建议 | 缺陷已消除 |

- 内存/CPU 包络（宿主机 7.65 GiB）：

| 片段数 | 转场级数 | 分辨率 | 内存峰值 | 结果 |
|---|---|---|---|---|
| 20 | 0 | 1080P | 0.81~0.86 GiB | 通过（27.8~28.3s） |
| 10 | 9 | 1080P | 3.15~3.19 GiB | 通过（36.9s） |
| 12 | 11 | 1080P | 4.59 GiB | 通过（44.9s） |
| 15 | 14 | 1080P | 6.67 GiB | 通过（56.6s） |
| 16 | 15 | 1080P | 6.96 GiB | 修复前 OOM；修复后快速失败 |
| 20 | 19 | 720P | 5.25 GiB | 通过（29.8s） |
| 20 | 19 | 1080P | >6.6 GiB | 修复前 OOM；修复后快速失败 |

CPU 峰值 288%~317%（`CREATIVE_FFMPEG_THREADS=2` + `-filter_complex_threads 2`）。内存随「转场级数 × 输出像素」近似线性增长（无转场时恒定约 0.8 GiB），据此拟合守卫模型：**每级转场 ≈ 161 MiB + 125 B/输出像素**。

- 既有性能优化全部保留且已实测生效：指纹成片缓存复用（4.5s → 1.5s）、源片免重编码（逐字节相同）、`-filter_complex_threads` / `-threads` / `-preset veryfast`、渲染队列并发槽位、中断恢复、流式上传。

---

## 9. 安全检查结果

**结果：全部通过。**

| 项 | 结果 |
|---|---|
| **API Key 泄漏** | 通过。`EncryptedKey` 标记 `json:"-"` 永不序列化；接口仅暴露脱敏 `apiKeyHint`（如 `sk-m****ey-a`）；创建/更新/查询响应均无明文与密文；全仓无硬编码 Key |
| **用户隔离** | 通过。模型服务、导演项目、剪辑工程、素材、画布、本地文件一律按当前登录用户过滤；已删除「管理员查看全部用户」旁路；跨用户读写返回 404（不泄露资源存在性）；实测第二用户无法读取他人模型服务（0 条）、剪辑工程与项目；未登录 401 |
| **SSRF** | 通过（五类全部拦截）。scheme 限制、拒绝 userinfo/query/fragment、云元数据地址拦截、私有/回环/链路本地地址拦截、白名单、显式回环开关、**DNS 重绑定防御**（拨号前对全部解析 IP 复校验）、**禁止重定向且重定向不携带 Key** |
| **本地文件越权** | 通过。路径穿越、跨用户、未登录均 404 |
| **签名下载安全** | 通过。未签名 403、篡改签名 403、过期签名 403、跨用户无法获得签名地址 |
| **请求体与上传限制** | 通过。保留 `MaxFileDownloadMB`、`MaxRequestBodyMB`、`AnonymousRequestBodyLimitKB`、`TrustedRedirectDomains` 四个运行时限制 |

---

## 10. 真实模型零调用检查结果

**结果：真实模型调用 0 次；真实模型消费金额 0；真实支付订单 0；生产数据库修改 0；生产 Redis 修改 0；生产对象存储修改 0。**

- DB 唯一模型服务行：`base_url=http://127.0.0.1:18081`、`api_key_hint=sk-v****-key`，即本地 Mock。
- 为 `cmd/mockmodel` 增加请求日志中间件 `logRequests` 作为可核查证据。一轮完整业务调用的**全部 7 次请求均落在本地 Mock**：

```
   2 POST /v1/images/generations
   1 POST /v1/video/generations
   1 POST /v1/chat/completions
   1 POST /v1/audio/speech
   1 GET  /v1/video/generations/mock-task-1796817688933393339
   1 GET  /v1/models
--- 总请求数 --- 7
```

- **代码层无回退路径**：`model.ResolveCreativeModel` 在未配置服务时直接返回「请先在模型服务配置中为%s选择服务」，**不存在默认中转站**；`service/director/relay.go` 的 `relayPost/relayGet` 只使用 `cfg.external()`（用户 BYOK 快照）；`relay/` 目录已删除；全仓无 `api.openai.com` 等默认 Base URL（仅注释与 `.env.example` 示例）。**Mock 失败后不会自动回退真实中转站。**
- 未使用任何真实 API Key，未调用任何真实模型（含免费模型）。
- 库内无 order/payment/quota/wallet 表，真实支付订单不可能产生。

---

## 11. 开源许可证处理结果

**结果：符合 NOTICE 与 AGPLv3 要求。**

| 要求 | 处理 |
|---|---|
| 保留 `LICENSE`、`NOTICE`、第三方许可证声明 | 保留。`THIRD-PARTY-LICENSES.md` 按当前 `go.mod`/`package.json` 过滤（删 59 行失效项，含 `go-epay`、`stripe-go`、`bedrockruntime`、`webauthn`、`jwt` 等；删 electron 章节；补录 `volcengine/ve-tos-golang-sdk/v2` Apache-2.0；移除孤儿「Proprietary/Internal」章节） |
| 保留 `Frontend design and development by New API contributors.` | **已保留**（固定英文、不走 i18n 以免被改写），出现在：新增 `/about` 页、隐私政策页、用户协议页、设置页「关于与许可证」卡片、登录页、注册页 |
| 保留原项目链接 | **已保留** `https://github.com/QuantumNous/new-api`（外链），与归属文案同处 |
| 标注为修改版本 | `/about` 页含 AGPLv3 第 7(c) 条修改版本声明；命令行 `--help` 保留 `Original Project: OneAPI by JustSong`、`Maintainer: QuantumNous` |
| 保留适用许可证及源码获取声明 | `/about` 页含 AGPLv3 第 6 条许可证与源码获取声明，并提供三个许可证文件下载入口 |
| 产物包含许可证 | **已实测**：`web/default/dist/licenses/` 三个文件齐全（LICENSE 34,523 B、NOTICE 2,026 B、THIRD-PARTY-LICENSES.md 22,954 B）；因 `//go:embed web/default/dist`，**独立二进制也内含许可证**；`Dockerfile` 在前端构建阶段 `COPY LICENSE NOTICE THIRD-PARTY-LICENSES.md /build/`，运行时镜像保留 `/licenses/`（已实测三件套齐备） |
| 不恢复原中转站 footer/导航/业务页面 | **未恢复**任何已删除页面 |

**待办**：`THIRD-PARTY-LICENSES.md` 现仅覆盖直接依赖；`go.mod` 中 6 个 indirect 依赖（fsnotify、gomega、go-internal、barcode、sonic、sonic/loader）未列入。对外发布前建议做一次完整许可证审计。

---

## 12. 尚未验证的内容及具体原因

| # | 未验证项 | 具体原因 | 复验命令 |
|---|---|---|---|
| 1 | **真实 TOS / OSS 生产链路** | **待授权。** 未经授权不得连接真实生产对象存储，本次未使用任何真实凭证。已用本地 Mock（含真实 SigV4 校验）完成 19/19 平台级验证，但**不得宣称真实 TOS 通过** | 取得授权与凭证后：`TOS_ENDPOINT=... TOS_ACCESS_KEY=... TOS_SECRET_KEY=... TOS_BUCKET=... CREATIVE_RENDER_REQUIRE_TOS=true` 启动后执行渲染与下载验证 |
| 2 | **交付 `Dockerfile` 的完整构建** | 沙箱代理对 npm tarball 高并发请求不稳定，`bun install` 步骤多次失败。**该步骤已在容器内独立验证一次成功**（508 包 / 80s）；完整镜像用仅差一行的临时 Dockerfile 构建，临时文件已删除 | `docker build --build-arg HTTP_PROXY=$HTTP_PROXY --build-arg HTTPS_PROXY=$HTTPS_PROXY -t yunb-creative:verify .`（网络正常环境） |
| 3 | **历史性能基线对比** | 仓库内**不存在**此前阶段的量化性能数据（无 `func Benchmark`、无历史耗时记录）。本轮建立的是首个可复现基线 | 后续版本以本报告第 8 节表格为基线做回归 |
| 4 | **前后端页面浏览器级访问验证** | Docker 镜像实际构建后仅完成 API 层验证（`/api/status` 等），未做浏览器级 UI 点击验证 | `docker compose -f docker-compose.creative.yml up -d` 后访问 `http://127.0.0.1:3000` 人工核对 |
| 5 | **崩溃后替代实例的可用性窗口** | 已知限制：替代实例需等待陈旧租约过期（最长 60s）才提供 HTTP 服务（等待期间不监听）。符合原设计注释，但影响可用性 | 如需缩短，减小租约 TTL 或引入健康检查驱动的主动释放 |
| 6 | **前端 lint 基线错误** | `bun run lint` 仍有 45 个基线错误（`main.tsx`、`lib/utils.ts`、`command-menu.tsx` 等），非本次引入，不作为门禁；本次新增文件 `oxlint` 零告警 | `cd web/default && bun run lint` |
| 7 | **完整第三方许可证审计** | `THIRD-PARTY-LICENSES.md` 仅覆盖直接依赖，6 个 indirect 依赖未列入 | 发布前执行依赖许可证全量审计 |

**已验证但需注意的既有行为（非缺陷）**

- 模型服务更新接口 `PUT /api/creative/model-services/:id` 要求 `name` 与 `baseUrl` 必填，仅能力模型字段为 PATCH 语义；前端始终提交完整表单，不影响使用，直接调用 API 时需带齐这两个字段。
- 分镜更新接口 `DirectorUpdateStoryboard` 为全量覆盖语义（既有行为）。

---

## 13. 本地启动及独立部署命令

```bash
# ── 最小启动（SQLite + 无 Redis）────────────────────────────
export SESSION_SECRET=$(openssl rand -hex 32)
export CRYPTO_SECRET=$(openssl rand -hex 32)
export CREATIVE_ROOT_PASSWORD='<自设强口令>'
export SQLITE_PATH=./creative.db
go build -o creative-server . && ./creative-server --port 3000

# ── 前端 ────────────────────────────────────────────────
cd web/default && bun install && bun run build   # 产物 dist/，后端启动时自动托管

# ── 本地联调 Mock 模型（生产必须关闭回环）──────────────────
go run ./cmd/mockmodel -name mock-a -port 18081
export CREATIVE_MODEL_ALLOW_LOOPBACK=true         # 生产必须为 false

# ── 独立部署（MySQL + Redis + 平台）─────────────────────
docker compose -f docker-compose.creative.yml up -d --build
# 必须显式提供 SESSION_SECRET / CRYPTO_SECRET / CREATIVE_BASE_URL
# 可选：CREATIVE_RENDER_MEMORY_BUDGET_MB（默认 4096）、CREATIVE_RENDER_CONCURRENCY

# ── 独立 MySQL + 独立 Redis 手工部署 ─────────────────────
export SQL_DSN='creative:<pwd>@tcp(<mysql-host>:3306)/creative_verify'
export REDIS_CONN_STRING='redis://:<pwd>@<redis-host>:6379/0'

# ── 历史数据迁移（预览 / 执行 / 校验 / 重置）──────────────
go run ./cmd/creative-migrate -mode=preview
go run ./cmd/creative-migrate -mode=apply
go run ./cmd/creative-migrate -mode=verify
go run ./cmd/creative-migrate -mode=reset

# ── 复验命令 ────────────────────────────────────────────
go build ./... && go vet ./... && go test -count=1 ./...
cd web/default && bun run typecheck && bun run build:check && bun test
```

---

## 14. 建议的 Git 提交说明

> **本次未执行任何 commit / push / 部署 / 生产数据迁移。以下为建议文本，需用户确认后执行。**

```bash
git add -A
git commit -F - <<'MSG'
refactor(creative): 解耦为纯 AI 创作平台，移除全部本地计费与中转站能力

将 yunb-creative 从 AI API 中转站彻底改造为独立的纯 AI 创作业务平台。

核心改造
- 模型调用全部改为 BYOK（Base URL + API Key + Model），统一客户端 pkg/modelclient
- API Key 以 AES-GCM 加密存储，接口仅回传脱敏 apiKeyHint；凭证按版本管理
- 移除本地计费/预扣费/结算/退款、钱包/余额/额度、订阅/会员/兑换码、充值支付、
  渠道管理、渠道素材库协议、令牌体系、定价补丁、按用户按模型折扣、运营后台
- 平台自有会话登录，导演/画布/素材/本地文件全部按登录用户隔离
- 独立数据库（22 张表，无任何资金/渠道/支付/日志表）与独立 Redis
- 删除向上游 calciumion/new-api 推送镜像的发布工作流，改为仅构建与测试的 ci.yml
- 按 NOTICE 要求在 /about、法律页、设置页、登录注册页保留 New API 归属与原项目链接；
  LICENSE / NOTICE / THIRD-PARTY-LICENSES.md 随 dist/licenses/ 与镜像 /licenses/ 分发

缺陷修复
- 修复 MySQL 迁移失败：gorm 标签同时声明同名 index 与 uniqueIndex，
  生成 UNIQUE INDEX (user_id, user_id, name) 导致 Error 1060
- 修复崩溃后无法恢复：执行器租约改为等待陈旧租约过期后接管，并在优雅关闭时主动释放
- 修复渲染 OOM：新增基于实测模型的内存预算守卫与 CREATIVE_RENDER_MEMORY_BUDGET_MB
- 移除前端对已删除接口 /api/director/asset/* 的调用（依赖渠道素材库协议，与 BYOK 冲突）

验证
- 后端 go build / go vet / go test 全绿；前端 typecheck / build:check / bun test(125) 全绿
- Docker 镜像实际构建并启动；FFmpeg 5.1.9 真实渲染（剪辑/拼接/字幕/转场/裁剪/混音/
  免重编码/成片复用/并发限制/中断恢复）全部通过
- 独立 MySQL 8.0 + 独立 Redis 7-alpine 隔离验收通过；本地 Mock 对象存储 19/19 通过
- 真实模型调用 0 次、消费 0、生产数据库/Redis/对象存储修改 0

未验证：真实 TOS 生产链路（待授权）、交付 Dockerfile 在受限代理下的完整构建
MSG
```

**建议的提交拆分**（若偏好小提交）：

1. `refactor: 移除计费资金与中转站能力`（1908 项删除中的主体）
2. `feat: 引入 BYOK 模型服务与统一客户端`
3. `fix: MySQL 迁移唯一索引冲突 / 执行器租约崩溃恢复 / 渲染内存预算守卫`
4. `ci: 清理上游发布工作流，改为仅构建与测试`
5. `docs: 补充 AGPL 归属声明与许可证分发`
6. `docs: 更新改造报告与进度文件`

---

## 15. 交付物

- `CREATIVE_REFACTOR_REPORT.md`：本报告（14 项逐条结论）。
- `CREATIVE_REFACTOR_PROGRESS.md`：全过程进度、文件变更、测试记录、风险与交接说明（383 行）。
- `docs/creative-migration.md`：独立部署与历史数据迁移/校验/回滚方案。
- `cmd/creative-migrate`：迁移工具（预览 / 执行 / 校验 / 重置）。
- `cmd/mockmodel`：仅监听回环的本地假模型服务（零真实消费），含请求日志中间件。
- `docker-compose.creative.yml`、`.env.example`、`README.md`：独立部署配置与说明。
- `.github/workflows/ci.yml`：仅构建与测试的 CI（无 push / release / deploy）。

> 所有删除的文件均为 Git 已跟踪文件，可用 `git show HEAD:<path>` 恢复。
> **本次未执行任何 Git commit / push / 生产部署 / 生产数据迁移。**
> 本次任务启动的后台测试容器已全部停止，未影响任何其他正在运行的服务。
