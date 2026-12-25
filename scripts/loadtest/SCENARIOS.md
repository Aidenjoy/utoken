# 业务场景与模拟边界

## 实际经过哪些代码

压测使用当前检出的 Go 源码。独立节点只装配本次需要的中间件、路由、模型、缓存和任务轮询。生产启动脚本 `deploy/start.sh`、生产进程和管理接口均不参与发压。客户端通过带本次签名的内部入口把请求交给隔离节点。节点校验后才还原下面的业务路径。不要将测试请求直接发送到线上 `/v1`。

| 场景键 | 网关调用 | 主要源码 | 成功条件 |
| --- | --- | --- | --- |
| `text` | `POST /v1/chat/completions`，`gpt-4o-mini` | [文本转发](../../relay/compatible_handler.go)、[OpenAI 响应](../../relay/channel/openai/relay-openai.go) | 一条完整回答，结束原因是 stop，输入及输出用量与模拟参数一致 |
| `sse` | 同一路径，启用 `stream` 和 `stream_options.include_usage` | [流式转发](../../relay/channel/openai/helper.go)、[SSE 写出](../../relay/helper/common.go) | 检查内容帧数、结束原因、模拟上游的 usage 帧和 `[DONE]`。网关补发的结束标记无法掩盖上游提前断流 |
| `image` | `POST /v1/images/generations`，`dall-e-3`，一张 1024×1024 | [图片计费](../../relay/image_handler.go)、[图片响应](../../relay/channel/openai/relay_image.go) | Base64 可解码，图片标识与字节数正确 |
| `audio` | `POST /v1/audio/speech`，`tts-1`，16 字符输入，PCM | [语音响应与时长推算](../../relay/channel/openai/audio.go) | 返回音频类型及指定字节数 |
| `video` | `POST /v1/videos`，`sora-2`，`mock.video_seconds` 秒（默认 4），720×1280，multipart 上传 `input_reference` | [视频路由](../../router/video-router.go)、[Sora 适配器](../../relay/channel/task/sora/adaptor.go) | 上游收到指定长度的文件和提交参数，客户端取得公开任务号 |
| 视频查询、下载 | `GET /v1/videos/:task_id` 和 `GET /v1/videos/:task_id/content` | [任务查询](../../relay/relay_task.go)、[上游轮询](../../service/task_polling.go)、[下载代理](../../controller/video_proxy.go) | 任务到达 completed，下载的视频标识和字节数正确。失败任务不下载 |

一次视频业务操作包含提交、每隔 100 ms 的客户端状态查询以及成功后的下载。任务号由本站生成，上游任务号只用于隔离节点和 Mock 之间的通信。主节点每隔 100 ms 触发一次 `RunTaskPollingOnce`，读取上游结果后通过 `ApplyUpstreamTaskResult` 进行状态条件更新及结算或退款。客户端读取本地任务快照。该部署使用加速轮询并关闭渠道轮询间的默认休眠，异步吞吐受此设置影响。

当前 Sora 路由采用轮询，未注册视频完成回调。测试不调用支付 Webhook，也不虚构任务回调。通用 `/v1/files` 在[中转路由](../../router/relay-router.go)中指向 `RelayNotImplemented`，`/pg/files/upload` 则依赖真实对象存储。这里通过视频请求验证文件上传及下载。图片和视频仅提供格式标识与长度可控的占位字节，PCM 为零值，不能据此评估解码质量、对象存储或 CDN。未覆盖其他供应商协议及其专有鉴权、回调或计价方式。

## 认证、调度与账本

1. [TokenAuth](../../middleware/auth.go) 校验隔离令牌及所属用户。[模型限流](../../middleware/model-rate-limit.go) 按 [setting/rate_limit.go](../../setting/rate_limit.go) 的项目默认开关执行。线上分组阈值未导入，Mock 的 429 只能验证上游限流处理。
2. [Distribute](../../middleware/distributor.go) 解析模型和可用渠道。[渠道选择](../../service/channel_select.go) 与 [Controller 重试](../../controller/relay.go) 使用本次独立数据库里的两条不同优先级的 OpenAI 渠道。两者均只指向同一个受保护的 Mock。视频任务使用独立的任务提交及重试分支。
3. [预扣与结算](../../service/billing.go) 和 [计费会话](../../service/billing_session.go) 操作本次生成的模拟余额。失败任务走 [RefundTaskQuota](../../service/task_billing.go)。[对账逻辑](node_audit.go) 按请求号校验消费回执，再按用户和令牌对比净余额变更、日志、模拟用量及任务终态。模拟账本只使用额度单位，与报表中的模型采购价和销售价分开。
4. 冒烟独立检查无效令牌、一次上游 503 后换渠道成功、一次上游 400 后退回预扣，以及视频已受理后异步失败的退款。上游错误计数包含这些预期注入，不能直接充当正式业务错误率。视频提交成功与异步任务最终成功是两种口径。
5. 节点复用 [GORM 连接池初始化](../../model/main.go)，主库及日志均在本次临时库中。可选的 Redis 使用本次私有套接字。生产 [实例上报](../../service/system_instance.go)、[心跳](../../service/cluster_heartbeat.go) 和 [缓存广播](../../model/cache_broadcast.go) 依赖真实部署状态。工具不订阅生产广播，不写生产心跳，不据此发现或加压其他节点。

