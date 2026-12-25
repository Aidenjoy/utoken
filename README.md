# yunb-creative

AI 创作业务平台。所有新模型调用默认走云大师单渠道。文本、图片和视频共用一把服务端渠道密钥。画布和工作台通过本站受管渠道生成时统一扣除画布积分。未同意扣分的旧桌面凭证须重新授权。

## 业务能力

| 业务 | 入口 | 说明 |
| --- | --- | --- |
| 视频工厂 | `/director` | 云导演：项目、分集、角色/场景/道具、分镜、图片与视频生成、在线剪辑导出 |
| 模特穿搭 | `/try-on` 等 | 图片工作台：单图/双人/多人穿搭 |
| 爆款主图 | `/viral-hero` 等 | 图片工作台：主图、套图、细节图 |
| 爆款设计 | `/viral-design` 等 | 图片工作台：产品设计、服饰设计、详情页 |

公共能力包括项目管理、素材上传下载、图片、视频与文本生成、
异步任务与历史记录、登录与数据隔离、模型设定、视频剪辑导出。

## 快速开始

```bash
# 1. 准备配置
cp .env.example .env
# 至少设置 SESSION_SECRET、CRYPTO_SECRET、CREATIVE_BASE_URL
#   openssl rand -hex 32

# 2. 构建前端（产物会被嵌入后端二进制）
cd web/default && bun install && bun run build && cd ../..

# 3. 启动（未设置 SQL_DSN 时使用 SQLite）
go build -o creative-server . && ./creative-server
```

也可以直接使用 `docker-compose.creative.yml`。SQLite 需事先准备数据库文件。

Web 仅使用本站账号。首次安装通过 `/setup` 设置超管，日常从 `/sign-in` 登录。升级前请按[本站登录与管理员交接](docs/operation/DEPLOYMENT.md)核对历史管理员和旧用户，升级后需要重新登录。

数据库、Redis、对象存储都可独立部署，不强制共享任何既有中转站实例：
SQLite/PostgreSQL/MySQL 三选一，Redis 留空即用进程内缓存。

## 云大师单渠道

1. 设置持久的 `CRYPTO_SECRET`，将唯一的 `YUNDASHI_API_KEY` 放在服务器环境或项目根目录的 `.env.channel.local`，也可直接在超管后台录入。
   本地密钥文件不进入 Git 和镜像。部署到其他机器时须单独提供。使用 Compose 的可选 `env_file` 需要 Compose 2.24 或更新版本。
2. 首次启动从 `https://token.yundashi.com/v1/models` 获取目录并按能力分类。升级时，已启用的默认云大师渠道可自动导入统一密钥。
   旧分项密钥及受管视频的历史密钥副本会被清除。原渠道停用、地址自定义或缺少统一密钥时，请在「运营控制台 → 权限与审计 → 渠道配置」填写一把密钥，启用并保存，再按类别获取模型。可为已同步的上游型号设置本地别名。
3. 在「模型设定」选择文本、图片和视频型号。视频默认优先使用已同步的 `doubao-seedance-2.0`，否则选用首个支持的 Seedance 型号。
   语言和图片分别调用 `/v1/chat/completions` 和 `/v1/images/generations`。
   受管视频支持已同步的非 4K Seedance 型号。提交前用实际型号和分辨率预查 `/api/video/channel`，按[素材审核规则](docs/points/migration/ASSETS.md)匹配已通过的渠道副本，再通过 `/api/v3/contents/generations/tasks` 提交和查询。
   参见[云大师文档](https://token.yundashi.com/docs)。
4. [桌面授权换码](docs/points/migration/AUTH.md) 返回用户专属 `api_key`，三类模型共用。登录会话使用独立的 `access_token`。升级后需重新授权，旧分项 Key 失效。
   受管模型请求不传报价或计费模式头。启用画布计费后，须获得扣分授权、配置相应价格与用量上限，并为每次生成提供唯一的 `Idempotency-Key`。

首次保存或同步后以数据库加密配置为准。后台换钥后需重新获取各类清单。
缺少密钥、停用或清空渠道时，受影响的新调用会被拒绝。清空后重启也不会重新导入环境中的密钥。
只有显式设置 `CREATIVE_CHANNEL_ONLY=false`、从未保存渠道且未注入任何渠道密钥的旧部署才启用个人服务。

外部服务的访问受 SSRF 防护约束：仅允许 HTTP(S)、拒绝云元数据地址与未授权的
内网/回环地址、禁止重定向跟随。`CREATIVE_MODEL_ALLOW_LOOPBACK=true` 仅用于本地
Mock 联调，生产必须为 `false`；`CREATIVE_MODEL_ALLOWED_HOSTS` 可配置域名白名单。

## 异步视频任务

提交后记录用户 ID、本地任务 ID、外部任务 ID、服务标识、凭证版本、实际模型、状态、
结果、错误与时间。

- 查询和取消受管视频时按原版本核对完整渠道地址，只使用当前统一密钥。换地址、停用或清空渠道后停止上游访问。同地址换钥后仍需当前密钥有权访问原任务，不会重新提交生成。
- 旧部署删除个人服务会吊销其凭证，未完成的任务会提示无法继续查询。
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
