# 04　场景索引

以下 JSON 可直接读入拦截器，默认 HTTP 200。文件名以英文半角字符组成。所有用户、任务号、网关、签名、图像和联系方式均为虚构占位。商品、会员、计费默认配置来自原表。Mock 只演示界面，不能证明已接入后端。签约结果与真实支付材料不由夹具决定。升档示例按原订阅开通锁价，剩余期数包含本期。

|用途|文件名（省略 .json）|切换与断言|
|---|---|---|
|面板|panel-empty、panel-newUser、panel-expiredMember、panel-active、panel-paidPack|非会员零分、首次注册、过期、模拟已签约的存量账户、超市成功后刷新|
|五档及三余额|panel-standard、panel-advanced、panel-pro、panel-deluxe、panel-supreme|普通支付 auto_renew=false，分别加载五档月付，三项之和等于 total，会员及积分到期独立|
|明细|details-earned、details-spent、details-expired、details-empty|数字串保持精度。退回关联 record_id。过期按 source 筛选。分页返回 total，下载用独立 CSV|
|消费顺序|order-preference-default、order-preference-custom|默认与调整结果，PUT 请求体只取 data。失败恢复原序|
|商品|catalog-defaults、catalog-gateway、catalog-empty、catalog-pack、catalog-plan|完整 21 卡无渠道、含示例方式、空态、六档或 15 卡筛选。本地子集不可用于整表保存|
|购买确认|quote-unavailable、quote-gateway、quote-upgrade|无方式、普通报价、月付标准升进阶剩半期，已耗 500 分时补 133 元、清零 1000 分、补发 4100 分。methods 为空禁付|
|补差下单与查询|create-upgrade、payment-upgrade-fulfilled、payment-upgrade-changed|订单快照不变。正常补发 4100 分。报价后再耗 100 分则实际补发 4000 分，按 upgrade_result 展示|
|按期分摊|quote-upgrade-quarter、quote-upgrade-transfer、quote-upgrade-zero|季付第二期补 21333 分人民币，依次分摊 10667 和 10666。后两例使用每期 300 积分的隔离配置，分别核对零补发转摊和末期订阅补差|
|收银台|create-gateway、payment-pending、payment-paid、payment-fulfilled|表单只模拟打开，不访问 URL。切换状态后重读 panel-paidPack。create-pending、quote-scan 仅预留原生码兼容示例|
|异常分支|payment-failed、payment-cancelled、payment-expired、payment-review、renewal-cancelled|失败、取消、本地超时、需核对、取消续费。过期后可再查，缺可信时刻的迟到通知先 review，已确认有效才显示 fulfilled。解约与关单成功仅供 Mock|
|生成|rates、estimate-normal、estimate-short、charge-frozen、charge-settled、charge-partial、charge-returned、charge-review|可试算、分不足、冻结、实扣、部分退、全退、待核对。各示例为独立快照|
|动态实扣|charge-dynamic、model-429|上限 10000 冻结 14，实耗 3000 扣 4 退 10。另测模型 HTTP 429，并发受限后等待再发|
|配置|admin-benefits、admin-products、admin-pricing|GET 响应。put-benefits、put-products、put-pricing 为独立请求体，需使用最新 revision。仅用作隔离夹具|
|HTTP 错误|E400、E401、E403、E404、E409、E422、E503 前缀|文件名前缀数字为状态码。E422-insufficient 余额不足、E422-blocked 禁购、E422-missing 缺价、E422-failure 未开放规则、E503-payment 渠道未开。model-400-project 为项目名无效，model-402 为模型协议，读 error.code|

建议将命名响应映射到 02 中的请求方法和路径。列表和导出重用完全相同的筛选条件。支付轮询示例按顺序替换同一路径的响应，不要在客户端累加余额。提交后网络超时只能原键同参重试。同版本多窗保存用 E409-failure，失效登录用 E401-failure。
