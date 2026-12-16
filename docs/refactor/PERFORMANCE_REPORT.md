# R7 可复现性能对照

|场景|调整前|调整后|证据及限制|
|---|---|---|---|
|8 个已发布、均可叠加的签到活动，捕获同一事实|8 条版本查询，另有活动列表查询|1 条版本与活动联查|model/activity_query_test.go TestActivitySnapshotQueries，GORM 查询回调不含 DryRun，校验返回全部 8 个快照 ID 及顺序。SQLite 实测，MySQL 和 PostgreSQL 也运行新用例。|
|两个主体依次查询同一模拟服务的模型目录|2 个不同 TCP 对端端口|同一个端口|pkg/modelclient/connection_test.go TestModelQueryReuse，在本机 httptest HTTP/1.1 测量。旧 client.go 通过 go test -overlay 从 HEAD 载入，排除依赖新读取函数的测试，断言在旧实现失败。新实现同时核对两次 Authorization 分离。|

复现新实现可执行 `go test -count=1 -v ./model -run '^TestActivitySnapshotQueries$'` 与 `go test -count=1 ./pkg/modelclient -run '^TestModelQueryReuse$'`。旧活动测试在改写前运行，参数沿用当时 User 类型，计数 8；当前改为 Subject。版本分组先取事发时点最大修订，再过滤暂停及当前状态，避免错误回退到较早的已发布版本。

其他调整包括队列只读首个主键、首创只查一条先前记录、同次匹配复用先前创作判断、内联文件限长和本地生成图片不再二次下载。这些属于代码路径变化，没有测算耗时收益。未对线上 P95、吞吐、完整历史快照聚合开销或慢查询索引作推断。写请求保持独立连接，避免复用连接时隐式重试改变提交语义。
