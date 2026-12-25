# 模型协议与任务

## 路由对照

- B 两个 GET 目录。`/v1/models` 与 `/v1/modelsinfo/canvas` 按本站令牌、渠道和模型服务权限过滤。画布沿用原视频白名单 doubao-seedance-2.0，type 限 all/text/image/video。目录失败不能换成另一付费主体。
- E GET /api/pricing 在本站渠道接管时返回空价目，画布价格读取 `GET /api/canvas/points/rates`。未接管时返回本人可见的 BillingOffers 积分价目。
- B/C POST /v1/chat/completions、/v1/responses、/v1/messages、/v1/images/generations、/v1/images/edits、/v1/audio/speech、/v1/audio/transcriptions、/v1/audio/translations。源 Relay + Distribute + 各供应商 adapter，目标个人凭证只对接明确配置的同协议服务，不复制渠道分发、令牌金额和额度计费。图片 variations 在源端未实现，未开放。
- B/C POST /v1/videos、/v1/video/generations、/v1/videos/:id/remix、/api/v3/contents/generations/tasks、/api/v1/services/aigc/video-generation/video-synthesis，GET /v1/videos/:id、/v1/videos/:id/content、/v1/video/generations/:id、/api/v3/contents/generations/tasks/:id、/api/v1/tasks/:id。源 RelayTask/RelayTaskFetch/VideoProxy 依赖 Task、Channel 和 Token。目标保存用户、令牌、任务、凭证版本映射，查询必须命中归属记录。
- E 源没有通用 /v1/tasks 通配代理。目标仅定义 POST /v1/tasks 视频提交别名及 GET /v1/tasks/:id 本人任务查询。未知后缀、删除和其他厂商任务列表保持 404。

## 任务和计费实现

- router/compat.go 注册具体业务路径。个人服务通过 controller/compat_catalog.go 根据本地令牌的模型、能力和服务过滤后精确选中。多服务出现同名模型需指定 X-Model-Service-Id。model/creative_model_catalog.go 复用原聚合逻辑，仅补元数据、可取消上下文和兼容调用前的服务筛选。pkg/modelclient 继续限制外部地址、禁止跳转，不透传客户端凭证。
- controller/compat_relay.go、compat_task.go 和 service/compat_protocol.go 处理 JSON 与 multipart、整数上限、厂商任务 ID 映射、SSE、二进制音视频和状态查询。请求上限 32 MiB，积分模式 12 MiB，普通结果上限 32 MiB。视频下载仅接受视频或二进制流。模型或规格不匹配直接拒绝。
- 本站受管渠道统一按积分计费。请求不要传 `X-Billing-Mode`、`X-Price-Code`、`X-Points-Quote`。新任务须有积分授权，按本站画布规则预扣和结算。每轮生成使用独立的 `Idempotency-Key`，重试沿用原键。未获扣分授权的旧桌面凭据须重新授权，历史未计费任务不补扣。
- 仅受管 `POST /v1/responses` 兼容已获扣分授权的桌面通用密钥省略 `Idempotency-Key`。显式空键和格式错误仍返回 400。相同用户、令牌、项目及请求参数下，处理中、受理未知和待核对的任务始终复用。成功后 30 秒内复用原任务，已交付的流返回 `409 already_streamed`。明确失败后或成功满 30 秒再提交视为新任务，重新预扣。无键请求无法准确区分重试和主动重新生成，超时应按 `X-Task-Id` 查原任务。
- 本站渠道视频任务失败、取消或过期时，查询仍返回 HTTP 200 和原协议的 `status`，可附带 `error.code` 和 `error.message`。提示取自本站白名单，不透传上游原文。历史任务可能没有 `error`，以 `status` 判断终态。
- 未接管时，个人模式为默认值。服务提供商使用用户已有上游凭证计费，本地积分不变。提供 Idempotency-Key 时，本地用户、令牌和键决定唯一请求。同键不同请求拒绝，流已交付时不重新执行。无幂等键无法识别独立的重复 POST。强烈建议调用方重试时复用原键。
- model/compat_request.go 在 compat_request_record 持久化请求摘要、固定服务版本、状态、必要的结果和上游任务号，不保存请求文件、原始提示词或密钥。原始响应可能含用户内容，限制库访问、备份和保留期。旧画布兼容请求保留非流式结果，其他未指定键的同步非视频请求不留结果正文。重启可查已受理视频及已完成的异步图。同步超时和进程在取得任务号前中断无法凭空找回上游 ID，标记待确认，不重发。
- 图片 POST 可选 Prefer: respond-async，返回 202、id 和 status_url。有效并发上限为每进程四个异步图任务。GET /v1/tasks/:id 按人和令牌查询。同步接口仍受入口 ALB 等待时间限制。积分模式走原有持久化队列和恢复机制。
- 仅未接管时，controller/compat_points.go 把授权令牌的显式积分请求转换为已有单节点画布。先发 X-Billing-Mode=quote、X-Price-Code 和 Idempotency-Key 获取 quote，提交同一参数和键，改为 points 并附 X-Points-Quote。需导入时 AllowPoints 为真，未绑定个人服务。model/canvas.go、consume.go 在原画布事务校验模型、规格、报价和域名，将请求号与消费互斥绑定。沿用原消费订单、冻结、过期、扣减、退款和人工核对，不增加账本。
- 积分模式支持单用户文本消息及 max_tokens、图片生成及单图编辑、视频秒数及本地首帧、MP3 语音和 WAV 转写。复杂对话、供应商原生请求、流式返回、remix 等无法无损映射的组合只可用个人模式。显式积分模式不自动切到个人上游。

## 复核

- 个人目录同用户、同服务范围只合并同时到达的请求，不跨用户共享，不长期缓存。供应商给出的 endpoint 类型用于补充分型，不根据输入模态把能读图的文本模型误判为生图。查询仅凭本地任务号，重新核对用户、令牌、模型、能力、服务和视频规格。允许本人网页 Cookie 获取视频内容。缓存首个匹配 ID 的明确视频终态，避免重复轮询与状态倒退。结果包含时效链接时仍受供应商链接寿命限制。
- 个人视频在首次确认上游任务号后持久化映射，查询由客户端拉取触发。同步接口没有收到任务号时不会编造结果。个人异步图在进程中断且未写回结果时超过模型超时加一分钟显示 unknown，不自动二次派发。明确失败和争议按原计费主体处理，个人模式不向本地账本发起退款。
- 临时 SQLite 和 MySQL 8.0.46 模拟 HTTP 验证结果见 [总报告](README.md)。未验证真实上游计价、部署网关超时、跨进程故障接管或所有提供商扩展字段。
