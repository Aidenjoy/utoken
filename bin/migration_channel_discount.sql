-- 渠道优惠数据迁移 v2（手工执行版，MySQL 方言；PostgreSQL 把反引号换双引号、
-- CONCAT 换 ||、JSON 函数换 ::json ->> 取值，SQLite 反引号可用、CONCAT 换 ||、
-- JSON_VALID/JSON_EXTRACT 换 json_valid/json_extract）。
--
-- 首选路径是程序启动时的自动迁移（model/channel_discount_migrate.go，
-- 随 migrateDB 执行、幂等）：它会叠加旧调整链生效值、跳过删除墓碑、
-- 把 v1「窗口+金额」合并记录追加墓碑后拆成两条互斥记录，并把无法映射的
-- 脏数据写入迁移日志。本脚本只覆盖「无调整链」的干净旧记录直接映射：
--   * 带调整链/墓碑的补录、v1 合并记录拆分、返利带修改链的记录，
--     必须走自动迁移，不要用本脚本手工改写，否则会丢失链上最新生效值。
--   * 本脚本无法写迁移日志；脏区间/负额度等跳过规则与自动迁移一致，
--     但跳过原因只在自动迁移中留痕。
--
-- 映射规则（与自动迁移一致，一条旧记录拆成多条互斥的新记录）：
--   1. 手工补录 upstream_graduation_records（trigger='retro' 且渠道级
--      model_name=''）：窗口 [effective_at, credit_end_at] → 一条未优惠
--      时间记录（retro_window）；effective_at 缺失回退 created_at；
--      脏区间（end<start 或 start<=0）窗口不映射。credit_quota → 一条
--      金额记录（retro_amount），带符号保留（负数=对方作废/扣回），
--      为 0 不映射。
--   2. 测试计划 upstream_trial_plans（渠道级 model_name=''）：
--      有效期 → 一条未优惠时间记录（trial_window）：end_condition='expire'
--      且 expire_at>0 取 [created_at, expire_at]，否则已转正取
--      [created_at, graduated_at]，再否则无窗口；脏区间窗口不映射。
--      quota_limit>0 → 一条金额记录（trial_amount）；负额度不映射；
--      旧已用额度 quota_used 不结转；操作人记「系统迁移」。
--   3. 上游优惠返利 upstream_adjustment_records（target_type='rebate' 且
--      target_id=0 的原始行，无修改链）：new_value 里 amount_quota ≠ 0
--      且未删除 → 一条金额记录（rebate_amount，带符号保留）；
--      备注取原始 reason，缺失回退「迁移自上游优惠返利 #id」。
--      返利的旧窗口不参与新口径。
--   4. 按模型记录、非 retro 转正事件、删除墓碑：不映射，原表档案留存。
--
-- 口径反转提醒：旧「未优惠窗口」内上游 0 成本；新口径窗口内按官方价
-- 100% 计渠道应收，金额累加为余额（最低 0）按日志顺序抵扣实收。
-- 历史日志只在管理端显式「重算」后修正。
--
-- 幂等守卫：legacy_type+legacy_id 已存在即跳过（含 v1 旧标记 retro/trial
-- 与 v2 部分标记 *_window/*_amount/rebate_amount；v1 合并记录存在时
-- 跳过直接映射，交给自动迁移拆分）。只写新表，不触碰渠道计数器、
-- 不触发重算。旧表（upstream_trial_plans / upstream_graduation_records /
-- upstream_adjustment_records）数据一律保留，不物理删除。

-- 1a) 渠道级手工补录 → 未优惠时间（无调整链、窗口干净）
INSERT INTO channel_discount_records
    (channel_id, start_at, end_at, amount_quota, note,
     legacy_type, legacy_id, operator_id, operator_name, created_at)
SELECT
    g.channel_id,
    CASE WHEN g.effective_at > 0 THEN g.effective_at ELSE g.created_at END,
    g.credit_end_at,
    0,
    CONCAT('迁移自手工补录记录 #', g.id, '（未优惠时间）'),
    'retro_window', g.id, g.operator_id, g.operator_name, g.created_at
FROM upstream_graduation_records g
WHERE g.`trigger` = 'retro'
  AND g.model_name = ''
  AND NOT EXISTS (
      SELECT 1 FROM upstream_adjustment_records a
      WHERE a.target_type = 'graduation' AND a.target_id = g.id
  )
  AND NOT EXISTS (
      SELECT 1 FROM channel_discount_records r
      WHERE r.legacy_type IN ('retro', 'retro_window', 'retro_amount')
        AND r.legacy_id = g.id
  )
  AND (CASE WHEN g.effective_at > 0 THEN g.effective_at ELSE g.created_at END) > 0
  AND g.credit_end_at >= (CASE WHEN g.effective_at > 0 THEN g.effective_at ELSE g.created_at END);

-- 1b) 渠道级手工补录 → 金额（带符号保留，0 不映射）
INSERT INTO channel_discount_records
    (channel_id, start_at, end_at, amount_quota, note,
     legacy_type, legacy_id, operator_id, operator_name, created_at)
SELECT
    g.channel_id, 0, 0, g.credit_quota,
    CONCAT('迁移自手工补录记录 #', g.id, '（优惠金额）'),
    'retro_amount', g.id, g.operator_id, g.operator_name, g.created_at
FROM upstream_graduation_records g
WHERE g.`trigger` = 'retro'
  AND g.model_name = ''
  AND g.credit_quota <> 0
  AND NOT EXISTS (
      SELECT 1 FROM upstream_adjustment_records a
      WHERE a.target_type = 'graduation' AND a.target_id = g.id
  )
  AND NOT EXISTS (
      SELECT 1 FROM channel_discount_records r
      WHERE r.legacy_type IN ('retro', 'retro_window', 'retro_amount')
        AND r.legacy_id = g.id
  );

-- 2a) 渠道级测试计划 → 未优惠时间（有效期，窗口干净）
INSERT INTO channel_discount_records
    (channel_id, start_at, end_at, amount_quota, note,
     legacy_type, legacy_id, operator_id, operator_name, created_at)
SELECT
    p.channel_id,
    p.created_at,
    CASE WHEN p.end_condition = 'expire' AND p.expire_at > 0 THEN p.expire_at
         WHEN p.graduated_at > 0 THEN p.graduated_at
         ELSE 0 END,
    0,
    CONCAT('迁移自测试计划 #', p.id, '（有效期→未优惠时间）'),
    'trial_window', p.id, 0, '系统迁移', p.created_at
FROM upstream_trial_plans p
WHERE p.model_name = ''
  AND NOT EXISTS (
      SELECT 1 FROM channel_discount_records r
      WHERE r.legacy_type IN ('trial', 'trial_window', 'trial_amount')
        AND r.legacy_id = p.id
  )
  AND p.created_at > 0
  AND (CASE WHEN p.end_condition = 'expire' AND p.expire_at > 0 THEN p.expire_at
            WHEN p.graduated_at > 0 THEN p.graduated_at
            ELSE 0 END) >= p.created_at;

-- 2b) 渠道级测试计划 → 金额（额度上限，负额度不映射，旧已用额度不结转）
INSERT INTO channel_discount_records
    (channel_id, start_at, end_at, amount_quota, note,
     legacy_type, legacy_id, operator_id, operator_name, created_at)
SELECT
    p.channel_id, 0, 0, p.quota_limit,
    CONCAT('迁移自测试计划 #', p.id, '（额度上限→优惠金额，旧已用额度不结转）'),
    'trial_amount', p.id, 0, '系统迁移', p.created_at
FROM upstream_trial_plans p
WHERE p.model_name = ''
  AND p.quota_limit > 0
  AND NOT EXISTS (
      SELECT 1 FROM channel_discount_records r
      WHERE r.legacy_type IN ('trial', 'trial_window', 'trial_amount')
        AND r.legacy_id = p.id
  );

-- 3) 上游优惠返利（无修改链的原始行）→ 金额（带符号保留）
INSERT INTO channel_discount_records
    (channel_id, start_at, end_at, amount_quota, note,
     legacy_type, legacy_id, operator_id, operator_name, created_at)
SELECT
    o.channel_id, 0, 0,
    CAST(JSON_UNQUOTE(JSON_EXTRACT(o.new_value, '$.amount_quota')) AS SIGNED),
    CASE WHEN o.reason <> '' THEN o.reason
         ELSE CONCAT('迁移自上游优惠返利 #', o.id) END,
    'rebate_amount', o.id, o.operator_id, o.operator_name, o.created_at
FROM upstream_adjustment_records o
WHERE o.target_type = 'rebate'
  AND o.target_id = 0
  AND NOT EXISTS (
      SELECT 1 FROM upstream_adjustment_records c
      WHERE c.target_type = 'rebate' AND c.target_id = o.id
  )
  AND NOT EXISTS (
      SELECT 1 FROM channel_discount_records r
      WHERE r.legacy_type = 'rebate_amount' AND r.legacy_id = o.id
  )
  AND JSON_VALID(o.new_value)
  AND COALESCE(JSON_UNQUOTE(JSON_EXTRACT(o.new_value, '$.deleted')), 'false') <> 'true'
  AND CAST(JSON_UNQUOTE(JSON_EXTRACT(o.new_value, '$.amount_quota')) AS SIGNED) <> 0;

-- 验证（示例：渠道 #46 的手工补录应拆出 retro_window + retro_amount 两条，
-- 窗口与 ¥200 金额都生效）：
--   SELECT * FROM channel_discount_records WHERE channel_id = 46 AND legacy_type <> '';
--   SELECT * FROM upstream_graduation_records WHERE channel_id = 46 AND `trigger` = 'retro';
--   SELECT legacy_type, COUNT(*) FROM channel_discount_records
--   WHERE legacy_type <> '' GROUP BY legacy_type;