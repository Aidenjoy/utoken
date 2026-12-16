# R1 全仓审查 · 2026-12-16

开发基线 yunb-creative-operation 6e85006e4，已有 49 项工作区变化。用 git ls-files -co --exclude-standard 枚举并读取 Go、TS/TSX、mjs、Python、部署 shell 和 yml 共 738 个文件。含 264 Go、445 TS/TSX。初筛得到 48 个 Transaction 调用、22 个匿名 goroutine、16 个 io.ReadAll、38 个 useQuery 匹配点。计数包含测试，作为定位线索。以下为调用链重点复核，未逐行证明所有页面无缺陷。

|范围|源码入口、现有边界及风险|
|---|---|
|平台|main.go、creative_runtime.go、router/creative_api.go、middleware/auth.go authHelper / OperationAuth → controller/user.go、service/creative_auth.go → model/account.go、utoken_binding.go、creative_model_service.go。原站凭证与独立账户共用本地 ID。注册直接建账及拼装事件，登录重试只需身份快照。|
|创作|router/director-router.go、controller/director_entity.go、service/director/{image_gen,video_gen,edit_queue,edit_media,storage}.go。已有任务检查点、剪辑队列和本地文件归属解析；生成回写和参考图路径存在缺口。素材入口 router/source_assets.go、model/source_asset_migration.go 保留原路径与历史归属。|
|工作台|web/default/src/features/workbench 的 66 个 TS/TSX 文件覆盖穿搭、主图和设计，controller/creative_image.go、creative_model_catalog.go、model/creative_model_service.go 处理目录与凭证。共用 pkg/modelclient，响应截断会影响共用调用方。历史选择器按 userId 组键。未改供应商或增加扣费入口。|
|画布和消费|controller/canvas.go → model/canvas.go、consume.go、consume_task.go → service/billing.go、canvas.go。预留与工作流同事务，任务有租约，受理未知不能重派。controller/billing.go 仍含统计和订单查询。|
|运营|service/operation.go → model/activity_engine.go、activity_reward.go、growth.go、voucher.go、point_ledger.go。版本快照和用户级锁值得保留，规则匹配依赖导演表且版本查询线性增加。|
|商业化|model/payment.go、membership.go、member_events.go 通过支付状态、周期记录和支付事件维护履约，退款预占必须沿用原事务。internal/paytest 只作隔离验证。|
|投放、生态、分析|model/segment_filter.go、reach_delivery.go、notification_worker.go、community_write.go、market_usage.go、contest_rank.go、insights_finance.go。受众、证据和统计存在跨域读取，保留原有审计和真实性校验。独立拆分须先建立投影。|
|前端|web/default/src/lib/api.ts 负责鉴权和 GET 合并；features/{operation,rewards,canvas,shop,community,reach,notifications} 各自管理缓存。合并键未区分取消信号。|
|基础设施|model/main.go 与各 Init 函数、service/http_client.go、Dockerfile、docker-compose.creative.yml、deploy/{start,stop}.sh。未改变数据库或部署配置。部署脚本只静态检查。|

编译时 Go 包环由全仓测试检查。同一 model 包内依赖不会由编译器隔离，需额外边界检查。详见 DEFECT_REGISTER 和 DATA_OWNERSHIP。
