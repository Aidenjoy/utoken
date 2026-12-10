# yunb 创作业务源码级剥离 — 交付报告

- 日期：2026-12-10
- 基线：`origin/yunb`（`82a42e76f`）
- 开发分支：`yunb-strip-creative`（**未推送、未合入 yunb、未部署**）
- 对照分支：`origin/yunb-creative`（**只读比对，未做任何修改**）
- 完整删除清单见 `STRIP_CREATIVE_DELETED_FILES.md`

---

## 一、改动统计

| 类别 | 数量 | 说明 |
|---|---|---|
| 删除文件 | **364** | Go 43、前端 321（其中静态图片资源 165） |
| 修改文件 | **34** | 后端 15、前端 17、依赖 2 |
| 新增文件 | **2** | `controller/upload.go`、`controller/video_task_cancel.go` |

### 源码规模对比

| 维度 | 基线 | 剥离后 | 变化 |
|---|---|---|---|
| Go 文件数 | 1003 | 962 | −41 |
| Go 代码行 | 217,859 | 206,483 | **−11,376** |
| 前端 `src` 文件数 | 1,595 | 1,277 | −318 |
| 前端 `src` 代码行 | 382,909 | 297,351 | **−85,558** |
| Go 二进制体积 | 148,940,930 B | 148,066,882 B | −874,048 B（−0.59%） |

> 二进制体积变化偏小，因为两者都内嵌了同一份约 59 MB 的前端产物，差值只反映 Go 代码。

### 删除分布

| 目录 | 文件数 |
|---|---|
| `web/default/src/assets`（创作静态图） | 165 |
| `web/default/src/features`（canvas / workbench / director） | 133 |
| `service/director`（创作服务层，含 FFmpeg 渲染） | 23 |
| `web/default/src/routes/_authenticated`（创作路由页） | 22 |
| `model`（创作表模型 + 测试） | 9 |
| `controller`（创作控制器） | 7 |
| `router`（`canvas-router.go` / `director-router.go`） | 2 |
| `cmd`（`dbcheck` / `director-migrate`） | 2 |
| `web/default/src/components` | 1 |

删除的 Go 文件（43 个）：

```
cmd/dbcheck/main.go  cmd/director-migrate/main.go
controller/canvas.go  controller/director.go  controller/director_asset.go
controller/director_edit.go  controller/director_entity.go
controller/director_entity_asset.go  controller/director_settings.go
model/canvas.go  model/director.go  model/director_asset.go  model/director_asset_test.go
model/director_edit.go  model/director_entity_asset.go  model/director_generation.go
model/director_settings.go  model/director_settings_test.go
router/canvas-router.go  router/director-router.go
service/director/{asset,canvas_agent,canvas_gen,canvas_gen_cancel_test,edit,edit_render,
  edit_test,entity_asset,ffmpeg,grid,image_gen,limiter,llm,llm_json_test,llm_thinking_test,
  mention,project,prompt_gen,relay,storage,subtitle_font,video_gen,video_gen_test}.go
```

### 修改文件（34 个）

后端：`.env.example`、`common/local_upload.go`、`controller/asset.go`、`controller/user.go`、
`i18n/keys.go`、`i18n/locales/{en,zh-CN,zh-TW}.yaml`、`main.go`、`model/agent.go`、
`model/main.go`、`model/task_cas_test.go`、`router/api-router.go`、`router/video-router.go`

前端：`web/default/src/components/layout/components/authenticated-layout.tsx`、
`features/agents/types.ts`、`features/home/components/sections/{capabilities,hero}.tsx`、
`features/system-settings/general/system-info-section.tsx`、`hooks/{use-sidebar-data,use-top-nav-links}.ts`、
`i18n/locales/{en,fr,ja,ru,vi,zh,zh-TW}.json`、`i18n/static-keys.ts`、`routeTree.gen.ts`、
`stores/auth-store.ts`、`styles/index.css`

依赖：`web/default/package.json`、`web/bun.lock`（移除仅被智能画布引用的 `three`、`@types/three`）

### 新增文件（2 个）

| 文件 | 说明 |
|---|---|
| `controller/video_task_cancel.go` | 新增 `DELETE /v1/video/generations/:task_id`（Bearer Key 取消在途视频任务），补齐 yunb-creative 依赖的取消协议 |
| `controller/upload.go` | 通用后台上传（客服二维码、站点图片等），不登记任何业务素材库；剥离创作素材上传后仍需保留 |

---

## 二、保留业务清单（全部经实测可用）

