# 第七阶段智能画布接入

## 7A · 代码基线与边界

- 友画 `yunb-creative-operation` @ `f59ee460642318187e67a8de525b074e69ad7c36`，开始时工作区与暂存区干净。复核架构、进度、交付、收口、接口及数据库文档。旧 CREATIVE_REFACTOR_REPORT 提及的画布工程表及路由不在此基线。`router/creative_api.go`、`model/main.go`、`web/default/creative/pages.json` 中没有独立画布编辑器、工作流或桌面授权注册。
- 关联仓库实际路径 `/Users/xinyang/yunCanvas-yun`，`/Users/xinyang/2026/yunCanvas-yun` 仅有 IDE 文件。关联仓工作区为 uyaogui @ 6c27beb3。通过 git show 和 ls-tree 只读核查本地 yun 与 origin/yun 指向的 af57a778c9ad97a857a4dd2d5e7dc2ad5aafe2bf。没有切换、拉取或改写关联仓库。未核实远端是否另有新提交。
- yun 的 `web/src/services/api/canvas-workflows.ts` 管理本地流程。`backend/internal/yundashi/bridge_auth.go` 让浏览器通过 S256 证明密钥交换 OAuth 授权码，回环回调后桥接桌面会话。既有桥接期望语言 Key 和原额度字段，友画不能提供平台密钥，也不能把本地积分冒充原站货币。`generation/executor.go` 按模式分发受管媒体和插件，本地执行成功回报不能直接作为友画结算凭证。

## 覆盖矩阵和计划

| 链路 | 基线 | 七期边界 |
| --- | --- | --- |
| 独立导演图、视频 | `/api/billing` 报价、冻结和异步恢复 | 保留。复用消费订单、服务版本、会员、预算、人工核账 |
| 导演项目脚本、角色、道具、场景、分镜、批量生成、图生视频、带引用的复合任务 | `service/director/llm.go`、`image_gen.go`、`video_gen.go` → relay.go → 用户模型服务 | 原调用仍由用户凭证计费，不能无确认迁移。新画布节点可另选平台模式 |
| 穿搭、主图、设计共 12 个工作台 | `/pg/images/generations` 用户直连或显式选择 workbench 积分模型 | 保持两轨，不重复发奖 |
| 画布图片 | yun 的 generation/image.go，生成及 multipart 编辑 | 以受控价格规格选择文生图、图生图、编辑、带遮罩扩图。原生放大插件不能假设与重绘等价 |
| 画布视频 | yun 的 video.go、video_polling.go 和 yundashi/bridge_media* | 支持友画现有视频协议的文本或首帧、分辨率和时长。独立桌面供应商插件、任意上传和原任务不迁移 |
| 文本及音频 | generation/text.go、audio.go、plugin-packages/openai-audio、transcription/whisper.go | 同步聊天按次或可信 Token，语音合成和 WAV 转写按次。语音克隆、实时流、插件自定义用量、离线推理和代理工具调用无可信统一计量，不扣本地积分 |
| 工作流 | yun 本地项目、节点及插件执行 | 服务端按一次运行的多个节点拆单，独立结算。保留客户端项目与本地素材归属，不导入历史项目 |
| 授权与奖励 | 网页 Cookie、活动引擎、用户本地 ID | 7B 授权绑定现有设备会话。7E 只采集服务端真实产物，授权或自报设备不能证明可信安装 |

## 步骤及接口分工

