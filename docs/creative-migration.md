# yunb-creative 独立部署与历史业务数据迁移

本文档描述纯 AI 创作业务平台的独立部署方式，以及把原中转站中的**创作业务数据**迁移到独立库的方案。

平台只通过用户配置的 `Base URL + API Key + Model` 调用模型。模型计费、渠道、余额、会员、额度、扣款、结算与退款全部由用户 API Key 所属服务承担，本平台不持有任何资金语义。

## 1. 部署形态

### 1.1 独立运行

平台具备独立运行能力，不强制共享原中转站的 MySQL、Redis、日志库或密钥。

| 组件 | 默认行为 | 可选外部依赖 |
| --- | --- | --- |
| 数据库 | 未设置 `SQL_DSN` 时使用 SQLite（`SQLITE_PATH`，默认 `/data/creative.db`） | 独立 MySQL ≥ 5.7.8 或 PostgreSQL ≥ 9.6 |
| 缓存 / 租约 | 未设置 `REDIS_CONN_STRING` 时使用进程内缓存与本地执行器租约 | 独立 Redis |
| 会话与加密 | 平台自有 `SESSION_SECRET`、`CRYPTO_SECRET`，不得与原站共用 | — |
| 首个管理员 | 空库首次启动时创建 `root`，口令取 `CREATIVE_ROOT_PASSWORD` | — |
| 对象存储 | 未配置 TOS 时使用本地回退上传 | 独立 TOS 桶 |

启动与健康检查：

```sh
cp .env.example .env        # 至少填写 SESSION_SECRET、CRYPTO_SECRET、CREATIVE_BASE_URL
docker compose -f docker-compose.creative.yml up -d
curl -fsS http://127.0.0.1:3001/healthz
```

数据库迁移由 `model.InitDB` 自动完成，**只创建身份、创作、素材、渲染与 BYOK 表**：

`users`、`options`、`setups`、`director_projects`、`director_episodes`、`director_characters`、`director_scenes`、`director_props`、`director_storyboards`、`director_image_generations`、`director_video_generations`、`director_edit_projects`、`director_assets`、`director_asset_categories`、`director_model_settings`、`creative_model_services`、`creative_model_credentials`、`canvas_projects`、`canvas_generations`。

不会创建任何计费、渠道、令牌、订阅、支付、钱包、额度或日志表，也不执行中转站迁移与后台任务。

### 1.2 身份与模型 Key 解耦

- 登录只用于创作平台的身份识别、项目归属与数据隔离，与模型 API Key 完全无关。
- 模型 Key 无效不影响登录，也不影响已有素材与历史记录的访问。
- `/api/user/self` 只返回 `id`、`username`、`display_name`、`email`、`role`、`status`、`setting`，不含任何资金字段。

### 1.3 外部模型服务访问控制

| 环境变量 | 作用 |
| --- | --- |
| `CREATIVE_MODEL_ALLOWED_HOSTS` | 允许的外部服务域名白名单（逗号分隔），留空表示不限制域名 |
| `CREATIVE_MODEL_ALLOW_LOOPBACK` | 仅本地联调 Mock 时设为 `true`；生产必须为 `false` |
| `CREATIVE_MODEL_TIMEOUT_SECONDS` | 单次模型调用超时（秒），默认 600 |

统一客户端 `pkg/modelclient` 在拨号阶段做 DNS 解析与 IP 校验，拒绝云元数据地址，禁用重定向，并在错误信息中对 API Key 做掩码。API Key 使用 AES-GCM 加密存储，前端只拿到脱敏提示。

## 2. 历史业务数据迁移

只迁移**创作业务数据**。资金、额度、渠道、令牌、订阅、支付、账单与消费日志一律不迁移。

### 2.1 迁移范围

| 迁入 | 不迁入 |
| --- | --- |
| 用户身份（`id`、`username`、密码哈希、`display_name`、`email`、`role`、`status`、`setting`） | 余额、额度、请求数、邀请与返佣字段 |
| 导演项目、分集、角色、场景、道具、分镜 | 中转站渠道、令牌、模型价格与倍率 |
| 图片/视频生成记录、剪辑工程、素材与分类 | 订阅、代金券、充值、支付订单、账单、退款 |
| 画布项目与生成记录 | 消费日志、组织、代理 |
| 各能力模型绑定（转换为 BYOK 服务，需用户重新提供 API Key） | 原站渠道凭证与内部令牌 |

