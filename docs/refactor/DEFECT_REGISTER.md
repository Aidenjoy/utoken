# 缺陷与验证索引

行号按 R1 基线，重构后以函数名定位。优先级表示风险，未推断已发生线上事故。

|级别|源码位置|原因与影响|修复与验证|
|---|---|---|---|
|P0|service/director/storage.go:113 toDataURL，mention.go:112，image_gen.go:401|忽略 LocalUploadPath 的 owner，站内引用在内联时缺少第二次归属校验|传已认证 ID，测试本人和异主引用|
|P1|service/director/storage.go:43 storeRemoteFileToTOS|普通 HTTP 客户端绕过项目受保护下载策略|复用受保护客户端及限时请求，验证拒绝访问及原有素材测试|
|P1|service/director/image_gen.go:327、video_gen.go:514|任务先成功，实体和素材写入失败被忽略，可能出现无素材成功记录|带用户及状态谓词的事务提交，故障回滚、重复完成验证|
|P1|pkg/modelclient/client.go:PostBytes、PostJSON、GetJSON|LimitReader 在上限处静默结束，二进制可能只返回前缀|多读一字节并明确失败，边界测试|
|P1|web/default/src/lib/api.ts:59 api.get|相同 GET 共用首个请求的取消生命周期，独立页面卸载可取消其他订阅|有独立信号时交由 Query 管理，验证类型和浏览器|
|P2|model/account.go:490、activity_engine.go:410/507|账户模块写积分表并构造活动记录，规则引擎直接查导演模型|事务内建账与登录事件、证据适配器，注册与活动回归|
|P2|model/activity_engine.go:460 matchVersions|每个已发布活动单查历史版本，在运营锁内放大查询|批量选事件时点最大版本，测试暂停、延迟和查询数|
|P2|service/billing.go:32 StartBilling|COUNT 加 Limit 仍聚合全部可领取订单，且与 ClaimConsumption 复制状态范围|按首行探测，复用同一资格谓词，测试任务状态|
|P2|controller/billing.go:181|控制器维护采购和订单聚合 SQL，依赖账务表|移到计费查询层并保留接口响应|
|P2|service/director/image_gen.go:333、video_gen.go:566|日志输出媒体完整地址或原始上游错误|保留任务号和错误类别，核查不记录地址与原始正文|

## 执行结果与补充定位

上表路径均已修改。归属、受保护下载组件、模型限长、事务回滚、任务重放和版本查询有自动化断言。界面取消、日志脱敏为代码审查及相关流程回归，未逐个注入故障。详见 REGRESSION_REPORT.md。

|级别|文件及定位|影响与原因|处理与验证边界|
|---|---|---|---|
|P0 防回归|model/account.go SetAccountPassword、model/point_ledger.go Initialize|重构期间若将注册建账冲突与老用户首次访问统一忽略，可能接管孤立余额|注册保留严格插入，只有老用户指令允许冲突后按 user_id 锁定。TestPointLedger 校验拒绝重复建账和持原流水重试|
|P1|controller/director_entity.go req.Count、service/director/video_gen.go MaxStoryboardVideos|单次请求可能超过页面提供的排队数量，取消后仍有轮询及回写竞争|按现有选择器限制到 8，0 保持默认 1，负数及超限拒绝。轮询校验任务状态，落库要求任务和用户匹配。TestDirectorCompletion 验证错号、错人和重放。未单测 8/9 的 HTTP 边界|
|P1|service/director/image_gen.go 写入及转存分支|本地生成数据写盘后再走远端下载会误用站内地址|内联结果只存一次，复核本地文件及素材路径。未接真实 TOS|
|P1|web/default/src/features/model-services/use-available-models.ts 和 src/main.tsx|账号切换可能短暂沿用上次的模型列表|目录键含 uid，切换时清理旧查询。已构建并跑登录和目录相关流程，未做双标签页时序注入|
|P2|pkg/modelclient/client.go GetJSON|重复查询每次重建连接|只复用查询连接，检查两次鉴权头与连接标识，见 PERFORMANCE_REPORT|
|P2|web/default/src/context/search-provider.tsx、components/command-menu.tsx、lib/operation-client.ts|菜单循环引用、用户端复用后台功能模块造成耦合|拆开依赖方向，通用请求移入 lib。复跑检查、构建和浏览器路由|

仍需关注外部文件写入成功但数据库事务失败后的孤立文件、未知受理时长、超大历史版本集聚合开销。现有异步任务和人工对账流程保留，未加入自动清理或自动重发。没有证据支持删除历史模型实现或旧路由。
