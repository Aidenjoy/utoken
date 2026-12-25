# 友画会员积分开发记录

本轮以 `yunb-creative-points` 的 `27e2e853198bd5217407aaf7717c6e4894df9fd1` 为开发起点。启动时原目录干净，相对远程跟踪分支已有 5 个本地提交。只在此目录和分支修改，未合并其他分支，未部署或推送。

## 核对依据

- 逐行读取《画布会员积分模式需求文档.docx》和《画布会员积分模式管理端需求文档.docx》。附件中用户版文件名不带“(2)”。解析正文、表格，查看四张用户端插图。原文位置与验证结果见[逐项矩阵](REQUIREMENTS_MATRIX.md)。
- 按管理端规则采用每期 31 天，月、季、年分别为 1、3、12 期。会员与超市历史权益保留快照，下架不删除。升级使用目标现价和剩余期数，结算以各批实际支付为准。金额先算乘积再舍入到 8 位，取消最低扣 1 分的旧处理。
- [OpenAPI 2.0.0](openapi.yaml) 与本目录六份英文文件名的文档对应本轮实现。较早的排期、联调清单及历史截图只供查阅。

## 已实施的链路

| 范围 | 源码入口与关键变化 | 主要回归 |
| --- | --- | --- |
| 账号与权限 | `controller/canvas_mail.go`、`model/canvas_email.go`、`model/canvas_directory.go`、`model/canvas_access.go`。验证码和重置凭证一次性使用，账号层级约束自定义角色。新旧查询入口实时复核，清空角色保留撤权，配置事务校验版本及自我授权。 | 邮件模拟器、用户管理、权限撤回、旧路由、只读接口和审计 |
| 赠送和明细 | `model/canvas_points.go`、`canvas_point_details.go`、`canvas_account_query.go`。复用积分账户和逐批流水，锁定免费单价和到账价值，补发失败赠礼，支持排序、筛选、分页、CSV。 | 同日重放、历史批次迁移、过期、余额一致性、浏览器下载 |
| 会员与超市 | `model/canvas_shop*.go`、`canvas_membership.go`、`canvas_upgrade.go`、`canvas_member_changes.go`。按订单和期次幂等履约，分开校验会员与超市代购，保留续费价、未消耗金额及权益快照。 | 新开、升档、零补差、跨期、漏单、重复回调、模拟续费与解约、购买及变更历史 |
| 定价 | `model/canvas_price*.go`、`canvas_precharge.go`。五种预扣、七个 Token 通道、输入输出分辨率及价格重置。独立对照表在 `model/testdata/canvas_prices.csv`。 | 46 个模型共 66 条规格、边界、混合单价、配置更新和历史锁价 |
| 生成和财务 | `controller/compat_relay.go` → `model/compat_request.go` → `canvas_price_task.go` → `canvas_settlement.go`。开始即扣，原名单补扣、逆序退还、到期立即清零、升档后重建退款批。终态日志与账本同事务提交，缺少可信实收时不推算利润。 | 零分差额、补扣不足、成功单行、失败双行、部分图片、断流、重复请求、恢复与归属 |
| 权益与存储 | `model/canvas_storage.go`、`model/compat_request.go`、`controller/reference_file.go`、`controller/source_asset.go`。入场校验模型、并发、存储，未知容量安全拒绝。 | 同账号并发占用、回滚、未知大小、权限及既有工作台路径 |
| Web | `web/default/src/features/{auth,operation/canvas,rewards}`。复用现有界面、翻译和 API，新增用户、权限、菜单、字典、只读账本与使用日志、会员变更、超市购买和代购界面。 | Bun、TypeScript、生产构建及真实 Chromium。独立客户端另行验证 |
| 运维 | `scripts/qa/`、[数据库与迁移](DATABASE_MIGRATION.md)、[部署回滚](DEPLOYMENT.md)、[外部依赖](EXTERNAL_DEPENDENCIES.md)。复用既有迁移入口，新增跨库离线 CSV 字段追踪。 | 临时数据库、多进程共享、重启、脚本退出状态和对账 |

## 本轮修复记录

1. 隔离回归暴露活动奖励落账失败时非管理员路径未标记失败，已统一失败标记，避免把待补偿奖励当成履约。
2. 调整受管请求的计量及恢复。缺失终态时保留待核，不自动重新调用上游。客户端断连后仍读取受管流式用量。个人渠道保留旧参数限制。
3. 修正旧令牌省略项目名后可提交受管生成、清空角色恢复默认权限、旧运营接口撤权不一致的问题。角色配置保存增加自我提权回归。
4. 会员变更按原支付快照核对，补订单时间、会员与超市用户排序及历史筛选。代购报价和下单均校验账号和经办人，已收款在途订单继续原单履约。
5. 使用日志明细在 MySQL 上使用 LONGTEXT，避免大量批次挤占普通 TEXT 容量。正式库迁移前仍需副本演练。

## 交付状态

以[验收记录](ACCEPTANCE_REPORT.md)中的实际测试版本、范围和失败项为准。运行命令为 `bash scripts/qa/run-all.sh`。未进行生产发布、真实支付、真实模型调用或跨仓库客户端修改。正式部署前需确认邮箱开关和发信配置、数据库与对象存储存量核对、渠道支持范围及独立客户端兼容性。
