-- 渠道优惠数据迁移 v2 回滚（MySQL 方言；PostgreSQL 把反引号换双引号）。
--
-- 只撤销「迁移产生」的记录（legacy_type 非空，含 v1 旧标记 retro/trial
-- 与 v2 部分标记 retro_window/retro_amount/trial_window/trial_amount/
-- rebate_amount），迁移后手工新建的渠道优惠（legacy_type=''）不受影响。
-- 旧表数据从未被迁移修改，无需恢复。
--
-- 回滚顺序：
--   1) 先删指向迁移记录的调整链（修改/删除墓碑，含 v1 合并记录拆分时
--      追加的墓碑——v1 合并记录本身 legacy_type 非空，随第 3 步删除）；
--   2) 再删「迁移拆分」给手工合并记录（legacy_type=''）追加的删除墓碑，
--      恢复这些记录拆分前的生效值（按 reason 精确匹配，不误删手工删除）；
--   3) 最后删迁移记录。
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

-- 2) 删除迁移拆分给手工合并记录追加的墓碑（恢复其拆分前生效值）
DELETE FROM upstream_adjustment_records
WHERE target_type = 'channel_discount'
  AND reason = '迁移拆分：未优惠时间与金额互斥，原合并记录拆为两条';

-- 3) 删除迁移记录
DELETE FROM channel_discount_records WHERE legacy_type <> '';

-- 验证：
--   SELECT COUNT(*) FROM channel_discount_records WHERE legacy_type <> '';  -- 应为 0
--   SELECT COUNT(*) FROM upstream_adjustment_records
--   WHERE target_type = 'channel_discount'
--     AND reason = '迁移拆分：未优惠时间与金额互斥，原合并记录拆为两条';    -- 应为 0