# 消费订单与任务

本地订单 ID 兼作持久任务号。用户和请求号联合唯一，相同参数（含报价）重放取回原单，同号异参拒绝。上游请求包含 yh-订单号 幂等头。视频服务与上游任务号的组合摘要唯一。

1. pending → frozen → queued 在一个事务内完成。仅 queued 可由本人取消。
2. 领取提交权后进入 submitting，提交事务先于网络请求。图片 POST /v1/images/generations 要求结果数量完整、链接各异且 HTTPS。视频 POST /v1/video/generations 返回任务 ID 后进入 accepted → generating，按原服务版本 GET /v1/video/generations/{id} 查询。
3. 可信成功进入 succeeded → settled。导演成功记录、订单及积分同事务提交。明确失败走 failed → refunding → refunded。中间状态可查订单日志。
4. 504、断连、部分成功和无效结果进入 unknown。到期转 review。详见 [异常处理](BILLING_RECOVERY.md)。

当前保存提示词和媒体链接，未归档媒体字节。上线前确认链接寿命、访问权限和内容保存期限。订单仅支持一次全额结算或释放。