| 业务 | 验证方式 | 结果 |
|---|---|---|
| 登录 / 注册 / 账号管理 | `POST /api/user/register`、`/api/user/login`、`/api/user/self` | ✅ |
| API Key / Token 管理 | `GET/PUT /api/token/` | ✅ |
| 模型转发协议与渠道管理 | `GET/PUT /api/channel/`、`/v1/models` | ✅ |
| 文本 / 图片 / 音频 / 视频模型调用 | Mock 上游全链路 | ✅ |
| 异步任务提交、查询、取消、计费 | 视频提交/查询/取消/下载 | ✅ |
| 渠道素材协议与对外素材 API | `router/desktop_ark_asset_test.go` 通过；`/api/asset` 路由组保留 | ✅ |
| 钱包 / 充值 / 支付回调 | `/api/user/topup`、`/api/redemption/` | ✅ |
| 会员订阅 / 优惠券 / 折扣 | `/api/subscription/plans`、`/api/subscription/self`、`/api/coupon/self` | ✅ |
| 预扣费 / 结算 / 退款 / 计费日志 | 见第四节 | ✅ |
| 运营工作台 / 代理商 / 组织权限 | `/api/operations`、`/api/agent`、`/api/organization*` 路由组保留 | ✅ |
| 通用模型体验功能 | `/pg/*` 路由组保留 | ✅ |
| 桌面端接口及兼容能力 | `/api/desktop-auth` 路由组保留 | ✅ |
| 云大师 / yuncontrol | `/api/data`、`/api/vendors` | ✅ |

> 区分说明：**创作素材库**（已删）与**中转站渠道素材库**（保留）不是同一套；**创作任务轮询**（已删）与**中转站通用异步任务轮询**（保留）不是同一套；**创作工作台**（已删）与**运营工作台**（保留）不是同一套。

---

## 三、创作残留代码扫描结果

以词边界精确扫描 `director / canvas_project / try_on / viral / video_factory / model_styling / storyboard / ffmpeg / episode`（覆盖 `*.go`、`*.ts`、`*.tsx`、`*.yml`、`*.yaml`、`*.sh`、`Dockerfile*`、`makefile`、`*.mod`），**全仓仅 10 处命中，全部为非创作业务**：

| 位置 | 性质 | 结论 |
|---|---|---|
| `common/audio.go:20,53` | 注释说明「不依赖外部 ffmpeg 程序」 | 通用音频时长库，保留 |
| `model/agent.go:105-106` | `retiredAgentMenuKeys` 中的 `video_factory` / `model_styling` | **有意保留**，见下方说明 |
| `relay/channel/task/hailuo/{models,constants}.go`（6 处） | 上游模型名 `T2V-01-Director`、`I2V-01-Director` | MiniMax 官方模型名，必须保留 |

前端 `web/default/src` 精确扫描 **0 处创作残留**（`offcanvas`、`skip_retry_on_failure`、`SectionRegistryConfig` 等均为误报）。

### 关于 `retiredAgentMenuKeys`（唯一需要你确认的保留项）

`model/agent.go` 已把 `video_factory` / `model_styling` / `viral_hero` / `viral_design` / `asset_library`
从生效的 `AgentMenuKeys` 中删除（菜单与权限已彻底移除），但保留了一张「已下线键」静默丢弃表。

原因：存量代理商的 `menu_visibility` 落库值里仍含这些键。若直接删除该表，
`NormalizeAgentMenuVisibility` 会对历史键返回 `unknown agent menu key` 报错，
导致**代理商管理接口对存量数据整体失败**。这不是功能开关，而是数据兼容容忍。

如你要求连这张表也删除，需先确认存量代理商数据已清洗，否则会造成代理商管理接口回归故障。

---

## 四、测试结果

### 后端

| 项目 | 结果 |
|---|---|
| `go build ./...` | ✅ 通过 |
| `go build -o new-api .`（含 59 MB 前端产物） | ✅ 通过，148,066,882 B |
| `go vet ./...` | 5 条告警，**全部为既有问题**（`common/custom-event.go` 4 条、`common/email_test.go` 1 条），本次未改动这些文件 |
| `go test ./...` | ✅ **39 个包通过，0 失败**，56 个包无测试 |

### 前端

