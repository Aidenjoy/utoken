# 会员积分数据库迁移与回滚

本说明对应本次源码。旧版《迁移与回滚》中的按原目标档锁价升档和全程冻结等规则只供追溯历史。后端按免费、会员订购、通用充值和人工发放四类汇总与消费，共用原积分账本。实际验证过的数据库和用例以 [验收报告](ACCEPTANCE_REPORT.md) 为准。

## 迁移顺序

1. 确认分支和制品、数据库身份、用户归属、素材模式、配置修订号、待处理订单和任务。暂停旧程序写入，保留一份一致时点的完整备份以及对应密钥、对象清单、素材目录和应用版本。单独备份积分四表无法恢复支付和任务幂等关系。
2. 在独立副本先恢复和核对备份，禁用真实外联，替换敏感配置和凭据。核对用户 ID、期次、每笔订单已收款及发放凭证、账户余额与冻结额、原单价和原到期时刻。保留当前审计记录和待处理业务列表。
3. 核实 [数据库选择](../../model/main.go) 和 [素材库身份](../../model/source_asset_migration.go)。`YH_ASSET_MODE` 默认 `shared`，独立模式 `isolated` 要求 `YH_ISOLATED_DB_NAME` 与实际库名或 SQLite 绝对文件路径一致。此次不转换素材布局，不需要执行独立素材库的清空或重建命令。
4. 在受控环境用单个实例执行 [完整启动](../../main.go)。依次检查 `InitDB`、`MigrateCreativeTables`、`CheckSetup`、`InitPoints`、`InitCanvasMembership`。连接检查本身不会完成迁移。完整启动还涉及渠道同步、运营、计费及恢复任务，需区分建表补列和正常业务进度变化。
5. 保存新增表、列、索引及回填记录，重复初始化相同数据库。除到期、支付恢复等真实业务变化外，不应重复建表、重发积分、覆盖已锁价格或改动旧流水。通过核对再按 [部署顺序](DEPLOYMENT.md) 切换。

| 数据库 | 预检和恢复要求 |
| --- | --- |
| SQLite | `SQL_DSN` 为空或以 `local` 开头时，`SQLITE_PATH` 必须指向现存可访问的文件。使用 SQLite 一致性备份，不能在 WAL 活跃时只复制主文件。预留独占 DDL 和写锁窗口。 |
| MySQL 5.7.8+ | 使用一致性快照和事务表，备份时避免并发 DDL。核对连接、时区、`parseTime`、数据库和实际文本列字符集，推荐 utf8mb4。启动会检查部分中文关键列，不能依靠修改连接字符集转换已有表。 |
| PostgreSQL 9.6+ | `SQL_DSN` 以 `postgres://` 或 `postgresql://` 开头。核对恢复目标、schema、搜索路径和建表、补列、建索引权限。在目标副本复查锁等待与唯一约束。 |

[prepareTables](../../model/schema.go) 会创建缺表并补安全缺列，保留已有列定义。缺主键、唯一键列或有数据的旧表缺少无安全默认值的必填列时会报错。整次结构准备和数据回填没有统一事务。中途失败应保留现场、确认实际完成项，修正原因后重试。避免在有写入的库上删除表、清空订单、强行填零或全表重建索引。

## 受影响的表和兼容规则