1. 7B 复用原站和独立邮箱登录及设备撤销。新增 `/api/desktop-auth/*`、`/api/operation/clients`。Web Cookie 与限定客户端令牌指向同一本地 ID。客户端令牌不得调用运营接口。
2. 7C 新增 `GET /api/canvas/catalog`、`POST /api/canvas/quote`、`POST /api/canvas/submit`、`GET /api/canvas/runs`、取消与受保护语音结果。按用户与运行请求号去重，报价预演整体回滚，确认在同一事务冻结多个节点，之后各自派发和恢复。
3. 7D 扩展现有计费策略、价格版本、异常处理和统计，增加可配置来源、计量、会员、体验和推广，缺用量不推断实付。新开关默认关闭。
4. 7E 复用活动版本、事件、任务、预算、审核及发放，按服务端完成记录去重。客户端推广只允许配置草稿，禁止发布。
5. 7F 新增 `/canvas` 任务工作区，复用个人钱包、权益、福利和订单入口以及 `/operation` 的管理面。
6. 7G 隔离 SQLite、临时 MySQL、模拟模型及邮件支付替身，重放、权限、并发、重启、浏览器和旧链路回归。按实际证据更新 TEST_REPORT，保留工作区不提交。

## 跨仓库待授权范围

仅建议在 `Aidenjoy/yunCanvas` 的 `yun` 基线上实施。调整 `backend/internal/yundashi/bridge_auth.go` 与 `bridge_catalog.go` 的友画目标地址、会话和积分/权益字段，禁止把 access_token 当模型 Key。新增受控画布网关适配，`generation/executor.go` 对用户明确选择的平台节点调用报价、确认、提交、按运行号查询，保留外部服务路径。客户端工作流 UI 需保存本地节点和远端请求号的映射，显示报价、冻结、实际结果、异常和重新执行，处理受限媒体下载。客户端安装证明须另行审定。以上未改动或联调，禁止将本仓接口验证认作桌面端到端验收。

## 运行契约与交付边界

`/canvas` 是本仓新增的节点工作区。入口位于创作侧栏、个人菜单和画布福利卡，支持查询余额、会员、账单、充值、报价、添加节点、重跑和分页查看记录。原有创作入口与原站凭证模式保持原协议。未导入 yun 的工程、素材、图插件和本地推理，未复刻节点编辑器。桌面授权见 [CLIENT_AUTH.md](CLIENT_AUTH.md)，计价及核账见 [MODEL_PRICING.md](MODEL_PRICING.md)，活动条件见 [CANVAS_ACTIVITIES.md](CANVAS_ACTIVITIES.md)。

- GET `/api/canvas/catalog` 返回本人 UserID、字符串 Balance 和 Frozen、Level、EndsAt、Offers。未启用时 Offers 为空。目录含服务显示名、模型、规格、单位、版本及个人报价，不含采购成本或凭证。可用总余额不代表该模型所有批次都能使用。
- POST `/api/canvas/quote` 和 `/api/canvas/submit` 只接受 `Mode=points`。写请求必须携带 `Content-Type: application/json` 和 `X-Operation: 1`，网页使用同源会话，桌面使用当前有效的 Bearer 或专用短会话。所有接口以认证主体为准。响应采用现有 success、message、data 信封。授权过期时重新登录或重新走浏览器授权，不得切换到其他凭证重试。
- 一次运行以本地用户和 RequestID 标识，包含 1–12 个 Nodes。请求号、节点 Key 均限 1–60 位字母、数字、下划线、短横线，节点键在运行内忽略大小写去重。每个节点的 Code、CanvasMode 必须与目录一致。Quantity 的含义按 [计量规则](MODEL_PRICING.md) 确定。Prompt 限 30000 字节，转写不传提示词。可选 After 只能引用列表中较早的一个节点，支持一对多分支，不支持多个父节点合流。
- 默认只等待前置成功。选中 UseParentText 时，将同一次运行已结算的前置文本或转写结果用换行追加到本节点提示词。目标不得为转写，合成提示词越界或前置无产物则不派发并释放。会员、价格、上限与输入计量口径在确认时锁定，Token 结果超过预授权上限留待核账。没有将上游 URL 任意转发到下一家供应商。
- 成功报价的 Offers 与请求顺序一致。展示 Total 和逐节点 Points、折扣、试用及版本后，逐项把 Offers[i].Quote 写入 Nodes[i].Quote，原样提交其他字段。报价时临时占用并整体回滚，确认时重核且在同一事务创建所有冻结。变价、权益变化、素材更改或限额不足须重新报价。历史报价尚未提交时不保证锁价。确认成功返回字符串 ID。请求中断可先按 request_id 查询，或使用完全相同的签名和内容重试。相同键不同内容报冲突。用户主动重新执行单节点或整组任务需新的 RequestID 并重新确认。
- GET `/api/canvas/runs` 每页 10 个运行，`before` 传上页末尾 ID。`id` 及 `request_id` 用于本人精确查询。ID、订单 ID 均为十进制字符串。返回节点顺序、依赖、模型、规格、提示词、冻结、实扣、退回、用量及状态。仅 settled 返回结果。文本作为纯文本展示。媒体 URL 仅允许 HTTPS，语音使用本人 GET `/api/canvas/audio/:id`。过期链接不保证长期可访问。
- POST `/api/canvas/cancel` 接受 ID（节点订单号）、RequestID、Confirm=true、Reason。仅本人尚未派发的 queued 可取消。明确拒绝或失败时释放未过期部分；超时、未知、重复上游任务号、用量缺失或矛盾均不能推定免费或直接重发。无用户自报成功、外部奖励回调或按客户端金额扣分接口。

