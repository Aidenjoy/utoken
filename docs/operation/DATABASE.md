# 积分数据字典

main.InitResources 在原有 InitDB、CheckSetup 后单独调用 model.InitPoints。使用现有 GORM 连接，不修改连接参数和历史表，不回填历史用户。迁移失败记录错误并使积分调用返回 503，修复后重启重试。上线前在副本核对 DDL 和角色。

| 表 | 内容 | 约束 |
|---|---|---|
| point_account_info | user_id 为本地用户，balance 为已结算余额 | 每用户唯一 |
| point_batch_info | point_record_id 对应发放记录，remaining 为剩余，expires_at 为 Unix 秒，0 永久 | 一次发放一个批次，按用户和到期索引 |
| point_record | action 为 grant、debit、refund、expire，amount 为请求数量，delta 为实际变化，balance 为完成后余额 | user_id + request_key 唯一，debit_record_id 可空且唯一，限制一单一次退回 |
| point_flow | point_record_id、point_batch_id、delta | 逐批次明细，按记录与批次分别索引 |

- 数量为有符号 int64，余额范围 0 至 9223372036854775807。时间字段 create_time、update_time 由 GORM 映射为方言日期时间类型。create_by、update_by 保存本地操作人 ID 字符串或 system。deleted 默认由代码写 0，使用方言兼容的小整数，无删除接口。
- 主键 id 禁止自增。雪花纪元为 UTC 2024-01-01，41 位毫秒、10 位节点、12 位序号。单实例 POINT_NODE_ID 默认 0，多进程必须分配不同的 0 至 1023 节点号，保持时钟同步。回拨保护仅限进程内，重启撞主键时依靠数据库约束，失败需使用原键重试。
- 同一事务先尝试建账，再用 lockForUpdate 锁账户。SQLite 依靠首条写语句串行写入，MySQL/PostgreSQL 使用行锁。持锁后按秒处理到期，再判断幂等与分配批次。失败整体回滚，包括本次到期处理。空闲用户在下次成功访问时清算，直接查询表中余额可能包含尚未清算的过期部分。
- 对账按 user_id 核验账户余额 = 批次剩余之和 = 操作 delta 之和。每笔操作 delta = 对应明细 delta 之和，完全过期的退回为 0，无批次变动。单批次 remaining 等于该批次明细净额。发放原始数量从关联 grant 记录取得。流水保留，不物理删除。
- 回退应用时保留四表和审计数据。旧版本不会读写积分，无需回滚用户或创作表。

## 二期
独立 InitOperations 迁移 operation_config（单例 global，含开关、策略、历史 ID 上界）、activity_info（唯一编码）、activity_snapshot（活动和版本唯一）、activity_event_record（唯一事件键）、activity_progress_record（每活动每事件唯一）、activity_reward_record（每参与记录一个资格）、operation_risk_record、operation_audit_log（请求唯一）、operation_sweep_log。沿用雪花 ID 和五个审计字段。配置由 common JSON 包序列化至 TEXT，结构见 model/activity.go。业务状态变化与快照、审计或对应奖励事务同步。原有积分四表和用户归属不变。

activity_info 的 proposal 保存待批变更。审批校验 Revision 并保留最新启停决定。operation_config 的 Opened 记录分类最近开启时刻，防止延迟采集把停用期事件当成新资格。历史用户边界只初始化一次。登录事实保存当时角色与上次登录时间。按配置可启用过期扫描，按访问清算继续保留。回退前先关闭活动，核对未结资格和流水，停止新版工作进程，保留全部表与备份，避免删表导致审计或历史边界丢失。
