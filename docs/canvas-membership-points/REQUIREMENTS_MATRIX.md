# 友画会员积分需求与证据矩阵

验收记录 [20261225T080013Z-70e502d7](acceptance/report.md)。U 是实际随任务提供的《画布会员积分模式需求文档.docx》，A 是《画布会员积分模式管理端需求文档.docx》。U 共 256 个正文段落与表格行、16 张表和 4 幅图。A 共 638 个正文段落与表格行、46 张表。段号为 Word 正文 XML 的块序号，表内单独按表号和行号定位。长段摘录前 100 字。

下表 898 条含标题、表头等索引 210 条。按可独立追踪的 688 条计算，已核验 670 条，部分核验 13 条，待核 5 条。严格核验比例 97.38%。该比例衡量已核对的文档条目，不代表项目代码量、真实渠道通过率或自动化语句覆盖率。

每行的关联码对应下方唯一一组实现文件、接口、页面与测试。已核验表示有针对该项的验收数据或断言支持，适用范围限隔离环境。部分核验包括已实现但缺单项操作证据、只能验证外部一侧或存在例外。未将悬停、文字细节等从编译结果推断为通过。索引不计入分母。用例全名可在[逐项测试结果](acceptance/report.json)搜索。

## 实现与证据索引

接口中 C 代表 `/api/canvas`，A 代表 `/api/operation/canvas`。管理界面入口 `/operation?tab=…`，用户入口 `/rewards?tab=points|plans|shop`。详细请求、响应见 [OpenAPI](openapi.yaml)。

| 关联码 | 功能 | 实现文件 | API / 验证命令 | 前端页面 | 关联用例 |
|---|---|---|---|---|---|
| P | 顶栏、会员和三类积分 | `model/canvas_points.go`、`controller/canvas_membership.go` | GET C/points | `web/default/src/features/rewards/WalletLink.tsx` | `TestCanvasMembershipHTTP`、`TestCanvasGiftDays` |
| S | 客服入口及站点信息 | `model/canvas_config.go`、`controller/canvas_membership.go` | GET C/points · GET/PUT A/benefits | `web/default/src/features/operation/canvas/Benefits.tsx`、`web/default/src/features/rewards/PointDialogs.tsx` | `TestCanvasBenefitsRevision`、`TestCanvasMembershipHTTP`、`TestCanvasConfigAuditHTTP` |
| D | 明细、过滤和下载 | `model/canvas_point_details.go`、`controller/canvas_membership.go` | GET C/points/{details,export} | `web/default/src/features/rewards/CanvasDetails.tsx` | `TestCanvasMembershipHTTP`、`TestCanvasPointExpiredHistory`、`TestCanvasPointAllocation`、`TestCanvasAccountGenerationHistory` |
| O | 消费顺序 | `model/canvas_points.go`、`model/point_ledger.go` | PUT C/points/order | `web/default/src/features/rewards/PointDialogs.tsx` | `TestCanvasPointAllocation`、`TestCanvasMembershipHTTP`、`TestCanvasPriceDynamicMixed` |
| G | 赠送、开关与补偿 | `model/canvas_points.go`、`model/canvas_config.go`、`model/canvas_storage.go` | GET/PUT A/benefits · GET C/points | `web/default/src/features/operation/canvas/Benefits.tsx`、`web/default/src/features/rewards/WalletLink.tsx` | `TestCanvasGiftDays`、`TestCanvasGiftFailureIsolation`、`TestCanvasBenefitsRevision` |
| T | 超市默认值及独立批次 | `model/canvas_shop.go`、`model/canvas_shop_order.go` | GET C/shop · POST C/orders | `web/default/src/features/rewards/shop/Catalog.tsx` | `TestCanvasShopCards`、`TestCanvasShopPayment` |
| N | 五档会员和周期 | `model/canvas_shop.go`、`model/canvas_membership.go` | GET C/shop · GET C/points | `web/default/src/features/rewards/shop/Catalog.tsx` | `TestCanvasShopCards`、`TestCanvasPaidPeriods` |
| W | 个人支付及履约 | `model/canvas_shop_payment.go`、`model/canvas_shop_order.go`、`service/canvas_shop_epay.go` | POST C/shop/quote · POST C/orders · GET C/orders/{id} | `web/default/src/features/rewards/shop/PurchaseConfirm.tsx`、`web/default/src/features/rewards/shop/OrderStatus.tsx` | `TestCanvasShopEpayHTTP`、`TestCanvasShopRecovery`、`TestCanvasShopTerminal` |
| E | 过期与退回 | `model/canvas_settlement.go`、`model/canvas_points.go`、`model/point_ledger.go` | GET C/points/details · GET A/accounts/{id}/flows | `web/default/src/features/rewards/CanvasDetails.tsx`、`web/default/src/features/operation/canvas/Ledger.tsx` | `TestCanvasFailureAfterExpiry`、`TestCanvasPriceVideoReload`、`TestCanvasPointExpiredHistory` |
| H | Web 工作台模型与计费 | `model/canvas_price.go`、`controller/compat_relay.go`、`controller/compat_catalog.go` | GET C/points/rates · GET /v1/modelsinfo/canvas · GET /v1/tasks/{id} | `web/default/src/features/workbench/components/generate-bar.tsx` | `TestCanvasPriceRelay`、`scripts/qa/fixtures/browser.cjs` |
| R | 逐项出厂定价 | `model/canvas_price_defaults.go`、`model/canvas_price.go`、`model/testdata/canvas_prices.csv` | GET A/pricing · GET C/points/rates | `web/default/src/features/operation/canvas/Pricing.tsx` | `TestCanvasCatalogContract` |
| M | 模型配置、重置与锁价 | `model/canvas_price.go`、`model/canvas_precharge.go`、`controller/canvas_price.go` | GET/PUT A/pricing · POST A/pricing/reset | `web/default/src/features/operation/canvas/Pricing.tsx`、`web/default/src/features/operation/canvas/PriceEditor.tsx` | `TestCanvasCatalogContract`、`TestCanvasPriceDynamicMixed`、`TestCanvasPriceCalculation` |
| B | 预扣、计量、扣退及利润 | `model/canvas_precharge.go`、`model/canvas_price_task.go`、`model/canvas_settlement.go`、`service/canvas_price_tokens.go` | POST C/points/quote · POST /v1/{images/generations,video/generations,chat/completions} · GET C/points/charges/{id} | `web/default/src/features/operation/canvas/Ledger.tsx`、`web/default/src/features/rewards/CanvasDetails.tsx` | `TestCanvasPriceCalculation`、`TestCanvasMixedRounding`、`TestCanvasSupplementLedger`、`TestCanvasPriceDynamicMixed`、`TestCanvasMultimodalTokenMeter`、`TestCanvasPartialImageMeter`、`TestCanvasRelayMeterEvidence`、`TestCanvasPriceRequest`、`TestCanvasRequestLimits` |
| I | 注册、登录和邮箱 | `model/canvas_email.go`、`model/local_account.go`、`controller/user.go`、`service/canvas_mail.go` | POST /api/user/{register,verification,login,reset} | `web/default/src/features/auth/sign-in/index.tsx`、`web/default/src/features/auth/sign-up/components/sign-up-form.tsx`、`web/default/src/features/auth/components/mail.tsx` | `TestCanvasMailBinding`、`TestCanvasMailDelivery`、`TestCanvasMailResetHTTP`、`TestCanvasAccountVerification` |
| U | 用户资料与批量操作 | `model/canvas_directory.go`、`controller/canvas_admin.go` | GET/POST A/users | `web/default/src/features/operation/canvas/Directory.tsx` | `TestCanvasDirectoryPermissions`、`TestCanvasMembershipHTTP`、`TestCanvasLivePermissionsHTTP` |
| A | 访问控制与菜单 | `model/canvas_access.go`、`model/canvas_directory.go`、`controller/canvas_admin.go` | GET C/permissions · GET/PUT A/access | `web/default/src/features/operation/canvas/AccessEditor.tsx`、`web/default/src/features/operation/canvas/Directory.tsx` | `TestCanvasDirectoryPermissions`、`TestCanvasMembershipHTTP`、`TestCanvasLivePermissionsHTTP`、`TestCanvasAccessChangeCeiling`、`TestCanvasAccessDefaultsHTTP` |
| Y | 字典和来源约束 | `model/canvas_access.go` | GET/PUT A/access | `web/default/src/features/operation/canvas/AccessEditor.tsx`、`web/default/src/features/operation/canvas/PriceEditor.tsx` | `TestCanvasDirectoryPermissions`、`TestCanvasAccessDefaultsHTTP` |
| J | 操作审计和版本 | `model/canvas_config.go`、`model/canvas_shop_audit.go`、`model/operation_audit.go` | GET /api/operation/admin/audit · PUT A/{access,products,benefits,pricing} | `web/default/src/features/operation/Records.tsx`、`web/default/src/features/operation/RecordDetails.tsx` | `TestCanvasShopPriceAudit`、`TestCanvasDirectoryPermissions`、`TestCanvasBenefitsRevision`、`TestCanvasConfigAuditHTTP` |
| L | 独立使用日志 | `model/canvas_settlement.go`、`controller/canvas_admin.go` | GET A/usage | `web/default/src/features/operation/canvas/Ledger.tsx` | `TestCanvasSupplementLedger`、`TestCanvasFailureAfterExpiry`、`TestCanvasUsageEvidence`、`TestCanvasReadOnlyHTTP` |
| Q | 用户余额和批次 | `model/canvas_account_query.go`、`model/point_ledger.go` | GET A/accounts · GET A/accounts/{id}/batches | `web/default/src/features/operation/canvas/Ledger.tsx` | `TestCanvasSupplementLedger`、`TestCanvasHistoricUnitMigration`、`TestCanvasFailureAfterExpiry`、`TestCanvasReadOnlyHTTP`、`TestCanvasLivePermissionsHTTP`、`TestCanvasAccountReadFilters` |
| F | 逐批流水 | `model/canvas_account_query.go`、`model/canvas_settlement.go`、`model/point_ledger.go` | GET A/accounts/{id}/flows | `web/default/src/features/operation/canvas/Ledger.tsx` | `TestCanvasSupplementLedger`、`TestCanvasFailureAfterExpiry`、`TestCanvasUpgradeAfterDebit`、`TestCanvasAccountReadFilters`、`TestCanvasAccountGenerationHistory` |
| C | 档位、上下架与权益配置 | `model/canvas_shop.go`、`model/canvas_shop_audit.go`、`model/canvas_shop_price.go` | GET/PUT A/products | `web/default/src/features/operation/canvas/Products.tsx`、`web/default/src/features/operation/canvas/ProductEditor.tsx` | `TestCanvasShopConfig`、`TestCanvasShopPriceAudit`、`TestCanvasShopCards`、`TestCanvasShopLegacyProducts` |
| V | 会员管理、权限、容量 | `model/canvas_shop_admin.go`、`model/canvas_membership.go`、`model/canvas_storage.go`、`model/compat_request.go` | GET A/members · GET C/points | `web/default/src/features/operation/canvas/Members.tsx` | `TestCanvasShopEntitlements`、`TestCanvasStorageAdmission`、`TestCanvasStorageUnknown`、`TestCanvasStorageConcurrent`、`TestCanvasShopMemberDirectory`、`TestCanvasShopDelegatedStatus` |
| X | 订阅与本期到期 | `model/canvas_membership.go`、`model/canvas_member_changes.go` | GET A/members/{user}/changes · GET C/points | `web/default/src/features/operation/canvas/Members.tsx` | `TestCanvasPaidPeriods`、`TestCanvasUpgradePeriodCutoff`、`TestCanvasShopRenewal`、`TestCanvasShopMemberTimeline` |
| Z | 续费、查单和解约 | `model/canvas_shop_renewal.go`、`model/canvas_shop_payment.go` | POST C/membership/cancel · GET C/orders/{id} | `web/default/src/features/rewards/shop/index.tsx`、`web/default/src/features/operation/canvas/Members.tsx` | `TestCanvasShopRenewal`、`TestCanvasLegacyCancellation` |
| K | 会员历史记录 | `model/canvas_member_changes.go`、`model/canvas_shop_admin.go` | GET A/members/{user}/changes | `web/default/src/features/operation/canvas/Members.tsx` | `TestCanvasShopAdmin`、`TestCanvasShopRenewal`、`TestCanvasUpgradeAfterDebit`、`TestCanvasShopMemberTimeline`、`TestCanvasReadOnlyHTTP` |
| Upgrade | 会员开通与升档 | `model/canvas_upgrade.go`、`model/canvas_shop_order.go`、`model/canvas_membership.go` | POST C/shop/quote · POST A/users/{user}/shop/quote · POST A/users/{user}/orders | `web/default/src/features/operation/canvas/Members.tsx`、`web/default/src/features/rewards/shop/PurchaseConfirm.tsx` | `TestCanvasUpgradeSevenPeriods`、`TestCanvasUpgradeNoGrant`、`TestCanvasUpgradeAfterDebit`、`TestCanvasShopDelegated`、`TestCanvasShopDelegatedStatus`、`TestCanvasShopMemberDirectory` |
| Shop | 购买与到期记录 | `model/canvas_shop_admin.go`、`model/canvas_shop_payment.go` | GET A/customers · GET A/customers/{user}/purchases · POST A/users/{user}/orders | `web/default/src/features/operation/canvas/Members.tsx` | `TestCanvasShopAdmin`、`TestCanvasShopDelegated`、`TestCanvasShopPayment`、`TestCanvasShopPurchaseHistory`、`TestCanvasReadOnlyHTTP` |
| QA | 验收与非功能指标 | `scripts/qa/run.py`、`scripts/qa/suite.py`、`scripts/qa/trace_field.py`、`scripts/qa/README.md` | bash scripts/qa/run-all.sh | — | `隔离环境预检`、`Go 画布与积分覆盖率门槛`、`跨库离线字段变动核对` |

## 补充证据

- 本轮只统计 Web 页面和服务这些页面的后端。390 和 1440 是同一 Web 应用的两个浏览器视口。独立客户端不参与计算。两份原文的 688 个有效定位项均可映射到 Web 场景，四张参考图按功能与信息核对，沿用现有站点主题。
- [计量、实收和补单核对](../../scripts/qa/suite.py) 对应 U169、A273–274、A359。[使用日志](acceptance/usage-detail-1440.png) 和 [Web 工作台倍率](acceptance/workbench-rate-1440.png) 来自本轮浏览器。
- [付款码状态](../../scripts/qa/fixtures/qr-browser.cjs) 覆盖 [查询失败](acceptance/qr-fixture-unavailable-390.png)、[恢复](acceptance/qr-fixture-recovered-390.png)、[已取消](acceptance/qr-fixture-cancelled-390.png) 和 [管理员超时](acceptance/admin-qr-fixture-expired-1440.png)。本地模拟订单不能证明真实商户已接通。

- 在 [浏览器验收脚本](../../scripts/qa/fixtures/browser.cjs) 中核对 U006、U024–U040 的余额展示、调序、客服入口与 U055–U056 下载。见 [Web 顶栏](acceptance/wallet-1440.png)、[窄屏 Web](acceptance/wallet-390.png)、[客服降级](acceptance/support-1440.png)、[调序](acceptance/order-390.png)。
- [管理端浏览器场景](../../web/default/tests/operation-browser.cjs) 对应 [A077–096 账号状态](acceptance/user-status-1440.png)、[A097–108 角色](acceptance/access-roles-1440.png)、[A131–155 添加字典项](acceptance/ui/dictadd.png)、[A258–277 使用日志](acceptance/usage-detail-1440.png)、[A407–433 流水](acceptance/account-flows-1440.png)、[U076–089 过期筛选](acceptance/expired-filters-1440.png)。
- 附加交互留证包括 [菜单编辑](acceptance/ui/menu.png)、[权限撤回](acceptance/ui/revoked.png)、[窄屏定价](acceptance/ui/pricing_mobileedit.png)、[管理员代购确认](acceptance/ui/adminplansconfirm.png)。独立截图不单独计入一键脚本通过数。
- [登录注册与重置](../../scripts/qa/fixtures/auth-browser.cjs) 对应 A041–071。注册验证、忘记密码、错误链接见 [注册页](acceptance/auth-registration-1440.png)、[邮件申请](acceptance/auth-forgot-1440.png)、[无效链接](acceptance/auth-invalid-link-1440.png)。
- U105–164 的 [超市购买确认](acceptance/purchase-390.png)、[年度会员](acceptance/plans-1440.png)、[升级补差](acceptance/upgrade-390.png)。A489 与 A531 见 [删除受阻](acceptance/member-delete-denied-1440.png)、[最高档限制](acceptance/ui/member-top.png)。
- A312–374 五种定价录入见 [Token](acceptance/pricing-token-1440.png)、[按秒](acceptance/pricing-second-1440.png)、[输入输出](acceptance/pricing-second_io-1440.png)、[视频 Token](acceptance/pricing-video_token-1440.png)、[按张](acceptance/pricing-image-1440.png)。仅 Token 模式另经浏览器验证新增、修改、删除。其他模式有对应计价与目录测试。
- 对应接口和源码见上表。可在 [管理接口测试](../../scripts/qa/mock/admin_test.go)、[会员与超市历史](../../model/canvas_shop_history_test.go)、[结算测试](../../model/canvas_settlement_test.go) 查看具体断言。每项界面证据仅限实际操作部分。

## 用户端

