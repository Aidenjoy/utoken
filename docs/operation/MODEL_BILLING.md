# 四期 4A 调用链审查与接入边界

基线 yunb-creative-operation / 6dd97c3b5。原站登录同步用户私有密钥，CreativeModelServiceConfig、ResolveCreativeModel 和用户目录绑定服务。导演经 service/director/relay.go 调用 pkg/modelclient。image_gen.go 异步执行、保存图片 URL 和完成时间。video_gen.go 保存提交状态、任务号和凭证版本，重启用 ResolveCreativeModelSnapshot 恢复。原视频取消、轮询异常、无结果超时等本地状态不能当作平台已免单证据。

模特穿搭、主图、设计共用 CreativeImageGeneration，直接返回 /v1/images/generations 字节，缺乏可恢复受理凭据。导演文本和批量项目操作也未具备每次报价确认。保留这些入口的用户 Key 路径。新积分入口在导演项目列表，独立文本提示生成图片或视频，不要求用户凭证。统一消费订单即持久任务，成功关联导演结果，由既有 CaptureDirectorResults 采集。禁止由 HTTP 200、用户上传或前端状态直接结算。

point_ledger.go 按账户加锁和最早过期批次分配，原 debit 会立刻计入累计消费，原 refund 只可退 debit。新增 freeze 原子移出可用批次，结算不再扣余额，释放按原批次有效期。独立配置行锁串行化预算预留，避免跨实例先查后扣。提交意图先提交事务，网络在锁外。未知不得重发或超时退款。独立上游账户不能从密钥名称推断，运维核实计费主体并绑定服务地址与密钥摘要。登录事件仍沿用三期有限补写，不按最后登录时间重建。

## 五期更新

workbench 通过独立报价及图片订单覆盖本地参考图，原工作台透传接口保持不变。 详见 [增长与创作操作指南](GROWTH.md)。