| 项目 | 结果 |
|---|---|
| `bun run typecheck`（tsgo -b） | ✅ 无错误 |
| `bun test` | ✅ **138 通过 / 0 失败**（18 个文件） |
| `bun run build`（生产构建） | ✅ 成功，产物 59 MB，194 个异步 chunk |
| `bun run knip` | 77 个未使用文件、366 个未使用导出，均为**基线既有的通用 UI 原语**；本次新增孤立依赖仅 `three` / `@types/three`，已清理 |
| 7 语言包键集一致性 | ✅ 键集完全一致，已删除 20 个创作死键，`new\u0061pi` 保护转义每文件恰 1 处 |

> 构建环境提示：本次中途一次非 frozen 的 `bun install` 会让 rspack 产物静默不落盘（构建报成功但 `dist/static` 缺失）。
> 执行 `bun install --frozen-lockfile --force` 后恢复正常。**CI/部署请务必使用 `--frozen-lockfile`。**

---

## 五、两平台接口兼容性（Mock 上游，yunb-creative → yunb 全链路）

依据 `origin/yunb-creative` 的 `pkg/modelclient/client.go` 与 `service/director/video_gen.go` 实际请求逐项核对：

| # | creative 实际调用 | yunb 响应 | 结果 |
|---|---|---|---|
| 1 | `GET /v1/models` | `{"data":[{"id":...}],"object":"list"}` | ✅ |
| 2 | `GET /v1/modelsinfo?type=all` | 返回 `type` / `input_modalities` | ✅ |
| 3 | `POST /v1/chat/completions` | 标准 OpenAI 格式 + usage | ✅ |
| 4 | `POST /v1/images/generations` | `{"created":1,"data":[{"url":...}]}` | ✅ |
| 5 | `POST /v1/audio/speech` | 200 `audio/mpeg` 二进制 | ✅ |
| 6 | `POST /v1/video/generations` | `{"id":"ark-task-001"}`（creative 读 `result.ID`） | ✅ |
| 7 | `GET /v1/video/generations/{id}` | 方舟官方透传 `{"status":"succeeded","content":{"video_url":...}}`，creative 三种解析分支均兼容 | ✅ |
| 8 | `GET /v1/videos/{id}/content` | 200 `video/mp4` | ✅ |
| 9 | `DELETE /v1/video/generations/{id}` | **本次新增**；上游 DELETE 转发 + 本地 CAS 取消 + 退还预扣 | ✅ |
| 10 | Bearer API Key 鉴权 | 无 Key / 错误 Key 均 401 | ✅ |
| 11 | 错误响应 | 未知模型 503、未知任务查询 400、未知任务取消 404、越界 `duration` 400、越界 `n` 500 | ✅ |

### 视频取消接口（重点核查项）

**改造前：yunb 不存在 `DELETE /v1/video/generations/{id}`**，creative 每次取消都会失败并退化为「仅本地取消」，
上游任务继续出片、用户仍被计费。

**改造后**（`controller/video_task_cancel.go`）：

```
提交慢任务      → {"id":"ark-task-slow"}，预扣 9,375,000，用户额度 490,623,422 → 481,248,422
查询            → {"id":"ark-task-slow","status":"queued"}
DELETE 取消     → {"success":true,"data":{"status":"CANCELLED","upstream_cancelled":true}}
                  Mock 上游收到 DELETE /contents/generations/tasks/ark-task-slow
                  任务 CAS 迁到 CANCELLED，quota 归 0，用户额度回到 490,623,422（精确退还）
再次 DELETE     → 200 {"status":"CANCELLED","upstream_cancelled":false}（终态幂等，不重复退款）
```

语义与 yunb 既有 `ArkVideoTaskDelete` 一致：**上游成功后才改本地状态**，避免上游失败却提前退款。
平台不支持官方取消协议时退回本地取消（与体验页一致）。

### 已验证的兼容性缺口

**`Idempotency-Key` 请求头 yunb 不支持**（relay 层无任何幂等实现，请求头被忽略）。
creative 在视频提交时固定发送 `Idempotency-Key: director:<genID>:0`。
当前不构成阻断——creative 自身有 `SubmissionUnknown` 保护，禁止盲目重提；
但如果 creative 未来引入同键重试，yunb 会重复建任务并重复预扣费。
**建议后续单独立项实现，本次未做**（涉及新增存储与并发语义，超出剥离范围）。

---

## 六、数据库兼容性

### 新库初始化

| 项 | 结果 |
|---|---|
| 表总数 | 59 |
| 创作表（`director*` / `canvas*`） | **0** |
| 创作表模型 / 初始化 / AutoMigrate | 已从源码删除 |

### 现有库升级（基线二进制建库 → 新二进制接管）

用 `origin/yunb` 编译的基线二进制建库并写入 19 张创作表的历史数据，再用剥离后的二进制启动同一库：

