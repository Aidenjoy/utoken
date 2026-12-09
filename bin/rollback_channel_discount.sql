-- 渠道优惠数据迁移回滚（MySQL 方言；PostgreSQL 把反引号换双引号）。
--
-- 只撤销「迁移产生」的记录（legacy_type 非空），迁移后手工新建的
-- 渠道优惠（legacy_type=''）不受影响。旧表数据从未被迁移修改，
-- 无需恢复。回滚顺序：先删指向迁移记录的调整链，再删迁移记录。
--
-- 注意：渠道计数器（channel_receivable_total / channel_credit_used_total）
-- 不在本脚本重置——它们由管理端显式「重算」从渠道第一条日志重建；
-- 回滚后如需对齐口径，请在管理端对受影响渠道发起重算。

-- 1) 删除指向迁移记录的调整链（修改/删除墓碑）
DELETE FROM upstream_adjustment_records
WHERE target_type = 'channel_discount'
  AND target_id IN (
      SELECT id FROM channel_discount_records WHERE legacy_type <> ''
  );

-- 2) 删除迁移记录
DELETE FROM channel_discount_records WHERE legacy_type <> '';

-- 验证：
--   SELECT COUNT(*) FROM channel_discount_records WHERE legacy_type <> '';  -- 应为 0