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

## 四期增量迁移

启动 InitPoints 成功后 StartBilling 执行 InitBilling。即使积分消费关闭也会建表。默认策略仅开放原轨，不自动创建服务、价格和活动。迁移前备份并在副本检查建表和索引权限。

|新表|约束和用途|
|---|---|
|model_billing_config|scope 唯一，platform 行保存策略版本并串行化预留|
|platform_service_snapshot|code + revision 唯一，密文与历史服务配置只追加|
|model_price_snapshot|code + revision 唯一，规格、版本、成本和生效秒|
|consume_order_info|user_id + request_key 唯一，任务引用唯一，价格、凭证引用、冻结和终态流水、结果及租约|
|consume_order_log|按 consume_order_id 索引，状态变迁与审计时间|

复用原账本、活动审计和导演结果表，不重写历史用户、原站余额或旧订单。关闭积分开关后仍须完成在途结算，回退时保留表、索引与密钥。生产库未执行迁移。

## 五期新增五张表

沿用雪花主键和 PointAudit。InitOperations 创建 invitation_rel（好友 user_id 唯一）、voucher_info（digest 唯一）、redemption_record（用户与请求键唯一）、benefit_task（活动与用户唯一）。InitBilling 增加 image_input_snapshot（消费订单唯一，二进制输入终态置空）。原 JSON 规则增加邀请、兑换、目标筛选字段，计费策略新增 Workbench，默认关闭。无历史用户重编号，无原站表迁移。上线前用副本复核，回退先停新增，再处理待发、待核账和已冻结订单，保留表及凭证。

## 第六阶段增量结构

新增 14 张运营表。共用 PointAudit 的 bigint 雪花 ID、create_time、update_time、create_by、update_by、deleted。字段与索引由 GORM 负责跨库生成。布尔列采用 is_ 前缀并使用方言映射，配置和不可变条款用 TEXT，金额单位分，积分、金额与业务时间戳为整数。不会根据邮箱回写历史绑定或迁移用户 ID。

| 表 | 关键约束与归属 |
| --- | --- |
| account_policy_config | scope 唯一，开关与 Revision |
| account_credential_info | user_id、login_name、email 分别唯一，密码哈希与协议版本 |
| account_code_record | target 唯一，验证码摘要、有效秒和剩余尝试 |
| account_session_info | digest 唯一，按用户管理设备、有效期和撤销 |
| account_security_log | 登录与安全事件，来源和主体只存摘要 |
| commerce_config | scope 唯一，商业化策略、版本和跨进程锁 |
| product_info | code 唯一，当前状态、版本和规则 |
| product_snapshot | product_id 与 revision 唯一，每次编辑或启停追加 |
| payment_order_info | user_id 与 request_key 唯一，记录商品快照、支付和补偿状态 |
| payment_order_log | 订单及退款状态变更同事务追加，关联 payment_order_id |
| payment_notice_record | event 唯一，非空 reference 唯一，重复成功交易不能跨订单使用 |
| payment_refund_record | payment_order_id 唯一，申请、金额、冻结数量、部分退款标记和处理状态 |
| user_membership_info | payment_order_id 唯一，按 user_id、ends_at 及 next_grant 检索 |
| membership_grant_record | user_membership_id 与 due 唯一，关联订单和积分操作记录 |

原有 point_batch_info 增加 source、scope、payment_order_id 及订单索引，空值按历史通用批次处理。model_price_snapshot 增加 is_member_only，consume_order_info 增加 member 文本快照，历史空值不限制免费用户。活动的 PointScope、MemberOnly 和 Threshold 存在配置快照内。管理审计继续使用 operation_audit_log，资产只走原有 point_account_info、point_record、point_batch_info 和 point_flow。

测试仅在全新 SQLite 与回环 MySQL 8 实例执行。PostgreSQL、MySQL 5.7 和正式数据量迁移耗时未实测。上线前备份主库、在隔离副本检查 DDL、唯一约束与耗时，核对雪花节点唯一。回退时先关销售、处理在途交易与权益、保留账户认证和全部新增记录，禁止通过删表或改用户 ID 回退。
