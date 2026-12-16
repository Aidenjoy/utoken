# 表归属与迁移顺序

按 model 下显式 TableName、GORM 默认命名和 many2many 关系整理。只列当前业务模型，不声称已探查任意存量库。写入列为责任边界，同包内权限尚未由数据库强制实施。跨域读取先走服务契约，报表与证据适配器例外仅允许只读投影。

|模块|表名|定义及写服务|关联与跨域只读键|提取办法|
|---|---|---|---|---|
|身份与平台配置|users|model/user.go · 平台用户、认证、授权|local_user_id / session|先保留身份源，向外提供主体查询|
|身份与平台配置|utoken_bindings|model/utoken_binding.go · 平台用户、认证、授权|local_user_id / session|先保留身份源，向外提供主体查询|
|身份与平台配置|setups|model/setup.go · 平台用户、认证、授权|local_user_id / session|先保留身份源，向外提供主体查询|
|身份与平台配置|options|model/option.go · 平台用户、认证、授权|local_user_id / session|先保留身份源，向外提供主体查询|
|身份与平台配置|account_policy_config, account_credential_info, account_code_record, account_session_info, account_security_log|model/account.go · 平台用户、认证、授权|local_user_id / session|先保留身份源，向外提供主体查询|
|身份与平台配置|client_auth_config, client_auth_record|model/client_auth.go · 平台用户、认证、授权|local_user_id / session|先保留身份源，向外提供主体查询|
|素材|assets|model/asset.go · 素材库、旧素材迁移|user_id / asset_id|保留原存储，提供归属查询|
|素材|asset_groups|model/asset_group.go · 素材库、旧素材迁移|user_id / asset_id|保留原存储，提供归属查询|
|素材|source_assets|model/source_asset.go · 素材库、旧素材迁移|user_id / asset_id|保留原存储，提供归属查询|
|导演|director_projects, director_episodes, director_characters, director_scenes, director_props, director_storyboards, director_episode_characters, director_episode_scenes, director_storyboard_characters|model/director.go · 导演项目、生成、剪辑|user_id / project_id / generation_id|按完成记录输出可信事件|
|导演|director_assets, director_asset_categories|model/director_asset.go · 导演项目、生成、剪辑|user_id / project_id / generation_id|按完成记录输出可信事件|
|导演|director_edit_projects|model/director_edit.go · 导演项目、生成、剪辑|user_id / project_id / generation_id|按完成记录输出可信事件|
|导演|director_image_generations, director_video_generations|model/director_generation.go · 导演项目、生成、剪辑|user_id / project_id / generation_id|按完成记录输出可信事件|
|导演|director_model_settings|model/director_settings.go · 导演项目、生成、剪辑|user_id / project_id / generation_id|按完成记录输出可信事件|
|个人模型|creative_model_services, creative_model_credentials|model/creative_model_service.go · 凭证与目录服务|service_id / version|保留平台侧，禁复制个人密钥|
|个人模型|creative_model_category_overrides|model/creative_model_catalog.go · 凭证与目录服务|service_id / version|保留平台侧，禁复制个人密钥|
|积分|point_account_info, point_batch_info, point_record, point_flow|model/point.go · PointLedger|user_id / point_record_id / point_batch_id|账户、批次、操作、流水同批迁移|
|活动增长|operation_config, activity_info, activity_snapshot, activity_event_record, activity_progress_record, activity_reward_record, operation_risk_record, operation_sweep_log|model/activity.go · 规则、进度、审计、邀请及发码服务|activity_id / revision / event_key / user_id|随积分迁移或建立事务发件箱|
|活动增长|operation_audit_log|model/operation_audit.go · 规则、进度、审计、邀请及发码服务|activity_id / revision / event_key / user_id|随积分迁移或建立事务发件箱|
|活动增长|invitation_rel|model/growth.go · 规则、进度、审计、邀请及发码服务|activity_id / revision / event_key / user_id|随积分迁移或建立事务发件箱|
|活动增长|voucher_info, redemption_record|model/voucher.go · 规则、进度、审计、邀请及发码服务|activity_id / revision / event_key / user_id|随积分迁移或建立事务发件箱|
|活动增长|benefit_task|model/benefit_task.go · 规则、进度、审计、邀请及发码服务|activity_id / revision / event_key / user_id|随积分迁移或建立事务发件箱|
|计费|model_billing_config, platform_service_snapshot, model_price_snapshot|model/billing.go · 定价、预留与订单服务|consume_order_id / revision / request_key|与冻结同迁，凭证在目标侧重新装配|
|计费|consume_order_info, consume_order_log|model/consume.go · 定价、预留与订单服务|consume_order_id / revision / request_key|与冻结同迁，凭证在目标侧重新装配|
|计费|image_input_snapshot|model/image_input.go · 定价、预留与订单服务|consume_order_id / revision / request_key|与冻结同迁，凭证在目标侧重新装配|
|画布|canvas_run_record, canvas_node_record|model/canvas.go · 画布编排和节点执行|canvas_run_id / consume_order_id|创作侧持有，仅交换订单号|
|商业化|commerce_config, product_info, product_snapshot, payment_order_info, payment_notice_record, payment_refund_record|model/commerce.go · 商品、支付、退款、会员履约|payment_order_id / user_membership_id|保留支付流水、授权和发放唯一键|
|商业化|payment_order_log|model/payment.go · 商品、支付、退款、会员履约|payment_order_id / user_membership_id|保留支付流水、授权和发放唯一键|
|商业化|user_membership_info, membership_grant_record|model/membership.go · 商品、支付、退款、会员履约|payment_order_id / user_membership_id|保留支付流水、授权和发放唯一键|
|触达|user_segment_info, user_segment_snapshot, user_segment_rel|model/segment.go · 分群、内容、通知任务|user_id / content_id / task_id|依赖用户画像投影，重建只读索引|
|触达|reach_config, reach_content_info, reach_content_snapshot|model/reach.go · 分群、内容、通知任务|user_id / content_id / task_id|依赖用户画像投影，重建只读索引|
|触达|reach_event_record|model/reach_delivery.go · 分群、内容、通知任务|user_id / content_id / task_id|依赖用户画像投影，重建只读索引|
|触达|reach_image_info|model/reach_image.go · 分群、内容、通知任务|user_id / content_id / task_id|依赖用户画像投影，重建只读索引|
|触达|notification_config, notification_preference_config, notification_task, notification_record|model/notification.go · 分群、内容、通知任务|user_id / content_id / task_id|依赖用户画像投影，重建只读索引|
|创作者|community_config, community_work_info, community_media_info, creator_profile_info, community_rel, community_comment_info, community_case_record, community_log|model/community.go · 作品、模板、竞赛与审核服务|work_id / template_id / contest_id|保留作者侧，发奖通过事件和预算预占|
|创作者|market_template_info, market_template_snapshot, market_favorite_rel, market_project_info, market_execution_record, market_usage_record|model/market.go · 作品、模板、竞赛与审核服务|work_id / template_id / contest_id|保留作者侧，发奖通过事件和预算预占|
|创作者|contest_info, contest_snapshot, contest_entry_record, contest_vote_record, contest_score_record, contest_result_snapshot, contest_prize_record|model/contest.go · 作品、模板、竞赛与审核服务|work_id / template_id / contest_id|保留作者侧，发奖通过事件和预算预占|

合计 99 个表名。model/main.go 先进行 source_asset_migration 再迁移基础用户、配置、导演、模型。运营以用户和积分为基础，先规则与审计，再分群、投放和通知。商业化依赖身份、规则和积分。计费依赖会员和积分，画布依赖订单。社区后接市场和竞赛。此为数据依赖，具体启动沿用 main.go 与各 Init 函数。

基础设施沿用 common Redis、internal/payment、controller/account_mail.go、pkg/modelclient、service/director/storage.go 与 service/http_client.go。Redis 只承担缓存等非账本职责。没有迁移表、变更默认开关或引入租户字段。