| 编号 | 原文位置 | 需求摘录 | 关联码 | 实际结果 | 剩余阻塞或口径 |
|---|---|---|---|---|---|
| U001 | 段1 | 第三章  产品功能性需求 | P | 索引 | 无独立验收动作 |
| U002 | 段2 | 3.1 积分超市、赠送与会员 | P | 索引 | 无独立验收动作 |
| U003 | 段3 | 3.1.1 涉及页面及功能 | P | 索引 | 无独立验收动作 |
| U004 | 段4 | 会员积分模式页面： | P | 索引 | 无独立验收动作 |
| U005 | 表1行1 | 画布页面功能／介绍 | P | 索引 | 无独立验收动作 |
| U006 | 表1行2 | 顶栏总积分／右上角显示积分合计；悬停展开个人会员与积分余额面板 | P | 已核验 | 见 Web 顶栏、余额浮层和入口跳转浏览器验收 |
| U007 | 表1行3 | 积分管理（积分明细）／个人账户余额分项；已获取 / 已消耗 /已过期 Tab；筛选、下载、分页 | D | 已核验 | 无 |
| U008 | 表1行4 | 积分消耗顺序设置／调整各类积分扣减先后 | O | 已核验 | 无 |
| U009 | 表1行5 | 联系客服／进入客服入口（做成跟云大师一样的，扫码联系客服或者邮件，可配置二维码和联系方式） | S | 已核验 | 浏览器拦截外部图片并核对客服地址与邮件降级，不外发。 |
| U010 | 表1行6 | 会员方案／连续包年 / 连续包季 / 连续包月；各档位卡片明细与开通 | N | 已核验 | 未开通账号从顶栏进入会员页，逐张比对年、季、月五档的价格、权益和开通入口。见 [guest-month-1440](acceptance/guest-month-1440.png) |
| U011 | 表1行7 | 积分超市／各档位通用积分卡 | T | 已核验 | 无 |
| U012 | 表1行8 | 购买确认／在线支付方式并完成付款 | W | 部分核验 | 已验证模拟订单。实际扫码支付、退款和远程关单需商户能力 |
| U013 | 表1行9 | 部分字段管理员可灵活配置／如下文中 | J | 已核验 | 核对两类商品编辑、自动计算和保存回读。按管理端 A463、A564 用下架保留历史数据。见 [plan-editor-1440](acceptance/plan-editor-1440.png) |
| U014 | 段6 | 管理页面（仅管理员可见）： | J | 索引 | 无独立验收动作 |
| U015 | 表2行1 | 管理页面／介绍 | J | 索引 | 无独立验收动作 |
| U016 | 表2行2 | 赠送配置／注册礼的积分数、有效期和开关；每日登录的积分数和开关 | G | 已核验 | 无 |
| U017 | 表2行3 | 积分超市配置／各档名称、充、赠、售价、原价、有效期；可新增、删除档位 | C | 已核验 | 核对两类商品编辑、自动计算和保存回读。按管理端 A463、A564 用下架保留历史数据。见 [plan-editor-1440](acceptance/plan-editor-1440.png) |
| U018 | 表2行4 | 会员方案配置／各档名称、定位、包年/包季/包月现价和划线原价、每期积分、续费价、可用模型和权益；可新增、删除档位 | C | 已核验 | 核对两类商品编辑、自动计算和保存回读。按管理端 A463、A564 用下架保留历史数据。见 [plan-editor-1440](acceptance/plan-editor-1440.png) |
| U019 | 表2行5 | 模型计费配置／各模型基准值、「模型 + 规格」倍率 | M | 已核验 | 无 |
| U020 | 表2行6 | 免费积分单价／扣免费积分时用的单价，默认 ¥0.032，可单独修改 | M | 已核验 | 无 |
| U021 | 段8 | 3.1.2 画布页面 | P | 索引 | 无独立验收动作 |
| U022 | 段9 | 顶部导航栏入口 | P | 索引 | 无独立验收动作 |
| U023 | 表3行1 | 入口名／图标/样式／交互与跳转 | P | 索引 | 无独立验收动作 |
| U024 | 表3行2 | 积分超市／蓝色加号图标 + 文字／点击跳转至「积分超市」页面 | P | 已核验 | 见 Web 顶栏、余额浮层和入口跳转浏览器验收 |
| U025 | 表3行3 | 开通会员／蓝色钻石图标 + 文字／未开通时显示「开通会员」；已开通时显示对应会员等级标识；点击打开会员订阅页面 | P | 已核验 | 见 Web 顶栏、余额浮层和入口跳转浏览器验收 |
| U026 | 表3行4 | 积分余额／闪电图标 + 当前可用总积分数值（如 100）／点击或 Hover 展开下方「详情浮层」 | P | 已核验 | 见 Web 顶栏、余额浮层和入口跳转浏览器验收 |
| U027 | 段13 | 积分余额 | P | 索引 | 无独立验收动作 |
| U028 | 段14 | 总积分与悬停面板 | P | 索引 | 无独立验收动作 |
| U029 | 段15 | 主界面右上角常驻显示总积分（个人账户三类余额合计）。鼠标悬停展开面板，结构如下： | P | 已核验 | 见 Web 顶栏、余额浮层和入口跳转浏览器验收 |
| U030 | 段16 | 个人会员情况 | P | 索引 | 无独立验收动作 |
| U031 | 段17 | 已是会员：展示当前档位名称、到期日或续费状态等摘要。 | P | 已核验 | 隔离会员账户验证顶栏方案、分项与合计，另见 wallet 截图。 |
| U032 | 段18 | 不是会员：展示未开通状态，并提供开通会员入口，点击进入会员方案页。 | P | 已核验 | 未开通账号从顶栏进入会员页，逐张比对年、季、月五档的价格、权益和开通入口。见 [guest-month-1440](acceptance/guest-month-1440.png) |
| U033 | 段19 | 积分余额情况 | P | 索引 | 无独立验收动作 |
| U034 | 段20 | 展示当前可用合计，以及分项（免费积分、会员订购积分、通用充值积分）的余额摘要。 | P | 已核验 | 见 Web 顶栏、余额浮层和入口跳转浏览器验收 |
| U035 | 段21 | 底部入口（三个） | P | 索引 | 无独立验收动作 |
| U036 | 表4行1 | 入口／行为 | P | 索引 | 无独立验收动作 |
| U037 | 表4行2 | 积分管理／进入「积分明细」页 | P | 已核验 | 见 Web 顶栏、余额浮层和入口跳转浏览器验收 |
| U038 | 表4行3 | 积分消耗顺序设置／打开消耗顺序设置（弹层） | O | 已核验 | 从顶栏进入调序及积分明细，核对三类余额、期限、调序持久化和默认顺序。见 [wallet-order-390](acceptance/wallet-order-390.png) |
| U039 | 表4行4 | 联系客服／进入客服入口（做成跟云大师一样的，扫码联系客服或者邮件，可配置二维码和联系方式） | S | 已核验 | 浏览器拦截外部图片并核对客服地址与邮件降级，不外发。 |
| U040 | 段23 | 移开悬停区域后面板收起；点进上述入口后进入对应页面或弹层。 | S | 已核验 | 只核对默认值和配置回显，未访问公网二维码和邮箱 |
| U041 | 段24 | 可配置二维码和联系方式 | S | 已核验 | 只核对默认值和配置回显，未访问公网二维码和邮箱 |
| U042 | 段26 | 积分管理 | D | 索引 | 无独立验收动作 |
| U043 | 段27 | 从悬停面板「积分管理」进入积分明细页。页面标题为积分明细。 | D | 已核验 | 从顶栏进入调序及积分明细，核对三类余额、期限、调序持久化和默认顺序。见 [wallet-order-390](acceptance/wallet-order-390.png) |
| U044 | 段28 | 账户与余额（页头） | D | 索引 | 无独立验收动作 |
| U045 | 段29 | 明确标注个人账户（后续再细化其他账户）。 | D | 已核验 | 浏览器在桌面和窄屏断言“个人账户”可见。 |
| U046 | 段30 | 展示当前账户积分余额合计。 | D | 已核验 | 无 |
| U047 | 段31 | 分项余额只展示三类： | D | 已核验 | 无 |
| U048 | 表5行1 | 分项／说明 | D | 索引 | 无独立验收动作 |
| U049 | 表5行2 | 会员订购积分／当前会员周期内还没用完的订购积分 | D | 已核验 | 无 |
| U050 | 表5行3 | 通用充值积分／通用积分卡还没到期的积分之和 | D | 已核验 | 无 |
| U051 | 表5行4 | 免费积分／注册礼、每日登录 | D | 已核验 | 无 |
| U052 | 段33 | 各分项独立加减；扣减、退回、清零只改对应分项并刷新合计。 | D | 已核验 | 无 |
| U053 | 段34 | 余额区下方三个 Tab：已获取 / 已消耗/已过期，默认打开已获取。 | D | 已核验 | 无 |
| U054 | 段35 | 已获取 | D | 索引 | 无独立验收动作 |
| U055 | 段36 | 筛选：可选择日期。 | D | 已核验 | 无 |
| U056 | 段37 | 操作：下载明细；列表分页。 | D | 已核验 | 无 |
| U057 | 段38 | 无数据时展示空状态（如「暂无数据」）。 | D | 已核验 | 真实日期筛选返回 0，检查空状态、表格和翻页及下载禁用。见 [empty-earned-390](acceptance/empty-earned-390.png) |
| U058 | 表6行1 | 表头／含义 | D | 索引 | 无独立验收动作 |
| U059 | 表6行2 | 获取时间／积分到账时间 | D | 已核验 | 无 |
| U060 | 表6行3 | 获取来源／如开通会员、积分充值、注册礼、每日登录、等 | D | 已核验 | 无 |
| U061 | 表6行4 | 获取详情／档位名称、加赠说明等摘要 | D | 已核验 | 无 |
| U062 | 表6行5 | 积分生效时间／该笔积分开始可用的时间 | D | 已核验 | 无 |
| U063 | 表6行6 | 积分到期时间／该笔积分到期清零时间；当日有效写当日结束时间 | D | 已核验 | 无 |
| U064 | 表6行7 | 积分值／本笔到账积分数（正数） | D | 已核验 | 无 |
| U065 | 段40 | 已消耗 | D | 索引 | 无独立验收动作 |
| U066 | 段41 | 筛选：可选择日期、任务类型、模型。 | D | 已核验 | 无 |
| U067 | 段42 | 操作：下载明细；列表分页。 | D | 已核验 | 无 |
| U068 | 段43 | 无数据时展示空状态。 | D | 已核验 | 真实日期筛选返回 0，检查空状态、表格和翻页及下载禁用。见 [empty-spent-390](acceptance/empty-spent-390.png) |
| U069 | 表7行1 | 表头／含义 | D | 索引 | 无独立验收动作 |
| U070 | 表7行2 | 消耗时间／扣减发生时间 | D | 已核验 | 无 |
| U071 | 表7行3 | 任务类型／如图片生成、视频生成、文本、音频、批量任务等 | D | 已核验 | 无 |
| U072 | 表7行4 | 项目名称／画布项目名称 | D | 已核验 | 无 |
| U073 | 表7行5 | 任务详情／规格与用量摘要，如 720P · 5秒 | D | 已核验 | 无 |
| U074 | 表7行6 | 任务 ID／本次生成任务标识，便于排查 | D | 已核验 | 无 |
| U075 | 表7行7 | 消耗积分／本笔扣减积分数（展示为消耗量） | D | 已核验 | 无 |
| U076 | 段45 | 已过期 | D | 索引 | 无独立验收动作 |
| U077 | 段46 | 筛选：可选择日期、任务类型、模型。 | D | 已核验 | 无 |
| U078 | 段47 | 操作：下载明细；列表分页。 | D | 已核验 | 无 |
| U079 | 段48 | 无数据时展示空状态。 | D | 已核验 | 真实日期筛选返回 0，检查空状态、表格和翻页及下载禁用。见 [empty-expired-390](acceptance/empty-expired-390.png) |
| U080 | 表8行1 | 表头／含义 | D | 索引 | 无独立验收动作 |
| U081 | 表8行2 | 消耗时间／扣减发生时间 | D | 已核验 | 无 |
| U082 | 表8行3 | 任务类型／如图片生成、视频生成、文本、音频、批量任务等 | D | 已核验 | 无 |
| U083 | 表8行4 | 项目名称／画布项目名称 | D | 已核验 | 无 |
| U084 | 表8行5 | 任务详情／规格与用量摘要，如 720P · 5秒 | D | 已核验 | 过期退回任务摘要由 TestCanvasFailureAfterExpiry 和 TestCanvasMembershipHTTP 验证。界面使用展示夹具，CSV 用真实接口。见 [expired-task-fixture-390](acceptance/expired-task-fixture-390.png) |
| U085 | 表8行6 | 任务 ID／本次生成任务标识，便于排查 | D | 已核验 | 无 |
| U086 | 表8行7 | 消耗积分／本笔扣减积分数（展示为消耗量） | D | 已核验 | 无 |
| U087 | 段50 | 下载明细导出当前 Tab、当前筛选条件下的数据。 | D | 已核验 | 无 |
| U088 | 段51 | 分页每页条数由实现约定，需展示总数或页码。 | D | 已核验 | 无 |
| U089 | 段52 | 流水与分项一致：到账记入「已获取」，扣减记入「已消耗」；失败退回在已消耗侧冲正或记退回明细（实现时保持余额正确）。每日登录到账与次日清零：到账在已获取；清零可记已消耗或单独清零类型，余额与分项一致即可。 | D | 已核验 | 无 |
| U090 | 段53 | 消耗顺序： | O | 索引 | 无独立验收动作 |
| U091 | 段54 | 一次扣积分先按类别顺序扣。某一类的余额扣完，再扣下一类。用户可以改类别先后。同一类别里，先扣到期日更早的。到期日相同的，先扣更早购买或更早发放的那一笔。默认类别顺序： | O | 已核验 | 无 |
| U092 | 段55 | 免费积分 | O | 已核验 | 无 |
| U093 | 段56 | 会员订购积分 | O | 已核验 | 无 |
| U094 | 段57 | 通用充值积分 | O | 已核验 | 无 |
| U095 | 段58 | 免费积分里，每日登录当天到期，先于还没到期的注册礼。通用充值积分按每一笔购买分开记，先看到期日，再看购买先后。会员订购积分按每一期到账分开记，先看到期日，再看到账先后。 | O | 已核验 | 无 |
| U096 | 段59 | 积分明细按实际扣到的每一笔流水要分开记，每条写清扣了多少、来自哪一笔、那一笔原来的到期日。失败退回时，退回这些笔，到期日仍是原来的到期日。 | O | 已核验 | 无 |
| U097 | 段60 | 顶栏悬停面板提供「积分消耗顺序设置」入口。右上角有恢复默认顺序按钮。说明文案：您可自定义积分的消耗顺序，每大类内优先消耗最早到期的积分。列表按当前顺序展示每一类的剩余积分和有效期说明。用户点「调整顺序… | O | 已核验 | 从顶栏进入调序及积分明细，核对三类余额、期限、调序持久化和默认顺序。见 [wallet-order-390](acceptance/wallet-order-390.png) |
| U098 | 段61 | 赠送（注册礼 + 每日登录） | G | 索引 | 无独立验收动作 |
| U099 | 段62 | 免费积分含注册礼和每日登录，流水里写清事由。 | G | 已核验 | 无 |
| U100 | 段63 | 注册礼 | G | 索引 | 无独立验收动作 |
| U101 | 段64 | 新用户注册成功后获得一次赠送。默认发放 80 积分，有效期 31 天。到期未用完的部分清零。每个用户只发一次。管理员可配置积分数、有效期、打开关闭此功能 | G | 已核验 | 无 |
| U102 | 段65 | 每日登录 | G | 索引 | 无独立验收动作 |
| U103 | 段66 | 用户每个自然日首次登录，发放 20 积分，计入免费积分，仅当日有效，次日 0 点清零。当天已领过则不再发。管理员可配置每日登录积分数、打开关闭此功能 | G | 已核验 | 无 |
| U104 | 段67 | 积分超市 | T | 索引 | 无独立验收动作 |
| U105 | 段69 | 每张卡展示：档位名称、到账积分、「充」和「赠」的构成、售价、原价、立省金额、购买按钮、有效期。立省金额等于原价减去售价。 | T | 已核验 | 无 |
| U106 | 段70 | 每档位的以下字段都可由管理员配置：档位名称、「充」和「赠」的构成、售价、原价、有效期、有效期  可配置，并且可以新增、删除档位。到账积分（=充+赠）、立省金额   由系统自动生成 | T | 已核验 | 核对两类商品编辑、自动计算和保存回读。按管理端 A463、A564 用下架保留历史数据。见 [plan-editor-1440](acceptance/plan-editor-1440.png) |
| U107 | 段71 | 标题下说明：全模型可用，2年有效。买到的积分计入通用充值积分。 | T | 已核验 | 无 |
| U108 | 表9行1 | 档位／到账积分／充／赠／售价／原价／立省／有效期 | T | 索引 | 无独立验收动作 |
| U109 | 表9行2 | 重度创作／180,000／90,000／90,000／¥5,999／¥11,999／¥6,000／2 年 | T | 已核验 | 无 |
| U110 | 表9行3 | 无忧创作／450,000／225,000／225,000／¥14,999／¥29,999／¥15,000／2 年 | T | 已核验 | 无 |
| U111 | 表9行4 | 轻量尝鲜／11,250／7,500／3,750／¥499／¥749／¥250／2 年 | T | 已核验 | 无 |
| U112 | 表9行5 | 日常创作／22,500／15,000／7,500／¥999／¥1,499／¥500／2 年 | T | 已核验 | 无 |
| U113 | 表9行6 | 项目启动／45,000／30,000／15,000／¥1,999／¥2,999／¥1,000／2 年 | T | 已核验 | 无 |
| U114 | 表9行7 | 高频创作／67,500／45,000／22,500／¥2,999／¥4,499／¥1,500／2 年 | T | 已核验 | 无 |
| U115 | 段73 | 每次购买到账积分=「充 + 赠」。赠送部分支付金额为 0，和充的部分写在同一笔到账流水里。确认页写明充、赠和实际到账积分。 | T | 已核验 | 无 |
| U116 | 段74 | 多次购买积分，进行叠加，分别记录积分的有效期。 | T | 已核验 | 无 |
| U117 | 段75 | 支付成功后积分立即到账，从到账时刻起算有效期。到期未用完的部分清零。会员到期后，已经买到的通用积分卡仍用到它自己的有效期。 | T | 已核验 | 无 |
| U118 | 段76 | 开通会员 | N | 索引 | 无独立验收动作 |
| U119 | 段77 | 会员方案页顶部三个续费方式页签： | N | 索引 | 无独立验收动作 |
| U120 | 表10行1 | 续费方式／扣款与周期／积分发放 | N | 索引 | 无独立验收动作 |
| U121 | 表10行2 | 连续包年／一次支付约 12 期费用，订阅约 365 天；可取消自动续费／订阅期内按 31 天一期发放， 12 期 | N | 已核验 | 采用 A494 的 31 × 12 天。 |
| U122 | 表10行3 | 连续包季／一次支付约 3 期费用，订阅约 92 天；到期自动续扣，可取消／订阅期内按 31 天一期发放， 3 期 | N | 已核验 | 采用 A494 的 31 × 3 天。 |
| U123 | 表10行4 | 连续包月／一次支付 1 期费用，订阅约 31 天；到期自动续扣，可取消／开通时发本期 1 期；续扣成功后再发下一期 | N | 已核验 | 无 |
| U124 | 段79 | 列表页主推展示连续包年活动价。连续包季、连续包月的实付现价与划线原价以开通时结算页为准。卡片上的「折合 ¥xx/月」= 年付现价 ÷ 12，只供对比，不是连续包月售价。连续包年折合月均最低，连续包月折… | N | 已核验 | 无 |
| U125 | 段80 | 会员在订阅有效期内，按 31 天一期 发放积分。每一期自到账时刻起 31 天内有效；到期未用完的清零。 | N | 已核验 | 无 |
| U126 | 段81 | 五档卡片共用展示结构 | N | 索引 | 无独立验收动作 |
| U127 | 段82 | 每张卡展示：档位名称、定位标签、现价/年/月/日、划线原价、立省、1 积分参考单价、每期积分、1年/1季/1月多少钱、可用模型、可用权益（并发、云端存储）、「立即开通」。 | N | 已核验 | 无 |
| U128 | 段83 | 活动变价时，每档位的以下字段都可由管理员配置：档位名称、定位标签、现价 / 年/月/日、划线原价、每期积分、可用模型、可用权益，并且可以新增、删除档位。立省、1积分单价、1年/1季/1月多少钱   由… | N | 已核验 | 核对两类商品编辑、自动计算和保存回读。按管理端 A463、A564 用下架保留历史数据。见 [plan-editor-1440](acceptance/plan-editor-1440.png) |
| U129 | 段84 | 连续包年售价与积分 | N | 索引 | 无独立验收动作 |
| U130 | 表11行1 | 会员／定位标签／现价 / 年／原价 / 年／立省／每期积分／1 积分=¥XXX／¥XXX/年／次年续费¥XXX／可用模型／可用权益 | N | 索引 | 无独立验收动作 |
| U131 | 表11行2 | 标准版／新手尝鲜／¥569／¥729／¥160／1,500／¥0.032／¥47／¥599／／5个并发任务云端存储空间10GB | N | 已核验 | 无 |
| U132 | 表11行3 | 进阶版／日常使用／¥1,199／¥2,199／¥1,000／4,600／¥0.022／¥100／¥1,799／／8个并发任务云端存储空间20GB | N | 已核验 | 无 |
| U133 | 表11行4 | 高级版／工作常用／¥3,899／¥7,399／¥3,500／16,300／¥0.020／¥325／¥5,099／／11个并发任务云端存储空间30GB | N | 已核验 | 无 |
| U134 | 表11行5 | 豪华版／专业必选／¥6,699／¥14,999／¥8,300／32,800／¥0.017／¥558／¥7,399／／20个并发任务云端存储空间50GB | N | 已核验 | 无 |
| U135 | 表11行6 | 至尊版／全能创作／¥16,999／¥40,999／¥24,000／92,000／¥0.015／¥1,417／一次性付费（不再按年续）／／30个并发任务云端存储空间60GB | N | 已核验 | 无 |
| U136 | 段86 | 1 积分单价以会员卡面展示为准。折合每月 = 年付现价 ÷ 12。1 积分单价=年付现价 ÷ 12 ÷ 每期积分。改价只影响新的开通与续费；已经生效的订阅保持开通时的每期积分与权益。 | N | 已核验 | 无 |
| U137 | 段87 | 连续包季售价与积分 | N | 索引 | 无独立验收动作 |
| U138 | 段88 | 可用模型、可用权限默认同包年 | N | 已核验 | 未开通账号从顶栏进入会员页，逐张比对年、季、月五档的价格、权益和开通入口。见 [guest-month-1440](acceptance/guest-month-1440.png) |
| U139 | 表12行1 | 会员／定位标签／现价 / 季／原价 / 季／立省／每期积分／1 积分=¥XXX／¥XXX/月／次季续费¥XXX／可用模型／可用权益 | N | 索引 | 无独立验收动作 |
| U140 | 表12行2 | 标准版／新手尝鲜／¥179／¥189／¥10／1,500／¥0.04／¥60／¥189／／ | N | 已核验 | 无 |
| U141 | 表12行3 | 进阶版／日常使用／¥499／¥559／¥60／4,600／¥0.036／¥166／¥559／／ | N | 已核验 | 无 |
| U142 | 表12行4 | 高级版／工作常用／¥1,599／¥1,899／¥300／16,300／¥0.033／¥533／¥1,899／／ | N | 已核验 | 无 |
| U143 | 表12行5 | 豪华版／专业必选／¥2,699／¥3,499／¥800／32,800／¥0.027／¥900／¥3,499／／ | N | 已核验 | 无 |
| U144 | 表12行6 | 至尊版／全能创作／¥6,699／¥8,999／¥2,300／92,000／¥0.024／¥2,233／¥8,999／／ | N | 已核验 | 无 |
| U145 | 段90 | 连续包月售价与积分 | N | 索引 | 无独立验收动作 |
| U146 | 段91 | 可用模型、可用权限默认同包年 | N | 已核验 | 未开通账号从顶栏进入会员页，逐张比对年、季、月五档的价格、权益和开通入口。见 [guest-month-1440](acceptance/guest-month-1440.png) |
| U147 | 表13行1 | 会员／定位标签／现价 / 月／原价 / 月／立省／每期积分／1 积分=¥XXX／次月续费¥XXX／可用模型／可用权益 | N | 索引 | 无独立验收动作 |
| U148 | 表13行2 | 标准版／新手尝鲜／¥66／¥66／¥0／1,500／¥0.044／¥66／／ | N | 已核验 | 无 |
| U149 | 表13行3 | 进阶版／日常使用／¥199／¥199／¥0／4,600／¥0.043／¥199／／ | N | 已核验 | 无 |
| U150 | 表13行4 | 高级版／工作常用／¥649／¥669／¥20／16,300／¥0.04／¥669／／ | N | 已核验 | 无 |
| U151 | 表13行5 | 豪华版／专业必选／¥1,199／¥1,299／¥100／32,800／¥0.037／¥1,299／／ | N | 已核验 | 无 |
| U152 | 表13行6 | 至尊版／全能创作／¥3,099／¥3,569／¥470／92,000／¥0.034／¥3,569／／ | N | 已核验 | 无 |
| U153 | 段93 | 未开通会员时：云端存储 3GB；并发生成低于标准版并可能排队；每日登录 20 积分仍可领取。 | V | 已核验 | 无 |
| U154 | 段94 | 同一时间只有一档画布会员生效： | Upgrade | 已核验 | 无 |
| U155 | 段95 | 已有更高档时，低档以及本档位的购买按钮不可用，并在页面正中央Toast 轻提示“当前已是XXX哪一档，不可购买XXX哪一档”，显示 3 秒后自动消失。 | Upgrade | 已核验 | 无 |
| U156 | 段96 | 购买更高档并支付成功后，资格立即改为高档，之后按高档发放每期积分与权益，计算差价收费，订阅到期日不变。当前这一期里低档已经发出、还没用完的积分清空。 | Upgrade | 已核验 | 无 |
| U157 | 段97 | 用户可在到期前取消自动续费；取消后当期权益用到订阅结束日，到期不再扣款、不再发新期积分。 | Z | 已核验 | TestCanvasShopRenewal 验证模拟解约后保留当期权益及到期停止扣款。网页仅模拟开关展示，正式代扣禁用。见 [renewal-fixture-390](acceptance/renewal-fixture-390.png) |
| U158 | 段98 | 标准版～豪华版次年按上表续费价续；包年的 至尊版为一次性付费，不适用「次年续费」。 | Z | 已核验 | 验证模拟签约和扣款状态机。正式自动续费、代扣和解约待渠道支持 |
| U159 | 段99 | 怎么付款 | W | 索引 | 无独立验收动作 |
| U160 | 段100 | 买会员或积分超市里的一档，使用在线支付。确认页写明商品信息以及订单明细、支付方式： | W | 已核验 | 已验服务端报价、订单确认和模拟支付回调。 |
| U161 | 段101 | 商品信息：续费方式（连续包年 / 包季 / 包月）、档位名称、支付金额、现价与原价、算出的一个月价格 XXX元/月、每期积分和充、赠各自多少 | W | 已核验 | 见积分超市确认与年度会员升级截图。正式代扣未开启。 |
| U162 | 段102 | 订单明细：积分数量、续费信息、商品原价、优惠金额、应付金额（如有，显示：次年/季/月 按¥XXX/年/季/月 可随时取消；如没有，显示：本订单为一次性支付，后续不会产生自动代扣） | W | 已核验 | 见积分超市确认与年度会员升级截图。正式代扣未开启。 |
| U163 | 段103 | 支付方式：请使用XXX扫码支付，XX：XX：XX后二维码失效（默认15分钟有效） | W | 部分核验 | [个人支付](acceptance/qr-fixture-1440.png) 已核对 15 分钟倒计时、查单失败撤码、刷新及超时。使用不可付款测试码，真实渠道仅提供托管表单。 |
| U164 | 段104 | 支付成功前，积分余额不变。支付成功后，积分按该档到账，支付金额按这次售价记一次。用户取消或支付失败，积分不变，不收款。同一笔支付重复成功时，积分只到账一次，售价只收一次。 | W | 已核验 | 已验证模拟订单。实际扫码支付、退款和远程关单需商户能力 |
| U165 | 段105 | 到期 | X | 索引 | 无独立验收动作 |
| U166 | 段106 | 会员某一期到期后，该期没花完的会员订购积分清零。订阅整体结束后，不再发放，当期剩余到期仍清零。通用充值积分和免费积分用到各自的有效期为止，到期只扣减对应分项。每日登录在每天 24:00（次日 0 点）… | X | 已核验 | 无 |
| U167 | 段107 | 失败退回 | E | 索引 | 无独立验收动作 |
| U168 | 段108 | 生成失败时，把这一次已经扣掉的积分退回扣减时的那几笔，沿用原来的到期日。退回后若那一笔已经到期，随到期清零，不再变成新的可用积分。 | E | 已核验 | 无 |
| U169 | 段109 | 批量里部分镜头失败时，成功的镜头保持已扣积分，只退失败镜头已经扣掉的积分。 | B | 已核验 | TestCanvasRelayMeterEvidence 验证 Web 后端两张图片一成一败，实扣 7 分、退 7 分，缺项保留待核。独立镜头分别按请求号结算。 |
| U170 | 段110 | 画布模型倍率设置 | H | 索引 | 无独立验收动作 |
| U171 | 段111 | 用户在画布节点上选择模型时，模型名称旁新增展示该模型当前倍率（如 1.2x），倍率只影响这次生成扣多少积分，不改变模型能力。 | H | 已核验 | 在 Web 主图设计页核对已授权模型、已选值与展开选项旁的 1×，价表不增加授权。见 [workbench-rate-1440](acceptance/workbench-rate-1440.png) |
| U172 | 段112 | 每个模型的「模型 + 规格」倍率、模型基准值（模型基础计费价格） 都可由管理员 单独灵活配置，可随时修改，配置页需要根据平台的模型变化（平台新增模型时，配置页面也需要同步更新）。改倍率只影响之后新开始… | H | 已核验 | 按 A320 同一模型一个倍率，各规格独立基价。TestCanvasSpecificationRates、默认价表和试算验证本仓配置，未调真实上游。见 [pricing-audio-1440](acceptance/pricing-audio-1440.png) |
| U173 | 表14行1 | 类型／规格 （有的模型也不区分规格） | H | 索引 | 无独立验收动作 |
| U174 | 表14行2 | 视频／480P ，720P ，1080P | H | 已核验 | 按 A320 同一模型一个倍率，各规格独立基价。TestCanvasSpecificationRates、默认价表和试算验证本仓配置，未调真实上游。见 [pricing-audio-1440](acceptance/pricing-audio-1440.png) |
| U175 | 表14行3 | 图片／1.5K ，2K，3K | H | 已核验 | 按 A320 同一模型一个倍率，各规格独立基价。TestCanvasSpecificationRates、默认价表和试算验证本仓配置，未调真实上游。见 [pricing-audio-1440](acceptance/pricing-audio-1440.png) |
| U176 | 表14行4 | 音频／8k ，16k，24k ，48k | H | 已核验 | 按 A320 同一模型一个倍率，各规格独立基价。TestCanvasSpecificationRates、默认价表和试算验证本仓配置，未调真实上游。见 [pricing-audio-1440](acceptance/pricing-audio-1440.png) |
| U177 | 表14行5 | 文本／ | H | 已核验 | 按 A320 同一模型一个倍率，各规格独立基价。TestCanvasSpecificationRates、默认价表和试算验证本仓配置，未调真实上游。见 [pricing-audio-1440](acceptance/pricing-audio-1440.png) |
| U178 | 段114 | 模型基准值 | R | 索引 | 无独立验收动作 |
| U179 | 段115 | （基准值按照云大师卡片上的原价） | R | 索引 | 无独立验收动作 |
| U180 | 表15行1 | 模型／基准值 | R | 索引 | 无独立验收动作 |
| U181 | 表15行2 | doubao-seedance-2.0-fast／480p、720p：不含视频输入 ¥37，含视频输入 ¥22/1M | R | 已核验 | 无 |
| U182 | 表15行3 | doubao-seedance-2.0-mini／480p、720p：不含视频输入 ¥23，含视频输入 ¥14/1M | R | 已核验 | 无 |
| U183 | 表15行4 | dreamina-seedance-2.5／480p、720p：不含视频输入 ¥70，含视频输入 ¥42/1M；1080p：不含视频输入 ¥77，含视频输入 ¥46/1M | R | 已核验 | 无 |
| U184 | 表15行5 | dreamina-seedance-2.5-flash／480p、720p：不含视频输入 ¥46，含视频输入 ¥28/1M | R | 已核验 | 无 |
| U185 | 表15行6 | dreamina-seedance-2.0／480p、720p：不含视频输入 ¥46，含视频输入 ¥28/1M；1080p：不含视频输入 ¥51，含视频输入 ¥31/1M；4k：不含视频输入 ¥26，… | R | 已核验 | 无 |
| U186 | 表15行7 | dreamina-seedance-2.0-fast／480p、720p：不含视频输入 ¥37，含视频输入 ¥22/1M | R | 已核验 | 无 |
| U187 | 表15行8 | dreamina-seedance-2.0-mini／480p、720p：不含视频输入 ¥23，含视频输入 ¥14/1M | R | 已核验 | 无 |
| U188 | 表15行9 | gemini-4-carbon／输入 ¥29.2/1M，输出 ¥146/1M，缓存 ¥1.46/1M | R | 已核验 | 无 |
| U189 | 表15行10 | gemini-4-hydrogen／输入 ¥10.95/1M，输出 ¥54.75/1M，缓存 ¥0.5475/1M | R | 已核验 | 无 |
| U190 | 表15行11 | gemini-4-neon／输入 ¥21.9/1M，输出 ¥109.5/1M，缓存 ¥1.095/1M | R | 已核验 | 无 |
| U191 | 表15行12 | gemini-3.1-flash-image／输入 ¥3.65/1M，输出 ¥438/1M，缓存 ¥102.2/1M | R | 已核验 | 无 |
| U192 | 表15行13 | gemini-3-pro-image／输入 ¥14.6/1M，输出 ¥876/1M，缓存 ¥102.2/1M | R | 已核验 | 无 |
| U193 | 表15行14 | glm-5.4／输入 ¥8/1M，输出 ¥28/1M，缓存 ¥2/1M | R | 已核验 | 无 |
| U194 | 表15行15 | glm-5.3／输入 ¥8/1M，输出 ¥28/1M，缓存 ¥2/1M | R | 已核验 | 无 |
| U195 | 表15行16 | gpt-6.3-astra／输入 ¥58.4/1M，输出 ¥292/1M，缓存 ¥2.92/1M，缓存写入 ¥146/1M | R | 已核验 | 无 |
| U196 | 表15行17 | gpt-6.2-astra／输入 ¥58.4/1M，输出 ¥292/1M，缓存 ¥2.92/1M，缓存写入 ¥146/1M | R | 已核验 | 无 |
| U197 | 表15行18 | gpt-6.2-sol／输入 ¥14.6/1M，输出 ¥73/1M，缓存 ¥0.73/1M，缓存写入 ¥36.5/1M | R | 已核验 | 无 |
| U198 | 表15行19 | gpt-6.1-sol／输入 ¥14.6/1M，输出 ¥73/1M，缓存 ¥0.73/1M，缓存写入 ¥36.5/1M | R | 已核验 | 无 |
| U199 | 表15行20 | gpt-6-astra／输入 ¥73/1M，输出 ¥365/1M，缓存 ¥7.3/1M，缓存写入 ¥182.5/1M | R | 已核验 | 无 |
| U200 | 表15行21 | gpt-image-2.5-flare／输入 ¥58.4/1M，输出 ¥219/1M，缓存 ¥14.6/1M | R | 已核验 | 无 |
| U201 | 表15行22 | gpt-image-2.5-sunburst／输入 ¥58.4/1M，输出 ¥219/1M，缓存 ¥14.6/1M | R | 已核验 | 无 |
| U202 | 表15行23 | grok-4.7／输入 ¥29.2/1M，输出 ¥87.6/1M，缓存 ¥7.3/1M | R | 已核验 | 无 |
| U203 | 表15行24 | grok-4.6／输入 ¥29.2/1M，输出 ¥87.6/1M，缓存 ¥7.3/1M | R | 已核验 | 无 |
| U204 | 表15行25 | qwen4-max／输入 ¥10/1M，输出 ¥30/1M，缓存 ¥0.5/1M，缓存写入 ¥20/1M | R | 已核验 | 无 |
| U205 | 表15行26 | qwen3.8-max／输入 ¥12/1M，输出 ¥36/1M，缓存 ¥1.5/1M，缓存写入 ¥15/1M | R | 已核验 | 无 |
| U206 | 表15行27 | qwen3.8-flash／输入 ¥0.8/1M，输出 ¥2.7/1M，缓存 ¥0.1/1M，缓存写入 ¥1.25/1M | R | 已核验 | 无 |
| U207 | 表15行28 | wan3.0-video／480p ¥0.3/秒，720p ¥0.6/秒，1080p ¥1.2/秒 | R | 已核验 | 无 |
| U208 | 表15行29 | happywan／480p 输入价格 ¥0.3、输出价格 ¥0.3/秒；720p 输入价格 ¥0.6、输出价格 ¥0.6/秒；1080p 输入价格 ¥1.2、输出价格 ¥1.2/秒 | R | 已核验 | 无 |
| U209 | 表15行30 | kimi-k3.1-pro／输入 ¥13/1M，输出 ¥68/1M，缓存 ¥1.3/1M，缓存写入 ¥13/1M | R | 已核验 | 无 |
| U210 | 表15行31 | kimi-k3／输入 ¥20/1M，输出 ¥100/1M，缓存 ¥2/1M，缓存写入 ¥20/1M | R | 已核验 | 无 |
| U211 | 表15行32 | MiniMax-M4／输入 ¥5/1M，输出 ¥20/1M，缓存 ¥0.3/1M | R | 已核验 | 无 |
| U212 | 表15行33 | claude-opus-5-5／输入 ¥29.2/1M，输出 ¥146/1M，缓存 ¥1.46/1M，缓存写入 ¥36.5/1M | R | 已核验 | 无 |
| U213 | 表15行34 | claude-sonnet-5-5／输入 ¥14.6/1M，输出 ¥73/1M，缓存 ¥0.73/1M，缓存写入 ¥18.25/1M | R | 已核验 | 无 |
| U214 | 表15行35 | claude-fable-5-2／输入 ¥58.4/1M，输出 ¥292/1M，缓存 ¥1.46/1M，缓存写入 ¥73/1M | R | 已核验 | 无 |
| U215 | 表15行36 | claude-fable-5-1／输入 ¥73/1M，输出 ¥365/1M，缓存 ¥1.825/1M，缓存写入 ¥91.25/1M | R | 已核验 | 无 |
| U216 | 表15行37 | claude-opus-5／输入 ¥36.5/1M，输出 ¥182.5/1M，缓存 ¥3.65/1M，缓存写入 ¥45.625/1M | R | 已核验 | 无 |
| U217 | 表15行38 | claude-sonnet-5／输入 ¥14.6/1M，输出 ¥73/1M，缓存 ¥1.46/1M，缓存写入 ¥18.25/1M | R | 已核验 | 无 |
| U218 | 表15行39 | deepseek-v4.1-flash／输入 ¥2/1M，输出 ¥8/1M，缓存 ¥0.04/1M | R | 已核验 | 无 |
| U219 | 表15行40 | doubao-seedream-5-5／输入图单价 ¥0.05/图片，输出图单价 ¥0.23/图片 | R | 已核验 | 无 |
| U220 | 表15行41 | doubao-seedream-5-0-pro／输入图单价 ¥0.02/图片，输出图单价 ¥0.3/图片 | R | 已核验 | 无 |
| U221 | 表15行42 | doubao-seedream-5-0-flash／输入图单价 ¥0/图片，输出图单价 ¥0.12/图片 | R | 已核验 | 无 |
| U222 | 表15行43 | doubao-seedance-2.5／480p、720p：不含视频输入 ¥70，含视频输入 ¥42/1M；1080p：不含视频输入 ¥77，含视频输入 ¥46/1M | R | 已核验 | 无 |
| U223 | 表15行44 | doubao-seedance-2.5-flash／480p、720p：不含视频输入 ¥46，含视频输入 ¥28/1M | R | 已核验 | 无 |
| U224 | 表15行45 | doubao-seed-2.1-pro／输入 ¥6/1M，输出 ¥30/1M，缓存 ¥1.2/1M，缓存写入 ¥0.017/1M | R | 已核验 | 无 |
| U225 | 表15行46 | doubao-seed-2.1-lite／输入 ¥0.8/1M，输出 ¥2.7/1M，缓存 ¥0.16/1M，缓存写入 ¥0.017/1M | R | 已核验 | 无 |
| U226 | 表15行47 | doubao-seedance-2.0／480p、720p：不含视频输入 ¥46，含视频输入 ¥28/1M；1080p：不含视频输入 ¥51，含视频输入 ¥31/1M；4k：不含视频输入 ¥26，含视… | R | 已核验 | 无 |
| U227 | 段117 | 默认倍率（模型 + 规格） | R | 索引 | 无独立验收动作 |
| U228 | 段118 | （默认按照云大师模型的折扣） | R | 索引 | 无独立验收动作 |
| U229 | 表16行1 | 模型／规格／倍率 | R | 索引 | 无独立验收动作 |
| U230 | 表16行2 | gemini-4-carbon／不区分／0.5 | R | 已核验 | 无 |
| U231 | 表16行3 | gemini-4-hydrogen／不区分／0.5 | R | 已核验 | 无 |
| U232 | 表16行4 | gemini-4-neon／不区分／0.5 | R | 已核验 | 无 |
| U233 | 表16行5 | gpt-6.3-astra／不区分／0.5 | R | 已核验 | 无 |
| U234 | 表16行6 | gpt-6.2-astra／不区分／0.5 | R | 已核验 | 无 |
| U235 | 表16行7 | gpt-6.2-sol／不区分／0.5 | R | 已核验 | 无 |
| U236 | 表16行8 | gpt-6.1-sol／不区分／0.5 | R | 已核验 | 无 |
| U237 | 表16行9 | gpt-6-astra／不区分／0.5 | R | 已核验 | 无 |
| U238 | 表16行10 | grok-4.7／不区分／0.4 | R | 已核验 | 无 |
| U239 | 表16行11 | grok-4.6／不区分／0.4 | R | 已核验 | 无 |
| U240 | 表16行12 | claude-opus-5-5／不区分／0.6 | R | 已核验 | 无 |
| U241 | 表16行13 | claude-sonnet-5-5／不区分／0.6 | R | 已核验 | 无 |
| U242 | 表16行14 | claude-fable-5-2／不区分／0.6 | R | 已核验 | 无 |
| U243 | 表16行15 | claude-fable-5-1／不区分／0.6 | R | 已核验 | 无 |
| U244 | 表16行16 | claude-opus-5／不区分／0.6 | R | 已核验 | 无 |
| U245 | 表16行17 | claude-sonnet-5／不区分／0.6 | R | 已核验 | 无 |
| U246 | 段120 | 计算逻辑 | B | 索引 | 无独立验收动作 |
| U247 | 段121 | 用户实付金额 = 用模型基准值 * 模型用量 *模型倍率（保留小数点后8位） | B | 已核验 | 无 |
| U248 | 段122 | 积分单价 ： | B | 索引 | 无独立验收动作 |
| U249 | 段123 | 免费积分，积分单价 = 默认为0.032元，并且可由管理员进行配置 | B | 已核验 | 无 |
| U250 | 段124 | 非免费积分，积分单价 = 根据会员/积分超市 算单价（金额/总积分） | B | 已核验 | 无 |
| U251 | 段125 | 用户实付积分 ： | B | 索引 | 无独立验收动作 |
| U252 | 段126 | 用户实付积分=用户实付金额/积分单价 | B | 已核验 | 无 |
| U253 | 段127 | （结果四舍五入到整数，最少扣 1 积分） | B | 规则更新，待运行核验 | 受管文本正金额整单最低预扣、实扣各 1 积分，明确失败或实际应付为零时退回。图片和视频沿用 A271、A283。 |
| U254 | 段128 | 利润： | B | 索引 | 无独立验收动作 |
| U255 | 段129 | 如果用到了免费积分，利润 =（用户实付积分-免费积分）* 积分单价-渠道实收 ； | B | 已核验 | 无 |
| U256 | 段130 | 如果没用免费积分，利润 = 用户实付-渠道实收 | B | 已核验 | 无 |

