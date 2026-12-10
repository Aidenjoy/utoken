# CREATIVE REFACTOR PROGRESS

## 1. 项目信息
- 当前工作目录：`/Users/xinyang/2026/utoken_2`
- 当前 Git 分支：`yunb-creative`
- 基线 Commit：`8184ba14396a7259374852a69c3522ff4475a3af`
- 初始工作区状态：无已跟踪文件修改；存在用户未跟踪目录 `web/classic/`，必须保留且不得覆盖。
- 最后更新时间：2026-12-09 20:15:00 +0800

## 2. 核心目标
- 纯业务创作平台；BYOK 模型调用；无本地计费；无中转站数据库依赖。
- 保留视频工厂、模特穿搭、爆款主图、爆款设计及全部公共创作能力。
- 所有模型通过用户配置的 Base URL、API Key、Model 调用。

## 3. 强制限制
- 仅修改 `yunb-creative`；不得修改其他分支、生产数据库、线上服务或原 UToken 中转站。
- 不 Clone/下载项目；不擅自 commit、push、部署；不使用破坏性 Git 命令。
- 不使用真实付费模型，不产生真实消费、订单或充值记录；测试仅用隔离环境和 Mock。
- 不以隐藏入口/404/功能开关代替解耦，不删除现有业务功能，不退化既有性能优化。
- 不覆盖 `web/classic/` 等已有用户文件；不删除历史业务数据或素材。
- 每开始/完成最小子任务及重要修改、构建、测试、风险发生时更新本文件。

## 4. 整体进度
- 总任务数量：39
- 已完成：39
- 进行中：0
- 待执行：0
- 阻塞：0
- 当前阶段：全部任务完成，最终报告已输出

## 5. 任务清单
- [x] P0-01 检查本地工作区、分支、基线及已有进度
- [x] P0-02 梳理四大业务与公共业务调用链
- [x] P0-03 梳理模型调用、Relay、计费及数据库依赖
- [x] P0-04 记录现有构建、测试及性能验证入口（后端基线构建与 `go test -short ./...` 通过；前端基线命令因目录参数失败，改用 `bun --cwd` 复跑）
- [x] P0-05 确定保留、替换、拆分及删除模块
- [x] P1-01 设计并实现独立模型服务配置及加密存储（`creative_model_services` + `creative_model_credentials`，AES-GCM，Key 不回传）
- [x] P1-02 实现防 SSRF 的统一模型客户端与模型列表获取（`pkg/modelclient`，禁重定向、DNS 解析校验、仅显式开启时允许回环）
- [x] P1-03 替换文本模型调用（`service/director/llm.go`、`prompt_gen.go`、`canvas_agent.go` 全部走统一客户端）
- [x] P1-04 替换图片生成、编辑及批量调用（导演/画布图片 + 图片工作台 `/pg/images/generations` 新控制器 `CreativeImageGeneration`）
- [x] P1-05 替换视频提交、查询、取消、结果获取及恢复（外部任务 ID、服务快照、凭证版本恢复、取消接口）
- [x] P1-06 替换业务音频模型调用（画布 TTS 走 `/v1/audio/speech`）
- [x] P1-07 完善模型异常、幂等、凭证版本及任务隔离（`submission_status` dispatching/accepted/unknown；未知状态禁止自动重提；删除服务即吊销全部凭证版本）
- [x] P1-08 建立 Mock 服务并完成模型调用回归（`cmd/mockmodel`；身份/BYOK/文本/图片/视频/音频/画布/幂等/取消/重启恢复/隔离与 SSRF 全部实测通过）
- [x] P2-01 移除计费引擎、价格、倍率、折扣及表达式（`pkg/billingexpr`、`setting/ratio_setting`、`setting/billing_setting` 及全部计费服务/控制器/模型已删除）
- [x] P2-02 移除钱包、余额、会员、订阅及资金来源（`wallet_summary`、`funding_*`、`coupon*`、`subscription*`、`quota_*` 等已删除）
- [x] P2-03 移除充值、支付、回调、账单、退款及财务任务（`topup*`、`payment_*`、`creative_refund`、`task_billing`、订阅重置任务已删除）
- [x] P2-04 移除渠道、调度、健康检测及中转站后台（`channel*`、`ability`、`distributor`、`asset_lock`、管理后台路由已删除）
- [x] P2-05 移除本地通用 Relay 与完整中转站运行模式（`relay/` 整目录、`APP_MODE=full`、Unix Socket 回环、账号代理与 `CreativeSession` 票据已删除）
- [x] P2-06 实现独立数据库、Redis 初始化并清除计费表依赖（`model.InitDB` 只迁移身份/创作/BYOK 表；不再要求原站已初始化；无 LOG_DB、无渠道缓存、无定价初始化）
- [x] P2-07 提供历史业务数据迁移预览、校验及回滚方案（`docs/creative-migration.md` 重写 + `cmd/creative-migrate` 四模式工具，已用含中转站表的 SQLite 源库实测预览/执行/校验/重置）
- [x] P2-08 清理前端计费、资金、渠道和中转站页面（`bun run typecheck` 仅剩待新建的 `/model-services` 路由一项）
- [x] P2-08b 修复 P2-08 遗漏的失效接口链路（**关键**：`/api/user/models` 已被删除但 10 个创作页面仍在调用，导致模特穿搭/爆款主图/爆款设计无法选择模型；已改为 BYOK 能力模型 hook）
- [x] P2-09 完善模型服务配置、连接测试和业务绑定页面（`/model-services` 新页面 + `/director/settings` 改造；`bun run typecheck` 全绿、`bun run build` 成功）
- [x] P2-10 清理无用依赖、环境变量及部署配置（`go mod tidy`、`package.json` 移除 23 个零引用依赖、删除 12 个失效中间件、重写 compose/`.env.example`/迁移文档）
- [x] P2-11 执行第二阶段构建与回归并修复问题（后端 build/vet/test 全绿；前端 typecheck + build + 125 项测试通过；Go 侧计费/资金/渠道关键词残留归零）
- [x] P3-01 执行 Go 后端完整构建与测试（`go build`/`go vet`/`go test -count=1 ./...` 全绿）
- [x] P3-02 执行前端类型检查、构建及自动化测试（`bun run build:check` 通过、`bun test` 125 项通过）
- [x] P3-03 验证四大业务及公共业务端到端流程（图片工作台、视频工厂、智能画布全链路；文本/图片/视频/音频四类模型调用均走 BYOK）
- [x] P3-04 验证计费解耦、独立数据库及双 Mock 服务切换（独立库 22 张表无任何计费/资金/渠道表；18081↔18082 切换后历史任务仍按原凭证版本访问）
- [x] P3-05 验证异常、取消、幂等、重启恢复及历史任务（`unknown` 不自动重提、取消区分上游/本地、幂等收据、重启恢复轮询）
- [x] P3-06 验证用户、Key、任务、素材隔离与 SSRF 安全（元数据/内网/协议/用户信息 URL 全部拒绝；跨用户读写与本地文件访问均被拒）
- [x] P3-07 验证 FFmpeg、缓存、渲染队列、OSS/TOS 性能不退化（指纹成片缓存复用、源片免重编码、`-filter_complex_threads`/`-threads`/`-preset veryfast`、渲染队列并发槽位与中断恢复、`UploadReaderToTOS` 流式上传、`ACLPrivate` + `PreSignedURL` 私有签名下载均逐项核查在位）
- [x] P3-08 验证 Docker 镜像及独立部署配置（删除中转站 compose 与 Dockerfile.dev；`docker compose config` 校验通过；`CREATIVE_RENDER_REQUIRE_TOS` 默认改为 false）
- [x] P3-09 执行源码扫描和最终独立启动验收（全新目录 + SQLite + 无 Redis 启动，四大业务端到端通过；品牌残留已清理）
- [x] P3-10 完成最终验收报告与交付检查（`CREATIVE_REFACTOR_REPORT.md` 已输出）

## 6. 当前执行任务
- 任务编号：无（P3-01~P3-10 全部完成）
- 当前执行步骤：最终残留清理 + 报告输出已完成。
- 已修改内容：见第 9 节。
- 当前代码状态：后端 `go build`/`go vet`/`go test -count=1 ./...` 全绿；前端 `typecheck`、`build:check` 与 125 项测试通过；全新 SQLite 独立启动冒烟通过（注册 → BYOK 服务 → 能力绑定 → 图片生成）。
- 下一步操作：等待用户确认后再决定是否提交/推送/部署（本次未做任何提交）。

## 7. 已完成任务记录
- P0-01：确认仅处于 `yunb-creative`，基线 `8184ba1`；保留未跟踪 `web/classic/`；创建持久化进度文件。
- P0-02：四类模型调用集中在 `service/director/relay.go`；导演与画布共用文本/图片/视频/音频配置；三类图片工作台经 `PlaygroundImage` 进入本地 Relay；剪辑、素材、历史及上传链路独立可保留。
- P0-03：创作启动依赖共享库初始化、渠道缓存、定价、权限和 Unix Socket Relay；`model/migrateDB` 创建全部计费资金表；视频提交与任务表含预扣、结算、退款及渠道字段，需替换而非仅关闭路由。

