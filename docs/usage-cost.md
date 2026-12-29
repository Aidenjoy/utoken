# 查询渠道实收

`GET /api/usage/cost` 仅查询当前渠道 Key 的消费日志，不限流。

启用时先由主节点完成日志表迁移。在各节点配置 `USAGE_COST_TOKEN_IDS=123` 并重启，123 替换为渠道令牌 ID，多个用英文逗号分隔。留空关闭。密钥只放在请求头。

```http
GET /api/usage/cost?client_request_id=yh_123456
Authorization: Bearer sk-...
```

- 创作站通过 `Idempotency-Key` 发送的 `yh_…` 对应 `client_request_id`。可重复传入，最多 100 个。省略时分页查询该 Key 的消费明细。
- 可传 `start_timestamp`、`end_timestamp`（Unix 秒，含两端）、`p`（从 1 起）、`page_size`（最多 100）。
- 返回 `data.items` 和 `data.total`。每行包含创作站请求号、网关请求号 `request_id`、模型、时间、原始额度 `upstream_paid_quota` 和实收 `channel_paid`（人民币元，8 位小数，如 `"0.00014800"`）。有任务号时另返 `task_id`。
- 直接读取通用日志原消费行，按当前人民币汇率换算。没有快照时金额为 `null`。异步任务完成后再查。相同编号的多笔消费逐条返回，不合并退款。历史记录缺少创作站请求号时不能按该号匹配。