## 管理端

| 编号 | 原文位置 | 需求摘录 | 关联码 | 实际结果 | 剩余阻塞或口径 |
|---|---|---|---|---|---|
| A001 | 段1 | 画布会员积分模式管理端需求文档 | QA | 索引 | 无独立验收动作 |
| A002 | 段2 | 文件信息 | QA | 索引 | 无独立验收动作 |
| A003 | 表1行1 | 编写人员 | QA | 索引 | 无独立验收动作 |
| A004 | 表1行2 | 评审人员 | QA | 索引 | 无独立验收动作 |
| A005 | 表1行3 | 第二次评审时间 | QA | 索引 | 无独立验收动作 |
| A006 | 表1行4 | 开发过审时间 | QA | 索引 | 无独立验收动作 |
| A007 | 表1行5 | 测试过审时间 | QA | 索引 | 无独立验收动作 |
| A008 | 表1行6 | 开发人员 | QA | 索引 | 无独立验收动作 |
| A009 | 表1行7 | 详细设计评审时间 | QA | 索引 | 无独立验收动作 |
| A010 | 表1行8 | 进入开发时间 | QA | 索引 | 无独立验收动作 |
| A011 | 表1行9 | 结束开发时间 | QA | 索引 | 无独立验收动作 |
| A012 | 表1行10 | 测试人员 | QA | 索引 | 无独立验收动作 |
| A013 | 表1行11 | 测试用例评审时间 | QA | 索引 | 无独立验收动作 |
| A014 | 表1行12 | 进入测试时间 | QA | 索引 | 无独立验收动作 |
| A015 | 表1行13 | 上线时间 | QA | 索引 | 无独立验收动作 |
| A016 | 表1行14 | 回归测试结束时间 | QA | 索引 | 无独立验收动作 |
| A017 | 段5 | 修订历史 | QA | 索引 | 无独立验收动作 |
| A018 | 表2行1 | 序号 | QA | 索引 | 无独立验收动作 |
| A019 | 表2行2 | 空表 | QA | 索引 | 无独立验收动作 |
| A020 | 段9 | 第一章 前言 | QA | 索引 | 无独立验收动作 |
| A021 | 段11 | 一、需求概述 | QA | 索引 | 无独立验收动作 |
| A022 | 段13 | 1.1 需求背景 | QA | 索引 | 无独立验收动作 |
| A023 | 段16 | 1.2 需求目标 | QA | 索引 | 无独立验收动作 |
| A024 | 段19 | 1.3 相关模块 | QA | 索引 | 无独立验收动作 |
| A025 | 段22 | 1.4 关联需求 | QA | 索引 | 无独立验收动作 |
| A026 | 段25 | 1.5 参考文档 | QA | 索引 | 无独立验收动作 |
| A027 | 段28 | 1.6 定义解释 | QA | 索引 | 无独立验收动作 |
| A028 | 段31 | 1.7 产品角色 | QA | 索引 | 无独立验收动作 |
| A029 | 段34 | 1.8 影响范围 | QA | 索引 | 无独立验收动作 |
| A030 | 段37 | 1.9 产品模型 | QA | 索引 | 无独立验收动作 |
| A031 | 段38 | 见功能需求描述附图 | QA | 索引 | 无独立验收动作 |
| A032 | 段40 | 1.10 展现区域 | QA | 索引 | 无独立验收动作 |
| A033 | 段42 | 第二章 产品概述 | QA | 索引 | 无独立验收动作 |
| A034 | 段43 | 2.1.产品简述 | QA | 索引 | 无独立验收动作 |
| A035 | 段44 | 2.1.1. 产品或项目的整体描述 | QA | 索引 | 无独立验收动作 |
| A036 | 段46 | 2.1.2 描述产品中包含的功能 | QA | 索引 | 无独立验收动作 |
| A037 | 段50 | 第三章  产品功能性需求 | QA | 索引 | 无独立验收动作 |
| A038 | 段52 | 3.2登录注册忘记密码 | I | 索引 | 无独立验收动作 |
| A039 | 段53 | 逻辑与原中转站保持一致 | I | 部分核验 | 邮箱投递只验证本地 SMTP。真实发信域名和收件环境待接入 |
| A040 | 段54 | 登录 | I | 索引 | 无独立验收动作 |
| A041 | 段55 | 标题是「登录」。标题下是「没有账号？注册。」「注册」带下划线，点进去是注册页。处于自用模式，或关闭了注册时，这一句不出现。 | I | 已核验 | 登录、注册链接和按钮样式、声明勾选、输入校验和真实路由跳转已在 Chromium 检查。见 [login-1440](acceptance/login-1440.png) |
| A042 | 表3行1 | 位置／页面上 | I | 索引 | 无独立验收动作 |
| A043 | 表3行2 | 用户名或电子邮件／填用户名或邮箱 | I | 已核验 | 邮箱投递只验证本地 SMTP。真实发信域名和收件环境待接入 |
| A044 | 表3行3 | 密码／标签右侧是「忘记密码?」，进入忘记密码页。输入框右侧有眼睛，点一下看明文，再点藏回去 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A045 | 表3行4 | 登录／黑底按钮，左侧有进入箭头。用户名和密码都填了才能提交 | I | 已核验 | 登录、注册链接和按钮样式、声明勾选、输入校验和真实路由跳转已在 Chromium 检查。见 [login-1440](acceptance/login-1440.png) |
| A046 | 段57 | 登录成功后进入登录前要去的页面。失败时停在登录页，并给出提示。 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A047 | 段58 | 注册 | I | 索引 | 无独立验收动作 |
| A048 | 段59 | 标题是「创建一个账户」。标题下是「已有账户？登录。」「登录」是下划线链接，回到登录页。 | I | 已核验 | 登录、注册链接和按钮样式、声明勾选、输入校验和真实路由跳转已在 Chromium 检查。见 [login-1440](acceptance/login-1440.png) |
| A049 | 表4行1 | 字段／占位／规则 | I | 索引 | 无独立验收动作 |
| A050 | 表4行2 | 用户名／输入您的用户名／必填，用户能重复 | I | 待核 | 用户名唯一约束沿用现有登录、邀请和审计体系。用户名可重复与既有登录名约束冲突，未放开同名登录。 |
| A051 | 表4行3 | 密码／输入密码（8-20 个字符）／8 到 20 个字符。输入框右侧有眼睛，可看明文 | I | 已核验 | 邮箱投递只验证本地 SMTP。真实发信域名和收件环境待接入 |
| A052 | 表4行4 | 确认密码／确认密码／必填，须和密码一致。右侧同样有眼睛 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A053 | 表4行5 | 电子邮件（验证必需）／name@example.com／必填 | I | 已核验 | 邮箱投递只验证本地 SMTP。真实发信域名和收件环境待接入 |
| A054 | 表4行6 | 验证码／验证码／右侧按钮「发送验证码」。邮箱为空时按钮不可点。发出后 60 秒内按钮改为倒计时 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A055 | 表4行7 | 邀请码（可选）／请输入邀请码／可以空着。从带邀请码的链接进来时，这里先带上那个码 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A056 | 段61 | 勾选区文案是「我已阅读并同意 数据使用与免责声明」。点「数据使用与免责声明」打开全文（按照中转站的文案），弹窗里可以点「同意」完成勾选，或点「关闭」离开。 | I | 待核 | 协议文本需运营提供最终发布版本，未确认和外部站点逐字一致。 |
| A057 | 段62 | 「创建账户」在未勾选声明时是灰色，不能提交。勾选后变为黑底可点。用户名、密码、确认密码、邮箱、验证码都要有。两次密码不一致时提示「两次输入的密码不一致。」创建成功提示「账户已创建！请登录」，并进入登录页。 | I | 已核验 | 登录、注册链接和按钮样式、声明勾选、输入校验和真实路由跳转已在 Chromium 检查。见 [login-1440](acceptance/login-1440.png) |
| A058 | 段63 | 忘记密码 | I | 索引 | 无独立验收动作 |
| A059 | 段64 | 标题是「忘记密码」。说明是「输入您注册的邮箱，我们将向您发送一个重置密码的链接。」下面是「没有账号？注册。」「注册」进入注册页。 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A060 | 表5行1 | 位置／页面上 | I | 索引 | 无独立验收动作 |
| A061 | 表5行2 | Email／标签就是 Email。占位 name@example.com，须是有效邮箱 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A062 | 表5行3 | 发送重置邮件／黑底按钮，右侧有箭头。发送成功提示「重置邮件已发送，请检查您的收件箱」。60 秒内按钮改为倒计时，这段时间不能再次发送 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A063 | 段66 | 邮件里的链接打开重置密码页，地址带上这个邮箱和令牌。 | I | 已核验 | 邮箱投递只验证本地 SMTP。真实发信域名和收件环境待接入 |
| A064 | 段67 | 重置密码 | I | 索引 | 无独立验收动作 |
| A065 | 段68 | 标题是「重置密码」。说明是「确认重置请求以生成新密码。」 | I | 已核验 | 邮箱投递只验证本地 SMTP。真实发信域名和收件环境待接入 |
| A066 | 表6行1 | 位置／页面上 | I | 索引 | 无独立验收动作 |
| A067 | 表6行2 | 邮箱／带出链接里的邮箱，灰底，不能改 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A068 | 表6行3 | 确认重置密码／黑底按钮。点后由系统生成新密码 | I | 已核验 | 邮箱投递只验证本地 SMTP。真实发信域名和收件环境待接入 |
| A069 | 表6行4 | 返回登录／按钮下方的文字链接，回到登录页 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A070 | 段70 | 链接里没有邮箱或令牌时，提示「无效的重置链接，请请求新的密码重置。」确认按钮不可点。 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A071 | 段71 | 确认成功后，说明改为「您的密码已成功重置」。邮箱下面出现「新密码」，灰底展示刚生成的密码，旁边可以复制。页面提示密码已重置并复制到剪贴板。这时主按钮改为「返回登录」。 | I | 已核验 | 真实回环表单及模拟邮件。复制操作使用内存剪贴板。 |
| A072 | 段72 | 3.3管理页面 | J | 索引 | 无独立验收动作 |
| A073 | 段73 | 管理页面仅管理员可见。并且每个页面都要有操作日志记录。 | J | 已核验 | 普通账号直调 24 个管理操作均拒绝。核对用户、菜单权限、价格及商品变更日志，配置与代购另有 HTTP 和模型用例。只读浏览不计业务变更。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A074 | 段74 | 新增、删除和修改点删除会先弹出确认弹窗，取消则配置表不变。点保存并且校验通过后，才一起生效，并写操作日志（要记录清楚操作人、操作时间、操作类型、变更字段、修改前、修改后）。校验没通过：页面保持保存前的… | J | 部分核验 | 取消后配置版本和成功审计不变，失败尝试保留安全审计。未逐一覆盖所有表单的离开路径。 |
| A075 | 段75 | 管理页面-系统设置 | U | 索引 | 无独立验收动作 |
| A076 | 段76 | 用户管理 | U | 索引 | 无独立验收动作 |
| A077 | 段77 | 列表可按用户名（模糊搜索）、邮箱、状态  搜索。可选择用户，进行批量设置状态和角色 | U | 已核验 | 无 |
| A078 | 段78 | 列表默认每页 20 条，打开时在第 1 页。先按搜索结果筛，再分页。改搜索词后回到第 1 页。 | U | 已核验 | 21 个隔离账号覆盖分页、检索和编辑，已绑定邮箱禁止重复绑定。见 [directory-edit-1440](acceptance/directory-edit-1440.png) |
| A079 | 表7行1 | 列／说明 | U | 索引 | 无独立验收动作 |
| A080 | 表7行2 | ID／用户编号 | U | 已核验 | 无 |
| A081 | 表7行3 | 用户名／用户名 | U | 已核验 | 无 |
| A082 | 表7行4 | 状态／启用、禁用、自动禁用、已删除。悬停可看请求次数 | U | 已核验 | 无 |
| A083 | 表7行5 | 角色／普通用户、运营、管理员.....等 | U | 已核验 | 无 |
| A084 | 表7行6 | 邮箱／绑定的邮箱 | U | 已核验 | 无 |
| A085 | 表7行7 | 创建时间／账号创建时间 | U | 已核验 | 无 |
| A086 | 表7行8 | 最后登录／最近一次登录时间。没有则空 | U | 已核验 | 无 |
| A087 | 表7行9 | 操作／见下表 | U | 索引 | 无独立验收动作 |
| A088 | 表8行1 | 操作／谁可以做／说明 | U | 索引 | 无独立验收动作 |
| A089 | 表8行2 | 编辑／管理员／打开编辑抽屉 | U | 已核验 | 21 个隔离账号覆盖分页、检索和编辑，已绑定邮箱禁止重复绑定。见 [directory-edit-1440](acceptance/directory-edit-1440.png) |
| A090 | 表8行3 | 启用 / 禁用／管理员／已禁用或自动禁用显示启用；启用中显示禁用 | U | 已核验 | 无 |
| A091 | 表8行4 | 绑定邮箱／管理员／对方已经绑了邮箱时提示已绑定，不再打开 | U | 已核验 | 21 个隔离账号覆盖分页、检索和编辑，已绑定邮箱禁止重复绑定。见 [directory-edit-1440](acceptance/directory-edit-1440.png) |
| A092 | 表8行5 | 删除／管理员／删除时要有确认弹窗。还有积分（免费积分、会员订购积分、通用充值积分合计大于 0），或有会员（生效中、已到期）的用户，不能删除。没有积分且未开通会员的，确认后可以删除。已删除的行不再给出操作 | U | 已核验 | 无 |
| A093 | 段81 | 添加用户（运营和管理员都有权限）在侧边抽屉里完成。字段包括：用户名（必填）、角色（必选，可多选）、密码（必填，8 到 20 位） | U | 已核验 | 创建用户和多选角色已验，运营只能添加普通用户。 |
| A094 | 段82 | 编辑在侧边抽屉里完成。字段包括：用户名、角色、密码（留空保持不变，并显示输入框占位符） | U | 已核验 | 21 个隔离账号覆盖分页、检索和编辑，已绑定邮箱禁止重复绑定。见 [directory-edit-1440](acceptance/directory-edit-1440.png) |
| A095 | 段83 | 用户管理员（运营，角色值 5）创建用户时，角色固定为普通用户，抽屉里不出现角色选择。用户管理员只能启用、禁用、删除比自己角色低的用户。管理员可以管理比自己角色低的用户 | U | 已核验 | 无 |
| A096 | 段84 | 角色取值：普通用户 1，用户管理员 5，管理员 10，编辑时角色不能把别人设成管理员。 | U | 已核验 | 无 |
| A097 | 段85 | 角色权限管理 | A | 索引 | 无独立验收动作 |
| A098 | 段86 | 搜索项：角色名称（模糊搜索） | A | 已核验 | 角色和菜单各增加 21 条记录，核对筛选回首页、序号、原有菜单、增删和取消时版本不变。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A099 | 段87 | 列表默认每页 20 条，打开时在第 1 页。先按搜索结果筛，再分页。改搜索词后回到第 1 页。 | A | 已核验 | 角色和菜单各增加 21 条记录，核对筛选回首页、序号、原有菜单、增删和取消时版本不变。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A100 | 表9行1 | 列／说明 | A | 索引 | 无独立验收动作 |
| A101 | 表9行2 | 序号／序号 | A | 已核验 | 角色和菜单各增加 21 条记录，核对筛选回首页、序号、原有菜单、增删和取消时版本不变。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A102 | 表9行3 | 角色名称／普通用户、运营、管理员.....等 | A | 已核验 | 无 |
| A103 | 表9行4 | 创建时间／账号创建时间 | A | 已核验 | 无 |
| A104 | 表9行5 | 操作／见下表 | A | 索引 | 无独立验收动作 |
| A105 | 表10行1 | 操作／谁可以做／说明 | A | 索引 | 无独立验收动作 |
| A106 | 表10行2 | 编辑／管理员／打开编辑抽屉 | A | 已核验 | 无 |
| A107 | 表10行3 | 权限／管理员／点击后打开弹窗，分配权限 | A | 已核验 | 无 |
| A108 | 表10行4 | 删除／管理员／删除时要有确认弹窗。已删除的行不再给出操作 | A | 已核验 | 角色和菜单各增加 21 条记录，核对筛选回首页、序号、原有菜单、增删和取消时版本不变。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A109 | 段90 | 菜单管理 | A | 索引 | 无独立验收动作 |
| A110 | 段91 | 搜索框：菜单名称（模糊搜索） | A | 已核验 | 角色和菜单各增加 21 条记录，核对筛选回首页、序号、原有菜单、增删和取消时版本不变。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A111 | 段92 | 列表默认每页 20 条，打开时在第 1 页。先按搜索结果筛，再分页。改搜索词后回到第 1 页。 | A | 已核验 | 角色和菜单各增加 21 条记录，核对筛选回首页、序号、原有菜单、增删和取消时版本不变。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A112 | 表11行1 | 列／说明 | A | 索引 | 无独立验收动作 |
| A113 | 表11行2 | 序号／序号 | A | 已核验 | 角色和菜单各增加 21 条记录，核对筛选回首页、序号、原有菜单、增删和取消时版本不变。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A114 | 表11行3 | 菜单名称／默认五档见上文表格 | A | 已核验 | 角色和菜单各增加 21 条记录，核对筛选回首页、序号、原有菜单、增删和取消时版本不变。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A115 | 表11行4 | 图标／ | A | 已核验 | 角色和菜单各增加 21 条记录，核对筛选回首页、序号、原有菜单、增删和取消时版本不变。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A116 | 表11行5 | 排序／ | A | 已核验 | 无 |
| A117 | 表11行6 | 路由地址／ | A | 已核验 | 浏览器保存 /operation?tab=usage 并回读。 |
| A118 | 表11行7 | 类型／左菜单、按钮 | A | 已核验 | 无 |
| A119 | 表11行8 | 状态／启用 / 禁用 | A | 已核验 | 无 |
| A120 | 表11行9 | 权限标识／ | A | 已核验 | 无 |
| A121 | 表11行10 | 创建时间／账号创建时间 | A | 已核验 | 无 |
| A122 | 表11行11 | 操作／见下表 | A | 索引 | 无独立验收动作 |
| A123 | 表12行1 | 操作／谁可以做／说明 | A | 索引 | 无独立验收动作 |
| A124 | 表12行2 | 新增／管理员／ | A | 已核验 | 角色和菜单各增加 21 条记录，核对筛选回首页、序号、原有菜单、增删和取消时版本不变。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A125 | 表12行3 | 修改／管理员／ | A | 已核验 | 无 |
| A126 | 表12行4 | 删除／管理员／删除时要有确认弹窗。已删除的行不再给出操作 | A | 已核验 | 角色和菜单各增加 21 条记录，核对筛选回首页、序号、原有菜单、增删和取消时版本不变。见 [directory-menu-1440](acceptance/directory-menu-1440.png) |
| A127 | 段95 | 新增时，弹窗： | A | 索引 | 无独立验收动作 |
| A128 | 段96 | 系统信息设置 | S | 索引 | 无独立验收动作 |
| A129 | 段97 | 表单有未保存修改时，离开页面前会拦住。 | S | 已核验 | 草稿取消后核对站内跳转、刷新及关闭标签页的拦截与未保存状态。见 [directory-benefits-1440](acceptance/directory-benefits-1440.png) |
| A130 | 段98 | 客服二维码默认https://resseedance.tos-cn-beijing.volces.com/2026-09-28/1_director/qun_kefu.jpg，默认联系方式为serve… | S | 已核验 | 默认地址经接口断言。二维码真实内容和邮箱投递未联调。 |
| A131 | 段99 | 字典管理 | Y | 索引 | 无独立验收动作 |
| A132 | 段100 | 搜索项：类型、字典名称（模糊搜索） | Y | 已核验 | 核对字典双筛选、第二页、空列表、编辑字段、序号与备注、取消及确认删除。见 [directory-item-1440](acceptance/directory-item-1440.png) |
| A133 | 段101 | 默认每页 20 条，打开时在第 1 页。先按搜索结果筛，再分页。改搜索词后回到第 1 页。 | Y | 已核验 | 核对字典双筛选、第二页、空列表、编辑字段、序号与备注、取消及确认删除。见 [directory-item-1440](acceptance/directory-item-1440.png) |
| A134 | 表13行1 | 列／必填／说明 | Y | 索引 | 无独立验收动作 |
| A135 | 表13行2 | 序号／／自动生成 | Y | 已核验 | 无 |
| A136 | 表13行3 | 类型／必填／ | Y | 已核验 | 无 |
| A137 | 表13行4 | 字典名称／必填／ | Y | 已核验 | 无 |
| A138 | 表13行5 | 备注／／ | Y | 已核验 | 无 |
| A139 | 表13行6 | 排序／必填／ | Y | 已核验 | 无 |
| A140 | 表13行7 | 创建时间／／自动生成 | Y | 已核验 | 无 |
| A141 | 表13行8 | 操作栏／／编辑、删除、字典项（如下表） | Y | 已核验 | 核对字典双筛选、第二页、空列表、编辑字段、序号与备注、取消及确认删除。见 [directory-item-1440](acceptance/directory-item-1440.png) |
| A142 | 段103 | 新增、编辑弹窗无需显示序号、创建时间、操作 | Y | 已核验 | 核对字典双筛选、第二页、空列表、编辑字段、序号与备注、取消及确认删除。见 [directory-item-1440](acceptance/directory-item-1440.png) |
| A143 | 段104 | 删除要有确认弹窗 | Y | 已核验 | 核对字典双筛选、第二页、空列表、编辑字段、序号与备注、取消及确认删除。见 [directory-item-1440](acceptance/directory-item-1440.png) |
| A144 | 段105 | 字典项管理 弹窗： | Y | 索引 | 无独立验收动作 |
| A145 | 段106 | 弹窗上边有增加字典项按钮，下边展示字典项列表，没有数据显示暂无数据 | Y | 已核验 | 核对字典双筛选、第二页、空列表、编辑字段、序号与备注、取消及确认删除。见 [directory-item-1440](acceptance/directory-item-1440.png) |
| A146 | 段107 | 新增、编辑弹窗无需显示序号、创建时间、操作 | Y | 已核验 | 核对字典双筛选、第二页、空列表、编辑字段、序号与备注、取消及确认删除。见 [directory-item-1440](acceptance/directory-item-1440.png) |
| A147 | 表14行1 | 列／必填／说明 | Y | 索引 | 无独立验收动作 |
| A148 | 表14行2 | 序号／／自动生成 | Y | 已核验 | 核对字典双筛选、第二页、空列表、编辑字段、序号与备注、取消及确认删除。见 [directory-item-1440](acceptance/directory-item-1440.png) |
| A149 | 表14行3 | 类型／必填／自动生成（生成规则按照友药柜系统） | Y | 待核 | 使用本地唯一标识。外部友药柜编码规则未提供，不能确认同码。 |
| A150 | 表14行4 | 数据值／必填／ | Y | 已核验 | 无 |
| A151 | 表14行5 | 备注／／ | Y | 已核验 | 核对字典双筛选、第二页、空列表、编辑字段、序号与备注、取消及确认删除。见 [directory-item-1440](acceptance/directory-item-1440.png) |
| A152 | 表14行6 | 排序／必填／ | Y | 已核验 | 无 |
| A153 | 表14行7 | 创建时间／／自动生成 | Y | 已核验 | 无 |
| A154 | 表14行8 | 操作栏／／编辑、删除 | Y | 已核验 | 核对字典双筛选、第二页、空列表、编辑字段、序号与备注、取消及确认删除。见 [directory-item-1440](acceptance/directory-item-1440.png) |
| A155 | 段109 | 目前默认字典项： | Y | 索引 | 无独立验收动作 |
| A156 | 段110 | 取值与「模型&定价配置」一致。标签可多选，计费方式和模式为单选。模式默认「按 Token」。 | Y | 已核验 | 权限字典选项与定价表单比对，核对默认模式和单选、多选。见 [directory-pricing-1440](acceptance/directory-pricing-1440.png) |
| A157 | 段111 | 标签： | Y | 索引 | 无独立验收动作 |
| A158 | 表15行1 | 列／值 | Y | 索引 | 无独立验收动作 |
| A159 | 表15行2 | 序号／1 | Y | 已核验 | 无 |
| A160 | 表15行3 | 类型／Model Tag | Y | 已核验 | 无 |
| A161 | 表15行4 | 字典名称／标签 | Y | 已核验 | 无 |
| A162 | 表15行5 | 备注／模型标签 | Y | 已核验 | 无 |
| A163 | 表15行6 | 排序／1 | Y | 已核验 | 无 |
| A164 | 表15行7 | 创建时间／（生成代码时的时间） | Y | 已核验 | 无 |
| A165 | 表16行1 | 列／值1／值2／值3／值4 | Y | 索引 | 无独立验收动作 |
| A166 | 表16行2 | 序号／1／2／3／4 | Y | 已核验 | 无 |
| A167 | 表16行3 | 类型／（系统自动生成）／（系统自动生成）／（系统自动生成）／（系统自动生成） | Y | 已核验 | 无 |
| A168 | 表16行4 | 数据值／语言模型／图片模型／视频模型／音频模型 | Y | 已核验 | 无 |
| A169 | 表16行5 | 备注／／／／ | Y | 已核验 | 无 |
| A170 | 表16行6 | 排序／1／2／3／4 | Y | 已核验 | 无 |
| A171 | 表16行7 | 创建时间／（生成代码时的时间）／（生成代码时的时间）／（生成代码时的时间）／（生成代码时的时间） | Y | 已核验 | 无 |
| A172 | 段114 | 计费方式： | Y | 索引 | 无独立验收动作 |
| A173 | 表17行1 | 列／值 | Y | 索引 | 无独立验收动作 |
| A174 | 表17行2 | 序号／2 | Y | 已核验 | 无 |
| A175 | 表17行3 | 类型／Billing Method | Y | 已核验 | 无 |
| A176 | 表17行4 | 字典名称／计费方式 | Y | 已核验 | 无 |
| A177 | 表17行5 | 备注／模型计费方式 | Y | 已核验 | 无 |
| A178 | 表17行6 | 排序／2 | Y | 已核验 | 无 |
| A179 | 表17行7 | 创建时间／（生成代码时的时间） | Y | 已核验 | 无 |
| A180 | 表18行1 | 列／值1／值2／值3 | Y | 索引 | 无独立验收动作 |
| A181 | 表18行2 | 序号／1／2／3 | Y | 已核验 | 无 |
| A182 | 表18行3 | 类型／（系统自动生成）／（系统自动生成）／（系统自动生成） | Y | 已核验 | 无 |
| A183 | 表18行4 | 数据值／按量计费／按秒计费／按张计费 | Y | 已核验 | 无 |
| A184 | 表18行5 | 备注／／／ | Y | 已核验 | 无 |
| A185 | 表18行6 | 排序／1／2／3 | Y | 已核验 | 无 |
| A186 | 表18行7 | 创建时间／（生成代码时的时间）／（生成代码时的时间）／（生成代码时的时间） | Y | 已核验 | 无 |
| A187 | 段117 | 模式： | Y | 索引 | 无独立验收动作 |
| A188 | 表19行1 | 列／值 | Y | 索引 | 无独立验收动作 |
| A189 | 表19行2 | 序号／3 | Y | 已核验 | 无 |
| A190 | 表19行3 | 类型／Pricing Mode | Y | 已核验 | 无 |
| A191 | 表19行4 | 字典名称／模式 | Y | 已核验 | 无 |
| A192 | 表19行5 | 备注／模型定价模式 | Y | 已核验 | 无 |
| A193 | 表19行6 | 排序／3 | Y | 已核验 | 无 |
| A194 | 表19行7 | 创建时间／（生成代码时的时间） | Y | 已核验 | 无 |
| A195 | 表20行1 | 列／值1／值2／值3／值4／值5 | Y | 索引 | 无独立验收动作 |
| A196 | 表20行2 | 序号／1／2／3／4／5 | Y | 已核验 | 无 |
| A197 | 表20行3 | 类型／（系统自动生成）／（系统自动生成）／（系统自动生成）／（系统自动生成）／（系统自动生成） | Y | 已核验 | 无 |
| A198 | 表20行4 | 数据值／按 Token／按秒分辨率／按秒输入/输出分辨率／按Token分辨率／按张输入输出 | Y | 已核验 | 无 |
| A199 | 表20行5 | 备注／默认模式／／／／ | Y | 已核验 | 无 |
| A200 | 表20行6 | 排序／1／2／3／4／5 | Y | 已核验 | 无 |
| A201 | 表20行7 | 创建时间／（生成代码时的时间）／（生成代码时的时间）／（生成代码时的时间）／（生成代码时的时间）／（生成代码时的时间） | Y | 已核验 | 无 |
| A202 | 段120 | 来源拆成三份，分别对应积分流水的到账、消耗、过期。 | Y | 已核验 | 无 |
| A203 | 段121 | 到账来源： | Y | 索引 | 无独立验收动作 |
| A204 | 段122 | 到账写：注册礼、每日登录、积分超市（到账 = 充 + 赠，记在同一批）、会员发放、升档补发、失败退回。 | Y | 已核验 | 无 |
| A205 | 表21行1 | 列／值 | Y | 索引 | 无独立验收动作 |
| A206 | 表21行2 | 序号／4 | Y | 已核验 | 无 |
| A207 | 表21行3 | 类型／Arrival Source | Y | 已核验 | 无 |
| A208 | 表21行4 | 字典名称／到账来源 | Y | 已核验 | 无 |
| A209 | 表21行5 | 备注／积分到账来源 | Y | 已核验 | 无 |
| A210 | 表21行6 | 排序／4 | Y | 已核验 | 无 |
| A211 | 表21行7 | 创建时间／（生成代码时的时间） | Y | 已核验 | 无 |
| A212 | 表22行1 | 列／值1／值2／值3／值4／值5／值6 | Y | 索引 | 无独立验收动作 |
| A213 | 表22行2 | 序号／1／2／3／4／5／6 | Y | 已核验 | 无 |
| A214 | 表22行3 | 类型／（系统自动生成）／（系统自动生成）／（系统自动生成）／（系统自动生成）／（系统自动生成）／（系统自动生成） | Y | 已核验 | 无 |
| A215 | 表22行4 | 数据值／注册礼／每日登录／积分超市／会员发放／升档补发／失败退回 | Y | 已核验 | 无 |
| A216 | 表22行5 | 备注／／／到账 = 充 + 赠，记在同一批／／／ | Y | 已核验 | 无 |
| A217 | 表22行6 | 排序／1／2／3／4／5／6 | Y | 已核验 | 无 |
| A218 | 表22行7 | 创建时间／（生成代码时的时间）／（生成代码时的时间）／（生成代码时的时间）／（生成代码时的时间）／（生成代码时的时间）／（生成代码时的时间） | Y | 已核验 | 无 |
| A219 | 段125 | 消耗来源： | Y | 索引 | 无独立验收动作 |
| A220 | 段126 | 消耗写：生成消耗、升档清零。 | Y | 已核验 | 无 |
| A221 | 表23行1 | 列／值 | Y | 索引 | 无独立验收动作 |
| A222 | 表23行2 | 序号／5 | Y | 已核验 | 无 |
| A223 | 表23行3 | 类型／Consume Source | Y | 已核验 | 无 |
| A224 | 表23行4 | 字典名称／消耗来源 | Y | 已核验 | 无 |
| A225 | 表23行5 | 备注／积分消耗来源 | Y | 已核验 | 无 |
| A226 | 表23行6 | 排序／5 | Y | 已核验 | 无 |
| A227 | 表23行7 | 创建时间／（生成代码时的时间） | Y | 已核验 | 无 |
| A228 | 表24行1 | 列／值1／值2 | Y | 索引 | 无独立验收动作 |
| A229 | 表24行2 | 序号／1／2 | Y | 已核验 | 无 |
| A230 | 表24行3 | 类型／（系统自动生成）／（系统自动生成） | Y | 已核验 | 无 |
| A231 | 表24行4 | 数据值／生成消耗／升档清零 | Y | 已核验 | 无 |
| A232 | 表24行5 | 备注／／ | Y | 已核验 | 无 |
| A233 | 表24行6 | 排序／1／2 | Y | 已核验 | 无 |
| A234 | 表24行7 | 创建时间／（生成代码时的时间）／（生成代码时的时间） | Y | 已核验 | 无 |
| A235 | 段129 | 过期来源： | Y | 索引 | 无独立验收动作 |
| A236 | 段130 | 过期写：到期清零。 | Y | 已核验 | 无 |
| A237 | 表25行1 | 列／值 | Y | 索引 | 无独立验收动作 |
| A238 | 表25行2 | 序号／6 | Y | 已核验 | 无 |
| A239 | 表25行3 | 类型／Expire Source | Y | 已核验 | 无 |
| A240 | 表25行4 | 字典名称／过期来源 | Y | 已核验 | 无 |
| A241 | 表25行5 | 备注／积分过期来源 | Y | 已核验 | 无 |
| A242 | 表25行6 | 排序／6 | Y | 已核验 | 无 |
| A243 | 表25行7 | 创建时间／（生成代码时的时间） | Y | 已核验 | 无 |
| A244 | 表26行1 | 列／值1 | Y | 索引 | 无独立验收动作 |
| A245 | 表26行2 | 序号／1 | Y | 已核验 | 无 |
| A246 | 表26行3 | 类型／（系统自动生成） | Y | 已核验 | 无 |
| A247 | 表26行4 | 数据值／到期清零 | Y | 已核验 | 无 |
| A248 | 表26行5 | 备注／ | Y | 已核验 | 无 |
| A249 | 表26行6 | 排序／1 | Y | 已核验 | 无 |
| A250 | 表26行7 | 创建时间／（生成代码时的时间） | Y | 已核验 | 无 |
| A251 | 段133 | 管理页面-使用日志 | L | 索引 | 无独立验收动作 |
| A252 | 段134 | 仅管理员可见。记画布的一次生成。日志只追加，不能修改，不能删除。 | L | 已核验 | 无 |
| A253 | 段135 | 积分在生成开始时扣除，并写好流水。使用日志在这次生成结束时写入，不改已经写下的行。渠道实收和利润写在这一次写入的行里。 | L | 已核验 | 无 |
| A254 | 段136 | 任务成功才走结算。任务成功是这次生成有结果。用上游实际用量算结算应付。结算应付少于预扣就退差额，使用日志仍一行，不另开退款行。结算应付多于已扣应付就补扣。结算应付等于预扣则不退、不补。任务失败走整单失… | L | 已核验 | 无 |
| A255 | 段137 | 成功：一行。类型为消耗，状态为成功。这一行算整单的钱：预扣金额、用户应付金额、用户实付金额、渠道实收、利润。预扣金额、用户应付金额、用户实付金额、用户实付积分为正数。渠道实收取中转站这一次已经算好的数… | L | 已核验 | 无 |
| A256 | 段138 | 整单失败：同时写两行，不再走「实际应付少于预扣」。结算应付不写入这两行。消耗行类型为消耗，状态为失败。预扣金额是开始扣下的正数。用户应付金额 = 开始时各批本批应付金额之和，也就是预扣金额。用户实付金… | L | 已核验 | 无 |
| A257 | 段139 | 积分流水在开始时按扣到的每一批写生成消耗。结算退差额时再写失败退回。下面几句里，失败退回的记法只用于实际应付少于预扣。整单失败见上面两行。从最后扣到的一批往前退。整批退完时，本批应付金额写该批原来的本… | L | 已核验 | 无 |
| A258 | 段140 | 搜索项：模型名称（模糊搜索）、用户名、类型（下拉选）、状态（下拉选）、上游请求 ID、任务ID、开始时间和结束时间。 | L | 已核验 | 无 |
| A259 | 表27行1 | 字段／说明 | L | 索引 | 无独立验收动作 |
| A260 | 表27行2 | 时间／这次生成的发生时间 | L | 已核验 | 无 |
| A261 | 表27行3 | 类型／消耗、退款 | L | 已核验 | 无 |
| A262 | 表27行4 | 用户／发起这次生成的用户 | L | 已核验 | 无 |
| A263 | 表27行5 | 模型名称／这次使用的模型 | L | 已核验 | 无 |
| A264 | 表27行6 | 规格／根据模型&计费配置中获取，没有则空着 | L | 已核验 | 无 |
| A265 | 表27行7 | 用户消耗／实际消耗的用量（多少token、多少s、多少张.......）。任务失败时也可以记下上游带回的用量，金额不按这些用量重算 | L | 已核验 | 无 |
| A266 | 表27行8 | 模型基准值／生成开始时锁定的模型基准值明细（定价明细） | L | 已核验 | 无 |
| A267 | 表27行9 | 模型倍率／生成开始时锁定的倍率 | L | 已核验 | 无 |
| A268 | 表27行10 | 预扣金额／开始时按预扣规则算出的金额，用来换成积分。使用日志写入时仍是这个数，不改成结算应付。预扣金额为 0 时，不开始生成，不扣积分，不写流水，不写使用日志。开始时用户应付金额为空 | L | 已核验 | 无 |
| A269 | 表27行11 | 用户应付金额／开始时为空。使用日志在结束时写入，这一列写成结算应付。结算应付是价表（模型基准值表）金额：单位是 ¥/1M 的通道，用量先除以 1,000,000，再乘该通道基准值。单位是 ¥/秒、¥/… | L | 已核验 | 无 |
| A270 | 表27行12 | 用户实付金额／各批本批实付金额之和。本批实付金额 = 这一批扣掉的积分 × 该批单价，保留 8 位小数。每一批都这样记，结清的那一批也这样记。可以低于或高于用户应付金额。扣不满时，等于已经扣到的各批本… | L | 已核验 | 无 |
| A271 | 表27行13 | 用户实付积分／预扣金额为 0 时，不开始生成，不扣积分，不写流水，不写使用日志。按消耗顺序逐批换算。还没分完的应付称为剩余应付，开始时等于预扣金额。单价不是大于 0 的批次跳过。（1）应扣积分 = 剩… | L | 已核验 | 无 |
| A272 | 表27行14 | 消耗明细／每一批写明积分类别（免费积分、会员订购积分、通用充值积分）、扣掉的积分、积分单价（该批到账时锁定的单价）、到期日、本批应付金额、本批实付金额。本批实付金额 = 扣掉的积分 × 该批单价。积分… | L | 已核验 | 无 |
| A273 | 表27行15 | 上游请求 ID／本站请求号，用来和中转站那一行对上，并取出渠道实收 | L | 已核验 | 模拟上游收到的本站请求号与实际响应中的实收，和使用日志、积分流水交叉核对。按回环范围验收，正式渠道未联调。见 [usage-detail-1440](acceptance/usage-detail-1440.png) |
| A274 | 表27行16 | 渠道实收／用中转站这一次已经算好的渠道实收 | L | 已核验 | 模拟上游收到的本站请求号与实际响应中的实收，和使用日志、积分流水交叉核对。按回环范围验收，正式渠道未联调。见 [usage-detail-1440](acceptance/usage-detail-1440.png) |
| A275 | 表27行17 | 利润／扣到了付费批次时，利润 = 各付费批次的本批实付金额之和 − 渠道实收。这是付费批次上的用户实付金额，不用用户应付金额。免费积分的本批实付金额不进利润。全部是免费积分时，利润 = 0 − 渠道实… | L | 已核验 | 无 |
| A276 | 表27行18 | 状态／成功、失败、退回。成功的生成为成功。整单失败的消耗行为失败，退款行为退回。 | L | 已核验 | 无 |
| A277 | 表27行19 | 任务 ID／异步任务编号。没有异步任务时空着 | L | 已核验 | 无 |
| A278 | 段142 | 开始扣积分 | B | 索引 | 无独立验收动作 |
| A279 | 段143 | 开始生成、校验通过并锁定倍率、基准值、各批次单价、消耗顺序和这次能扣的批次名单后，按这个顺序逐批扣。结束补扣和这次的失败退回只走这份名单。开始之后新到账的积分不参与这一次补扣，也不拿来承接这一次的失败… | B | 已核验 | 无 |
| A280 | 段144 | 每一批：批次剩余积分减去扣掉的积分。批次剩余金额按本批实付金额减少。本批实付金额 = 扣掉的积分 × 该批单价。本批应付金额在整批扣光时等于本批实付金额，在结清时等于结清当时的剩余应付。利润和升档已消… | B | 已核验 | 无 |
| A281 | 段145 | 按上面的换算走完仍没有一批结清，或没有任何一批能扣：不开始生成，不扣积分，不写流水，不写使用日志。结清后应付和实付之间的零头不算没结清。 | B | 已核验 | 无 |
| A282 | 段146 | 预扣与结束结算 | B | 索引 | 无独立验收动作 |
| A283 | 段147 | 开始时算出预扣金额，按预扣金额扣，并写好生成消耗。开始时用户应付金额为空。预扣金额不是用户应付金额。换算规则与用户实付积分相同。预扣金额为 0，或换算后没有一批结清，不开始生成，不扣积分，不写流水，不… | B | 已核验 | 无 |
| A284 | 段148 | 按秒分辨率：预扣金额 = 该档每秒单价 × 秒数 × 模型倍率。秒数用用户提交的秒数。没填、填 0 或填 -1 时按 5 秒。超过 3600 秒拒绝这次生成。没填分辨率时，用该模型已配置里最高的每秒单… | B | 已核验 | 无 |
| A285 | 段149 | 按秒输入/输出分辨率：预扣金额 = 该档输出每秒单价 × 秒数 × 模型倍率。输入视频时长不计入预扣。秒数没填、填 0 或填 -1 时按 5 秒，超过 45 秒时按 45 秒预扣。没填分辨率时，用已配… | B | 已核验 | 无 |
| A286 | 段150 | 按Token分辨率：预扣不按这次的实际 token，也不按秒数。预扣金额 = 该档每百万 token 单价 × 25万 ÷ 100万 × 模型倍率。没填分辨率时，按这次有没有参考视频，用该变体已配置里… | B | 已核验 | 无 |
| A287 | 段151 | 按张输入输出：预扣金额 =（输入图张数 × 输入图单价 + 输出图张数 × 输出图单价）× 模型倍率。输出张数用请求里的张数，没填按 1。输入张数用这次带上的参考图张数。 | B | 已核验 | 无 |
| A288 | 段152 | 按 Token：预扣 token = max(本次输入 token, 500)。请求里有最大输出 token 时，把这个数加进预扣 token。没有最大输出 token 时，预扣不含输出。预扣金额 =… | B | 已核验 | 无 |
| A289 | 段153 | 五种预扣都先算出乘积，再四舍五入保留 8 位。这个 8 位数才是预扣金额，再用它换成积分。使用日志里的预扣金额就是这个数，结束时不改成结算应付。少扣的应付差额 = 8 位预扣 − 8 位结算应付。例如… | B | 已核验 | 无 |
| A290 | 段154 | 生成开始后不停掉已经在生成的结果。使用日志在结束时写入。预扣金额仍写开始时算出的 8 位数。任务成功才把用户应付金额写成结算应付。任务失败走上面的整单失败，不用结算应付。用户实付金额按结算后留下的各批… | B | 已核验 | 无 |
| A291 | 段155 | 结束时用开始锁定的基准值和倍率，按实际用量重算。按秒分辨率用上游实际时长和实际分辨率。按秒输入/输出分辨率用上游输入秒数、输出秒数和实际分辨率。按Token分辨率用上游实际 token、实际分辨率，以… | B | 已核验 | 无 |
| A292 | 段156 | 实际应付少于预扣：还没退完的应付差额从预扣金额减去结算应付开始。从最后扣到的一批往前退。退回积分 = 还没退完的应付差额 ÷ 该批单价，四舍五入到整数，不超过该批已扣积分。还没退完的应付差额大于等于该… | B | 已核验 | 无 |
| A293 | 段157 | 实际应付多于已扣应付：差额按开始时锁定的消耗顺序，只在开始时锁定的批次名单里继续扣。只用开始扣积分的第 1 到第 4 步，不用第 5 步。单价不大于 0、已经到期、已经是已清零、剩余积分是 0 的批次… | B | 已核验 | 无 |
| A294 | 段158 | 管理页面-积分管理 | G | 索引 | 无独立验收动作 |
| A295 | 段159 | 赠送配置 | G | 索引 | 无独立验收动作 |
| A296 | 表28行1 | 字段／默认／必填／说明 | G | 索引 | 无独立验收动作 |
| A297 | 表28行2 | 注册礼开关／开／／关闭后，新注册用户不再发放注册礼 | G | 已核验 | 无 |
| A298 | 表28行3 | 注册礼积分／80／如果注册礼开关打开，积分必填且大于0／每个用户只发一次 | G | 已核验 | 无 |
| A299 | 表28行4 | 注册礼有效期／31 天／如果注册礼开关打开，必填／从到账时刻起算，到期未用完清零 | G | 已核验 | 无 |
| A300 | 表28行5 | 每日登录开关／开／／关闭后，不再发放每日登录积分 | G | 已核验 | 无 |
| A301 | 表28行6 | 每日登录积分／20／如果每日登录开关打开，积分必填且大于0／每个自然日首次登录发放一次，当天已领过不再发 | G | 已核验 | 无 |
| A302 | 表28行7 | 免费积分单价／¥0.032／必填且大于0／到账时写入该批。改后只影响之后新发放的免费积分。已经到账的批次单价不变 | M | 已核验 | 无 |
| A303 | 表28行8 | 并发任务数／4／必填／非会员权限 | G | 已核验 | 无 |
| A304 | 表28行9 | 云端存储／3GB／必填／非会员权限 | G | 已核验 | 无 |
| A305 | 段161 | 免费积分单价：免费积分的单价在到账时写入该批，用当时的免费积分单价。改配置只影响之后新发放的免费积分。已经到账的批次单价不变。扣的时候用该批单价，不用现在配置里的数。会员积分和超市积分用到账时锁定的 … | M | 已核验 | 无 |
| A306 | 段162 | 每日登录固定当日有效，次日 0 点清零，这一条不单独配置。 | G | 已核验 | 无 |
| A307 | 段163 | 点击保存后的生效范围： | G | 索引 | 无独立验收动作 |
| A308 | 段164 | ● 赠送配置只影响之后新发放的注册礼和每日登录。已经到账的积分和到期日不变。 | G | 已核验 | 无 |
| A309 | 段165 | ● 免费积分单价只影响之后新发放的免费积分。已经到账的单价不变。已经开始的生成仍用开始时各批次上的单价。 | M | 已核验 | 无 |
| A310 | 段166 | 模型&定价配置 | M | 索引 | 无独立验收动作 |
| A311 | 段167 | 可以手动新增、删除、修改模型。页面左侧是模型列表，右侧是「添加模型定价」。删光后，前端页面显示暂无模型。 | M | 已核验 | 无 |
| A312 | 段168 | 列表默认按添加时间排序，最新添加的排在最上边。列表默认每页 20 条，打开时在第 1 页，并显示总计。先按搜索结果筛，再分页。改搜索词后回到第 1 页。 | M | 已核验 | 核对新模型置顶、分页重置、重复名、标签多选、计费方式和倍率组合筛选。见 [pricing-combined-1440](acceptance/pricing-combined-1440.png) |
| A313 | 段169 | 列表上方：搜索框占位「搜索模型...」。筛选项为「+ 标签」「+ 计费方式」「+ 倍率」「+ 模式」。页面右上角：「添加模型」「重置价格」。 | M | 已核验 | 核对搜索占位、四个筛选项、添加和重置入口及组合筛选结果。见 [pricing-combined-1440](acceptance/pricing-combined-1440.png) |
| A314 | 段170 | 重置价格：先确认。确认后，默认表里有的模型，基准值和倍率恢复成默认表；默认表里没有的模型，价格不动，倍率恢复为 1。写操作日志。未确认则不改。 | M | 已核验 | 无 |
| A315 | 段171 | 左侧模型列表： | M | 索引 | 无独立验收动作 |
| A316 | 表29行1 | 列／说明 | M | 索引 | 无独立验收动作 |
| A317 | 表29行2 | 模型名称／模型名称 | M | 已核验 | 核对新模型置顶、分页重置、重复名、标签多选、计费方式和倍率组合筛选。见 [pricing-combined-1440](acceptance/pricing-combined-1440.png) |
| A318 | 表29行3 | 标签／可多选。语言模型、图片模型、视频模型、音频模型等，可由管理员配置。没有则空着 | M | 已核验 | 核对新模型置顶、分页重置、重复名、标签多选、计费方式和倍率组合筛选。见 [pricing-combined-1440](acceptance/pricing-combined-1440.png) |
| A319 | 表29行4 | 计费方式／按量计费、按秒计费、按张计费等，可由管理员配置。没有则空着 | M | 已核验 | 核对新模型置顶、分页重置、重复名、标签多选、计费方式和倍率组合筛选。见 [pricing-combined-1440](acceptance/pricing-combined-1440.png) |
| A320 | 表29行5 | 倍率／每个模型 1 个。没有单独配置的为 1，新增默认为 1，必须大于 0。 | M | 已核验 | 无 |
| A321 | 表29行6 | 模式／当前定价模式。可由管理员配置 | M | 已核验 | 核对新模型置顶、分页重置、重复名、标签多选、计费方式和倍率组合筛选。见 [pricing-combined-1440](acceptance/pricing-combined-1440.png) |
| A322 | 表29行7 | 操作／铅笔为编辑，打开右侧定价。省略号中为删除 | M | 索引 | 无独立验收动作 |
| A323 | 段173 | 添加/编辑  模型定价 | M | 索引 | 无独立验收动作 |
| A324 | 段174 | 点「添加模型」或某一行的编辑，右侧打开定价表单。没通过校验就不加入表，也不写日志。修改后只影响之后新开始的生成。 | M | 已核验 | 无 |
| A325 | 表30行1 | 字段／默认／必填／说明 | M | 索引 | 无独立验收动作 |
| A326 | 表30行2 | 模型名称／空，占位 gpt-4／必填／手填，不能重复。说明文案：API 请求中使用的确切模型标识符 | M | 已核验 | 核对新模型置顶、分页重置、重复名、标签多选、计费方式和倍率组合筛选。见 [pricing-combined-1440](acceptance/pricing-combined-1440.png) |
| A327 | 表30行3 | 标签／空／／可多选 | M | 已核验 | 核对新模型置顶、分页重置、重复名、标签多选、计费方式和倍率组合筛选。见 [pricing-combined-1440](acceptance/pricing-combined-1440.png) |
| A328 | 表30行4 | 计费方式／空／／单选 | M | 已核验 | 核对新模型置顶、分页重置、重复名、标签多选、计费方式和倍率组合筛选。见 [pricing-combined-1440](acceptance/pricing-combined-1440.png) |
| A329 | 表30行5 | 倍率／1／必填／手填 | M | 已核验 | 无 |
| A330 | 表30行6 | 模式／按 Token／必填／单选：按 Token、按秒分辨率、按秒输入/输出分辨率、按Token分辨率、按张输入输出等等。切换后，下面的价格项换成该模式的表单。切换模式后，上一种模式的价格清掉，只保留… | M | 已核验 | 无 |
| A331 | 段176 | 删除：先弹出确认弹窗。点取消则这一行还在。点确认后，模型列表不再出现它；模型列表，如果当前搜索条件中已经没有模型时，显示暂无模型。模型定价表当前选中的就是它时，更新为当前搜索条件中的第一个；如果不是它… | M | 已核验 | 无 |
| A332 | 段177 | 按 Token 时，价格单位是 ￥/1M，占位为 0。输入价格始终展示，没有开关。其余通道各有一个开关，关闭时输入框不可改。 | M | 索引 | 无独立验收动作 |
| A333 | 表31行1 | 价格通道／默认￥/1M／说明 | M | 索引 | 无独立验收动作 |
| A334 | 表31行2 | 输入价格／空／每百万输入 token 的价格 | M | 已核验 | 无 |
| A335 | 表31行3 | 补全价格／空，开关默认关／生成内容的输出 token 价格 | M | 已核验 | 无 |
| A336 | 表31行4 | 缓存读取价格／空，开关默认关／缓存读取 token 价格 | M | 已核验 | 无 |
| A337 | 表31行5 | 缓存写入价格／空，开关默认关／缓存写入 token 价格。 | M | 已核验 | 无 |
| A338 | 表31行6 | 图像输入价格／空，开关默认关／ | M | 已核验 | 无 |
| A339 | 表31行7 | 音频输入价格／空，开关默认关／ | M | 已核验 | 无 |
| A340 | 表31行8 | 音频输出价格／空，开关默认关／ | M | 已核验 | 无 |
| A341 | 段179 | 按秒分辨率 | M | 索引 | 无独立验收动作 |
| A342 | 段180 | 顶部说明文字：每档分辨率生成视频的每秒单价。开始时按用户提交的秒数预扣。结束时按上游实际时长和实际分辨率重算。实际更少则退差额，实际更多则按差额继续扣。扣不满也保留生成结果。 | M | 已核验 | 无 |
| A343 | 段181 | 底部文字：未填写的分辨率，对该模型返回 400，拒绝请求。 | M | 已核验 | 无 |
| A344 | 段182 | 单位是 ￥/秒。占位为 0。 | M | 已核验 | 无 |
| A345 | 表32行1 | 分辨率／价格／说明 | M | 索引 | 无独立验收动作 |
| A346 | 表32行2 | 480p／空／该档每秒单价 | M | 已核验 | 无 |
| A347 | 表32行3 | 720p／空／该档每秒单价 | M | 已核验 | 无 |
| A348 | 表32行4 | 1080p／空／该档每秒单价 | M | 已核验 | 无 |
| A349 | 表32行5 | 4k／空／该档每秒单价 | M | 已核验 | 无 |
| A350 | 段184 | 按秒输入/输出分辨率 | M | 索引 | 无独立验收动作 |
| A351 | 段185 | 顶部说明文字：每档分辨率的每秒单价，输入（参考）视频与生成视频分开计价。开始时只按输出秒数预扣，输入视频不计入预扣。结束时按上游输入秒数、输出秒数和实际分辨率重算。实际更少则退差额，实际更多则按差额继… | M | 已核验 | 无 |
| A352 | 段186 | 单位是 ￥/秒。占位为 0。 | M | 已核验 | 无 |
| A353 | 表33行1 | 分辨率／输入价格／输出价格 | M | 索引 | 无独立验收动作 |
| A354 | 表33行2 | 480p／空／空 | M | 已核验 | 无 |
| A355 | 表33行3 | 720p／空／空 | M | 已核验 | 无 |
| A356 | 表33行4 | 1080p／空／空 | M | 已核验 | 无 |
| A357 | 表33行5 | 4k／空／空 | M | 已核验 | 无 |
| A358 | 表33行6 | 4k-hdr／空／空 | M | 已核验 | 无 |
| A359 | 段188 | 底部文字：仅当输出价格大于 0 时，该分辨率才生效。输入价格填 0，表示只对生成视频计费。未填写的分辨率，对该模型返回 400，拒绝请求。 | M | 已核验 | 无 |
| A360 | 段189 | 按Token分辨率 | M | 索引 | 无独立验收动作 |
| A361 | 段190 | 顶部说明：每档分辨率含视频输入、不含视频输入的每百万 token 单价。每一格都是该档的 ¥/1M 单价，不拿 480p 去换算其他档。 | M | 已核验 | 无 |
| A362 | 段191 | 单位是 ￥/1M。占位为 0。 | M | 已核验 | 无 |
| A363 | 表34行1 | 分辨率／不含视频输入／含视频输入 | M | 索引 | 无独立验收动作 |
| A364 | 表34行2 | 480p／空／空 | M | 已核验 | 无 |
| A365 | 表34行3 | 720p／空／空 | M | 已核验 | 无 |
| A366 | 表34行4 | 1080p／空／空 | M | 已核验 | 无 |
| A367 | 表34行5 | 4k／空／空 | M | 已核验 | 无 |
| A368 | 段193 | 底部文字：未填写的分辨率，对该模型返回 400，拒绝请求。 | M | 已核验 | 无 |
| A369 | 段194 | 按张输入输出 | M | 索引 | 无独立验收动作 |
| A370 | 段195 | 单位是 ￥/张。占位为 0。 | M | 已核验 | 无 |
| A371 | 表35行1 | 字段／价格／说明 | M | 索引 | 无独立验收动作 |
| A372 | 表35行2 | 输入图单价／空／每张参考图，单位 ¥/张 | M | 已核验 | 无 |
| A373 | 表35行3 | 输出图单价／空／每张生成图，单位 ¥/张 | M | 已核验 | 无 |
| A374 | 段197 | 表单右下角是「保存模型价格」。 | M | 已核验 | 无 |
| A375 | 段198 | 保存成功：列表仍按添加时间把最新的排在最上边。画布生成文字、图、视频等按新表的模型标签选择对应模型。 | M | 已核验 | 新增模型置顶。TestCanvasPriceRelay 验证新标签立即筛选已授权模型。见 [pricing-filtered-1440](acceptance/pricing-filtered-1440.png) |
| A376 | 段199 | 点击保存后的生效范围： | M | 索引 | 无独立验收动作 |
| A377 | 段200 | ● 模型价格和倍率只影响之后新开始的生成。已经开始的生成仍用开始时锁定的数值。 | M | 已核验 | 无 |
| A378 | 段201 | 操作日志写出新增模型、删除模型、编辑模型的变化。 | M | 已核验 | 无 |
| A379 | 段202 | 用户积分管理 | Q | 索引 | 无独立验收动作 |
| A380 | 段203 | 仅管理员可见。查看每个用户账上的积分。这一页不能改余额，也不能改赠送、超市档位和免费积分单价。在「3.1.3管理页面-字段配置页」里改，改配置的记录写在那里的操作日志。 | Q | 已核验 | 无 |
| A381 | 段204 | 默认每页 20 条，打开时在第 1 页。先按搜索结果筛，再分页。改搜索词后回到第 1 页。 | Q | 已核验 | 21 条命中，第一页 20 条、下一页 1 条，改条件回首页，核对接口与页面记录一致。见 [ledger-accounts-1440](acceptance/ledger-accounts-1440.png) |
| A382 | 段205 | 搜索项：用户名（模糊搜索） | Q | 已核验 | 无 |
| A383 | 表36行1 | 列／说明 | Q | 索引 | 无独立验收动作 |
| A384 | 表36行2 | 用户／积分所属用户 | Q | 已核验 | 无 |
| A385 | 表36行3 | 免费积分／注册礼和每日登录还没用完、还没到期的合计 | Q | 已核验 | 无 |
| A386 | 表36行4 | 会员订购积分／当前各期会员积分还没用完、还没到期的合计 | Q | 已核验 | 无 |
| A387 | 表36行5 | 通用充值积分／超市购买还没用完、还没到期的合计 | Q | 已核验 | 无 |
| A388 | 表36行6 | 合计／上面三类相加 | Q | 已核验 | 无 |
| A389 | 表36行7 | 消耗顺序／该用户当前的类别顺序。默认免费积分 → 会员订购积分 → 通用充值积分。用户改过的，按改后的顺序显示。同一类里先扣到期更早的。到期日相同，先扣更早到账的那一批 | Q | 已核验 | 无 |
| A390 | 表36行8 | 详情／积分批次、积分流水。点跳转到该用户的积分明细页面 | Q | 已核验 | 无 |
| A391 | 段207 | 积分批次明细 | Q | 索引 | 无独立验收动作 |
| A392 | 段208 | 默认每页 20 条，打开时在第 1 页。先按搜索结果筛，再分页。改搜索词后回到第 1 页。 | Q | 已核验 | 21 条命中，第一页 20 条、下一页 1 条，改条件回首页，核对接口与页面记录一致。见 [ledger-batches-1440](acceptance/ledger-batches-1440.png) |
| A393 | 段209 | 页面上方展示  用户名，以及积分合计、免费积分、会员订购积分、通用充值积分 | Q | 已核验 | 无 |
| A394 | 段210 | 搜索项：积分类别（下拉）、来源（下拉）、状态（下拉）。 | Q | 已核验 | 无 |
| A395 | 表37行1 | 列／说明 | Q | 索引 | 无独立验收动作 |
| A396 | 表37行2 | 积分类别／免费积分、会员订购积分、通用充值积分 | Q | 已核验 | 无 |
| A397 | 表37行3 | 来源／注册礼、每日登录、积分超市、会员发放、升档补发。失败退回通常退回原批次。原批次已是已清零时，不把积分加回旧批次，也不改已有升档补发批次。退回积分大于 0 且单价大于 0 时另建一批，来源为失败退… | Q | 已核验 | 无 |
| A398 | 表37行4 | 到账积分／这一批到账时的积分 | Q | 已核验 | 无 |
| A399 | 表37行5 | 剩余积分／还没用完的积分。用完为 0（各类积分消耗之后，此字段要及时更新！！） | Q | 已核验 | 无 |
| A400 | 表37行6 | 批次金额／到账时锁定，保留 8 位小数。免费积分 = 到账积分 × 当时的免费积分单价。会员和超市先算单价 = 业务金额 ÷ 到账积分，四舍五入保留 8 位小数，批次金额 = 到账积分 × 该单价。业… | Q | 已核验 | 无 |
| A401 | 表37行7 | 剩余金额／到账时等于批次金额。生成消耗时减去本批实付金额。失败退回退回原批次时，加上退回的实付。退回的实付用正数，等于退回积分 × 该批单价。退回的实付是 0 时，剩余金额不加。到期清零、升档清零把剩… | Q | 已核验 | 无 |
| A402 | 表37行8 | 该批单价／到账时锁定，保留 8 位小数。免费积分用当时的免费积分单价。会员和超市：单价 = 业务金额 ÷ 到账积分，四舍五入保留 8 位小数。扣费和退回用这个 8 位单价，不用页面上四舍五入到元的折合… | Q | 已核验 | 无 |
| A403 | 表37行9 | 生效时间／这一批开始可用的时间 | Q | 已核验 | 无 |
| A404 | 表37行10 | 到期时间／到账时锁定的到期日。每日登录为当天结束。退回不改这个日期 | Q | 已核验 | 无 |
| A405 | 表37行11 | 创建时间／ | Q | 已核验 | 无 |
| A406 | 表37行12 | 状态／可用、已用完、已过期、已清零。全部用完才是已用完，全部过期才是已过期。已清零只用于升档清掉的批次。各类积分过期或升档清零之后，此字段要及时更新。 | Q | 已核验 | 无 |
| A407 | 段212 | 积分流水明细 | F | 索引 | 无独立验收动作 |
| A408 | 段213 | 记这个用户积分账上的每一次变动。只追加，不能修改，不能删除。 | F | 已核验 | 无 |
| A409 | 段214 | 生成消耗既扣积分，也算这一批换成的钱。来源为「生成消耗」的行，就是使用日志消耗明细里的一批。整单的预扣金额、用户应付金额、用户实付金额、渠道实收、利润在使用日志那一行，用上游请求 ID、任务 ID 打… | F | 已核验 | 无 |
| A410 | 段215 | 搜索项：用户名（模糊搜索）、操作类型（下拉）、来源（下拉）、时间范围。 | F | 已核验 | 无 |
| A411 | 段216 | 默认每页 20 条，打开时在第 1 页。先按搜索结果筛，再分页。改搜索词后回到第 1 页。 | F | 已核验 | 21 条命中，第一页 20 条、下一页 1 条，改条件回首页，核对接口与页面记录一致。见 [ledger-flows-1440](acceptance/ledger-flows-1440.png) |
| A412 | 段217 | 以下字段没有的时候空着： | F | 已核验 | 无 |
| A413 | 表38行1 | 字段／说明 | F | 索引 | 无独立验收动作 |
| A414 | 表38行2 | 时间／余额发生变化的时间 | F | 已核验 | 无 |
| A415 | 表38行3 | 用户／积分所属用户 | F | 已核验 | 无 |
| A416 | 表38行4 | 操作类型／到账（失败退回的算在这里）、消耗、过期 | F | 已核验 | 无 |
| A417 | 表38行5 | 来源（对应前端页面的获取来源、任务类型）／注册礼、每日登录、积分超市、会员发放、升档补发、升档清零、生成消耗、失败退回、到期清零。默认项不能新增、不能删除、不能改数据值。排序可以改 | F | 已核验 | 无 |
| A418 | 表38行6 | 积分类别／免费积分、会员订购积分、通用充值积分。 | F | 已核验 | 无 |
| A419 | 表38行7 | 模型／所用模型 | F | 已核验 | 无 |
| A420 | 表38行8 | 变更积分／按照来源判断正负，正（注册礼、每日登录、积分超市、会员发放、升档补发、失败退回）负（升档清零、生成消耗、到期清零） | F | 已核验 | 无 |
| A421 | 表38行9 | 积分值／变动之后的这一批剩余，以及这一类余额 | F | 已核验 | 无 |
| A422 | 表38行10 | 该批单价／这一批到账时锁定的单价 | F | 已核验 | 无 |
| A423 | 表38行11 | 本批应付金额／这一批当初从预扣金额里分到的数。整批扣光时等于本批实付金额。结清时等于结清当时的剩余应付。生成消耗写这个数。实际应付少于预扣的失败退回，从最后扣到的一批往前退。整批退完时，写该批原来的本… | F | 已核验 | 无 |
| A424 | 表38行12 | 本批实付金额／这一批扣掉的积分 × 该批单价。生成消耗写这个数。失败退回写退回的实付的相反数。退回的实付 = 退回积分 × 该批单价。不足 1 积分时写 0。整单失败写扣减时这个数的相反数。其他没有金额的空着 | F | 已核验 | 无 |
| A425 | 表38行13 | 到期日／这一批原来的到期日。退回不改这个日期。这一批已经过了到期日的，先记一行到账、失败退回，再记一行过期、到期清零 | F | 已核验 | 无 |
| A426 | 表38行14 | 上游请求 ID／生成消耗和失败退回时写上游请求的 id。 | F | 已核验 | 无 |
| A427 | 表38行15 | 任务 ID／异步任务编号。没有异步任务时空着 | F | 已核验 | 无 |
| A428 | 表38行16 | 创建时间／ | F | 已核验 | 无 |
| A429 | 段219 | 根据字典管理，操作类型选定后，下拉应该只出对应那一份字典： | F | 已核验 | 无 |
| A430 | 段220 | 到账的来源：注册礼、每日登录、积分超市（到账 = 充 + 赠，记在同一批）、会员发放、升档补发、失败退回。 | F | 已核验 | 无 |
| A431 | 段221 | 消耗的来源：生成消耗、升档清零。 | F | 已核验 | 无 |
| A432 | 段222 | 过期的来源：到期清零。 | F | 已核验 | 无 |
| A433 | 段223 | 到期没用完、每日登录次日 0 点清掉，用到期清零。 | F | 已核验 | 无 |
| A434 | 段224 | 免费积分到期 | E | 索引 | 无独立验收动作 |
| A435 | 段225 | 注册礼到期、每日登录次日 0 点，都按到期清零。 | E | 已核验 | 无 |
| A436 | 段226 | 到期时刻到达且该批剩余大于 0：剩余积分改为 0，剩余金额改为 0，状态改为已过期。流水写一行，操作类型为过期，来源为到期清零，变更积分是被清掉的剩余、为负，到期日仍是原来的到期日。本批应付金额、本批… | E | 已核验 | 无 |
| A437 | 段227 | 失败退回 | E | 索引 | 无独立验收动作 |
| A438 | 段228 | 失败退回时，按当时扣掉的每一批把积分加回原批次。流水写一行，操作类型为到账，来源为失败退回，变更积分为正。到期日不改。剩余金额按退回的实付增加。退回的实付用正数，等于退回积分 × 该批单价。退回的实付… | E | 已核验 | 无 |
| A439 | 段229 | 这一批已经过了到期日：剩余金额先按退回的实付增加。先记一行到账、失败退回，再立刻记一行过期、到期清零，剩余积分和剩余金额都改为 0，状态仍为已过期。三类余额不增加。 | E | 已核验 | 无 |
| A440 | 段230 | 原批次已是已清零时，不把积分加回旧批次，旧批次剩余积分和剩余金额仍是 0，状态仍是已清零。已有的升档补发批次不改到账积分、批次金额和单价。退回积分是 0：不新建批次，不除单价。流水仍写到账、失败退回，… | E | 已核验 | 无 |
| A441 | 段231 | 实际应付少于预扣的失败退回：从最后扣到的一批往前退。整批退完时，本批应付金额写该批原来的本批应付金额的相反数，差额减去该批原来的本批应付金额后继续往前。只退一部分时，本批应付金额写还没退完的整段应付差… | E | 已核验 | 无 |
| A442 | 段232 | 管理页面-会员管理 | C | 索引 | 无独立验收动作 |
| A443 | 段233 | 会员方案配置 | C | 索引 | 无独立验收动作 |
| A444 | 段234 | 默认五档见上文表格，列表按照金额从小到大排序。 | C | 已核验 | 无 |
| A445 | 段235 | 搜索框：档位名称（模糊搜索）、定位标签（模糊搜索）、可用模型。 | C | 已核验 | 三周期录入、同名与价格校验、搜索、上下架确认和重新载入。已售按原快照履约。见 [plan-status-1440](acceptance/plan-status-1440.png) |
| A446 | 段236 | 有三个tab可以切换： 连续包年、连续包季、连续包月。 | C | 已核验 | 三周期录入、同名与价格校验、搜索、上下架确认和重新载入。已售按原快照履约。见 [plan-status-1440](acceptance/plan-status-1440.png) |
| A447 | 表39行1 | 字段／默认／必填／说明 | C | 索引 | 无独立验收动作 |
| A448 | 表39行2 | 档位名称／新档位／必填／手填。不能重名，已有同名时用「新档位2」「新档位3」 | C | 已核验 | 三周期录入、同名与价格校验、搜索、上下架确认和重新载入。已售按原快照履约。见 [plan-status-1440](acceptance/plan-status-1440.png) |
| A449 | 表39行3 | 定位标签／空／／手填 | C | 已核验 | 三周期录入、同名与价格校验、搜索、上下架确认和重新载入。已售按原快照履约。见 [plan-status-1440](acceptance/plan-status-1440.png) |
| A450 | 表39行4 | 现价／0／必填／手填，不小于 0。每月积分大于 0 时必须大于 0。每月积分是 0 时可以是 0。原价不能小于现价 | C | 已核验 | 三周期录入、同名与价格校验、搜索、上下架确认和重新载入。已售按原快照履约。见 [plan-status-1440](acceptance/plan-status-1440.png) |
| A451 | 表39行5 | 原价／0／必填／手填，不小于 0 | C | 已核验 | 三周期录入、同名与价格校验、搜索、上下架确认和重新载入。已售按原快照履约。见 [plan-status-1440](acceptance/plan-status-1440.png) |
| A452 | 表39行6 | 立省／原价 − 现价／／自动生成 | C | 已核验 | 无 |
| A453 | 表39行7 | 折合每月金额／包年折合每月 = 年付现价 ÷ 12包季折合每月 = 季付现价 ÷ 3包月=现价／／自动生成。数据库存入金额按精确值到小数点后八位，页面上四舍五入到元。扣费不用这个页面价 | C | 已核验 | 无 |
| A454 | 表39行8 | 每月积分／0／必填／手填，不小于 0。大于 0 时，现价必须大于 0。是 0 时不建积分批次，积分单价空着，不除 | C | 已核验 | 无 |
| A455 | 表39行9 | 积分单价／包年 1 积分单价 = 年付现价 ÷ 12 ÷ 每月积分包季 1 积分单价 = 季付现价 ÷ 3 ÷ 每月积分包月 1 积分单价 = 月付现价 ÷每月积分／／自动生成。每月积分为 0 时，积… | C | 已核验 | 无 |
| A456 | 表39行10 | 续费价／空／／手填，空着表示一次性付费。填写时必须大于 0，为次年价、次季价或次月价。包年至尊填一次性付费，不填次年续费价 | C | 已核验 | 无 |
| A457 | 表39行11 | 可用模型／空／必填／可多选，并且模型后边附带模型的基准值 | C | 已核验 | 无 |
| A458 | 表39行12 | 并发任务数／空／必填／手填，不小于 0。个数。可用权益 | C | 已核验 | 无 |
| A459 | 表39行13 | 云端存储／空／必填／手填，不小于 0，单位是 GB。可用权益 | C | 已核验 | 无 |
| A460 | 表39行14 | 状态／在售／／在售、已下架。新增默认在售。下架、上架改状态，保存后生效。同一档在三个续费方式里状态相同。已下架仍留在配置表 | C | 已核验 | 无 |
| A461 | 段238 | 可新增、下架、上架、修改档位。三个连续付费方式的名称、积分、模型和权益分开设置。同一档的在售或已下架是一个状态，下架后包年、包季、包月都不再出售。全部下架后，开通会员页显示暂无在售档位。 | C | 已核验 | 无 |
| A462 | 段239 | 新增：点「新增档位」，加在列表最上方。默认名称「新档位」，同一付费方式里已经有同名时用「新档位2」「新档位3」。新增默认在售。 | C | 已核验 | 三周期录入、同名与价格校验、搜索、上下架确认和重新载入。已售按原快照履约。见 [plan-status-1440](acceptance/plan-status-1440.png) |
| A463 | 段240 | 下架：点该行「下架」，先弹出确认弹窗。点取消则这一行还是在售。点确认后，这一行仍留在配置表，状态先改为已下架。保存成功后不再出售这一档。开通会员页不展示它，也不能新开通或升到这一档。可以全部下架。已经… | C | 已核验 | 三周期录入、同名与价格校验、搜索、上下架确认和重新载入。已售按原快照履约。见 [plan-status-1440](acceptance/plan-status-1440.png) |
| A464 | 段241 | 上架：点该行「上架」，先弹出确认弹窗。点取消则仍是已下架。点确认后，状态先改为在售。保存成功后，三个续费方式重新出售这一档。 | C | 已核验 | 三周期录入、同名与价格校验、搜索、上下架确认和重新载入。已售按原快照履约。见 [plan-status-1440](acceptance/plan-status-1440.png) |
| A465 | 段242 | 保存成功：保存成功后按照金额从小到大排序。开通会员页面按在售档展示。操作日志按档位内部身份对照，所以改名称记在原档上，写变化前和变化后。新增、下架、上架各记一行。三个连续付费方式里改过的名称、每期积分… | C | 已核验 | 无 |
| A466 | 段243 | 点击保存后的生效范围： | C | 已核验 | 三周期录入、同名与价格校验、搜索、上下架确认和重新载入。已售按原快照履约。见 [plan-status-1440](acceptance/plan-status-1440.png) |
| A467 | 段244 | ● 会员方案配置只影响之后的新开通和续费。已经生效的订阅保持开通或升档时锁定的每期积分、价格、并发任务数和云端存储。 | C | 已核验 | 无 |
| A468 | 段245 | 会员用户管理 | V | 索引 | 无独立验收动作 |
| A469 | 段246 | 仅管理员可见。查看每个用户当前的会员。 | V | 已核验 | 无 |
| A470 | 段247 | 同一时间一个用户只有一档生效。列表按用户一行。 | V | 已核验 | 无 |
| A471 | 段248 | 默认每页 20 条，打开时在第 1 页。先按搜索结果筛，再分页。改搜索词后回到第 1 页。 | V | 已核验 | 无 |
| A472 | 段249 | 搜索项：用户名（模糊搜索）、档位名称（模糊搜索）、续费方式（下拉：全部、连续包年、连续包季、连续包月、未开通）、状态（下拉：全部、生效中、已到期、未开通）。列表按充值会员的时间倒序，最新的在最上边，未… | V | 已核验 | 无 |
| A473 | 表40行1 | 列／说明 | V | 索引 | 无独立验收动作 |
| A474 | 表40行2 | 用户／会员所属用户 | V | 已核验 | 无 |
| A475 | 表40行3 | 续费方式／连续包年、连续包季、连续包月。未开通空着 | V | 已核验 | 无 |
| A476 | 表40行4 | 当前档位／生效中的档位名称。没有会员时写未开通 | V | 已核验 | 无 |
| A477 | 表40行5 | 售价／未开通空着。开通、升档或续费成功当时锁定。续费成功改为这次实付的续费价，现价写成同一个数。配置更改会员方案时，这一行不变 | V | 已核验 | 无 |
| A478 | 表40行6 | 原价／未开通空着。开通、升档或续费成功当时锁定。续费成功改为扣款当时方案里的原价。配置更改会员方案时，这一行不变 | V | 已核验 | 无 |
| A479 | 表40行7 | 续费价／未开通空着。开通、升档或续费成功当时锁定。续费成功改为扣款当时方案里的续费价。配置更改会员方案时，这一行不变 | V | 已核验 | 无 |
| A480 | 表40行8 | 每月积分／未开通默认0。开通、升档或续费成功当时锁定。续费成功改为扣款当时方案里的每月积分。配置更改会员方案时，这一行不变 | V | 已核验 | 无 |
| A481 | 表40行9 | 状态／生效中、已到期、未开通。 | V | 已核验 | 无 |
| A482 | 表40行10 | 订阅到期日／整段订阅的结束日。未开通空着 | V | 已核验 | 无 |
| A483 | 表40行11 | 本期／第几期 。包年 12 期，包季 3 期，包月 1 期。每一期 31 天。未开通空着 | V | 已核验 | 无 |
| A484 | 表40行12 | 本期到期日／当前这一期积分和权益的到期时刻 | V | 已核验 | 无 |
| A485 | 表40行13 | 可用模型／未开通空着  。开通或升档当时锁定的数据，配置更改会员方案时，这一行不变 | V | 已核验 | 无 |
| A486 | 表40行14 | 并发任务数／未开通用赠送配置里的数。生效中用开通、升档或续费时锁定的数，配置更改会员方案时这一行不变 | V | 已核验 | 无 |
| A487 | 表40行15 | 云端存储／未开通用赠送配置里的数，单位是 GB。生效中用开通、升档或续费时锁定的数，配置更改会员方案时这一行不变 | V | 已核验 | 无 |
| A488 | 表40行16 | 自动续费状态／开或关、无（没有续费价）。（已取消自动续费的，权益用到订阅结束日） | V | 已核验 | 无 |
| A489 | 表40行17 | 操作栏／删除、升级会员、会员变更记录（点击显示变更记录弹窗） | V | 已核验 | 会员页与用户目录共用资格校验。有余额时确认删除返回 409，保留账号。 |
| A490 | 段251 | 未开通的用户仍在列表里。并发任务数和云端存储用赠送配置里的数。生效中的会员用开通或升档时锁定的这两个数。每日登录积分仍会发放，记在积分管理。 | V | 已核验 | 无 |
| A491 | 段252 | 到期处理 | X | 索引 | 无独立验收动作 |
| A492 | 段253 | 自动续费状态为开、关、无。到期分本期到期和订阅到期。 | X | 已核验 | 无 |
| A493 | 段254 | 本期到期 | X | 索引 | 无独立验收动作 |
| A494 | 段255 | 每一期 31 天。订阅到期日按期计算，最后一期的结束时刻就是订阅到期日。本期到期只在订阅结束日还没到时发生。两个到期落在同一时刻时只走订阅到期，积分只清一次。开、关、无三种状态处理相同。 | X | 已核验 | 无 |
| A495 | 段256 | 这一期没花完的会员订购积分按批次清掉。每一批写一行积分流水，操作类型为过期，来源为到期清零，变更积分是这一批剩余、为负。该批剩余积分改为 0，剩余金额改为 0，状态改为已过期。本批应付金额、本批实付金… | X | 已核验 | 无 |
| A496 | 段257 | 这次订阅里还有下一期时，到点发放下一期积分，不再扣款。下一期发放记流水。每期积分为 0 则不写批次、不写流水。没升过档：操作类型为到账，来源为会员发放。积分 = 锁定的每期积分。业务金额 = 这一轮售… | X | 已核验 | 无 |
| A497 | 段258 | 档位、续费方式、自动续费状态、订阅到期日不变。 | X | 已核验 | 检查真实历史快照中的档位、订阅日期及周期。 |
| A498 | 段259 | 记录在会员变更记录。 | X | 已核验 | 无 |
| A499 | 段260 | 订阅到期 | Z | 索引 | 无独立验收动作 |
| A500 | 段261 | 订阅结束日到达后，按当时的自动续费状态处理。 | Z | 已核验 | 验证模拟签约和扣款状态机。正式自动续费、代扣和解约待渠道支持 |
| A501 | 表41行1 | 自动续费状态／到期处理 | Z | 索引 | 无独立验收动作 |
| A502 | 表41行2 | 开／按该用户锁定的续费价自动扣款。扣款成功：先把上一轮最后一期还没用完的会员订购积分按批清掉。每一批剩余积分改为 0，剩余金额改为 0，状态改为已过期，流水记过期、到期清零。本批应付金额、本批实付金额… | Z | 已核验 | 已在模拟渠道验证签约、锁定续费价、扣款、拒付、幂等、恢复和解约。真实易支付禁用该能力。 |
| A503 | 表41行3 | 关／不扣款。改按下面的到期结束处理 | Z | 已核验 | 验证模拟签约和扣款状态机。正式自动续费、代扣和解约待渠道支持 |
| A504 | 表41行4 | 无／没有续费价，含包年至尊这种一次性订阅。不扣款。改按下面的到期结束处理 | Z | 已核验 | 验证模拟签约和扣款状态机。正式自动续费、代扣和解约待渠道支持 |
| A505 | 段263 | 到期结束： | X | 索引 | 无独立验收动作 |
| A506 | 段264 | 状态改为已到期。不再发放新的一期。 | X | 已核验 | 无 |
| A507 | 段265 | 最后一期没花完的会员订购积分按批次清掉。每一批写一行积分流水，操作类型为过期，来源为到期清零，变更积分是这一批剩余、为负。该批剩余积分改为 0，剩余金额改为 0，状态改为已过期。本批应付金额、本批实付… | X | 已核验 | 无 |
| A508 | 段266 | 权益回到未开通：并发任务数和云端存储改用赠送配置里的数。每日登录积分仍发放。 | X | 已核验 | 无 |
| A509 | 段267 | 通用充值积分、免费积分继续用到各自的到期日。 | X | 已核验 | 无 |
| A510 | 段268 | 会员变更记录写到期，操作人是系统，支付金额空着。 | X | 已核验 | 无 |
| A511 | 段269 | 会员变更记录 | K | 索引 | 无独立验收动作 |
| A512 | 段270 | 点某一行的「会员变更记录」，弹出这个用户的会员变更。只看这一个用户。记录只追加，不能修改，不能删除。这里记会员资格怎么变，买更低档被拦住、支付未成功，资格没变，不记。没有记录时显示暂无变更记录。 | K | 已核验 | 无 |
| A513 | 段271 | 搜索项：变更类型（下拉：全部、开通、续费、升档、取消自动续费、本期到期、订阅到期）、开始时间和结束时间。 | K | 已核验 | 无 |
| A514 | 段272 | 列表默认每页 20 条，打开时在第 1 页。先按搜索结果筛，再分页。改搜索词后回到第 1 页。 | K | 已核验 | 无 |
| A515 | 表42行1 | 字段／说明 | K | 索引 | 无独立验收动作 |
| A516 | 表42行2 | 变更时间／会员发生变化的时间 | K | 已核验 | 无 |
| A517 | 表42行3 | 变更类型／开通、续费、升档、取消自动续费、本期到期、订阅到期 | K | 已核验 | 无 |
| A518 | 表42行4 | 触发方／用户自己开通、续费、升档、取消自动续费时写该用户。管理员在本页升级时写该管理员用户名。本期到期和订阅到期写系统 | K | 已核验 | 无 |
| A519 | 表42行5 | 变更前／续费方式、档位、售价、原价、续费价、每月积分、状态、订阅到期日、本期、本期到期日、可用模型、并发任务数、云端存储、自动续费状态。原来没有会员时写未开通 | K | 已核验 | 无 |
| A520 | 表42行6 | 变更后／变化之后的续费方式、档位、售价、原价、续费价、每月积分、状态、订阅到期日、本期、本期到期日、可用模型、并发任务数、云端存储、自动续费状态。订阅结束，扣款未成功，不顺延时写订阅到期且不续费 | K | 已核验 | 无 |
| A521 | 表42行7 | 支付金额／开通和续费写实付金额。升档写补差款，管理员在本页升级时也写补差款。补差款为 ¥0.00 时写 ¥0.00。本期到期、订阅到期、取消自动续费空着。 | K | 已核验 | 无 |
| A522 | 表42行8 | 退未消耗／只有升档写。当期补发积分为 0 时，写清零前的未消耗金额，保留 8 位小数。未消耗金额是 0 时写 0。补发积分大于 0 时，未消耗金额进当期批次，这一格空着。其他变更类型空着。 | K | 已核验 | 无 |
| A523 | 段274 | 各类型写什么： | K | 索引 | 无独立验收动作 |
| A524 | 段275 | 开通：支付成功后写入。变更后为所买档位，到期日从支付成功起算。同时写会员用户行和第一期积分。会员用户行：状态为生效中。续费方式、档位、售价、原价、续费价、每月积分、可用模型、并发任务数、云端存储按这次… | K | 部分核验 | 已核验支付后权益快照。续费价不代表用户签约，只有渠道确认签约或有效续签才开启代扣，代购不能替本人签约。 |
| A525 | 段276 | 续费：订阅结束日扣款成功后写入。订阅顺延，自动续费仍为开。上一期清零和新一轮第 1 期的写法见上面「订阅到期」。每期积分为 0 则不写批次和流水。 | K | 已核验 | 无 |
| A526 | 段277 | 升档：升级成功后写入。档位改为目标档，订阅到期日不变。支付金额写补差款。当期补发积分为 0 时，退未消耗写清零前的未消耗金额，保留 8 位小数；未消耗金额是 0 时写 0。补发积分大于 0 时，退未消耗空着。 | K | 已核验 | 无 |
| A527 | 段278 | 取消自动续费：用户取消后写入。自动续费从开改为关，档位、到期日、积分不变，支付金额空着，触发方是该用户。 | K | 已核验 | 无 |
| A528 | 段279 | 本期到期：一期结束且订阅还没结束时写入。档位、续费方式和订阅到期日不变，本期进入下一期。这一期积分清零和下一期发放另记在积分流水。两个到期落在同一时刻时不写本期到期。 | K | 已核验 | 无 |
| A529 | 段280 | 订阅到期：只在不再顺延时写入，状态改为已到期。自动续费为开但扣款未成功时，变更后的自动续费写关。扣款成功并顺延时写续费，不写订阅到期。 | K | 已核验 | 无 |
| A530 | 段281 | 升级会员 | Upgrade | 索引 | 无独立验收动作 |
| A531 | 段282 | 点某一行的「升级会员」。已到期、已经是该续费方式在售档里的最高档时，这个操作不可点。 | Upgrade | 已核验 | 已核对同周期更高档下架、最高档和到期后禁升。 |
| A532 | 段283 | 同一时间仍只有一档。续费方式不变，订阅到期日不变。只能选同一续费方式里比当前更高的在售档，并且该档现价高于这次升档前会员行上锁定的低档现价。同档、更低档和已下架档不出现在选项里。已下架档仍按配置表里的… | Upgrade | 已核验 | 无 |
| A533 | 段284 | 如果是还未开通的用户，同画布页面开通会员 | Upgrade | 已核验 | 未开通会员的管理员代购报价与周期、档位和支付金额核对。见 [admin-join-1440](acceptance/admin-join-1440.png) |
| A534 | 段285 | 如果是之前已经是会员的用户，弹窗展示： | Upgrade | 已核验 | 核对升级选项和补差字段，模拟支付后另查变更快照、批次与资格。见 [admin-upgrade-1440](acceptance/admin-upgrade-1440.png) |
| A535 | 表43行1 | 序号／项／说明 | Upgrade | 索引 | 无独立验收动作 |
| A536 | 表43行2 | 1／用户／当前这一行的用户，不能改 | Upgrade | 已核验 | 无 |
| A537 | 表43行3 | 2／当前档位／只读 | Upgrade | 已核验 | 无 |
| A538 | 表43行4 | 3／续费方式／只读。连续包年/连续包季/连续包月 | Upgrade | 已核验 | 无 |
| A539 | 表43行5 | 4／目标档位／必选。只列出同一续费方式中更高的在售档，且该档现价高于会员行上锁定的低档现价 | Upgrade | 已核验 | 无 |
| A540 | 表43行6 | 5／剩余期数／还没结束的期，含当期。包年总期数 12，包季 3，包月 1 | Upgrade | 已核验 | 无 |
| A541 | 表43行7 | 6／低档现价／这次升档前会员行上锁定的现价。这一轮还没升过档时，用这一轮锁定的现价：开通的那一轮是开通价，续费成功后的那一轮是这次实付的续费价。同一轮再次升档，这是上一档升档成功时锁定的现价，不用更早… | Upgrade | 已核验 | 无 |
| A542 | 表43行8 | 7／高档现价／发起这次升档时、方案里目标档的现价。这一单写出后锁定，方案再改价不影响这一单。低档现价用这次升档前会员行上锁定的现价 | Upgrade | 已核验 | 无 |
| A543 | 表43行9 | 8／每期差价／（高档现价 − 低档现价）÷ 总期数。页面四舍五入到分，只用于显示。页面上的每期差价再乘剩余期数，不写入批次 | Upgrade | 已核验 | 无 |
| A544 | 表43行10 | 9／补差款／（高档现价 − 低档现价）× 剩余期数 ÷ 总期数，只四舍五入到分一次。这个数就是支付金额。按期计算，不按剩余天数折算。已结束的期不退款。高档现价低于或等于低档现价时，这一档不出现，不按负… | Upgrade | 已核验 | 无 |
| A545 | 表43行11 | 10／当期补发积分／高档每期积分 − 本期已消耗积分。结果小于 0 时为 0 | Upgrade | 已核验 | 无 |
| A546 | 表43行12 | 11／订阅到期日／只读，保持原到期日 | Upgrade | 已核验 | 无 |
| A547 | 表43行13 | 12／续费信息／如有，显示：次年/季/月 按¥XXX/年/季/月 可随时取消；如没有，显示：本订单为一次性支付，后续不会产生自动代扣 | Upgrade | 已核验 | 管理员无权替会员签约，代购确认明确标示一次性支付。TestCanvasShopDelegated 核对付款与权益归属。见 [admin-upgrade-1440](acceptance/admin-upgrade-1440.png) |
| A548 | 段287 | 支付方式：请使用XXX扫码支付，XX：XX：XX后二维码失效（默认15分钟有效） | Upgrade | 部分核验 | [代购扫码](acceptance/admin-qr-fixture-1440.png) 已核对金额、倒计时、失败撤码和恢复。未接通正式原生扫码。 |
| A549 | 段288 | 管理员升级同样扫码支付，支付成功才改资格。补差款为 ¥0.00 时不发起支付，直接按支付成功处理。支付金额写补差款。未开通用户按开通处理，支付金额写实付金额。 | Upgrade | 部分核验 | 管理员代购金额、模拟回调履约、零补差均已测。正式渠道使用托管收银台，未实测原生扫码。 |
| A550 | 段289 | 支付成功后： | Upgrade | 已核验 | 核对升级选项和补差字段，模拟支付后另查变更快照、批次与资格。见 [admin-upgrade-1440](acceptance/admin-upgrade-1440.png) |
| A551 | 段290 | 资格立即改为目标档，并锁定该档当时的每期积分、现价、原价、续费价、可用模型、并发任务数、云端存储。目标档有续费价则自动续费为开，没有续费价则自动续费为无。 | Upgrade | 部分核验 | 已核验支付后权益快照。续费价不代表用户签约，只有渠道确认签约或有效续签才开启代扣，代购不能替本人签约。 |
| A552 | 段291 | 清零前先读本期已消耗和未消耗金额。本期已消耗积分 = 这一期全部会员订购积分批次上，生成消耗扣掉的积分 − 失败退回退回的积分。两边都用正数。流水里生成消耗是负数、失败退回是正数，这里不要用带符号的变… | Upgrade | 已核验 | 无 |
| A553 | 段292 | 本期已经消耗的低档会员订购积分留在原批次，单价不变。还没用完的那一批剩余积分改为 0，剩余金额改为 0，状态改为已清零。已经是已用完的批次不改状态。操作类型为消耗，来源为升档清零，变更积分是这一批被清… | Upgrade | 已核验 | 无 |
| A554 | 段293 | 当期补发积分大于 0，且当期业务金额大于 0 时，记一条到账，来源为升档补发。当期业务金额 = 清零前的未消耗金额 + 本期记账差价。单价 = 当期业务金额 ÷ 当期补发积分，四舍五入保留 8 位小数… | Upgrade | 已核验 | 无 |
| A555 | 段294 | 补发积分为 0，或当期业务金额小于等于 0 时，不新建积分批次，也不新增订阅补差字段。没用完的低档积分仍做升档清零，剩余积分和剩余金额改为 0。未消耗金额不退款，不转入其他批次。本期记账差价留在升档变… | Upgrade | 已核验 | 无 |
| A556 | 段295 | 之后各期每期积分大于 0 才到账，来源仍是升档补发。积分 = 高档每期积分。业务金额 = 低档折合每期价 + 该期记账差价。单价 = 业务金额 ÷ 高档每期积分，四舍五入保留 8 位小数。批次金额 =… | Upgrade | 已核验 | 无 |
| A557 | 段296 | 写一条会员变更记录，操作类型为升档。 | Upgrade | 已核验 | 无 |
| A558 | 段297 | 低档现价 ¥569，高档现价 ¥1,000，总期数 12，剩余 7 期。补差款 = 431 × 7 ÷ 12 = 251.4166…，支付金额 ¥251.42。前 6 期记账差价各 ¥35.91714… | Upgrade | 已核验 | 无 |
| A559 | 段298 | 取消时，都不变，不写变更记录。 | Upgrade | 已核验 | 取消升级后逐字段比对变更记录和会员行，未提交订单。见 [admin-upgrade-offers-1440](acceptance/admin-upgrade-offers-1440.png) |
| A560 | 段299 | 管理页面-积分超市管理 | C | 索引 | 无独立验收动作 |
| A561 | 段300 | 积分超市配置 | C | 索引 | 无独立验收动作 |
| A562 | 段301 | 默认六档见上文「积分超市」表。列表从上到下按照 金额从小到大排序。可以新增、下架、上架、修改。全部下架后，超市显示暂无在售档位。 | C | 已核验 | 无 |
| A563 | 段302 | 新增：点「新增档位」，在表最上方加一行进行编辑。名称默认「新档位」，已经有同名时用「新档位2」「新档位3」...  到账和立省随这行的数字自动变。新增默认在售。 | C | 已核验 | 核对默认上架、重名编号、充值赠量与立省联动及保存后回读。见 [pack-editor-mobile-390](acceptance/pack-editor-mobile-390.png) |
| A564 | 段303 | 下架：点该行「下架」，先弹出确认弹窗。点取消则这一行还是在售。点确认后，这一行仍留在配置表，状态先改为已下架。保存成功后，超市不再展示该档，也不能再买。已经买到的这一档积分留在账上，数量和到期日都不变。 | C | 已核验 | 无 |
| A565 | 段304 | 上架：点该行「上架」，先弹出确认弹窗。点取消则仍是已下架。点确认后，状态先改为在售。保存成功后重新出现在超市，可以再买。 | C | 已核验 | 无 |
| A566 | 段305 | 保存成功：保存成功后按照金额从小到大排序。超市页面按在售档展示。操作日志按档位名称对照，写出新增档位、下架、上架，以及充、赠、售价、原价、有效期的变化前和变化后。改了名称，按原名称删除、新名称新增来记… | C | 已核验 | 无 |
| A567 | 段306 | 点击保存后的生效 范围： | C | 已核验 | 无 |
| A568 | 段307 | ● 积分超市配置只影响之后的新购买。已经到账的通用充值积分、到账数量和有效期不变。 | C | 已核验 | 无 |
| A569 | 段308 | 搜索框：档位名称（模糊搜索）。换到另一个配置页时，搜索词清空。 | C | 已核验 | 无 |
| A570 | 表44行1 | 字段／默认／必填／说明 | C | 已核验 | 无 |
| A571 | 表44行2 | 档位名称／新档位／必填／手填，不能和别的档重复。已有同名时用「新档位2」「新档位3」 | C | 已核验 | 无 |
| A572 | 表44行3 | 充／无／必填／手填，不小于 0。到账积分里的充值部分 | C | 已核验 | 无 |
| A573 | 表44行4 | 赠／0／必填／手填，不小于 0。在「充」之外加赠的积分。充 + 赠必须大于 0，否则不能保存。到账为 0 时不写批次，也不计算单价 | C | 已核验 | 无 |
| A574 | 表44行5 | 售价／无／必填／手填，必须大于 0。原价不能小于售价。已经买到的批次不因这条改单价 | C | 已核验 | 无 |
| A575 | 表44行6 | 原价／无／必填／手填，不小于 0，划线价 | C | 已核验 | 无 |
| A576 | 表44行7 | 有效期／24／必填／手填，不小于 1 的整数，单位是月。新增默认 24 个月，前端展示 2 年。（如果是12的倍数，前端页面展示X年。例如，填了24，前端展示2年） | C | 已核验 | 无 |
| A577 | 表44行8 | 状态／在售／／在售、已下架。新增默认在售。下架、上架改状态，保存后生效。已下架仍留在配置表 | C | 已核验 | 无 |
| A578 | 段310 | 系统自动生成，不手填： | C | 已核验 | 无 |
| A579 | 段311 | ● 到账积分 = 充 + 赠 | C | 已核验 | 无 |
| A580 | 段312 | ● 立省 = 原价 − 售价 | C | 已核验 | 无 |
| A581 | 段313 | 积分超市用户管理 | Shop | 索引 | 无独立验收动作 |
| A582 | 段314 | 仅管理员可见。 | Shop | 已核验 | 管理员查看购买与到期记录并发起充值报价，普通用户页面和接口均被拒绝。见 [admin-purchases-1440](acceptance/admin-purchases-1440.png) |
| A583 | 段315 | 每个用户一行数据。默认每页 20 条，打开时在第 1 页。先按搜索结果筛，再分页。改搜索词后回到第 1 页。列表按用户创建时间排序，最新的在最上边。 | Shop | 已核验 | 无 |
| A584 | 段316 | 搜索项：用户名（模糊搜索）、状态（下拉：全部、可用、已用完、已过期）。 | Shop | 已核验 | 无 |
| A585 | 表45行1 | 列／说明 | Shop | 索引 | 无独立验收动作 |
| A586 | 表45行2 | 用户名／用户 | Shop | 已核验 | 无 |
| A587 | 表45行3 | 积分超市积分余额／在积分超市购买的可用积分总和 | Shop | 已核验 | 无 |
| A588 | 表45行4 | 操作／积分充值、购买&到期记录，点击弹出这一笔的记录 | Shop | 已核验 | 管理员查看购买与到期记录并发起充值报价，普通用户页面和接口均被拒绝。见 [admin-purchases-1440](acceptance/admin-purchases-1440.png) |
| A589 | 段318 | 积分充值 | Shop | 索引 | 无独立验收动作 |
| A590 | 段319 | 同画布前端页面，也需要支付。管理员充值写管理员用户名 | Shop | 已核验 | 无 |
| A591 | 段320 | 购买&到期记录 | Shop | 索引 | 无独立验收动作 |
| A592 | 段321 | 查看用户买到的超市积分。一笔购买一行。多次购买分别列出，各自有自己的到期日。 | Shop | 已核验 | 无 |
| A593 | 段322 | 这一页不能改到账数量、单价和到期日。档位、充、赠、售价、原价、有效期在「积分超市配置」里改，改配置记在操作日志，只影响之后的新购买。 | Shop | 已核验 | 无 |
| A594 | 段323 | 默认每页 20 条，打开时在第 1 页。先按搜索结果筛，再分页。改搜索词后回到第 1 页。列表按到账时间倒序，最新的在最上边。 | Shop | 已核验 | 无 |
| A595 | 段324 | 搜索项：档位名称（模糊搜索）、状态（下拉：全部、可用、已用完、已过期）。 | Shop | 已核验 | 无 |
| A596 | 表46行1 | 列／说明 | Shop | 索引 | 无独立验收动作 |
| A597 | 表46行2 | 档位名称／支付成功时的档位名称。之后改档位名称，这一行不变 | Shop | 已核验 | 无 |
| A598 | 表46行3 | 充／这一笔里的充值积分 | Shop | 已核验 | 无 |
| A599 | 表46行4 | 赠／这一笔里的加赠积分。和充写在同一批 | Shop | 已核验 | 无 |
| A600 | 表46行5 | 到账积分／充 + 赠 | Shop | 已核验 | 无 |
| A601 | 表46行6 | 售价／这一笔实付金额 | Shop | 已核验 | 无 |
| A602 | 表46行7 | 原价／支付成功时的划线价 | Shop | 已核验 | 无 |
| A603 | 表46行8 | 立省／原价 − 售价 | Shop | 已核验 | 无 |
| A604 | 表46行9 | 该批单价／售价 ÷ 到账积分，四舍五入保留 8 位小数。到账时锁定。批次金额 = 到账积分 × 该批单价。售价和批次金额的零头不写入积分批次 | Shop | 已核验 | 无 |
| A605 | 表46行10 | 到账时间／支付成功的时间。积分从这时起可用 | Shop | 已核验 | 无 |
| A606 | 表46行11 | 有效期／支付成功时锁定的月数。是 12 的倍数时，列表展示为 X 年 | Shop | 已核验 | 无 |
| A607 | 表46行12 | 到期时间／从到账时间起按有效期计算 | Shop | 已核验 | 无 |
| A608 | 表46行13 | 剩余积分／这一笔还没用完的积分。用完或到期清掉后为 0 | Shop | 已核验 | 无 |
| A609 | 表46行14 | 状态／可用、已用完、已过期。剩余为 0 且未到到期时间，为已用完。到期时还有剩余，改为已过期。已经是已用完的，到期后仍为已用完 | Shop | 已核验 | 无 |
| A610 | 表46行15 | 触发方／购买写该用户。到期写系统。管理员充值写管理员用户名 | Shop | 已核验 | 无 |
| A611 | 段326 | 没有购买时，列表显示暂无购买记录。 | Shop | 已核验 | 无 |
| A612 | 段327 | 购买：支付成功后写入。积分立即到账，从到账时间起算有效期。支付未成功或用户取消，不出现在列表里，不写购买记录。同一笔支付重复成功时，只保留一行，积分只到账一次。 | Shop | 已核验 | 无 |
| A613 | 段328 | 到期：不另建一行，也不写变更类型。原来那笔还有剩余时，购买记录的剩余积分改为 0，对应积分批次的剩余积分和剩余金额都改为 0，状态改为已过期，触发方改为系统，并写一条到期清零流水。本批应付金额、本批实… | Shop | 已核验 | 无 |
| A614 | 段329 | 到期处理 | E | 索引 | 无独立验收动作 |
| A615 | 段330 | 到期时间到达后： | E | 索引 | 无独立验收动作 |
| A616 | 段331 | 这一笔还没用完的积分清零，购买记录的剩余积分改为 0，对应积分批次的剩余积分和剩余金额都改为 0，状态改为已过期。触发方改为系统。 | E | 已核验 | 无 |
| A617 | 段332 | 积分流水写一行：操作类型为过期，来源为到期清零，积分类别为通用充值积分，变更积分是被清掉的剩余、为负，到期日仍是原来的到期日。本批应付金额、本批实付金额空着。 | E | 已核验 | 无 |
| A618 | 段333 | 不另建购买记录，也不写变更类型。 | E | 已核验 | 无 |
| A619 | 段334 | 已经是已用完的，到期后仍为已用完，不改成已过期，不再写流水。 | E | 已核验 | 无 |
| A620 | 段335 | 免费积分、会员订购积分不受这一笔到期影响。会员到期后，这一笔仍用到自己的到期时间。 | E | 已核验 | 无 |
| A621 | 段342 | 第四章 产品非功能性需求 | QA | 索引 | 无独立验收动作 |
| A622 | 段343 | 1.响应时间 | QA | 索引 | 无独立验收动作 |
| A623 | 段344 | 在推荐配置环境下：页面响应时间在2秒内，数据同步时间在3秒内 | QA | 部分核验 | 仅有本机隔离短测，未指定推荐服务器或生产数据量。 |
| A624 | 段345 | 2.资源使用率 | QA | 索引 | 无独立验收动作 |
| A625 | 段346 | CPU占用率<=80%。内存占用率<=80%。 | QA | 部分核验 | 双应用进程短时采样，不代表整机长时间负载。 |
| A626 | 段347 | 3.安全需求 | QA | 索引 | 无独立验收动作 |
| A627 | 段348 | 通过权限配置功能后应完全符合权限限制，权限范围外的角色无法通过任何途径使用此功能。 | A | 部分核验 | 已测角色、按钮、跨账号、撤权和直调拒绝。未穷尽全部组合。 |
| A628 | 段349 | 4.可靠性需求 | QA | 索引 | 无独立验收动作 |
| A629 | 段350 | 因软件系统的失效而造成不能完成业务的概率要小于5‰。要求系统7x24小时运行，全年持续运行故障停运时间累计不能超过10小时。系统缺陷率每1,000小时最多发生1次故障。 | QA | 待核 | 需持续运行与故障记录，不能从本地短测推断年度停机和千小时缺陷率。 |
| A630 | 段351 | 5.可测试性需求 | QA | 索引 | 无独立验收动作 |
| A631 | 段352 | 交付的系统必须通过单元测试，并且是70%覆盖。开发活动必须使用回归测试，并允许在12小时内重新进行完整的测试。 | QA | 部分核验 | 本轮画布、积分和兼容请求 Go 语句覆盖率达标。整仓未达到相同证明范围。 |
| A632 | 段353 | 6.可维护性需求 | QA | 索引 | 无独立验收动作 |
| A633 | 段354 | 从接到修改请求后，对于普通修改应在1~2天内完成；对于评估后为重大需求或设计修改应在1周内完成。BUG修改时间不超过1个工作日，其他不超过2个工作日。任何对象的任何方法都不允许超过200行代码。安装新… | QA | 待核 | 已检查本次修改的 Go 业务方法，提供 trace_field.py 对比任意列快照并验证变动位置。历史代码全库、维护时限及生产升级仍需记录。 |
| A634 | 段355 | 7.系统扩展性要求 | QA | 索引 | 无独立验收动作 |
| A635 | 段356 | 暂无 | QA | 索引 | 无独立验收动作 |
| A636 | 段361 | 第五章 开发详细设计 | QA | 索引 | 无独立验收动作 |
| A637 | 段365 | 第六章  测试报告 | QA | 索引 | 无独立验收动作 |
| A638 | 段368 | 第七章  版本风险记录 | QA | 索引 | 无独立验收动作 |

## 用户端插图

| 编号 | 原文位置 | 需求摘录 | 关联码 | 实际结果 | 剩余阻塞或口径 |
|---|---|---|---|---|---|
| U图1 | 图片1 | 顶栏会员及悬停面板 | P | 已核验 | 核对 Web 顶栏、未开通入口、三类余额、消费顺序及客服。沿用站点主题。见 [wallet-inactive-1440](acceptance/wallet-inactive-1440.png) |
| U图2 | 图片2 | 客服二维码 | S | 部分核验 | [Web 客服入口](acceptance/support-1440.png) 已核对邮箱和二维码加载失败回退。隔离环境禁止访问公网图片，未核验实际二维码内容。 |
| U图3 | 图片3 | 超市档位和价格 | T | 已核验 | 核对 Web 六档积分商品及价格，按后台配置排序。见 [shop-1440](acceptance/shop-1440.png) |
| U图4 | 图片4 | 会员方案卡片 | N | 已核验 | 核对 Web 五档会员、三周期、价格和权益。无签约时按一次性购买显示。见 [guest-year-1440](acceptance/guest-year-1440.png) |
