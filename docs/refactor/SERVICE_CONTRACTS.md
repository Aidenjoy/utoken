# 进程内服务契约

- 身份。model/operation_identity.go 的 operationSubject 在调用事务内只读 id、role、status，保留软删除范围。internal/operation.Subject 不含凭证。注册经 registerActivity、登录经 EnqueueLogin，使用相同 loginEvent 构造；登录仍保留短超时和有界重试。
- 事件。internal/operation.EventV1 表示服务端事实，普通键为 Kind:UserID:Object。使用原始时间、Source、Object 和稳定本地 ID。比赛历史专用键 contest_win:entryID 不变。版本 V1 由代码定义，数据库仍持久化原字段和活动规则版本 ID，没有新增消息协议列。支付履约与事件同事务，注册及账户初始化同事务。导演读取已完成记录补采，画布核齐所有节点再记工作流。客户端不能直接构造资产事件。
- 积分。model.PointLedger.Initialize / Apply 由 ledgerOn(tx) 绑定调用方的工作单元，保留锁、唯一键、保存点、过期和分批退回。活动、会员、支付、消费和增长共用。ApplyPoints 保留原入口。原路退款只认原订单批次，禁止跨来源替补。外部调用方不得传入私有预览和部分释放参数。
- 计费。ReserveConsumption / ReserveCanvas 保留报价和确认语义。ConsumptionDue 只做探测，ClaimConsumption 在计费事务中复核并租约领取。网络执行在事务外，RecordConsumption / RecordCanvasConsumption 在事务中登记可信结果，未确定受理继续对账。BillingCosts 保留估算及未核账口径。
- 商业化。BuyProduct → PayOrder → ConfirmPayment → fulfillOrder，会员周期经 membership.go，退款 holdProduct 使用同一事务的积分服务。支付在 internal/payment 边界，模拟支付仅供测试。活动、分群和分析仍有同库读依赖。
- HTTP 路由、消息签名、订单状态、默认开关、供应商和数据库表名本轮不变。
