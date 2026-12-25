# 用客户日消费估算请求量

`pricing` 把一次成功业务的模型用量折算成人民币。单价按**请求数占比**加权，金额为客户消费，基础设施成本和上游采购成本另算。视频从提交到下载算一笔业务，轮询只增加 HTTP 请求量。报价配置不会改变压测请求、渠道、隔离钱包或真实网关的计费选项。

## 先看一份离线示例

将下列内容保存为 `scripts/loadtest/demo.local.yaml`。在已具备本地工具链和依赖的项目根目录执行 `bash scripts/loadtest/run.sh --plan --config scripts/loadtest/demo.local.yaml`。该模式只生成报告，不发压。

```yaml
pricing:
  project_defaults: true
  cny_per_unit: 1
planning:
  existing_daily_cny: 500
  new_daily_cny: 1000
```

这里假设每计价单位等于 1 元，使用仓库内置售价、默认业务比例和 Mock 用量。项目默认价与本地快照互斥，默认价强制标为未经确认。以下是按当前代码默认值的手算示例。

| 业务 | 请求占比 | 用量和计价 | 元/笔 |
| --- | ---: | --- | ---: |
| 文本 | 45% | gpt-4o-mini 输入 32、输出 12，输出倍率 4，模型倍率 0.075 | 0.000012 |
| SSE | 25% | 与文本相同，流式输出只计算一次 | 0.000012 |
| 图片 | 12% | dall-e-3 标准 1024×1024，1 张 | 0.04 |
| 语音 | 10% | tts-1 按 16 个字符 × 7.5 额度 | 0.00024 |
| 视频 | 8% | sora-2 按 720×1280、4 秒 × 0.3 单位/秒 | 1.2 |

每单位 500000 额度时，混合单价为 **0.1008324 元/笔**。视频只占 8% 请求，却贡献每笔均价中的 0.096 元。调整视频占比、分辨率或时长前须核对实际客户结构。示例只说明计算方法，不能证明实际售价或服务器容量。

## 使用已有脱敏快照

只使用已获授权、可信的本地 `/api/pricing` 成功响应。与目标客户匹配的分组倍率应已包含个人分组覆盖。保留所需模型及对应折扣即可，请勿保存请求头、凭据、用户信息或请求正文。工具不请求该接口，拒绝超过 16 MiB 的快照、非普通文件和文件符号链接。建议放在已忽略的 `scripts/loadtest/pricing.local.json`。报告保留公开模型名、计算规则、换算参数和结果，不写入快照路径、表达式原文或整份快照。

下列示例仅展示结构，价格和折扣为假设。配套配置将流量限制在快照包含的业务内。

```json
{
  "success": true,
  "data": [
    {"model_name":"gpt-4o-mini","quota_type":0,"model_ratio":0.075,"completion_ratio":4,"enable_groups":["default"]},
    {"model_name":"dall-e-3","quota_type":1,"model_price":0.04,"enable_groups":["all"]}
  ],
  "group_ratio":{"default":1},
  "public_model_discounts":{"gpt-4o-mini":0.9}
}
```

```yaml
mix: {text: 60, sse: 30, image: 10}
pricing:
  snapshot: scripts/loadtest/pricing.local.json
  cny_per_unit: 1
  quota_per_unit: 500000
  group: default
  verified: false
  models:
    - {kind: text, name: gpt-4o-mini, weight: 100, input_tokens: 1200, output_tokens: 300}
    - {kind: sse, name: gpt-4o-mini, weight: 100, input_tokens: 800, output_tokens: 400, user_discount: 0.8}
    - {kind: image, name: dall-e-3, weight: 100, quantity: 1}
```

- `mix` 合计 100。同一 `kind` 内各行 `weight` 合计 100。每行请求占比等于两者相乘后除以 10000。允许同一模型按不同用量拆行，以分别计算跨档价格。
- `cny_per_unit` 是一个系统计价单位对应的实际人民币金额，必须按部署口径填写。每笔人民币等于折后额度除以 `quota_per_unit` 再乘 `cny_per_unit`。默认额度取项目的 `common.QuotaPerUnit`。
- 对照 `group_ratio` 与 `enable_groups` 检查所选分组。个人模型折扣不会由接口下发，可用 `user_discount` 填入已核实的有效比例。小于 1 的个人折扣优先，未填或为 1 时使用公开折扣，二者不叠乘。
- 普通倍率按输入量加输出量乘输出倍率，再乘模型和分组倍率。普通按次价格按单位换算，标准图片乘张数。Sora 按默认适配器先截断基础额度，再合并秒数和折扣截断。其他常规结算复用项目额度取整与折扣函数。
- 文本和 SSE 的 `tiered_expr` 复用 `pkg/billingexpr`，按纯文本输入、输出和上下文长度结算，缓存、多模态和工具调用量均假设为零。依赖请求参数、请求头、时钟或附加请求规则的表达式无法离线还原。
- 快照不能确认服务端全部设置，例如未配倍率时的兜底值、视频按次补丁、个人折扣或独立规格价。核对实际成交价、单位、用量及分组后才设置 `verified: true`。有缺失行时自动取消确认。

