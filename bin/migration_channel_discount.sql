-- 渠道优惠数据迁移（手工执行版，MySQL 方言；PostgreSQL 把反引号换双引号、
-- CONCAT 换 ||，SQLite 反引号可用、CONCAT 换 ||）。
--
-- 首选路径是程序启动时的自动迁移（model/channel_discount_migrate.go，
-- 随 migrateDB 执行、幂等）：它会叠加旧调整链生效值并跳过删除墓碑。
-- 本脚本只覆盖「无调整链」的手工补录与渠道级测试计划的直接映射；
-- 带调整链/墓碑的补录记录（NOT EXISTS 守卫排除）必须走自动迁移，
-- 不要用本脚本手工改写，否则会丢失链上最新生效值。
--
-- 映射规则（与自动迁移一致）：
--   1. 手工补录 upstream_graduation_records（trigger='retro' 且渠道级
--      model_name=''）：窗口 [effective_at, credit_end_at] → 未优惠时间，
--      credit_quota → 优惠金额；effective_at 缺失回退 created_at；
--      脏区间（end<start）只保留金额；金额负数归零；窗口金额皆空跳过。
--   2. 测试计划 upstream_trial_plans（渠道级 model_name=''）：
--      quota_limit → 优惠金额（旧已用额度 quota_used 不结转）；
--      end_condition='expire' 且 expire_at>0 取 [created_at, expire_at]，
--      否则已转正取 [created_at, graduated_at]，再否则无窗口；
--      脏区间只保留金额；操作人记「系统迁移」。
--   3. 按模型记录、非 retro 转正事件、返利：不映射，原表档案留存。
--
-- 幂等守卫：legacy_type+legacy_id 已存在即跳过。只写新表，
-- 不触碰渠道计数器、不触发重算（重算由管理端显式发起）。
-- 旧表（upstream_trial_plans / upstream_graduation_records /
-- upstream_adjustment_records）数据一律保留，不物理删除。

-- 1) 渠道级手工补录（无调整链）
INSERT INTO channel_discount_records
    (channel_id, start_at, end_at, amount_quota, note,
     legacy_type, legacy_id, operator_id, operator_name, created_at)
SELECT
    g.channel_id,
    CASE WHEN g.credit_end_at < (CASE WHEN g.effective_at > 0 THEN g.effective_at ELSE g.created_at END)
         THEN 0
         ELSE (CASE WHEN g.effective_at > 0 THEN g.effective_at ELSE g.created_at END)
    END,
    CASE WHEN g.credit_end_at < (CASE WHEN g.effective_at > 0 THEN g.effective_at ELSE g.created_at END)
         THEN 0
         ELSE g.credit_end_at
    END,
    CASE WHEN g.credit_quota < 0 THEN 0 ELSE g.credit_quota END,
    CONCAT('迁移自手工补录记录 #', g.id),
    'retro', g.id, g.operator_id, g.operator_name, g.created_at
FROM upstream_graduation_records g
WHERE g.`trigger` = 'retro'
  AND g.model_name = ''
  AND NOT EXISTS (
      SELECT 1 FROM upstream_adjustment_records a
      WHERE a.target_type = 'graduation' AND a.target_id = g.id
  )
  AND NOT EXISTS (
      SELECT 1 FROM channel_discount_records r
      WHERE r.legacy_type = 'retro' AND r.legacy_id = g.id
  )
  AND (
      (CASE WHEN g.credit_quota < 0 THEN 0 ELSE g.credit_quota END) > 0
      OR (
          (CASE WHEN g.effective_at > 0 THEN g.effective_at ELSE g.created_at END) > 0
          AND g.credit_end_at >= (CASE WHEN g.effective_at > 0 THEN g.effective_at ELSE g.created_at END)
      )
  );

-- 2) 渠道级测试计划
INSERT INTO channel_discount_records
    (channel_id, start_at, end_at, amount_quota, note,
     legacy_type, legacy_id, operator_id, operator_name, created_at)
SELECT
    p.channel_id,
    CASE WHEN (CASE WHEN p.end_condition = 'expire' AND p.expire_at > 0 THEN p.expire_at
                    WHEN p.graduated_at > 0 THEN p.graduated_at
                    ELSE 0 END) > 0
              AND (CASE WHEN p.end_condition = 'expire' AND p.expire_at > 0 THEN p.expire_at
                        WHEN p.graduated_at > 0 THEN p.graduated_at
                        ELSE 0 END) < p.created_at
         THEN 0
         ELSE p.created_at
    END,
    CASE WHEN (CASE WHEN p.end_condition = 'expire' AND p.expire_at > 0 THEN p.expire_at
                    WHEN p.graduated_at > 0 THEN p.graduated_at
                    ELSE 0 END) > 0
              AND (CASE WHEN p.end_condition = 'expire' AND p.expire_at > 0 THEN p.expire_at
                        WHEN p.graduated_at > 0 THEN p.graduated_at
                        ELSE 0 END) < p.created_at
         THEN 0
         ELSE (CASE WHEN p.end_condition = 'expire' AND p.expire_at > 0 THEN p.expire_at
                    WHEN p.graduated_at > 0 THEN p.graduated_at
                    ELSE 0 END)
    END,
    CASE WHEN p.quota_limit < 0 THEN 0 ELSE p.quota_limit END,
    CONCAT('迁移自测试计划 #', p.id, '（额度上限→优惠金额，旧已用额度不结转）'),
    'trial', p.id, 0, '系统迁移', p.created_at
FROM upstream_trial_plans p
WHERE p.model_name = ''
  AND NOT EXISTS (
      SELECT 1 FROM channel_discount_records r
      WHERE r.legacy_type = 'trial' AND r.legacy_id = p.id
  )
  AND (
      (CASE WHEN p.quota_limit < 0 THEN 0 ELSE p.quota_limit END) > 0
      OR p.created_at > 0
  );

-- 验证（示例：渠道 #46 的手工补录应映射出 1 条 retro 记录）：
--   SELECT * FROM channel_discount_records WHERE channel_id = 46 AND legacy_type <> '';
--   SELECT * FROM upstream_graduation_records WHERE channel_id = 46 AND `trigger` = 'retro';