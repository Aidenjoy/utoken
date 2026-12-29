# 渠道实收查询

`GET /api/usage/cost` · 服务端调用 · 无请求体

用 `utoken_2` 使用记录的「上游请求 ID」作为 `client_request_id`，从返回的同号记录读取 **`channel_paid`（人民币元）**。

## 请求

使用生成时的同一把渠道 API Key。只传一个 `Authorization` 请求头，密钥不放在 URL 中。

每把有效的 API Key 只能查询所属账号使用这把 Key 产生的消费记录。同一账号的其他 Key 和其他账号的记录均不可见。令牌额度耗尽后仍可查询，令牌有效期、账号状态和 IP 限制继续生效。

```http
GET /api/usage/cost?client_request_id=yh_123456 HTTP/1.1
Host: <utoken 域名>
Authorization: Bearer sk-<渠道密钥>
```

以下查询参数均可选。省略全部参数时，按消费时间从新到旧返回当前 Key 的消费记录。

| 参数 | 类型 | 规则 |
| --- | --- | --- |
| `client_request_id` | 字符串 | `yh_` 加正整数，不带前导零。可重复传，最多 100 个 |
| `start_timestamp` | 整数 | 开始时间，Unix 秒，含起点。省略或 0 表示不限 |
| `end_timestamp` | 整数 | 结束时间，Unix 秒，含终点。省略或 0 表示不限 |
| `p` | 整数 | 页码，默认 1 |
| `page_size` | 整数 | 1～100。默认 20，批量超过 20 个编号时默认取编号个数 |

批量查询时重复参数名。时间条件与请求号同时生效。

```http
GET /api/usage/cost?client_request_id=yh_123456&client_request_id=yh_123457
GET /api/usage/cost?start_timestamp=1798128000&end_timestamp=1798214399&p=1&page_size=100
```

## 成功响应

HTTP 200 示例。假设每单位额度为 500000，人民币汇率为 1。

```json
{
  "success": true,
  "message": "",
  "data": {
    "page": 1,
    "page_size": 20,
    "total": 1,
    "items": [
      {
        "client_request_id": "yh_123456",
        "request_id": "gateway_123456",
        "model_name": "example-model",
        "created_at": 1798128000,
        "upstream_paid_quota": 74,
        "channel_paid": "0.00014800"
      }
    ]
  }
}
```

| `data.items[]` 字段 | 含义 |
| --- | --- |
| `client_request_id` | 对应 `utoken_2` 使用记录的 `request_id`。历史记录未保存时为空串 |
| `request_id` | `utoken` 网关请求号，用于查通用日志 |
| `task_id` | 网关任务号，无任务号时省略 |
| `model_name`、`created_at` | 模型名称、消费时间（Unix 秒） |
| `upstream_paid_quota` | 原始渠道实收额度，整数或 `null` |
| `channel_paid` | 通用日志原消费行的渠道实收，按查询时的人民币汇率换算，8 位小数字符串或 `null` |

**对账规则**

- `data.total` 是匹配的消费行数。同号多笔逐条返回，按编号匹配，不依赖顺序。无匹配时 `items` 为空数组。
- `"0.00000000"` 表示实收为零。`null` 表示没有可用金额。异步任务完成后再查。
- 只返回原消费行，不重复列出差额结算行，不扣减整单退款。接口不回写 `utoken_2`。

## 错误响应

失败时返回 `{"success":false,"message":"invalid_token"}` 这类结构。

| HTTP | `message` | 处理方式 |
| --- | --- | --- |
| 400 | `invalid_query`、`invalid_client_request_id`、`invalid_pagination` | 检查参数名、请求号格式、时间范围和分页 |
| 401 | `invalid_token` | 检查密钥、令牌状态、有效期及账号状态 |
| 403 | `forbidden` | 检查调用方 IP 是否在令牌允许范围内 |
| 500 | `usage_cost_unavailable` | 检查数据库及额度、汇率配置 |

## 首次启用

主节点完成日志表迁移后，保持消费日志开启。各节点部署新版后，无需额外配置令牌白名单。生成时通过单个 `Idempotency-Key` 请求头传入有效的 `yh_…` 编号，即可按该编号查询。未保存编号的历史消费记录仍可按时间查询。