## 图片、视频专用计价

使用快照中与 `billing_mode` 同名的 `*_config` 字段，保留接口原本的 JSON 字符串格式。下面是单个模型行的配置示意，替换为快照中的模型名，并将同一类的权重重新分配到合计 100。分辨率用实际输出档位，数量用成功结算值。

| 模式 | 对应模型行示例 | 结算依据 |
| --- | --- | --- |
| Seedream | `{kind: image, name: sample-image, weight: 100, input_quantity: 0, quantity: 2}` | 输入及生成张数分别乘各自单价，纯文生图明确填 0 张输入 |
| Wan | `{kind: video, name: sample-wan, weight: 100, resolution: 720p, quantity: 5}` | 生成 5 秒乘对应档位每秒单价 |
| HappyWan | `{kind: video, name: sample-happywan, weight: 100, resolution: 4k-hdr, input_quantity: 3, quantity: 5}` | 输入与输出秒数分别乘对应单价，4k-hdr 缺档时遵循项目规则使用 4k |
| Seedance | `{kind: video, name: sample-seedance, weight: 100, resolution: 1080p, has_video: false, total_tokens: 125000}` | 使用已含用户 Token 费率调整的最终总量，按是否含视频输入选档，总量乘档价的一半得到分组调整前额度 |

任务报价假定快照分组倍率与任务最终倍率相同。缺少实际档位、必要用量、表达式上下文或其他计价参数时，报告显示缺失原因。不同客户有不同成交价时，可按实际流量拆成多行手工报价。

## 直接使用人民币成交价

指定 `unit` 后，该行直接按手工成交价计算，跳过快照与项目默认价，避免二次应用折扣或汇率。以下价格均为示意值。

```yaml
pricing:
  verified: false
  models:
    - {kind: text, name: sample-a, weight: 70, unit: tokens, input_tokens: 1200, output_tokens: 300, input_cny_per_million: 1, output_cny_per_million: 4}
    - {kind: text, name: sample-b, weight: 30, unit: call, unit_cny: 0.02}
    - {kind: sse, name: sample-a, weight: 100, unit: tokens, input_tokens: 800, output_tokens: 500, input_cny_per_million: 1, output_cny_per_million: 4, latency_ms: 8500}
    - {kind: image, name: sample-image, weight: 100, unit: quantity, unit_cny: 0.15, quantity: 2}
    - {kind: audio, name: sample-voice, weight: 100, unit: quantity, unit_cny: 0.0001, quantity: 600}
    - {kind: video, name: sample-video, weight: 100, unit: second, unit_cny: 0.3, quantity: 4, latency_ms: 22000, http_per_request: 13}
```

- `call` 为每次成交价，`quantity` 为每个计量单位的单价，`second` 为每秒单价。数量与单价必须同单位。音频示例按 600 个字符计算，视频示例按 4 秒计费，完成一笔预计在途 22 秒。
- 未指定模型的业务使用上表中的 Mock 模型。文本和 SSE 未填 Token 数时使用 Mock 配置。自动报价的标准图片默认 1 张，tts-1 使用 16 个字符，sora-2 使用 `mock.video_seconds`。没有任何价源时保留缺失，任一有流量的报价缺失或整组单价为零时，不从金额推算请求量。
- 未填时延时按 Mock 档位估计，SSE 包含首 Token 及后续输出间隔，视频包含提交、任务等待、轮询和下载。该估计不含网关排队、网络抖动和失败重试。可用 `latency_ms` 覆盖完整业务平均毫秒数，`http_per_request` 单独覆盖每笔的平均入口 HTTP 请求次数。
- 详见报告的“模型售价与测算依据”及 `raw/quotes.csv`。CSV 中 `Missing` 非空表示该行金额不可用，不能把占位的 0 计作免费。
