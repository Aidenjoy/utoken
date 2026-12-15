# 规则口径
持久状态 draft、submitted、published、paused、ended、archived。已发布后按全局、分类、活动开启状态与 [开始,结束) 推导 closed、scheduled、running、ended。展示独立。时间采用 Unix 秒，日期、周一开始的 ISO 周和自然月按业务时区计算。
历史用户边界为首次启用迁移时的本地最大 ID。新人需超过边界且原登录时间为零。回归按未登录满 N 个 24 小时计算。按优先级从高到低，同事件同分类只有双方都允许时叠加。周期 daily、weekly、monthly 每周期至多一份；累计可多次，连续签到断日重算。人数、次数按有效奖励资格统计。有效期以事件时间为起点。总预算必填，其他数值上限 0 为不限。已占用的总额不能被调低覆盖。到期与取消释放占用。

## 四期更新

积分消费与活动预算独立。开创作奖励前核对每张最低消费、套餐、首次和普通任务叠加风险，限制次数和预算。详见 COST_CONTROL.md。

## 五期更新

新增 invitation、voucher、bulk、creative_streak。前两者用 cumulative、目标 1 和允许重复，批量用 once，连续创作用 continuous。推广 client 禁止发布。 详见 [增长与创作操作指南](GROWTH.md)。

## 六期商业化条件

活动新增首单、付款、首充、充值、会员开通、续期、到期召回。在原预算、时段和次数限制基础上，按 Threshold 人民币分及 Stack 判断是否允许套餐赠分和活动额外奖励叠加。会员专属活动需同时满足有效会员及套餐活动授权。PointScope 控制奖励用途，历史空值通用。详见 ENTITLEMENT.md 和 RECHARGE.md。
