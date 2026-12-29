# 渠道实收查询

`GET /api/usage/cost` 供服务端对账。使用创作站调用网关的渠道 API Key，密钥仅放在 `Authorization: Bearer sk-…` 请求头中。

## 启用

1. 先由主节点完成日志库迁移。关系库为 `logs` 新增可空的 `client_request_id` 和非唯一联合索引 `(token_id, client_request_id)`。大表建议在低峰期建索引。独立 ClickHouse 日志库补同名列。
2. 在所有网关节点配置 `USAGE_COST_TOKEN_IDS=123,456`，将示例数字替换为获授权的渠道令牌 ID，重启生效。留空关闭。保持消费日志开启。
3. 使用有效、未禁用、符合 IP 限制的令牌。余额耗尽仍可只读查询。授权范围为该令牌本身的全部消费记录，包括没有创作站请求号的历史消费。

## 查询

创作站受管请求已通过 `Idempotency-Key` 发送 `yh_…`。启用后用这个编号匹配使用日志的 `request_id`。不传筛选条件时按原消费时间倒序分页。

```sh
curl -G "$UTOKEN_BASE_URL/api/usage/cost" \
  -H "Authorization: Bearer $UTOKEN_API_KEY" \
  --data-urlencode "client_request_id=yh_123456"
```

| 参数 | 说明 |
| --- | --- |
| `client_request_id` | 可重复传入，最多 100 个，如 `?client_request_id=yh_123&client_request_id=yh_456` |
| `start_timestamp`、`end_timestamp` | 原消费时间，Unix 秒，包含两端。省略或 0 表示该端不限 |
| `p`、`page_size` | 页码从 1 起，每页最多 100 条。默认 20 条，批量查询默认至少覆盖提交的编号数量 |

## 返回

示例假设每单位额度为 500000，人民币汇率为 1。

```json
{
  "success": true,
  "message": "",
  "data": {
    "page": 1,
    "page_size": 20,
    "total": 1,
    "items": [{
      "client_request_id": "yh_123456",
      "request_id": "gateway-123",
      "model_name": "example-model",
      "created_at": 1798128000,
      "status": "settled",
      "upstream_paid_quota": 74,
      "channel_paid": "0.00014800",
      "refund_channel_paid": null,
      "net_channel_paid": "0.00014800"
    }]
  }
}
```

- `client_request_id` 对应创作站使用记录。未记录时为空串。响应的 `request_id` 是网关请求号，`task_id` 存在时是网关任务号。按编号匹配，不能依赖返回顺序。未查到的编号不返回占位行。
- `channel_paid` 取通用日志原消费行的渠道实收，`upstream_paid_quota` 为原额度。人民币金额按查询时的 `upstream_paid_quota × USDExchangeRate ÷ QuotaPerUnit` 换算，保留 8 位。零值有效，`null` 表示没有可信金额。
- 差额结算不单列。整单退款按原网关请求号和任务号匹配，即使退款在筛选时间外也会计入。`refund_channel_paid` 已带符号，`net_channel_paid` 为净额。退款缺少任一快照时净额为空。

| 状态 | 对账处理 |
| --- | --- |
| `settled` | 可用原消费实收 |
| `pending` | 任务尚未确认结算，稍后重查 |
| `missing` | 快照或任务依据不足。刚结束的异步任务可稍后复查，仍为空时保留待核对 |
| `refunded` | 已有整单退款日志，以非空净额核对，勿重复冲销 |
| `conflict` | 同一请求号对应多笔消费或冲销不匹配，金额留空，需人工核对 |

HTTP 400 表示参数有误，401 表示凭据无效，403 表示未授权或 IP 受限，500 表示查询失败。接口不修改原始账目，也不会自动回写创作站。