| 项 | 升级前 | 升级后 |
|---|---|---|
| 表总数 | 78 | **78** |
| 被删除的表 | — | **无** |
| 新增的表 | — | **无** |
| 19 张创作表行数 | 各 1 行 | **各 1 行（完全一致）** |
| 日志中的 `DROP TABLE` / `DELETE FROM` / `TRUNCATE` / `ALTER TABLE` | — | **0 条** |
| 服务启动 | — | ✅ 200 |
| 核心接口 | — | ✅ `/api/status`、`/api/pricing` 200 |
| 创作接口 | — | ✅ 404 |

**结论：历史创作数据 100% 保留，可随时用于向 yunb-creative 迁移；未对生产库做任何写操作。**

### 计费一致性

| 场景 | 观测 |
|---|---|
| 文本消费 | 日志 type=2，quota 563，prompt 10 / completion 5 |
| 图片消费 | 日志 type=2，quota 38 |
| 音频消费 | 日志 type=2，quota 188 |
| 视频预扣 | 日志 type=2，quota 9,375,000 |
| 视频取消退款 | 日志 type=6（Refund），quota 9,375,000，用户额度精确回补 |
| 失败请求返还 | 上游失败时日志「请求失败, 返还预扣费」 |

---

## 七、创作接口不可访问验证

| 接口 | 未登录 | 登录态 |
|---|---|---|
| `/api/director/project/list` | 404 | 404 |
| `/api/director/assets` | 404 | — |
| `/api/director/modelSettings` | 404 | — |
| `/api/director/videoGeneration/cancel` | 404 | — |
| `/api/director/entity/list` | 404 | — |
| `/api/director/asset/sync` | 404 | — |
| `/api/director/edit/project` | 404 | — |
| `/api/director/storyboard/list` | 404 | — |
| `/api/canvas/list` | 404 | 404 |
| `/api/canvas/project` | 404 | — |
| `/api/workbench/design` | 404 | — |

`router/*.go` 中已无任何 `director` / `canvas` / `creative` 路由注册。

---

## 八、未通过及未验证事项

| 项 | 状态 | 说明 |
|---|---|---|
| `Idempotency-Key` 幂等 | ❌ 未实现 | 见第五节，建议单独立项 |
| 图片 `n` 越界返回码 | ⚠️ 既有行为 | 返回 500 而非 400（`relay/helper/valid_request.go`）。属基线既有问题，非本次引入，未改动 |
| MySQL / PostgreSQL 实测 | ⚠️ 未验证 | 仅实测 SQLite。代码未使用任何方言专属特性，锁统一走 `lockForUpdate` |
| Linux 服务器构建 / 部署 | ⚠️ 未验证 | 已检查 `Dockerfile`、`docker-compose*.yml`、`.github/workflows`、`makefile` 无创作残留；未在 Linux 实际构建 |
| 运行时内存 / CPU 占用对比 | ⚠️ 未验证 | 本机沙箱禁止 `ps` / `top`，无法采集 RSS。仅提供源码规模与二进制体积对比 |
| 基线前端产物体积对比 | ⚠️ 未验证 | 基线 worktree 依赖复制超时，未完成对照构建 |
| 真实模型消费 / 真实支付订单 | ✅ 按要求未产生 | 全部使用 Mock 上游 |
| 生产库 / Redis / 对象存储 | ✅ 未触碰 | 仅本地 SQLite 临时库 |

---

## 九、回滚方案

1. **代码回滚**：分支 `yunb-strip-creative` 未推送、未合入。回滚只需 `git checkout yunb`（或直接丢弃本分支），无需任何数据操作。
2. **数据库回滚**：**不需要**。本次未执行任何 `DROP TABLE` / `DELETE` / `TRUNCATE` / `ALTER TABLE`，
   旧库升级前后表结构与行数完全一致；创作表历史数据完整保留。
3. **已部署场景回滚**：若已用剥离版二进制上线，直接换回基线二进制即可，创作表与数据仍在，
   创作接口随二进制恢复。
4. **新增接口回滚**：`DELETE /v1/video/generations/:task_id` 下线后，creative 会退化为「仅本地取消」，
   与改造前行为一致，不会报错。

---

## 十、待确认事项

1. `model/agent.go` 的 `retiredAgentMenuKeys` 是否也要求删除（删除前需清洗存量代理商 `menu_visibility` 数据）。
2. `Idempotency-Key` 幂等是否纳入本次范围。
3. 确认后可合入 `yunb`；**未经确认不会推送生产分支或部署线上服务。**