### 调用示例

以下为结构示例。实际 Code、模式、规格和数量上限必须先读取目录。示例中的两个价格码不会被迁移自动创建。

```json
{
  "RequestID": "run_example_01",
  "Mode": "points",
  "Nodes": [
    {"Key":"outline","Code":"text_offer","Quantity":256,"Prompt":"提炼画面关键词"},
    {"Key":"cover","After":"outline","UseParentText":true,"Code":"image_offer","Quantity":1,"Prompt":"根据关键词生成封面"}
  ]
}
```

### 模型接口和恢复

| 友画受管能力 | 上游协议 | 计量与结果 |
| --- | --- | --- |
| 文生图 | POST /v1/images/generations | 固定 n、size、response_format=url，数量和去重 URL 校验 |
| 图生图、编辑、扩图 | POST /v1/images/edits | multipart 的 image，edit/expand 另需 PNG mask。扩图使用预先准备好的扩展画幅与遮罩，模型须支持对应编辑能力 |
| 视频 | POST /v1/video/generations，GET /v1/video/generations/{任务号} | metadata.mode 为 text_to_video 或 first_frame，后者提交 images。按冻结的时长和分辨率，轮询可信终态 |
| 文本 | POST /v1/chat/completions | 非流式单选，max_tokens 取确认上限。按次或 usage 中的 prompt_tokens、completion_tokens。也接受匹配的 input_tokens、output_tokens |
| 语音合成 | POST /v1/audio/speech | 受控音色与 MP3，按次。结果最大 8 MiB，仅授权用户下载 |
| 语音识别 | POST /v1/audio/transcriptions | multipart WAV 文件与 verbose_json，按次，以非空 text 为准 |

上传正文上限 12 MiB（含编码）。网页限制原始附件合计 8 MiB。Image 接受 PNG、JPEG 数据 URL，Mask 接受 PNG，Audio 接受 WAV。服务端校验输入类型与基本文件头，实际可解码性以服务端模型结果为准。上传正文在终态清空，重跑需重新选取本地素材。处理中的 payload 和已付语音是用户数据，生产备份应加密并按用户数据策略限制访问。未提供通用转码、任意文件上传或长期语音归档清理任务。

订单通过既有配置行锁与提交租约竞争，任务标识为 `yh-订单号`。多个独立节点可以并行，等待依赖的节点也占用并发和预算。节点超过并发上限时整体拒绝报价，需拆分工作流。冻结后尚未派发可重启领取；提交租约中断只进入待确认，不能再次 POST；已受理的视频恢复 GET 查询。未派发的超时节点在完整日志可证时释放。管理员在消费订单按画布业务筛选异常订单，记录证据及原因后查询、退款或核销。处理结果、差额和子节点唤醒在同一事务提交。人工核销本身不发奖。