| 代码与表 | 核验要点 |
| --- | --- |
| [原账本](../../model/point.go) `point_account_info` | 检查 `canvas_order`、`canvas_login_day`、`canvas_gifts`。保留原三项或四项顺序。仅在同一用户的原发放记录与成功调账审计匹配时共享 `manual` 或空来源批次，未核实的入账、`topup` 和活动积分不纳入。无需重发。 |
| `point_batch_info` | 原 `price_cents`、`price_points`、`price_ratio`、`canvas_models` 和到期时间保留。核查新增 `unit_price`、`status`。新批次锁到八位元单价，状态包括 `available`、`used`、`expired`、`cleared`。不把历史空状态、零价和已用完混为一类。 |
| `point_record`、`point_flow` | 复核任务类型、ID、模型、项目、明细和 `async`。流水新增 `due`、`paid`、`batch_balance`、`category_balance`，保留 `expired_return`。未采集的历史字段不伪造。失败退回、到期和升档清零保留原批次关系。 |
| [协议请求](../../model/compat_request.go) `compat_request_record` | `canvas_terms` 保存版本化受理和结算信息。新任务按原扣减凭证结算，兼容旧冻结。历史无快照的任务不补造价格或二次扣款。保留请求哈希、凭据版本、状态及上游任务号。 |
| [变更配置](../../model/canvas_config.go) `canvas_config`、`operation_audit_log` | 赠送和客服、商品、定价、角色菜单及字典按 scope 和 revision 追加版本。审计保留操作人、前后快照和请求键。会员三周期按内部档位合并，充值卡改名按旧名称移除和新名称新增记录。 |
| [用户与邮箱](../../model/canvas_email.go) `canvas_email_record`、[角色关系](../../model/canvas_access.go) `canvas_role_rel` | 核对邮箱唯一、用户角色关联唯一。邮箱保存绑定和短时凭证摘要，历史邮箱先核实重复或错误归属。角色绑定仍受本站账号基础角色约束。保留原 `users`、登录和桌面授权数据。 |
| [订单](../../model/canvas_shop_order.go) `canvas_order_record`、`canvas_order_flow` | 核对 `quote_snapshot`、`payment_provider`、`payment_code`、`paid_at`、`membership_end`、`next_grant_at`、`is_auto_renew`、`locked_prices`、`upgrade_from_id`、`replaced_by_id`、`upgrade_settlement`。新增 `product_name`、`cycle`、`actor_name`、`contract_order_id`、`renewal_from_id`、`is_ended`。每笔超市购买从原订单、履约凭证和批次联查，消费与到期不增加购买行。 |
| [支付凭据](../../model/compat_wallet.go) `epay_trade_record` | 画布和旧钱包共同校验商户流水。保留 `point_topup_record`、`point_topup_receipt_record`、加密站点设置及原订单引用。 |
| [会员历史](../../model/canvas_member_changes.go) `canvas_member_change_log` | 只追加开通、升档、续费、取消、期次和到期事件。保留业务时间、触发人、前后权益、实付金额和适用时的未消耗金额。零元支付与无支付事件分开。 |
| [使用日志](../../model/canvas_settlement.go) `canvas_usage_log` | 按 `request_id`、`kind` 去重。一次成功只追加消耗行，整单失败另有退回行。核对 `snapshot` 中计量、分批明细、渠道成本与利润。 |
| [上传预留](../../model/canvas_storage.go) `canvas_storage_record` | 保存所属用户、实际字节和对象地址摘要。素材登记后在同一事务移交用量，复用原件按地址去重。保留原 `source_assets` 及共享布局下的导演素材，上传中断保守保留未核实的预留。 |

### 回填与业务日期

- [旧商品目录](../../model/canvas_shop.go) 按原商品编号和周期读取。同名充值卡保留各自编号、价格和积分。旧会员档位如曾按周期单独下架，原来下架的周期仍不可买。包年至尊在当前目录按一次性购买展示，历史配置和原订单快照不改。首次发布新版本前，逐个核对同周期重名商品、整档三周期上下架状态和包年至尊的续费字段。重名须更名，三个周期须统一上下架，包年至尊不可填续费价。旧配置的空模型名单可保留，新档位及已有非空名单的档位必须填写可用模型。保存后核对逐卡改名的移除与新增日志，确认旧修订内容未被覆盖。
- [单价回填](../../model/canvas_config.go) 只扫描画布来源的空单价。注册礼、每日登录和已核实的人工发放按到账时已经生效的最近定价版本恢复，尚无配置时使用初始免费价 0.032 元。同一时刻通过 ID 排序。付费批次按原始分数或成交分价和积分数还原。已有单价不覆盖，流水和审计时间不改。出现 `legacy canvas unit price unavailable` 时记录批次号并停查对应产品，不能用新目录顶替缺失价格。
- [订单回填](../../model/canvas_member_changes.go) 从原报价恢复缺失周期的商品名和周期，不改历史报价、权益、发放时刻或补造历史变更。旧包年 365 天和包季 92 天沿用原合同。新合同每期 31 天，年、季、月分别为 372、93、31 天。后续升档沿用原订阅和本期截止日，低档取本轮锁价，高档取本次确认的现价。
- 每次升档按本期所有会员批次计算净消耗，包括原批已清零后按原价和原期限新建的退回批次。实收补差款分配到含本期在内的剩余期，最后一期吸收八位尾差。原单保留 `fulfilled`，以 `replaced_by_id` 排除失效订单。若已有旧冻结待结算，应先处理冻结再履约，避免把未完成冻结当作已消耗。
- 按 [订单验签](../../model/canvas_shop_payment.go) 检查收款和履约两个事务。易支付没有可信付款时刻时保留 `paid_at=0`，使用首次持久化的验签成功流程时刻计算普通购买权益。重启补偿不得把回查时刻当作新付款。