模型绑定无法自动迁移：原站的令牌/渠道凭证属于中转站能力，且明文密钥不应跨系统搬运。迁移后由用户在「模型服务」页面自行配置 Base URL 与 API Key，再在「导演模型设定」中绑定各能力。

### 2.2 迁移前预览

在**只读**连接原库的前提下先做预览，确认范围与冲突，再决定是否执行。

```sh
# 预览：只读统计，不写入目标库
go run ./cmd/creative-migrate \
  --source 'user:pass@tcp(127.0.0.1:3306)/utoken?parseTime=true' \
  --target "$SQL_DSN" \
  --mode preview
```

预览输出必须包含：

1. 各表待迁行数与按 `user_id` 的分布。
2. 目标库中已存在的同 ID 记录数量（冲突清单）。
3. 引用了不存在用户的孤儿记录（项目、分集、素材、生成记录）。
4. 素材 URL 的域名分布（判断是否需要搬运到 TOS）。
5. 待迁移用户中缺少 `username` 或密码哈希的异常账号。

### 2.3 执行与校验

```sh
# 执行：按用户维度事务写入，失败用户整体回滚
go run ./cmd/creative-migrate \
  --source 'user:pass@tcp(127.0.0.1:3306)/utoken?parseTime=true' \
  --target "$SQL_DSN" \
  --mode apply

# 校验：逐表比对行数与关键字段摘要
go run ./cmd/creative-migrate \
  --source 'user:pass@tcp(127.0.0.1:3306)/utoken?parseTime=true' \
  --target "$SQL_DSN" \
  --mode verify
```

校验项：

| 校验 | 判定标准 |
| --- | --- |
| 行数一致 | 每张迁入表在源与目标的有效行数相等 |
| 归属一致 | 每条记录的目标 `user_id` 与源一致 |
| 关联完整 | 分集、素材、生成记录引用的项目/分集在目标库中均存在 |
| 无资金残留 | 目标库不存在任何计费、渠道、令牌、订阅、支付相关表 |
| 身份可用 | 抽样用户可用原密码哈希通过 `ValidateAndFill` |

### 2.4 回滚

- 迁移工具按用户维度开启事务，单个用户失败只回滚该用户，不影响其他用户。
- 目标库为全新独立库时，回滚只需清空目标库并重新执行：

```sh
# 清空目标库中的创作表（仅限迁移专用目标库）
go run ./cmd/creative-migrate --target "$SQL_DSN" --mode reset
```

- **禁止**对原中转站库执行任何写入、清空或结构变更。源库全程只读。
- 迁移完成后保留源库不动，作为可回退的数据来源；确认稳定运行后再由运维按原站流程处置。

## 3. 与原中转站的关系

- 平台不注册任何中转站转发、渠道、计费、资金或支付路由；`/v1`、`/pg`、`/api` 下的中转站接口一律返回 JSON 404。
- 不存在 `APP_MODE=full`；进程恒为创作平台。
- 不代理原站账号接口，不共享原站会话票据。
- 原中转站的生产库、线上服务与代码均不受本次改造影响。

## 4. 保留的能力

四大业务（视频工厂、模特穿搭、爆款主图、爆款设计）与公共能力（智能画布、导演工作台、角色/场景/道具/分镜管理、项目管理、素材库与上传下载、图片生成/编辑/批量、视频生成、文本生成、音频生成、异步任务、历史记录、登录与数据隔离、模型服务配置、API Key 管理、视频剪辑导出、OSS/TOS）全部保留。

既有第三阶段性能优化（FFmpeg 免重编码、成片复用缓存、并发限制、持久化渲染队列、幂等、故障恢复、流式上传、私有签名下载、重启恢复）保持不变。

## 5. 复验入口

```sh
go build ./...
go test -count=1 ./...
(cd web/default && bun run typecheck && bun run build)
```