现有 Nginx 或 ALB 的规则、权重和目标组无法仅凭源码核实。直接双实例模式由客户端按 HTTP 请求轮询实例，视频的多次 HTTP 请求可能由不同节点处理。提交与查询分别轮转，报告中的节点业务分布按提交请求计。只有经登记并验证的隔离入口实际返回两台独立主机的有效回执，才有双机入口测试证据。

## 调整 Mock

将需要覆盖的字段写到本地配置的 `mock` 段。下例模拟一条渠道在首次命中后的 3 秒内持续返回 503，另一条渠道仍可服务。适用于文本、SSE、图片和音频。Sora 任务提交未透传渠道标签，不参与该项注入。

```yaml
mock:
  mode: fast
  fault: channel
  error_pct: 100
  recovery_ms: 3000
```

| 参数 | 缺省值和范围 | 含义 |
| --- | --- | --- |
| `mode` | `fast`、`normal`、`slow`、`mixed` | 依次按 1、4、12 倍或三者随机缩放响应等待、任务等待和输出间隔，缺省 fast |
| `delay_ms` / `first_token_ms` | 12 / 20，均为 0–30000 | 非流式响应等待与 SSE 第一帧等待，单位毫秒 |
| `tokens_per_sec` | 200，1–10000 | SSE 基准速度，每帧一个模拟输出 Token，实际速度还受调度、网关缓冲和传输影响 |
| `input_tokens` / `output_tokens` | 32 / 12，分别为 1–65536 和 1–4096 | 文本及 SSE 上游报告用量。网关自行估算预扣，计入消息格式开销的预估值可与最终用量不同 |
| `file_bytes` | 16384，32–4194304 | 单个媒体文件字节数。Base64、请求头及表单边界会额外占用流量 |
| `video_seconds` | 4，1–3600 | Sora 表单计费秒数，Mock 与模拟预扣及任务退款对账使用相同数量 |
| `task_ms` | 80，0–60000 | 视频提交后到模拟终态的等待，另加上游轮询、数据库写入和客户端查询耗时 |
| `error_pct` | 0，0–100 | 正式请求每次上游提交独立抽样，重试可能再次命中。状态查询和下载不随机注入 |
| `fault` | 缺省 `random` | 可选 `"429"`、`"500"`、`"502"`、`"503"`、`"504"`、`timeout`、`disconnect`、`interrupt`、`task`、`channel` |
| `timeout_ms` / `recovery_ms` | 5000 / 3000，分别为 1–60000 和 1–600000 | 故障等待及单渠道故障窗口，不随模式倍率缩放 |

- `random` 从适用的 HTTP 错误、超时、连接中断、SSE 断流和异步失败中抽取。单渠道故障需要单独选 `channel`。窗口结束后 Mock 恢复正常，网关是否重新选中该渠道取决于其实际调度及熔断状态。
- `timeout` 在指定等待结束后返回 504。如果节点先达到响应头超时，客户端会看到网关转换后的错误。提高普通延迟或延长 SSE、视频等待前，也要核对模式倍率和客户端截止时间，避免冒烟阶段即超时。
- `disconnect` 在发头前关闭连接。`interrupt` 仅对 SSE 在输出约一半内容时断开。`task` 仅让视频在查询终态时失败。指定不适用的业务不会注入故障。
- 重试计数按同一请求标识再次到达 Mock 统计。文本、图片和音频采用网关请求号，视频提交采用表单中本次生成的随机标识。轮询不计为重试。通道切换数只统计带渠道标签的请求。
- 中转开销估计取有计时信息的文本、SSE 和图片业务耗时减去 Mock 的处理时间，包含本机传输、编码、排队和客户端开销，无法单独归因给网关。SSE 首 Token 只计算第一帧非空内容，忽略保活消息。