## 8. 架构及技术决策
- 先替换业务模型调用，再删除计费及中转站代码，避免中间状态破坏业务。
- 保留业务鉴权、任务状态、调用日志、历史记录及必要限流，不保留财务语义。
- 新增用户级 `creative_model_services` 与凭证版本表；Base URL/API Key 变化生成新版本，历史异步任务按服务 ID + 凭证版本恢复原调用上下文，删除服务即不可再取凭证。
- `DirectorModelSettings` 改为各能力绑定服务 ID + 模型；前端直接通过所选服务获取 `/v1/models`，不再读取渠道、价格或本地 Token。
- `pkg/modelclient` 统一处理协议路径、鉴权、响应错误、SSRF 拨号校验和禁止重定向；不导入 Relay、计费、渠道或定价模块。
- 渠道素材映射（`asset://`）整体删除：视频与图片引用一律使用对象存储地址，不伪造 asset ID。
- 异步视频任务在业务表内记录 `model_service_id`、`credential_version`、`submission_status`；外部明确拒绝才直接失败，网络中断等未知状态标记 `unknown` 并提示人工核查，禁止自动重提；提交携带 `Idempotency-Key`。
- 身份与模型 Key 解耦：平台使用自身会话登录（`/api/user/login|register|logout`、`/api/user/self`），不再代理原 UToken 账号接口，也不再共享原站会话票据。
- 数据隔离收紧：导演/画布/素材接口一律按当前登录用户过滤，删除原“管理员可查看全部用户”的旁路。
- 独立数据库：`model.InitDB` 仅迁移身份、创作、素材、渲染与 BYOK 表；不再有 LOG_DB、渠道缓存、定价初始化与共享库前置检查。
- 已删除运行模式：`APP_MODE=full` 与 `common.AppMode()`；进程恒为创作平台。

## 9. 文件变更记录
- 新增 `CREATIVE_REFACTOR_PROGRESS.md`：跨模型持久化任务进度。
- 新增 `pkg/modelclient/client.go`：统一外部模型客户端（Base URL 规范化、SSRF 防护、禁重定向、模型列表、视频取消、超时）。
- 新增 `model/creative_model_service.go` 与测试：模型服务与凭证版本的加密存储、归属校验、能力解析与历史快照。
- 新增 `controller/creative_model_service.go`、`controller/creative_auth.go`、`controller/creative_image.go`：BYOK 服务 CRUD/连接测试/模型列表、创作平台身份接口、图片工作台生成。
- 重写 `model/director_settings.go`、`controller/director_settings.go`、`service/director/relay.go`、`router/creative_api.go`、`router/main.go`、`router/web-router.go`、`common/app_mode.go`、`main.go`、`creative_runtime.go`、`model/main.go`、`model/user.go`、`model/option.go`、`model/errors.go`（待同步）、`middleware/auth.go`、`middleware/body_cleanup.go`、`controller/user.go`、`controller/misc.go`、`controller/setup.go`、`logger/logger.go`。
- 删除：`relay/`、`pkg/billingexpr/`、`pkg/perf_metrics/`、`oauth/`、`setting/{billing_setting,ratio_setting,perf_metrics_setting,operation_setting,model_setting,reasoning,console_setting,performance_setting}`、全部渠道/计费/订阅/支付/令牌/组织/代理相关 controller、service、model、middleware、router 文件，以及 `service/creative_submission.go`、`model/director_entity_asset.go`、`controller/director_entity_asset.go`、`service/director/entity_asset.go`。
- 保留：四大业务与公共业务（导演、画布、图片工作台、素材、剪辑渲染、FFmpeg、TOS/OSS、幂等提交中间件、渲染队列）。
- 前端 P2-08 清理（`web/default/src`）：
  - 删除资金门禁与死代码：`components/layout/components/quota-gated-outlet.tsx`（无余额即拦截四大业务并引导充值）、`chat-presets-item.tsx`、`config/system-settings.config.ts`、`components/ai-elements/`（整目录无引用）、`components/owner-filter.tsx`、`lib/owner.ts`、`components/model-discount-rows*`、`components/notification-popover.tsx`、`hooks/use-notifications.ts`、`hooks/use-top-nav-links.ts`、`hooks/use-sidebar-config.ts`（sidebar_modules 后台开关）、`hooks/use-admin.ts`、`lib/admin-permissions.ts`、`lib/format.ts`、`lib/currency.ts`、`lib/discount.ts`、`lib/channel-connection-info.ts`、`lib/oauth.ts`、`lib/passkey.ts`、`lib/secure-verification.ts`、`lib/nav-modules.ts`、`stores/notification-store.ts`、`routes/_authenticated/asset-library/`。
  - 删除认证死链路：`features/auth/{forgot-password,otp,passkey,secure-verification,reset-password-confirm}`、`features/auth/components/{oauth-providers,oauth-callback-screen}.tsx`、`features/auth/hooks/{use-oauth-login,use-email-verification,use-phone-verification}.ts`、`features/auth/lib/oauth.ts`、`routes/(auth)/oauth.tsx`。
  - 删除 profile 资金与安全模块：`checkin-calendar-card`、`passkey-card`、`two-fa-card`、`sidebar-modules-card`、`profile-security-card`、`tabs/`、`dialogs/`、`hooks/{use-two-fa,use-access-token}.ts`、`lib/`、`constants.ts`。
  - 删除顶栏中转站导航：`public-header.tsx`、`public-navigation.tsx`、`mobile-drawer.tsx`、`top-nav.tsx`、`nav-link-item.tsx`、`header-logo.tsx`、`config/top-nav.config.ts`、`footer.tsx`（含 New API 归属与演示站模式）。
  - 重写：`features/auth/{types,api,constants,index}.ts`、`lib/{storage,validation}.ts`、`sign-in/components/user-auth-form.tsx`、`sign-up/components/sign-up-form.tsx`、`hooks/use-auth-redirect.ts`、`stores/auth-store.ts`（AuthUser 精简为纯身份字段）、`features/profile/{types,api,lib,index}.tsx`、`hooks/use-profile.ts`、`components/{profile-header,profile-settings-card,language-preferences-card}.tsx`、`hooks/{use-sidebar-data,use-sidebar-view,use-user-display,use-system-config}.ts`、`stores/system-config-store.ts`（移除货币配置）、`components/profile-dropdown.tsx`、`components/layout/{index.ts,types.ts,lib/sidebar-view-registry.ts}`、`components/layout/components/{app-header,public-layout,authenticated-layout,nav-group}.tsx`、`routes/{__root,index}.tsx`、`lib/app-mode.ts`（删除 `full` 模式）、`creative/pages.json`。
  - 移除导演/素材页的“管理员归属筛选”UI：后端 `directorOwnerFilter` 已恒为当前用户，前端保留即为死 UI 且暗示越权。
- 前端 P2-09 新增：
  - `features/model-services/api.ts`：BYOK 服务 CRUD、连接测试、模型列表（`/api/creative/model-services`）。
  - `features/model-services/model-services-page.tsx`：服务增删改、Base URL、API Key（密文输入、编辑时留空沿用已存 Key）、测试连接、获取模型、四项能力模型绑定、异常展示、删除二次确认（提示历史任务将无法继续查询）。
  - `routes/_authenticated/model-services/index.tsx`：新增 `/model-services` 路由。
  - 重写 `features/director/director-settings-page.tsx`：改为“各能力选择模型服务 + 模型”，移除 `getDirectorTokenOptions`、`getUserModels` 与令牌相关 UI。
  - 更新 `features/director/types.ts`、`features/director/api.ts`（`DirectorModelSettings` 改为服务 ID 绑定，删除 `DirectorTokenInfo`/`tokens`）、`features/canvas/canvas-editor-page.tsx`（模型就绪判断改为服务 ID + 模型）。
  - 修正 3 处导演路由非法分类跳转：由已删除的 `/dashboard` 改为 `/director`。
- 前端 P2-08b（修复失效接口链路）：
  - 新增 `features/model-services/use-capability-models.ts`：按能力读取导演设置绑定的服务与模型，再用 `GET /api/creative/model-services/:id/models` 拉取该服务模型；绑定模型恒在首位，上游 `/v1/models` 不可用时仍可使用绑定模型。
  - 10 个创作页面/hook 改用该 hook，移除对已删除接口的依赖：`try-on-page`、`duo-try-on-page`、`multi-try-on-page`、`model-studio-page`、`product-design-page`、`closeup-image-page`、`hero-set-page`、`hero-image-page`、`fashion-design-page`、`detail-page-page`、`hooks/use-design-generation.ts`。
  - `lib/api.ts`：删除 `getUserModels`、`getUserGroups`、`getNotice`、`get2FAStatus`/`setup2FA`/`enable2FA`/`disable2FA`/`regenerate2FABackupCodes`、`getCommonHeaders`，并停止发送中转站请求头 `New-Api-User`（平台身份改由会话 Cookie 承担）。
  - 删除中转站遗留死代码：`assets/brand-icons/`（OAuth 供应商与 Stripe 图标）、`assets/clerk-*.tsx`、`components/data-table/`（后台表格）、`truncated-text.tsx`、`provider-badge.tsx`、`lib/lobe-icon.tsx`、`lib/use-chart-theme.ts`、`lib/vchart.ts`、`group-badge.tsx`、`model-group-selector.tsx`、`masked-value-display.tsx`、`risk-acknowledgement-dialog.tsx`、`table-id.tsx`、`react-icon-by-name.tsx`、`json-editor.tsx`、`json-code-editor.tsx`、`tag-input.tsx`、`multi-select.tsx`、`hooks/use-table-*.ts`、`tanstack-table.d.ts`；`env.d.ts` 移除 vchart 声明。
  - `package.json` 移除 23 个零引用依赖（codemirror×4、lezer、lobehub、react-table、react-virtual、visactor×2、ai、nanoid、next-themes、qrcode.react、react-icons、shiki、sse.js、stream-markdown-parser、tokenlens、use-stick-to-bottom、react-query-devtools、router-devtools、xyflow），`bun install` 同步锁文件。
  - `features/model-services/model-services-page.tsx`：列表区由嵌套三元改为三个并列条件块，消除 lint `no-nested-ternary`。
