# 重构进度

### R1 · 2026-12-16
已记录基线、738 份源码及脚本扫描、调用链和风险，见 docs/refactor/{ARCHITECTURE_REVIEW,REFACTOR_PLAN,DEFECT_REGISTER}.md。尚未运行回归。下一步按风险隔离领域入口和修复文件访问。

### R2 · 2026-12-16
controller/billing.go 采购聚合移入 model/billing_query.go，model/consume_task.go 统一候选集，service/billing.go 改为单行探测。计费与画布筛选测试通过，controller 该筛选无用例。提前修复导演参考图归属，临时文件验证通过。R7 基线测到 8 次版本查询。下一步收口注册、积分和活动事件。

### R3 · 2026-12-16
已收口 PointLedger、Subject、EventV1、注册登录事件与导演证据，沿用历史事件键、积分批次和保存点。活动批量读取修复了首轮联测暴露的会员编码和定向注册 ID 遗漏。go test -count=1 -v ./model 通过，版本查询由 8 降到 1。详见 SERVICE_CONTRACTS。下一步核对表归属和多数据库结果。

### R4 · 2026-12-16
DATA_OWNERSHIP 列出 99 个表名和关联、责任、拆分依赖，未改库。下载路径复用受保护 HTTP 客户端。MySQL 8.0.46 独立临时库 model 包通过。PostgreSQL 第一次会员用例混入上一用例的 8 个活动，改为一例一 schema 后 7 项通过；无业务条件放宽。下一步统一生成回写。

### R5 · 2026-12-16
model/director_completion.go 与 service/director 图片、视频回写改为同事务，登记失败回滚。对齐页面单次 1–8 个视频，0 仍默认 1，排队及轮询检查状态，校验首尾本地帧归属。pkg/modelclient 限长读取，查询复用连接。导演、归属、模型客户端、视频恢复筛选通过；controller 筛选无测试。网络调用与存储非数据库事务，仍需关注孤立文件与受理未知。下一步前端隔离请求。

### R6 · 2026-12-16
web/default/src/lib/operation-client.ts 统一运营读写，用户侧支付、比赛和模板等移除对后台写客户端的依赖。修正取消信号串用、目录按账号缓存和登出清理，解除命令菜单依赖环。全量 Lint 首轮 44 个错误，在临时副本检查后逐项修正，未改规则。最终类型检查、全量 Lint（15 条警告）、生产构建通过。下一步复核性能与七套浏览器流程。

### R7 · 2026-12-16
性能对照记录在 PERFORMANCE_REPORT。活动版本 SQL 8→1，连续目录查询 TCP 连接 2→1，独立鉴权头验证通过。未测线上延迟。下一步跑完整 Go、竞态、依赖门禁和浏览器重启套件。

### R8 · 2026-12-16
tests/module_boundaries_test.go 增加依赖检查。model/point_ledger.go 恢复注册严格插入，防止与已有积分账户冲突时继续注册。model/migration_regression_test.go 保留重复迁移验证。全仓 Go 和 race 各 11 个测试包通过，MySQL 8 多进程及竞态、5.7 utf8mb4、SQLite、PG17 定向迁移和业务回归通过。七组浏览器首次和重启通过，建账调整后复跑 BASE、SHOP。原始 MySQL 5.7 字符集不能保存中文，见 REGRESSION_REPORT。下一步输出 R9 拆分条件和最终交付。

### R9 · 2026-12-16
EXTRACTION_PLAN.md 列明未来提取批次、身份映射、接口替换、事务边界、投递补偿、影子读取与回退门槛。实际代码仍为同库模块化单体，未实施远程服务、租户或物理分库。验收范围与限制见 REGRESSION_REPORT.md、REFACTOR_DELIVERY.md。下一步统一人工验收，本轮停止开发。