### 唯一约束和只读核对

新建表按模型创建索引，既有表补列不会自动修复所有历史索引。程序单独补 `idx_canvas_order_record_next_grant_at`。核查账户用户、批次发放凭证、原扣款凭证、请求哈希、订单发分凭证、商户单号和审计请求号的唯一性。还需复核以下组合唯一约束。

- `point_record`、`canvas_order_record` 的 `(user_id, request_key)`。
- `canvas_config` 的 `(scope, revision)`，`canvas_usage_log` 的 `(request_id, kind)`。
- `canvas_order_record` 和 `epay_trade_record` 的 `(merchant, provider_trade_no)`。
- `canvas_member_change_log` 的订单、事件和事件时间组合。

以下查询用于获准的隔离恢复库。在一致性快照内比较迁移前后结果。前两项预期没有差异，第三、四项用于统计待核记录。整账余额包括旧钱包和尚未结转的批次，画布面板另按有效来源和期限过滤。

```sql
SELECT a.user_id, a.balance, a.frozen, COALESCE(b.total, 0) AS batch_total
FROM point_account_info a
LEFT JOIN (
  SELECT user_id, SUM(remaining) AS total
  FROM point_batch_info WHERE deleted = 0 GROUP BY user_id
) b ON b.user_id = a.user_id
WHERE a.deleted = 0 AND
  (a.balance < 0 OR a.frozen < 0 OR a.balance <> COALESCE(b.total, 0));

SELECT r.id, r.user_id, r.delta, COALESCE(SUM(f.delta), 0) AS flow_delta
FROM point_record r
LEFT JOIN point_flow f ON f.point_record_id = r.id AND f.deleted = 0
WHERE r.deleted = 0
GROUP BY r.id, r.user_id, r.delta
HAVING r.delta <> COALESCE(SUM(f.delta), 0);

SELECT source, COUNT(*) AS missing_prices
FROM point_batch_info
WHERE deleted = 0 AND source IN ('register','login','member','recharge')
  AND (unit_price IS NULL OR unit_price = '')
GROUP BY source;

SELECT status, COUNT(*) AS orders_to_check
FROM canvas_order_record
WHERE deleted = 0 AND status IN ('pending','paid','review','renewing')
GROUP BY status;
```

另按 `compat_request_record.state` 核对待完成请求和原扣款凭证，按 `canvas_storage_record` 中未移交且摘要为空的记录核对未完成上传。核对结果出现异常时保存只读证据。不得直接更新余额、重写单价、删除日志或把待核订单改成已支付。

## 回滚决策

1. **仅结构变化且无业务增量**。确认所有实例已经停止写入、无新增外部交易或任务，先在副本验证上一版本兼容新增列和回填结果。兼容时可保留新增结构并回退成套制品。不兼容时恢复一致性备份、原密钥和对应素材，再复核数据与授权。
2. **已经产生订单、赠送、扣退、续费、邮件绑定或上传**。立即限制新增业务，保留原渠道验签、受理凭证、配置、快照及未决任务。禁止直接让旧程序接管写入或覆盖为旧备份。优先修复当前版本并重跑幂等恢复。确需恢复时，在隔离环境合并并逐笔核对备份后的交易、任务、账户、素材和审计增量，完成双向对账后再切换。
3. **状态不确定**。以订单号、渠道交易号、用户、请求 ID 和批次关联取证。隔离异常范围，保留 `review` 和 `unknown` 记录，不根据前端返回、超时或临时余额推断收款与上游结果。未能核对清楚前维持停写。
