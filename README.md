# yunb-creative

纯 AI 创作业务平台。平台只通过用户自己配置的 **Base URL + API Key + Model** 调用模型，
模型计费、渠道、余额、会员、额度、扣款、结算与退款全部由用户 API Key 所属的服务承担。

平台自身不含任何计费引擎、钱包、订阅、支付、渠道管理或通用 Relay 能力。

## 业务能力

| 业务 | 入口 | 说明 |
| --- | --- | --- |
| 视频工厂 | `/director` | 云导演：项目、分集、角色/场景/道具、分镜、图片与视频生成、在线剪辑导出 |
| 模特穿搭 | `/try-on` 等 | 图片工作台：单图/双人/多人穿搭 |
| 爆款主图 | `/viral-hero` 等 | 图片工作台：主图、套图、细节图 |
| 爆款设计 | `/viral-design` 等 | 图片工作台：产品设计、服饰设计、详情页 |

公共能力：智能画布（`/canvas`）、项目管理、素材库与上传下载、图片/视频/文本/音频生成、
异步任务与历史记录、登录与数据隔离、模型服务配置（`/model-services`）、视频剪辑导出。

## 快速开始

```bash
# 1. 准备配置
cp .env.example .env
# 至少设置 SESSION_SECRET、CRYPTO_SECRET、CREATIVE_ROOT_PASSWORD
#   openssl rand -hex 32

# 2. 构建前端（产物会被嵌入后端二进制）
cd web/default && bun install && bun run build && cd ../..

# 3. 启动（未设置 SQL_DSN 时使用 SQLite）
go build -o creative-server . && ./creative-server
```

也可以直接使用 `docker-compose.creative.yml`。

数据库、Redis、对象存储都可独立部署，不强制共享任何既有中转站实例：
SQLite/PostgreSQL/MySQL 三选一，Redis 留空即用进程内缓存。

## 配置模型服务（BYOK）

1. 登录后进入 **模型服务**（`/model-services`）。
2. 新增服务：填写名称、Base URL、API Key，点击「测试连接」拉取 `/v1/models`。
3. 为文本、图片、视频、音频分别选择模型并保存。
4. 进入 **导演设置**（`/director/settings`），把各能力绑定到对应服务与模型。

API Key 使用 AES-GCM 加密存储，前端只显示脱敏提示（如 `sk-m****ey-a`），
日志与错误信息中不出现明文。

外部服务的访问受 SSRF 防护约束：仅允许 HTTP(S)、拒绝云元数据地址与未授权的
内网/回环地址、禁止重定向跟随。`CREATIVE_MODEL_ALLOW_LOOPBACK=true` 仅用于本地
Mock 联调，生产必须为 `false`；`CREATIVE_MODEL_ALLOWED_HOSTS` 可配置域名白名单。

## 异步视频任务

提交后记录用户 ID、本地任务 ID、外部任务 ID、服务标识、凭证版本、实际模型、状态、
结果、错误与时间。

- 修改服务配置会生成新的凭证版本，历史任务仍按其原始版本访问原服务。
- 删除服务即吊销全部凭证版本；未完成的任务会明确提示无法继续查询，不会静默使用废弃凭证。
- 取消任务时区分「上游已取消」与「仅停止本地轮询」，后者会提示外部任务可能仍在执行。
- 提交携带 `Idempotency-Key`；上游受理状态未知时标记为 `unknown` 并提示人工核查，
  不会自动重提。

## 存储

配置 TOS 后，素材与生成产物统一走对象存储；未配置时回退到本地磁盘，
通过 `/api/local-file/{name}` 会话鉴权访问（仅归属用户可读）。

## 历史数据迁移

从原中转站迁移创作业务数据（用户、项目、分镜、画布、素材等）时使用
`cmd/creative-migrate`，支持预览、执行、校验与重置四种模式，目标库不会创建任何
计费、资金、渠道或令牌表。详见 [docs/creative-migration.md](docs/creative-migration.md)。

```bash
go run ./cmd/creative-migrate -mode preview -source "原库DSN" -target "目标库DSN"
go run ./cmd/creative-migrate -mode apply   -source "原库DSN" -target "目标库DSN"
go run ./cmd/creative-migrate -mode verify  -target "目标库DSN"
go run ./cmd/creative-migrate -mode reset   -target "目标库DSN"
```

## 本地联调

`cmd/mockmodel` 提供仅监听回环地址的假模型服务，覆盖文本、图片、视频、音频与
`/v1/models`，不产生任何真实消费：

```bash
go run ./cmd/mockmodel -addr 127.0.0.1:18081 -name mock-a
# 服务端设置 CREATIVE_MODEL_ALLOW_LOOPBACK=true 后即可在 /model-services 中配置
```

## 目录结构

```
router/      HTTP 路由（身份、画布、导演、图片工作台、模型服务）
controller/  请求处理
service/     业务逻辑（director/ 为云导演与画布生成）
model/       数据模型与数据库访问
pkg/modelclient/  统一外部模型客户端（SSRF 防护、禁重定向、模型列表、视频取消）
middleware/  会话鉴权、限流、日志
cmd/         creative-migrate（数据迁移）、mockmodel（本地假模型服务）
web/default/ 前端（React + TypeScript）
docs/        部署与迁移文档
```

## 测试

```bash
go build ./... && go vet ./... && go test -count=1 ./...
cd web/default && bun run typecheck && bun run build:check && bun test
```
