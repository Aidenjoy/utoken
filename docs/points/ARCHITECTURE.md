# 积分模块边界

P1 确认复用原站认证和本地用户 ID。账本是资产写入的唯一入口，活动消费可信事实，计费负责报价和订单。共享现有数据库，保留模块化单体。

P2 复用第三阶段控制台和福利中心路由，工作树与运营版隔离。

## P3 选择性迁移

model/point* 管账户和批次。model/activity*、growth、voucher 处理活动与核销。model/billing、consume、canvas 负责定价和持久任务，service/billing 负责模拟或真实的模型通信。创作入口只选择模式和提交参数，原站轨保留原协议。

## P4 权限与一致性

登录建立会话后再传入可信事实。创作侧读取已落库的成功记录，消费侧只认本人的签名报价、服务和定价快照。超时不自动重发。授权以服务端当前用户、权限与状态为准。操作记录自动保存操作者、对象、动作、结果及前后快照。

## P5 隔离验证与交付

### 数据归属

沿用一个创作数据库和原有用户、绑定、素材、视频工厂表。没有给历史用户重新编号。下列 24 张表相对原版新增。第三阶段已有前两行共 13 张表，本次在此基础上新增后 11 张，启动时由 GORM 增量迁移。历史库应先备份并在副本演练，勿用完整版的真实库直接试跑。

| 模块 | 表 |
| --- | --- |
| 账本 | `point_account_info`、`point_batch_info`、`point_record`、`point_flow` |
| 活动与审计 | `operation_config`、`activity_info`、`activity_snapshot`、`activity_event_record`、`activity_progress_record`、`activity_reward_record`、`operation_risk_record`、`operation_sweep_log`、`operation_audit_log` |
| 邀请与兑换 | `invitation_rel`、`voucher_info`、`redemption_record` |
| 定价 | `model_billing_config`、`platform_service_snapshot`、`model_price_snapshot` |
| 消费与输入 | `consume_order_info`、`consume_order_log`、`image_input_snapshot` |
| 本仓画布 | `canvas_run_record`、`canvas_node_record` |

- 账本首次访问按本地用户 ID 创建唯一账户。整数积分按批次分配，读写前清到期余额。冻结记录与结算或解冻互斥，原扣减与退款一一关联。原批次过期后释放不恢复可用额。人工调整、活动发放和模型订单共用 `PointLedger`，在外层事务中履约。
- 活动以 `internal/operation/event.go` 的事实标识去重。登录在会话保存之后记录，落库失败限时重试，不阻断登录。首次启用时以历史 ID 水位区分老用户。成功创作由服务端从视频工厂完成记录或有真实产物的画布、工作台结算记录补采。人工核账和前端点击都不算成功作品。
- `model/billing.go` 维护服务和价格快照，`model/consume*.go` 负责报价及任务状态，`service/billing.go` 和 `service/canvas.go` 负责上游通信。提交须用本人报价，参数、价格或服务变更需要重新确认。相同用户、请求号和参数只冻结一次。工作器按租约领取持久任务，在锁外请求模型。重启后继续查询已有任务号，不重投受理情况不明的请求。
- 失败或派发前取消释放原冻结。超时、部分结果、用量异常等保留冻结等待查询或核账。管理员对异常单需提供核账凭证编号，不能重复退款。关闭消费入口不取消在途责任。活动开关、积分消费开关相互独立，两者都不影响个人凭证入口。
- 账本串行化范围是账户，活动预算及计费限额分别通过配置锁协调。当前适合单体。配置锁和订单轮询是放量前应测量的热点。图片输入和订单结果按创作数据保护，控制台不下发平台密钥和他人作品内容。

### HTTP 清单

下表列出相对原版的增量。每格为组路径下的子路径，根表示不追加子路径。以 `router/creative_api.go` 和 `router/canvas.go` 为准。所有用户操作基于现有登录 Cookie。写请求使用同源 JSON 和 `X-Operation: 1`，配置写入保留确认和版本校验，资产请求使用稳定幂等键。

| 组路径 | GET | POST |
| --- | --- | --- |
| `/api/points` | 根、history | 无 |
| `/api/operation/points/:user` | 根、history | grant、debit、refund |
| `/api/operation/user` | ledger、participations、benefits、wallet、activities、tasks、progress、rewards、checkin、growth、invites、redeemed | join、checkin、claim、bind、check、redeem |
| `/api/operation/admin` | overview、settings、activities、tasks、users、versions、progress、rewards、batches、records、account、events、risk、sweeps、growth、invites、vouchers、redeemed、audit | create、edit、copy、submit、propose、adjust、pause、resume、enable、disable、publish、accept、decline、reject、end、archive、approve、cancel、retry、event、risk、settings、role、growth/issue、growth/block、growth/allow |
| `/api/billing` | catalog、orders | quote、submit、cancel |
| `/api/canvas` | catalog、runs、audio/:id | quote、submit、cancel |
| `/api/operation/billing` | services、prices、orders、settings | price、preview、refund、settle、query、service、policy、verify |

### 将来独立拆分

1. 先固定 `PointLedger`、账户投影和 `EventV1` 的输入输出兼容性。保留本地 ID 与稳定业务请求号。由创作系统提供统一成功事件，逐步替换直接读取视频工厂表的补采逻辑。
2. 账本先保持单写。只有需要跨进程时，才把现有同事务调用换成持久事件、幂等消费及对账补偿。订单、奖励保存原账本凭证，网络超时按原请求号查询。
3. 按账户核对可用、冻结、未过期批次、未终态订单及审计记录。核平再切换写入，禁止两个账本同时扣减。本次不新增独立服务、数据库或中间件。

积分计费迁移未就绪时，目录在访问计费表之前即返回空集合。原始个人凭证调用无需经过它。
