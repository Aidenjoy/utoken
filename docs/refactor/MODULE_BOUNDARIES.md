# 模块边界

|责任域|入口和允许依赖|禁止事项|
|---|---|---|
|身份|middleware/auth.go、controller/user.go 和 model/account.go 产出稳定本地 ID。原站认证和模型凭证仍由平台持有。|不将令牌、客户端自报 ID 传入活动规则|
|创作|service/director、controller/canvas.go 发起调用，service/billing.go 用持久订单调度。个人凭证仍走原链路。|不能改账、伪造奖励或切换计费主体|
|商业化|model/consume*.go 管理预留、权限定价和结算。model/billing_query.go 管理采购汇总。model/point*.go 唯一记账。支付和会员持有履约事实。|探测队列不授予派发权，禁止直接改余额|
|活动和生态|活动按事发版本匹配，创作与社区适配器提供证据，活动判断预算和资格。|不靠客户端成功标记发积分|
|前端|鉴权与 HTTP 拦截归 lib/api.ts，页面缓存与交互由各 feature 负责。|不能通过菜单隐藏替代后端校验|

当前同库同进程。model 中的跨域调用仍需审查，架构测试只覆盖列明的边界。同库事务是这次保持的业务约束。

运行 `go test ./tests -run '^TestOperationBoundaries$' -count=1`。tests/module_boundaries_test.go 使用 Go AST 检查 internal/operation 只依赖标准库，活动规则核心不反向引用创作模型和表，扫描 model、controller、service 及 service/director 顶层 Go 文件中的显式积分表写调用。动态 SQL、变量别名、其他子目录、越过接口的间接调用仍须代码评审，不能据此推断数据库权限已物理隔离。