- 后端 P2-08b：
  - 新增 `GET /api/user-agreement`、`GET /api/privacy-policy`（读取 `CREATIVE_USER_AGREEMENT` / `CREATIVE_PRIVACY_POLICY`，支持 Markdown/HTML/外链）；`GetStatus` 增加 `user_agreement_enabled` / `privacy_policy_enabled`，注册页法律同意勾选恢复可用。
  - 删除失效中间件：`secure_verification.go`、`email-verification-rate-limit.go`、`recover.go`（RelayPanicRecover）、`gzip.go`（DecompressRequestMiddleware）；移除 `AdminAuth`、`RootAuth`、`PublicReadCORS`、`DownloadRateLimit`、`SearchRateLimit`、`GetLanguage`。
  - `middleware/cors.go` 版本响应头由 `X-New-Api-Version` 改为 `X-Creative-Version`。
  - 修正 `router/director-router.go`、`router/canvas-router.go`、`router/creative_api.go` 中残留的“回环网关 /v1/*、计费计到调用者账户、New-Api-User”注释。
- 后端 P2-11 死代码彻底清理（编译驱动 + 全仓引用扫描，全部经 `go build`/`go test` 验证）：
  - `dto/` 由 30 个文件收敛为 2 个：删除全部中转站 Relay 协议 DTO（claude/gemini/openai_request/openai_response/midjourney/suno/notify/pricing/ratio_sync/release_file/rerank/sensitive/audio/embedding/realtime/video/openai_video/openai_compaction/task/request_common/values/error/playground/channel_settings/operations_workbench/desktop_usage 等）及其测试；仅保留 `dto/limits.go`（`MaxImageN`、`MaxTaskDurationSeconds`）与 `dto/user_settings.go`（`UserSetting` 精简为仅 `language`，移除额度预警/通知渠道/扣费策略/侧边栏模块字段）。
  - 删除 `types/` 整个包（111 个导出符号中 110 个无引用，剩余 1 个仅被已删除的中间件使用）。
  - 删除 `constant/` 中的 `azure.go`、`cache_key.go`、`finish_reason.go`、`midjourney.go`、`multi_key_mode.go`、`task.go`、`waffo_pay_method.go`；`context_key.go` 收敛为仅剩实际使用的键。
  - 删除 `common/` 中的 `device_auth.go`、`endpoint_defaults.go`、`hash.go`、`pprof.go`、`quota.go`、`topup-ratio.go`、`api_type.go`、`endpoint_type.go`、`model.go`、`verification.go`、`totp.go`、`yuncontrol_revoke.go`、`user_discount.go` 等计费/渠道/2FA/邮箱验证残留；`constants.go`、`str.go`、`gin.go`、`redis.go`、`utils.go`、`errors.go`、`i18n/keys.go` 中的零引用符号（额度、渠道、令牌、兑换码、充值、订阅、支付、组织、代理、OAuth、2FA 等）全部移除，`i18n/keys.go` 由 400+ 键收敛为 12 个在用键。
  - 删除 `setting/rate_limit.go`（模型请求限流，中转站能力）。
  - `middleware/turnstile-check.go` 由“未接线死代码”改为接回 `POST /api/user/login|register`（`TurnstileCheckEnabled=false` 时直通，行为不变），并改用 `common.DecodeJson` 满足项目 JSON 规范。
  - `go mod tidy`：`go.sum` 减少 2824 行，`go.mod` 减少 54 行。
  - 第二轮符号级清理（逐个确认零引用后删除，脚本批量回滚漏掉的残余）：`common/quota_math.go`（39 处额度换算符号，零引用）、`common/topup-ratio.go`、`common/endpoint_type.go`、`common/model.go`（`IsOpenAIResponseOnlyModel`/`IsImageGenerationModel` 仅被已删的渠道端点映射使用）、`constant/channel.go`（63 个渠道类型常量）、`constant/api_type.go`、`constant/endpoint_type.go`；`common/str.go` 删除 `NormalizeBillingPreference`、`common/constants.go` 删除 `ThemeAwarePath`（`/console/topup` → `/wallet` 等中转站路径重写）；`constant/context_key.go` 收敛为仅 `ContextKeyUserSetting` 与 `ContextKeyLanguage`（移除渠道锁定、模型折扣、文件清理、管理员拒绝原因、审计标记）。
  - 清理过程产生的临时备份目录 `.deadcode-backup/` 已删除；所有被删文件均为 Git 已跟踪文件，可随时由 `git show HEAD:<path>` 恢复。
- 后端 P1-08 回归中发现的缺陷与修复：
  - **Redis 可选性缺陷（影响独立部署）**：文档声明 Redis 可选，但 `creative_runtime.go` 的执行器租约与 `router/creative_submit.go` 的幂等收据无条件使用 `common.RDB`，未配置 Redis 时启动即 nil panic。修复：租约在 `!common.RedisEnabled` 时跳过并记录“本进程即唯一执行器”；幂等收据新增进程内回退（`reserveSubmission`/`loadSubmission`/`completeSubmission`，保留 pending→payload 的 CAS 语义），Redis 启用时行为不变。
  - **会话上下文缺失（导致身份与业务接口全部不可用）**：`router/creative_api.go` 的 `validateSession` 只校验会话、未把用户 ID 写入 gin 上下文，`/api/user/self` 与 `/pg/images/generations` 的 `c.GetInt("id")` 恒为 0，返回 `invalid credentials`。修复：删除该自定义中间件，两处路由直接复用 `middleware.UserAuth()`。
  - **模型服务更新会清空能力模型**：`UpdateCreativeModelService` 全量写入四项能力模型，只改 Base URL 时模型绑定被清空。修复：新增 `CreativeModelServiceUpdate`，能力模型改为指针字段，未提交字段保留原值；补充单元测试覆盖“只改名称与地址时保留模型且不生成新凭证版本”。
  - **视频任务取消未接线**：`VideoGenerationService.CancelVideoTask` 无任何调用方，也没有 HTTP 路由与前端入口。修复：新增 `CancelGeneration`（区分上游取消与仅本地取消：无外部任务 ID、受理状态未知、凭证已吊销、上游拒绝取消时均只停止本地轮询并给出明确说明）、`POST /api/director/videoGeneration/cancel`、前端 `cancelDirectorVideoGeneration` 与视频步骤卡片上的取消按钮（仅对 pending/processing 任务显示，提示区分“已取消上游”与“仅停止本地轮询”）。
  - 删除零引用包 `pkg/cachex`、`pkg/ionet`（中转站缓存与代理遗留），`go mod tidy` 同步依赖。
- 新增 `cmd/mockmodel/main.go`：仅监听回环的本地假模型服务，实现 `/v1/models`、`/v1/chat/completions`、`/v1/images/generations`、`/v1/audio/speech`、`/v1/video/generations`（提交/查询/取消）、`/mock/*` 静态资源与 `/healthz`；支持 `-name` 与 `-video-delay`（用于验证未完成任务场景），不产生任何真实消费。
- 存储回退统一（P3 回归中发现）：画布生成与用户上传在未配置 TOS 时回退本地磁盘，导演链路的 `storeBytesToTOS`/`storeRemoteFileToTOS` 却强制要求 TOS，导致无对象存储时视频工厂不可用。修复：两处同样回退本地存储；`toDataURL` 增加本地文件支持（读取后内联为 data URL，限制 20 MB），保证参考图仍可被外部模型消费。
- 品牌与文档清理：`common.SystemName` 默认值由 `New API` 改为 `yunb-creative`（`CREATIVE_SITE_NAME` 可覆盖）；删除零引用的邮件与 2FA 残留（`common/email.go`、`email_test.go`、`totp.go`、`email_ntlm_auth.go`、`email-outlook-auth.go`）；删除中转站文档与部署配置（`README.{en,fr,ja,zh_CN,zh_TW}.md`、`README_MY.md`、`docs/` 下 agent-*、conversation-*、desktop-*、wallet-subscription-accounting、subscription-markup、ionet-client、release-files、regression-*、translation-glossary*、creative-yunb-compat.patch 及 `docs/{channel,openapi,installation,images}`、`docker-compose.yml`、`docker-compose.dev.yml`、`Dockerfile.dev`）；`Dockerfile` 产物与入口由 `new-api` 改为 `creative-server`；重写 `README.md` 为创作平台说明（业务能力、BYOK 配置、异步任务语义、存储、迁移、本地联调、目录结构）。
- 最终残留清理轮（P3-10 阶段，编译驱动 + 逐符号引用复核）：
  - **前端初始化向导去除中转站「使用模式」步骤**：删除 `features/setup/components/usage-mode-step.tsx`；`setup-wizard.tsx` 由 4 步改 3 步（数据库 / 管理员 / 复核），移除 `SelfUseModeEnabled`、`DemoSiteEnabled` 预填与 `validateUsageModeStep`；`types.ts` 删除 `SetupUsageMode` 与两个后端从未接收的字段；`api.ts` 的 `buildSetupPayload` 只提交 `username/password/confirmPassword`；`complete-step.tsx` 移除「Usage mode」展示行。该步骤文案直接宣称「billing and quota control / Pricing and billing options」，属于可达的中转站残留。
  - **i18n 死键清理**：`src/i18n/static-keys.ts` 全仓零引用，直接删除；7 个语言包（en/zh/zh-TW/fr/ru/ja/vi）由 8214 键裁剪为 1829 键（第一轮按源码子串命中裁剪，第二轮按引号字面量精确裁剪，保留 `preset.*` 动态键），其中 1072 个资金/渠道类键全部清除；随后 `bun run i18n:sync` 重新对齐。生产包总体积由 16.3 MB 降至 12.7 MB。
  - **删除桌面端死代码**：`electron/`（New API 桌面壳，依赖后端已删除的 `/api/desktop-auth/authorize|token|session`，client_id `yun-token-desktop`，打包 `new-api` 二进制）与 `.github/workflows/electron-build.yml` 一并删除。
  - **删除中转站脚本**：`bin/migration_v0.2-v0.3.sql`、`bin/migration_v0.3-v0.4.sql`（额度/令牌迁移 SQL）、`bin/time_test.sh`（中转站压测脚本）。
  - **构建与部署脚本对齐**：`makefile` 重写（移除已删除的 `docker-compose.dev.yml`、`new-api` 服务名、`one-api.db` 及 `SelfUseModeEnabled`/`DemoSiteEnabled` 重置逻辑）；`auto.sh`、`deploy/start.sh`、`deploy/stop.sh` 的应用名与二进制由 `new-api` 改为 `creative-server`。
  - **中转站运行时配置清除**：`constant/env.go` 由 25 个变量收敛为 4 个（保留 `MaxFileDownloadMB`、`MaxRequestBodyMB`、`AnonymousRequestBodyLimitKB`、`TrustedRedirectDomains`），删除 `TaskPricePatches`（定价补丁）、`GenerateDefaultToken`、`CountToken`、`GetMediaToken`、`ForceStreamOption`、`StreamingTimeout`、`TaskTimeout*`、`NotifyLimit*`、`AzureDefaultAPIVersion`、`DifyDebug`、`ErrorLogEnabled`、`StreamScannerMaxBufferMB`、`UpdateTask`、`TaskQueryLimit`；`common/constants.go` 删除 SMTP 全套、`EmailLoginAuthServerList`、`MemoryCacheEnabled`、`RequestInterval`、`BatchUpdateInterval`、`GeminiSafetySetting`、`CohereSafetySetting`、`SearchRateLimit*`、未使用角色常量（`RoleGuestUser`/`RoleUserManager`/`RoleAdminUser`）与空 `var ()`/`const ()` 块；`common/init.go` 同步删除对应环境变量装配，并把请求 ID 头由 `X-Oneapi-Request-Id` 改为 `X-Creative-Request-Id`、`--help` 文案改为创作平台（保留 OneAPI/QuantumNous 归属行）。清理后再次扫描 `common/constants.go` + `constant/*.go`，死符号为 0。
  - **依赖与许可证**：`go mod tidy` 移除 `github.com/pquerna/otp`（2FA）、`github.com/boombuler/barcode`（2FA 二维码）、`github.com/Azure/go-ntlmssp`（邮件 NTLM）；`THIRD-PARTY-LICENSES.md` 按当前 `go.mod`/`package.json` 过滤，删除 59 行已不存在的依赖（含 `go-epay`、`stripe-go`、`bedrockruntime`、`webauthn`、`jwt` 等）与 electron 章节，补录 `github.com/volcengine/ve-tos-golang-sdk/v2`（Apache-2.0），移除孤儿「Proprietary/Internal」章节。
  - **默认配置**：`common.SQLitePath` 默认值由 `one-api.db` 改为 `creative.db`；`.env.example` 删除已失效的 `MEMORY_CACHE_ENABLED`、`POLLING_INTERVAL`。

### 最终收尾轮（2026-12-09 19:00 起，用户确认后执行）
- **GitHub Actions 发布流程清理（用户已确认）**：
  - 删除 `.github/workflows/docker-build.yml`、`docker-image-branch.yml`、`release.yml`——三者均登录 Docker Hub 并向 `calciumion/new-api` 推送多架构镜像、cosign 签名，且构建/发布名为 `new-api` 的中转站二进制。
  - 新增 `.github/workflows/ci.yml`：**仅构建与测试**（后端 `go build`/`vet`/`test`；前端 `typecheck`/`bun test`/`build:check`；Docker 镜像 `push: false` 本地构建 + 许可证文件存在性校验 + FFmpeg 运行时校验 + 启动冒烟并断言 `/api/status` 不含价格/额度/余额字段）。无任何 registry 登录、无推送、无 Release、`permissions: contents: read`，仅在 `yunb-creative` 分支与 PR 上触发，**不触发任何远程发布任务**。
  - 保留 `.github/workflows/pr-check.yml`（PR 质量门禁，非发布流程）；全仓复扫 `calciumion`、`new-api:`、`new-api-` 残留为 0（仅进度/报告文档中的历史描述）。
  - YAML 结构经 `yaml` 解析校验通过（`ci.yml` jobs：`backend`/`frontend`/`docker-smoke`）。
- **开源许可证与归属声明（用户已确认）**：
  - 新增 `web/default/src/features/legal/attribution.tsx`：导出 NOTICE 要求的原文 `Frontend design and development by New API contributors.`（固定英文、不走 i18n 以免被改写）与原项目链接 `https://github.com/QuantumNous/new-api`，并附「本软件为修改版本、遵循 AGPLv3」说明。
  - 新增 `web/default/src/features/legal/about.tsx` 与路由 `web/default/src/routes/about.tsx`（`/about`）：修改版本声明（AGPLv3 第 7(c) 条）、原项目归属、许可证与源码获取声明（AGPLv3 第 6 条）、三个许可证文件下载入口。
  - 归属区块接入位置：隐私政策页、用户协议页（`legal-document.tsx` 四个分支全覆盖）、设置页新增「关于与开源许可」卡片（`features/profile/components/about-license-card.tsx`）、登录页与注册页底部。**未恢复**原中转站 footer、导航或任何已删除业务页面。
  - 许可证随产物分发：`rsbuild.config.ts` 增加 `rspack.CopyRspackPlugin`（`toType: 'file'`），把根目录 `LICENSE`、`NOTICE`、`THIRD-PARTY-LICENSES.md` 复制到 `dist/licenses/`；因后端 `//go:embed web/default/dist`，**独立二进制也内含许可证文件**；`Dockerfile` 同步在 builder 阶段 `COPY LICENSE NOTICE THIRD-PARTY-LICENSES.md /build/`，运行时镜像仍保留 `/licenses/`。已实测 `dist/licenses/` 三个文件齐全。
  - `Dockerfile` 版本注入加固：`VERSION` 为空时回退 `creative-dev`，避免把空串注入 `common.Version`。
- **前端静态资源残留清理**：删除零引用的 `web/default/public/{abc.png,icon.png,pay-apple.png,pay-card.png,pay-google.png,true.png,waffo-logo-dark.svg,waffo-logo-light.svg}`（支付品牌与中转站杂项图标），保留 `favicon.ico` 与 `logo.png`（`index.html` 与 `DEFAULT_LOGO` 引用）。
- 路由树用 `@tanstack/router-generator` 的 `Generator` 类重新生成，`/about` 已进入 `routeTree.gen.ts`。
- 格式化影响面核查：执行 `bun run format` 后，389 个被触碰文件中 322 个 Git 零 diff（仅重写相同内容），其余 60 个为本次改造已修改文件；`git diff` 与 `git diff -w` 仅 5 个文件各 1 行纯空白差异、1 个文件引号归一，**未引入无关的大规模格式化变更**。`bun run typecheck`、`bun run build:check`、`bun test`（125 项）复验通过，新增文件 `oxlint` 零告警、版权头合规。

### 第三轮：最终收尾审查（GitHub Actions / 许可证 / 全量审查）

- **发布流水线清理**：删除 `.github/workflows/docker-build.yml`、`docker-image-branch.yml`、`release.yml`（原向上游 `calciumion/new-api` 推送镜像、构建 `new-api` 二进制）；新增 `.github/workflows/ci.yml`，仅做后端 `go build`/`go vet`/`go test`、前端 `bun install`/`typecheck`/`test`/`build` 与 Docker 镜像**构建校验**，**不含任何 push / release / deploy 步骤**，不触发远程 Actions。YAML 已用 `@rsbuild/core` 同源 `yaml` 解析器校验通过。
- **开源许可证与归属**：新增 `web/default/src/features/legal/attribution.tsx`（`AttributionNotice`，含 "Frontend design and development by New API contributors." 与 `https://github.com/QuantumNous/new-api` 外链、修改版声明、AGPLv3 许可证与源码获取声明）；新增 `/about` 页面（`routes/about.tsx` + `features/legal/about.tsx`）；法律文档页（用户协议 / 隐私政策）底部挂载归属区块；个人设置页新增「关于与许可证」卡片（`features/profile/components/about-license-card.tsx`）；登录页与注册页底部挂载归属行。**未恢复**原中转站 footer、导航或业务页面。
- **许可证随产物分发**：`rsbuild.config.ts` 新增 `output.copy`，把仓库根 `LICENSE`、`NOTICE`、`THIRD-PARTY-LICENSES.md` 复制到 `dist/licenses/`（实测三个文件均已产出）；`Dockerfile` 在前端构建阶段 `COPY LICENSE NOTICE THIRD-PARTY-LICENSES.md /build/`，镜像内同样携带。
- **前端静态资源清理**：删除零引用的支付品牌与杂项图标 `abc.png`、`icon.png`、`pay-apple.png`、`pay-card.png`、`pay-google.png`、`true.png`、`waffo-logo-dark.svg`、`waffo-logo-light.svg`。
- **误删接口修复（重要）**：审查发现前端 `features/director/api.ts` 仍在调用 `GET/POST /api/director/asset/sync`、`GET /api/director/asset/entity/list`，而对应后端 `controller/director_entity_asset.go`、`controller/asset.go` 已被删除。核对 `git show HEAD:` 确认这两个接口是**本次改造误删**（HEAD 中存在）。进一步追溯发现该功能依赖「渠道素材库 + asset_id 协议」，与 BYOK 纯创作定位冲突且在无渠道表的新库中无法工作，因此按**前端移除**处理而非后端重建：删除 `components/entity-asset-row.tsx`、`DirectorEntityAsset` 类型、两个 API 函数，以及 `studio/entity-step.tsx`、`studio/shots-step.tsx` 中的资产查询/轮询/行渲染代码。实体图片本身仍通过 `firstFrameImage` / 本地路径正常参与视频生成，业务链路未受影响。
- **死代码清理**：`common/user_discount.go`（240 行按用户按模型折扣/代理商授权定价，零引用）及其测试删除；`i18n/keys.go` 删除 26 个空 `const ()` 块及孤立注释；`model/errors.go` 删除 2 个空 `var ()` 块。
- **后端语言包裁剪**：`i18n/locales/{en,zh-CN,zh-TW}.yaml` 由 328 键裁剪到 12 个服务端实际引用键（三个文件一致）。核查依据：全部翻译调用均经 `i18n.Msg*` 常量，无动态拼接键；语言包仅 `go:embed` 内嵌、无 HTTP 暴露。清掉的 316 键含 token 额度、兑换码、订阅、支付、渠道、钱包等全部中转站文案。
- **品牌残留**：`logger/logger.go` 日志文件名由 `oneapi-%s.log` 改为 `creative-%s.log`。`common/init.go` 启动时的 `Original Project: OneAPI by JustSong` 归属行属 NOTICE 要求，保留。

#### 审查结论（11 项重点）

| # | 审查项 | 结果 |
|---|---|---|
| 1 | 是否误删四大核心创作业务 | 未误删。视频工厂/模特穿搭/爆款主图/爆款设计/智能画布/导演工作台路由与控制器均在位 |
| 2 | 是否误删智能画布、素材库、历史记录、公共组件 | 未误删。仅删除依赖「渠道素材库协议」的实体素材同步（见上），素材库 CRUD、画布、历史记录完整 |
| 3 | 业务接口缺失 | 修复 1 处（见上）。其余 7 条扫描告警经核实为脚本 BASE 常量解析误判——后端 `character`/`scene`/`prop`/`storyboard` 四类实体的 `GET`/`POST`/`PUT`/`DELETE` + `/list` + `/prompt` + `/image` 全部注册 |
| 4 | 前后端接口不一致 | 0 处（106 条后端路由 vs 69 处前端调用，逐一核对） |
| 5 | 本地计费、预扣费、结算、退款逻辑 | 0 处。命中项全为注释、`cmd/creative-migrate` 的禁迁表清单（有意保留） |
| 6 | 钱包、订阅、渠道、余额、定价依赖 | 0 处（`user_discount.go` 已删） |
| 7 | 原中转站数据库与 Redis 依赖 | 0 处。`one-api.db` 默认路径已改为 `creative.db` |
| 8 | 失效引用、无用依赖、废弃配置 | 本轮再清 1 个死文件 + 316 个死翻译键 + 8 个无引用静态资源；`go mod tidy` 已收敛 |
| 9 | API Key 泄漏、用户隔离、SSRF | 通过。`EncryptedKey` 标记 `json:"-"` 永不序列化，仅暴露 `apiKeyHint` 脱敏值；全部模型服务/导演设置查询均带 `user_id` 条件，凭证读取前先做归属校验；SSRF 含 scheme 限制、用户信息/查询/片段拒绝、元数据地址拦截、私有/回环/链路本地地址拦截、白名单与显式回环开关、**DNS 重绑定防御**（拨号前对全部解析 IP 复校验）、禁止重定向且重定向不携带 Key |
| 10 | 是否误删 FFmpeg、TOS、任务恢复、幂等、成片复用 | 未误删。`ffmpeg.go`、`edit_render.go`(934 行)、`edit_queue.go`、`storage.go`、`video_gen.go`、`common/tos.go`、`router/creative_submit.go`、`creative_runtime.go` 全部在位；并发槽位（`releaseRenderSlot`/`ImageSlot`/`VideoSlot`/`LLMSlot`）、sha256 指纹缓存复用、`canReuseEditSource` 免重编码、`RequeueInterruptedEditRenders` 中断恢复、`ResumeDirectorPolling`/`ResumeCanvasPolling` 均保留 |
| 11 | 无关的大规模格式化、生成文件、构建产物 | 无。`bun run format` 触碰的 389 个文件中，仅 60 个同时被 Git 记录为已修改（其余为幂等重写）；这 60 个的 `git diff` 与 `git diff -w` numstat 完全一致（无纯空白 churn），双引号计数无变化。工作区无 `dist/`、`node_modules`、`.log`、`.db` 等产物 |

#### 变更分类统计（本轮结束时）

- 已跟踪删除：1910 项
- 已跟踪修改：162 项
- 新增未跟踪：22 项（`.github/workflows/ci.yml`、`cmd/creative-migrate/`、`cmd/mockmodel/`、`pkg/modelclient/`、`controller/creative_*.go`、`model/creative_model_service*.go`、`dto/limits.go`、`web/default/src/features/legal/{about,attribution}.tsx`、`web/default/src/features/model-services/`、`web/default/src/features/profile/components/about-license-card.tsx`、`web/default/src/features/profile/lib.ts`、两份交付文档，以及用户既有的 `web/classic/`，后者不得改动）

### 第四轮：Docker 实际构建、FFmpeg 真实渲染、独立 MySQL/Redis 验收与缺陷修复

#### 环境与前置发现

- Docker 29.1.3 可用；本机无 FFmpeg / MySQL，有 `redis-server`；宿主 `bun 1.4.4`、`go` 可用。
- **宿主存在疑似原中转站实例**：MySQL 监听 `*:3306` / `*:33060`（`/usr/local/mysql/bin/mysqld`），Redis 监听 `*:6379`。**全程未连接、未读取、未修改**。此前所有测试均使用 `SQLITE_PATH` + `REDIS_CONN_STRING` 留空（已核对 `/tmp/creative-run/run.env`），确认从未触碰。
- 沙箱网络：宿主机经 `HTTP(S)_PROXY=http://127.0.0.1:59729` 上网，容器不继承。`docker build` 需显式传 `--build-arg HTTP_PROXY/HTTPS_PROXY=http://host.docker.internal:59729`。

#### Docker 镜像实际构建（结果：成功）

- 交付 `Dockerfile` 的 `bun install --frozen-lockfile` 在沙箱代理下多次失败（`ConnectionRefused`、`502`、`Integrity check failed for tarball`，每次失败包不同），根因是代理对 npm tarball 的高并发请求不稳定。
- 已在容器内**独立验证该步骤本身可用**：`oven/bun:1` + 仓库 `web/package.json` / `web/bun.lock` / `web/default/package.json`，`bun install --frozen-lockfile --network-concurrency=4` 一次成功（508 包 / 80s）。
- 完整镜像改用 `Dockerfile.verify.tmp` 构建，**与交付 Dockerfile 仅差一行**（把 `RUN bun install --frozen-lockfile` 换成 `COPY --from=creative-deps:verify /build/web/node_modules ./node_modules`；`creative-deps:verify` 是用同一 lockfile 在 linux/arm64 容器内真实安装的依赖镜像）。宿主 `node_modules` 为 darwin 原生绑定，不可用于 linux 容器。
- 镜像产物 `yunb-creative:verify`（946 MB）实测内容：
  - `/licenses/LICENSE`、`/licenses/NOTICE`、`/licenses/THIRD-PARTY-LICENSES.md` 三件套齐备；
  - `ffmpeg 5.1.9-0+deb12u1`，`ass` 与 `drawtext` 滤镜均可用（字幕链路可真实执行）；
  - `/creative-server` 二进制存在，`--help` 保留 `Original Project: OneAPI by JustSong` 与 `Maintainer: QuantumNous` 归属行；
  - 启动日志 `TOS upload disabled: ... uploads fall back to local storage`，无任何自动调用真实模型的行为。

#### 独立 MySQL + 独立 Redis 验收（结果：通过）

- 创建 `--internal` 隔离网络 `creative-verify-net`（无外网网关，**物理上无法访问宿主 3306/6379**）。
- 容器：MySQL 8.0（`creative_verify` 库）、Redis 7-alpine（`requirepass`）、平台容器三者同处该内部网络；平台以 `SQL_DSN=creative:***@tcp(creative-verify-mysql:3306)/creative_verify` 与 `REDIS_CONN_STRING=redis://:***@creative-verify-redis:6379/0` 启动，日志确认 `using MySQL as database`、`Redis is enabled`。
- 全新库初始化后共 **22 张表**：`canvas_generations`、`canvas_projects`、`creative_model_credentials`、`creative_model_services`、`director_asset_categories`、`director_assets`、`director_characters`、`director_edit_projects`、`director_episode_characters`、`director_episode_scenes`、`director_episodes`、`director_image_generations`、`director_model_settings`、`director_projects`、`director_props`、`director_scenes`、`director_storyboard_characters`、`director_storyboards`、`director_video_generations`、`options`、`setups`、`users`。**资金/渠道/支付/日志类表为 0**。
- Mock 模型服务以 `--network container:creative-verify-app` 与平台共享网络命名空间（Mock 强制回环监听），Base URL 为 `http://127.0.0.1:18081`，配合 `CREATIVE_MODEL_ALLOW_LOOPBACK=true`。

#### 端到端验证（结果：31/32 通过，唯一失败为测试脚本参数错误，已修正）

覆盖：健康检查、`/api/status` 不含价格/额度/钱包字段、注册与会话、BYOK 模型服务创建（响应不含明文 Key、`apiKeyHint=sk-v****-key`）、连接测试取模型列表、四项能力绑定、SSRF 五类拦截、图片生成、模特穿搭/爆款套图（带参考图多张）、智能画布文本/图片/音频/视频生成与取消、素材上传、剪辑渲染、成片复用、免重编码、跨用户隔离（模型服务 0 条、他人剪辑工程与项目均不可读）。

#### 修复的真实缺陷（本轮新发现）

1. **MySQL 迁移失败（阻断性）**：`model/creative_model_service.go` 中 `UserID` 与 `ServiceID` 的 gorm 标签同时声明了同名 `index` 与 `uniqueIndex`，GORM 合并后生成 `UNIQUE INDEX idx_creative_model_service_user_name (user_id, user_id, name)`，MySQL 报 `Error 1060 (42S21): Duplicate column name 'user_id'`，服务启动即 FATAL。SQLite 容忍该语句，因此此前未暴露。已移除冗余的同名 `index` 声明（唯一索引本身即索引）。
2. **崩溃后无法恢复（阻断性）**：`creative_runtime.go` 用 `SetNX` 抢执行器租约，崩溃实例遗留的租约在 TTL（60s）内仍存在，替代实例立即返回错误导致 `FatalLog` 退出——注释写的「A replacement waits for expiry after a crash」并未实现。已重写为：轮询等待陈旧租约自然过期后接管（上限 TTL+30s），并在优雅关闭（SIGTERM）时主动释放租约。实测：注入 20s 陈旧租约后启动，日志 `lease is held by another instance (ttl=20s); waiting for it to expire` → 20s 后 `lease acquired after waiting for the stale lease to expire`，进程持续存活；`docker stop` 后租约 TTL 立即变为 `-2`（已释放）。
3. **渲染内存无上限导致 OOM**：时间轴无片段数上限，20 片段 + 19 级 dissolve + 1080P 时容器内存涨至 6.96 GiB（宿主机 7.65 GiB）后 ffmpeg 被 OOM 杀死。已在 `service/director/edit_render.go` 增加基于实测模型的内存预算守卫（`estimateEditFilterMemory` / `editRenderMemoryBudget`），在启动 ffmpeg 前快速失败并给出可执行建议；新增 `CREATIVE_RENDER_MEMORY_BUDGET_MB`（默认 4096，按并发数均分），已同步 `.env.example` 与 `docker-compose.creative.yml`。

#### FFmpeg 真实渲染验证（结果：通过）

渲染在容器内以真实 FFmpeg 5.1.9 执行，素材由 FFmpeg 自行合成（无外部下载）：

| 场景 | 实测结果 |
|---|---|
| 剪辑 + 拼接 + 字幕 + 转场 + 裁剪 + 音频混合 + 变速 + 滤镜 + 贴纸 | 通过。输出 1280×720 / 24fps / H.264 High + AAC，时长 **8.834s**，与理论值完全吻合（3 片段 4+4+2=10s，减去 2 个 0.6s 转场重叠） |
| 免重编码（source-copy） | 通过。单片段 1280×720/24fps 源，产物 **1988742 字节与源逐字节相同**、144 帧 / 6.000s，确认为流复制；渲染耗时 0.81s |
| 成片复用（指纹缓存） | 通过。相同时间轴二次提交耗时 **1.5s**，首次 4.5s |
| 并发限制 | 通过。`CREATIVE_RENDER_CONCURRENCY=1` 时任务进入 `queued` 后串行执行 |
| 服务中断后的任务恢复 | 通过。渲染进入 `encoding` 后 `docker kill`（exit 137），重启后日志 `剪辑渲染队列启动: recovered=1`，任务自动续跑并在 10.1s 内完成；产物 1920×1080 / 24fps / 1177 帧 / 49.552s，与素材实际时长一致 |
| 跨用户素材隔离 | 通过。`editInput` 校验 `userID != owner` 即拒绝 |

**内存/CPU 包络（1080P 与 720P 实测，宿主机 7.65 GiB）**：

| 片段数 | 转场级数 | 分辨率 | 内存峰值 | 结果 |
|---|---|---|---|---|
| 20 | 0 | 1080P | 0.81~0.86 GiB | 通过（27.8~28.3s） |
| 10 | 9 | 1080P | 3.15~3.19 GiB | 通过（36.9s） |
| 12 | 11 | 1080P | 4.59 GiB | 通过（44.9s） |
| 15 | 14 | 1080P | 6.67 GiB | 通过（56.6s） |
| 16 | 15 | 1080P | 6.96 GiB | 修复前 OOM；修复后 0.09 GiB 快速失败 |
| 20 | 19 | 720P | 5.25 GiB | 通过（29.8s） |
| 20 | 19 | 1080P | >6.6 GiB | 修复前 OOM；修复后快速失败 |

CPU 峰值 288%~317%（`CREATIVE_FFMPEG_THREADS=2` + `-filter_complex_threads 2`）。内存随「转场级数 × 输出像素」近似线性增长（无转场时恒定约 0.8 GiB），据此拟合出守卫模型：每级转场 ≈ 161 MiB + 125 B/输出像素。

**性能回归结论**：仓库内**不存在**此前阶段的量化性能基线（`CREATIVE_REFACTOR_PROGRESS.md` 与报告仅记录了「优化代码在位」的代码级核查，无 `func Benchmark`、无历史耗时数据），因此无法与历史数值对比。本轮建立的是首个可复现的量化基线（见上表）；与修复前相比，正常规模用例无退化（10 片段 1080P：3.15 → 3.19 GiB；20 片段无转场：0.86 → 0.81 GiB，均在采样抖动范围内）。

### 第五轮：本地 Mock 对象存储验证、真实模型零调用证据、独立库/Redis 隔离证据

#### 本地 Mock 对象存储（结果：19/19 通过；真实 TOS 标记为待授权）

- **未连接任何真实生产 TOS/OSS。** 自建 `creative-tosmock:verify`（`/tmp/tosmock`，不属于交付物），实现 TOS/S3 最小接口并做**真实 SigV4 签名校验**——按 SDK `sign_v4.go` 对齐：签名密钥链 `HMAC(secret,date)→region→"tos"→"request"`（无算法前缀）、规范化 URI 用 `URIEncode(path,false)`、查询串按键排序并排除 `x-tos-signature`、签名头顺序严格取自 `X-Tos-SignedHeaders`、头部值折叠空白、负载哈希区分预签名（`UNSIGNED-PAYLOAD`）与头部签名（`X-Tos-Content-Sha256` 或空体哈希）。
- Mock 侧 9 项 SDK 级验证全部通过：流式上传私有对象、HeadObject 存在性、签名下载（内容逐字节一致）、未签名访问私有对象 403、篡改签名 403、过期签名 403、下载附件头、上传失败被正确报告、不存在对象 404 语义。
- 平台级验证（`CREATIVE_RENDER_REQUIRE_TOS=true` + `TOS_*` 指向 Mock）**19/19 通过**：
  - **流式上传**：渲染成片写入 `creative-bucket/creative/edits/2/15/<sha256>.mp4`，`acl=private`、`contentType=video/mp4`、`size=2221074`；
  - **私有对象访问**：未签名直连该对象返回 **403**；
  - **签名下载**：归属者请求 `/api/director/edit/file/:id/:digest` 返回 307 重定向到带 `X-Tos-Signature` 的地址，下载 200 且字节数与对象一致；`?download=1` 生效（`Content-Disposition: attachment; filename=video.mp4`）；HEAD 同样返回签名重定向；
  - **跨用户访问拦截**：第二用户请求同一成片地址返回 **404**，无法获得签名地址（`SignEditFile` 先校验 `project.UserID != userID`）；
  - **成片复用**：相同时间轴二次提交耗时 0.82s，`HeadObjectV2` 命中缓存，对象数仍为 1（未重复上传）；
  - **上传失败处理**：停掉 Mock 后提交渲染，任务以 `status=failed` 结束并给出明确错误（`检查已有成片失败: ... connection refused`），未挂起、未崩溃。
- **已知限制（不是缺陷）**：素材经 TOS 上传后，`common.uploadTOS` 构造的公共 URL 硬编码为 `https://{bucket}.{endpoint-host}/{key}`，需要真实 TLS 与桶子域解析，本地 HTTP Mock 无法解引用，因此渲染输入改用此前在无 TOS 模式下上传的本地站内素材。素材上传本身已验证成功（两个对象 `acl=private`、`contentType=video/mp4`、大小正确）。生产 TOS 场景该 URL 形式是正确的。
- **真实 TOS 验收：待授权。** 未使用任何真实凭证，未连接生产对象存储，不得宣称通过。

#### 真实模型零调用（结果：0）

- 全部模型服务配置（DB 唯一一行）：`base_url = http://127.0.0.1:18081`、`api_key_hint = sk-v****-key`，即本地 Mock。
- 为 `cmd/mockmodel` 增加了请求日志中间件（`logRequests`），作为可核查证据。本轮一次完整业务调用共 **7 次请求，全部落在本地 Mock**：
  `GET /v1/models` ×1、`POST /v1/images/generations` ×2、`POST /v1/chat/completions` ×1、`POST /v1/audio/speech` ×1、`POST /v1/video/generations` ×1、`GET /v1/video/generations/{id}` ×1。
- 代码层面无回退路径：`model.ResolveCreativeModel` 在未配置服务时直接返回「请先在模型服务配置中为%s选择服务」，不存在默认中转站；`service/director/relay.go` 的 `relayPost/relayGet` 只使用 `cfg.external()`（用户 BYOK 快照）；全仓无硬编码 API Key、无 `api.openai.com` 等默认 Base URL（仅注释与 `.env.example` 示例）；`relay/` 目录已删除。
- **真实模型调用次数 0；真实模型消费金额 0；真实支付订单 0**（库内无任何 order/payment/quota/wallet 表）。

#### 生产环境零改动（结果：0）

- 平台容器位于 `--internal` 隔离网络，实测无法访问宿主 MySQL/Redis：
  `host.docker.internal:3306 / 33060 / 6379` 全部**不可达**；宿主 LAN IP `192.168.110.152:3306 / 6379` 同样**不可达**。
- 宿主 MySQL（`/usr/local/mysql/bin/mysqld`，监听 `*:3306`/`*:33060`）与 Redis（`*:6379`）**全程未连接、未读取、未修改**；所有验证使用容器内全新 MySQL 8.0 实例（`creative_verify` 库）与全新 Redis 7-alpine 实例，未使用原 Redis 的不同 DB 编号或 Key 前缀。
- 生产对象存储：未连接（仅本地 Mock）。

### 第六轮：完整回归、临时产物清理与最终报告（2026-12-09 20:05 起）

- **修复后完整回归（全部通过）**：
  - `go build ./...` → 零输出（exit 0）
  - `go vet ./...` → 零输出（exit 0）
  - `go test -count=1 ./...` → **7 个测试包通过、0 失败**（`common`、`logger`、`model`、`service`、`service/director`、`setting/config`、`tests`）
  - `bun run typecheck`（`tsgo -b`）→ 零错误
  - `bun run build:check` → 成功，产物总计 12,778.8 kB
  - `bun test` → **125 pass / 0 fail**（7 个文件）
  - `dist/licenses/` 三个许可证文件齐备（LICENSE 34,523 B、NOTICE 2,026 B、THIRD-PARTY-LICENSES.md 22,954 B）
- **镜像包含本轮修复的复核**：对运行中容器内 `/creative-server` 做 `grep`，命中 `waiting for it to expire` ×1、`CREATIVE_RENDER_MEMORY_BUDGET_MB` ×2，确认镜像构建晚于全部缺陷修复（镜像创建 19:49:30，修复最晚 19:48:38）。
- **运行中容器最终冒烟**：`/api/status` 返回 `app_mode=creative`、`system_name=云创作平台`、`version=creative-dev`，无任何价格/额度/余额字段。
- **`.gitignore` 补充**：新增 `.workbuddy/`（本地工程数据）与 `web/classic/`（用户既有未跟踪目录，20,784 个文件、零代码引用、来源为已删除前端变体的遗留 `dist` + `node_modules`），防止误入提交。**未删除该目录**（用户既有资产，禁止清理）。
- **临时产物清理（已完成）**：
  - 已删除仓库根 `Dockerfile.verify.tmp`（与交付 Dockerfile 仅差一行，差异已在本文件与报告中存档）；
  - 已**停止并移除**本次任务启动的全部容器：`creative-verify-app`、`creative-verify-mysql`、`creative-verify-redis`、`creative-verify-mock`、`creative-verify-tos`（已退出）、`creative-verify-perf`（已退出）；已移除隔离网络 `creative-verify-net`；
  - **其他正在运行的服务未受任何影响**（`agents-anywhere-local-postgres-1`、`agents-anywhere-local-redis-1`、`mpay-redis` 全部保持运行，状态与停止前一致）；
  - 保留但可按需删除的测试产物：镜像 `yunb-creative:verify`(946 MB)、`creative-deps:verify`(1.3 GB)、`creative-mock:verify`(164 MB)、`creative-tosmock:verify`(164 MB)；卷 `creative-verify-data`。另有 `utoken-creative-ffmpeg-fixture:latest`(1.55 GB) 建于 2026-12-08 09:08，属此前阶段产物，未触碰。
  - 宿主机临时目录 `/tmp/verify`、`/tmp/tosmock`、`/tmp/deps`、`/tmp/mockimg`、`/tmp/ffmpeg-assets`、`/tmp/tosprobe` 为本次验证脚本与素材，不属于交付物。
- **最终变更统计**：删除 1,910 项、修改 164 项、新增 22 个文件（20 个未跟踪条目）；合计 2,096 个文件；已跟踪行数 +2,301 / −484,136，未跟踪新增 +3,636 行。Go 源码 144 文件 / 21,959 行；前端 400 个 `.ts`/`.tsx`；路由文件 41 个。
- **最终报告**：`CREATIVE_REFACTOR_REPORT.md` 已按用户要求的 14 项逐条重写，未通过/未验证项均如实标注（真实 TOS 待授权、交付 Dockerfile 在受限代理下的完整构建、浏览器级 UI 验证、历史性能基线对比）。

## 10. 测试记录
- 最终清理轮复验（2026-12-09 19:00）：后端 `go build ./...`、`go vet ./...`（零输出）、`go test -count=1 ./...` 全绿；前端 `bun run typecheck`、`bun run build:check`、`bun test`（125 项 / 7 文件）全绿；`go mod tidy` 后再次 build/vet/test 通过；死配置符号扫描结果为 0。
- 最终清理轮独立冒烟（全新目录 `/tmp/creative-smoke`、SQLite、无 Redis、Mock 18081）：`/api/status` 返回 `app_mode=creative`、`system_name=云创作平台` 且无任何价格/额度/余额字段；`/api/setup` 正常；注册 `smokeuser` 直接建立会话，`/api/user/self` 仅返回身份字段；创建 BYOK 服务返回 `apiKeyHint=sk-m****ey-a`（明文与密文均不回传）；连接测试返回 4 个 Mock 模型；`PUT /api/director/settings` 绑定四项能力后 `POST /pg/images/generations` 成功返回 2 张图片；库内 22 张表全部为身份/创作/BYOK/渲染表，无资金、渠道、令牌、订阅、支付、日志表。
- 前端 i18n 清理后复扫：7 个语言包键数一致（1829），资金/渠道/额度类键为 0；`preset.*` 动态键保留；`config-drawer.tsx` 的 `t(\`preset.${preset.value}\`)` 仍可正常取值。
- 后端：`go build ./...` 通过；`go vet ./...` 仅剩 `common/email_test.go` 的 IPv6 地址格式提示（基线问题，非本次引入）；`go test -count=1 ./...` 全部包通过（common、logger、model、service、service/director、setting/config、tests）。
- Go 侧计费/资金/渠道关键词复扫：`quota|billing|wallet|topup|subscription|coupon|redemption|channel|distributor|model_price|token_rate` 命中仅剩 6 行，且全部是 Go channel 并发注释与 `pkg/modelclient` 中“上游错误不附加本地计费语义”的说明性注释——业务代码残留为 0。
- 前端：`bun run typecheck`（`tsgo -b`）零错误；`bun run build:check`（`tsgo -b` + rsbuild 生产构建）成功，产出 `dist/`；`bun test` 125 项全部通过。
- 前端路由树：`src/routeTree.gen.ts` 由 `@tanstack/router-generator` 重建，路由数由 112 降至 40（钱包、渠道、订阅、运营后台、聊天、模型广场等全部消失），新增 `/model-services`。
- 前后端接口清单比对：前端调用的全部路径（`/api/status|setup|user-agreement|privacy-policy|user/login|register|logout|self`、`/api/canvas/*`、`/api/director/*`、`/api/creative/model-services*`、`/api/local-file/*`、`/pg/images/generations`）与后端注册路由一一对应，已无 404 死接口。
- 迁移工具实测：SQLite 源库（含 `channels`/`tokens`/`quota_logs`）→ 预览 2 用户 / 2 项目 / 1 分集 / 1 画布 / 1 生成，无冲突无孤儿；apply 成功；verify 输出“无资金、渠道、令牌、订阅、支付或日志表”，关联完整性校验通过。
- 前端 lint：`bun run lint` 仍有 45 个错误，分布在 `main.tsx`、`lib/utils.ts`、`command-menu.tsx` 等基线文件（非本次引入），不作为门禁；本次新增文件中仅 `model-services-page.tsx` 的 `no-nested-ternary` 已修复。
- 代码规模：Go 源码 158 个文件 / 24,694 行（基线约 40 万行含前端与中转站模块）；Git 变更 1,953 个文件、+1,680 / -404,388 行。
- P1-08 本地 Mock 回归（独立 SQLite、无 Redis、两个 Mock 服务 18081/18082）：
  - 启动：无 Redis 正常启动，日志输出“Redis is not enabled; this process is the only creative executor”；`/api/status` 返回 `app_mode: creative`，无任何价格、额度、余额字段。
  - 身份：注册 alice/bob 成功并直接建立会话；`/api/user/self` 返回 `id/username/display_name/email/role/status/setting`，无资金字段。
  - BYOK：连接测试返回 4 个模型；创建服务后 `apiKeyHint` 为 `sk-m****ey-a`，明文与密文均不回传。
  - SSRF：云元数据地址、未授权内网地址、非 HTTP 协议、带用户信息的 URL 全部被拒。
  - 隔离：bob 读取不到 alice 的服务，跨用户更新/删除返回“模型服务不存在或无权访问”，未登录访问返回 401。
  - 文本模型：角色提示词生成返回 `mock reply from mock-a`。
  - 图片工作台（模特穿搭/爆款主图/爆款设计共用）：`POST /pg/images/generations` 返回 2 张图片；`n` 超上限与非整数均被 400 拒绝；未登录 401。导演角色图片任务走到存储环节因未配置 TOS 失败，模型调用本身成功。
  - 视频工厂：提交成功并记录 `taskId`、`modelServiceId`、`credentialVersion`、`submissionStatus=accepted`；轮询到 `success` 并写回视频地址；TOS 未配置时降级使用原始链接。
  - 幂等：相同 `Idempotency-Key` 返回同一收据且不新增任务；相同 Key 不同请求体返回 409；非法 Key 返回 400（进程内回退生效）。
  - 双 Mock 切换：改 Base URL 生成凭证版本 2，调用切到 `mock-b`，历史任务仍按版本 1 查询。
  - 凭证版本：只改名称不生成新版本且保留能力模型；删除服务后新提交明确报错。
  - 取消：上游支持时 `upstreamCancelled=true` 且状态变 `cancelled`；重复取消报错；跨用户取消返回“任务不存在”；凭证吊销后取消返回 `upstreamCancelled=false` 与“无法取得该任务的模型服务凭证，仅停止本地轮询；外部任务可能仍在执行”。
  - 重启恢复：无外部任务 ID 的中断任务标记为“外部受理状态未知，请核查后重新提交”，未自动重提；有外部任务 ID 的任务按落库的服务与凭证版本恢复轮询。
  - 画布：文本、音频、图片生成均 `success`；视频 `processing`→`accepted`；本地参考图经 `toDataURL` 内联后成功提交视频任务。
  - 上游不可达：提交标记 `submissionStatus=unknown`、`taskId` 为空，提示“外部服务可能已受理，请核查后重新提交”，未自动重提。
  - 本地文件访问：归属用户 200；其他用户、未登录、路径穿越均返回 404（不泄露文件存在性）。
  - 最终独立启动验收：全新目录 + SQLite + 无 Redis，`/api/status` 返回 `system_name: 云创作平台`、`app_mode: creative`；注册、配置服务、绑定能力、图片工作台、视频工厂项目与角色、智能画布全部 200；独立库共 22 张表，全部为身份/创作/BYOK/渲染表，无任何计费、资金、渠道、令牌、订阅、支付或日志表。

## 11. 已知问题及风险
- `web/classic/` 为已有未跟踪目录，来源及用途待确认；禁止清理或覆盖。
- ~~AI 生成产物（图片/音频/视频转存）已统一为「优先 TOS、未配置时回退本地磁盘」，未配置 TOS 时可完整运行；但 TOS SDK 硬编码 https 与 bucket 子域，本地无法用 S3 兼容服务端到端验证上传段，需真实凭证才能完整验收该段链路。~~ → **已用本地 Mock 对象存储（含真实 SigV4 校验）完成平台级 19/19 验证（见第五轮）；真实 TOS 生产链路仍为「待授权」，未使用任何真实凭证。**
- 分镜更新接口（`DirectorUpdateStoryboard`）为全量覆盖语义，未提交的字段会被清空（既有行为，非本次引入；前端始终提交完整对象）。
- 模型服务更新接口（`PUT /api/creative/model-services/:id`）要求 `name` 与 `baseUrl` 必填，仅能力模型字段为 PATCH 语义；前端始终提交完整表单，因此不影响使用，但直接调用 API 时需带齐这两个字段。
- 前端 lint 仍有 45 个基线错误（`main.tsx`、`lib/utils.ts`、`command-menu.tsx` 等），非本次引入，不作为门禁。
- ~~Docker 镜像未实际构建（沙箱内镜像拉取受限），仅完成 `docker compose config` 语法与变量校验。~~ → **已实际构建成功并启动运行（`yunb-creative:verify`，946 MB），见第四轮。残留限制：交付 `Dockerfile` 的 `bun install` 步骤在沙箱代理下不稳定，完整镜像用仅差一行的临时 `Dockerfile.verify.tmp` 构建（该步骤已在容器内独立验证一次成功：508 包 / 80s）；临时文件已删除，未随交付保留。**
- ~~FFmpeg 真实渲染未在本机执行（本机无 FFmpeg）。~~ → **已在容器内以真实 FFmpeg 5.1.9 完成全部场景验证，见第四轮。**
- **崩溃后替代实例的可用性窗口**：替代实例需等待陈旧租约过期（最长 60s）才提供 HTTP 服务（等待期间不监听）。符合原设计注释，但影响可用性；如需缩短可减小租约 TTL。
- **Docker 镜像未做浏览器级页面访问验证**：实际构建启动后仅完成 API 层验证（`/api/status` 等），未做 UI 点击验证。
- **无历史量化性能基线可对比**：仓库内不存在此前阶段的量化性能数据（无 `func Benchmark`、无历史耗时记录），本轮建立的是首个可复现基线；不得宣称「与历史基线对比通过」。
- **待用户决策 1（发布流水线）**：~~`.github/workflows/docker-build.yml`、`docker-image-branch.yml`、`release.yml` 仍向上游命名空间推送~~ → **已按用户确认处理（见第 9 节「最终收尾轮」）**。
- **待用户决策 2（AGPL 归属）**：~~是否需要在新 UI 中补回可见归属~~ → **已按用户确认处理：新增 `/about` 页、法律页与设置页归属区块（见第 9 节「最终收尾轮」）**。
- **待补录**：`THIRD-PARTY-LICENSES.md` 现仅覆盖直接依赖；`go.mod` 中 6 个 indirect 依赖（fsnotify、gomega、go-internal、barcode、sonic、sonic/loader）未列入，对外发布前建议做一次完整许可证审计。

## 12. 环境及启动方式
- 依赖：Go 1.22+（当前 go.mod 工具链）、Bun（前端）、FFmpeg（剪辑渲染，可选）、SQLite/MySQL/PostgreSQL（任选其一）。
- 最小启动（SQLite + 无 Redis）：
  ```bash
  export SESSION_SECRET=$(openssl rand -hex 32)
  export CRYPTO_SECRET=$(openssl rand -hex 32)
  export CREATIVE_ROOT_PASSWORD='<自设强口令>'
  export SQLITE_PATH=./creative.db
  go build -o creative-server . && ./creative-server --port 3000
  ```
- 前端：`cd web/default && bun install && bun run build`（产物 `web/default/dist/`，后端启动时自动托管）。
- 本地联调 Mock 模型：`go run ./cmd/mockmodel -name mock-a -port 18081`，并在环境变量中设置 `CREATIVE_MODEL_ALLOW_LOOPBACK=true`（生产必须为 false）。
- 独立部署：`docker compose -f docker-compose.creative.yml up -d --build`（必须显式提供 `SESSION_SECRET`、`CRYPTO_SECRET`、`CREATIVE_BASE_URL`）。
- 迁移：`go run ./cmd/creative-migrate -mode=preview|apply|verify|reset`（详见 `docs/creative-migration.md`）。
- 禁止在任何文档或配置中写入真实密钥、口令与真实模型凭证。

## 13. 下一模型交接说明
- 当前任务执行到哪里：**全部改造与验收完成**，`CREATIVE_REFACTOR_REPORT.md` 已按 14 项要求重写；**未提交、未推送、未部署**。本次任务启动的后台测试容器已全部停止。
- 哪些功能已经验证：四大业务与公共业务 Mock 全链路；BYOK 调用、凭证版本、SSRF、跨用户隔离、幂等、取消、`unknown` 不重提、重启恢复；独立 MySQL 8.0 + 独立 Redis 7-alpine 隔离验收；Docker 镜像实际构建与启动；FFmpeg 5.1.9 真实渲染全部场景；本地 Mock 对象存储 19/19；后端 build/vet/test 与前端 typecheck/build/125 项测试；死代码与死配置扫描归零。
- 哪些内容尚未验证：真实 TOS 生产链路（**待授权**，未使用任何真实凭证）；交付 `Dockerfile` 在受限代理下的完整构建（该步骤已独立验证可用）；浏览器级 UI 访问验证；与历史性能基线的对比（仓库内不存在历史基线）。
- 当前是否可以编译：可以（后端 `go build ./...` 零输出、前端 `bun run build:check` 通过）。
- 当前是否可以运行：可以（按第 12 节启动；已在容器内以独立 MySQL + 独立 Redis 实测注册→BYOK→能力绑定→四大业务→渲染→下载）。
- 下一步必须执行什么：无强制项。**未经用户确认，禁止执行 Git commit / push / 生产部署 / 生产数据迁移。** 建议的提交说明见报告第 14 节。
- 需要优先阅读哪些文件：`CREATIVE_REFACTOR_REPORT.md`、本文件、`pkg/modelclient/client.go`、`model/creative_model_service.go`、`controller/creative_image.go`、`service/director/relay.go`、`service/director/edit_render.go`、`creative_runtime.go`、`web/default/src/features/model-services/use-capability-models.ts`。
- 可以复用哪些测试结果：后端 `go build`/`go vet`/`go test -count=1 ./...` 全绿（7 个测试包通过、0 失败）、前端 `bun run typecheck`/`bun run build:check`/`bun test`（125 项）通过（勿重复怀疑编译）。
- 重要教训 1：删除后端路由后必须同步核对前端调用方。P2-08 删掉 `/api/user/models` 时遗漏了 10 个创作页面，直到 knip + 类型检查才暴露；后续删除接口务必先做“前端路径 ↔ 后端路由”全量比对。
- 重要教训 2：死代码扫描不要只靠批量脚本。脚本按“文件内是否有引用”批量删除会在 `common` 包内互相引用时误判，必须逐个符号确认包外引用后再删，并保留可恢复路径（本次所有删除均为 Git 已跟踪文件）。
- 重要教训 3：`common`、`constant` 这类基础包内的零引用符号会成链出现（渠道类型 → 端点映射 → 模型判断函数），需沿引用链一路删到底，只删一端会留下编译通过但语义残留的孤岛。
- 重要教训 4：i18n 语言包必须按“引号字面量”而非“子串”判断是否在用。子串匹配会把 `numberOfChannels`、`color balance` 这类标识符/正文误判为在用键，遗留 `Channel`、`balance` 等中转站键；精确匹配后资金/渠道类键才真正归零。
- 重要教训 5：可达 UI 残留不会出现在编译错误里。初始化向导的「使用模式」步骤文案直接宣称计费与额度，后端虽不接收该字段，但页面仍会展示——清理必须包含“后端已删、前端仍展示”的只读残留。

## 14. 最终验收清单
- [x] 四大创作业务通过 Mock 全链路运行（独立 MySQL + 独立 Redis）
- [x] 所有模型通过 BYOK 配置调用
- [x] 本地计费引擎、计费表、计费后台任务、支付充值、渠道管理均为 0
- [x] 原中转站数据库强制依赖为 0，原站代码及生产数据修改为 0
- [x] 真实模型消费为 0（7 次请求全部落在本地 Mock，代码层无回退路径）
- [x] 既有性能优化保留且无回归（已实测生效；无历史量化基线可对比）
- [x] 用户数据及 API Key 隔离、安全测试通过
- [x] 独立启动及部署验证通过
- [x] GitHub Actions 发布流程已清理（无 push / release / deploy）
- [x] 开源许可证与归属声明已补齐并随产物分发
- [x] Docker 镜像实际构建成功并启动运行
- [x] FFmpeg 真实渲染全部场景验证通过
- [x] 本地 Mock 对象存储 19/19 通过
- [x] 修复后完整回归测试全绿
- [x] 进度文件与最终报告完整（报告按 14 项要求逐条给出结论）
- [ ] **真实 TOS 生产链路 —— 待授权，未验证，不得宣称通过**
- [ ] **交付 `Dockerfile` 在受限代理下的完整构建 —— 未验证（`bun install` 步骤已独立验证可用）**
- [ ] **浏览器级 UI 页面访问验证 —— 未验证（仅 API 层）**
- [ ] **与历史性能基线对比 —— 无法对比（仓库内不存在历史量化基线）**
- [x] 未执行 Git commit / push / 生产部署 / 生产数据迁移
- [x] 本次任务启动的后台测试进程/容器已全部停止
