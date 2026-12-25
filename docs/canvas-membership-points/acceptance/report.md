# 友画会员积分隔离验收

- **started**　2026-12-25T08:00:13.988836+00:00
- **reproduce**　bash scripts/qa/run-all.sh
- **scope**　本机双进程独立 SQLite WAL，仅回环模拟支付、模型、邮件与对象存储
- **coverage_scope**　Go 门槛为画布、积分、本地账号和兼容请求相关文件；四包其他文件另计。Bun 只统计画布测试实际导入的模块。
- **performance_scope**　双实例 24 次面板请求、4 路并发，CPU 和 RSS 只采两应用进程，浏览器从登录后路由切换至首条记录可见。
- **long_term**　长期故障率、全年停机时长、千小时故障次数与维护周期未验证
- **server**　xinyangdeMacBook-Pro-7.local
- **platform**　macOS-27.2.1-arm64-arm-64bit-Mach-O
- **branch**　yunb-creative-points
- **commit**　0fc58b8c4c4748d401fe2188ef02e6d0fc4b781b
- **dirty**　True
- **versions**　{"go": "go version go1.27.4 darwin/arm64", "bun": "1.4.4", "node": "v26.8.1", "sqlite": "3.51.2"}
- **all_instrumented**　{"covered": 7443, "statements": 16058, "percent": 46.35}
- **canvas_and_points**　{"covered": 3870, "statements": 4894, "percent": 79.08}
- **frontend_imported**　{"functions": 76.43, "lines": 75.86}
- **sync_ms**　3.47
- **panel**　{"requests": 24, "concurrency": 4, "p95_ms": 4.96, "max_ms": 11.13, "process_cpu_pct": 10.23, "process_rss_mib": 117.38, "process_memory_pct": 0.358}
- **browser**　[{"user": "qa_member", "width": 1440, "renderMs": 121, "totalInteractionMs": 16778}, {"user": "qa_member", "width": 390, "renderMs": 155, "totalInteractionMs": 30706}, {"user": "qa_admin", "width": 1440, "renderMs": 236, "totalInteractionMs": 39314}]
- **counts**　{"pass": 164, "fail": 0, "skip": 0}
- **elapsed_seconds**　138.05
- **finished**　2026-12-25T08:02:32.034539+00:00

## 执行记录

|检查项|结果|秒|
|---|---|---:|
|隔离环境预检|pass|0.518|
|跨库离线字段变动核对|pass|0.001|
|model.TestActivitySnapshotQueries|pass|0.07|
|model.TestActivityLifecycle|pass|0.05|
|model.TestActivityReservation|pass|0.07|
|director.TestValidateRenderTimeline|pass|0|
|director.TestClipDuration|pass|0|
|director.TestTimelineTotalDuration|pass|0|
|director.TestPrivateReferenceOwnership|pass|0|
|tests.TestPendingVideoRecoveryIsPrefixAgnostic|pass|0|
|director.TestQueryVideoTaskSupportsExternalProtocols|pass|0|
|director.TestVideoPromptAssetReferencesBecomeMediaInputs|pass|0.01|
|model.TestActivitySettlement|pass|0.08|
|service.TestBillingLostResult|pass|0.1|
|service.TestCanvasPartialImageMeter|pass|0|
|service.TestCanvasMultimodalTokenMeter|pass|0|
|service.TestCreativeVideoAssetResolutionUsesOwnedServiceCopy|pass|0|
|model.TestActivitySweep|pass|0.05|
|model.TestActivityLoginFacts|pass|0.07|
|controller.TestCanvasPriceRelay|pass|0.27|
|model.TestActivityStreakAndTargeting|pass|0.04|
|model.TestActivityDirectorRecovery|pass|0.04|
|model.TestActivityProposal|pass|0.02|
|model.TestActivityAuditRollback|pass|0.02|
|model.TestActivitySwitchAndRisk|pass|0.03|
|controller.TestCanvasRelayMeterEvidence|pass|0.15|
|model.TestActivityBenefits|pass|0.03|
|model.TestBillingUnits|pass|0|
|mock.TestCanvasAccessDefaultsHTTP|pass|0.25|
|model.TestBillingCompetition|pass|0.05|
|model.TestBillingRecovery|pass|0.05|
|model.TestBillingConcurrentFreeze|pass|0.05|
|router.TestCanvasMembershipHTTP|pass|0.41|
|model.TestCanvasAccountReadFilters|pass|0.04|
|model.TestCanvasAccountGenerationHistory|pass|0.04|
|controller.TestLocalLogin|pass|0.34|
|controller.TestSourceAssetsAreOwnedAndBothReferenceFormatsResolve|pass|0|
|router.TestCanvasShopEpayHTTP|pass|0.24|
|router.TestCreativeAssetEndpointsAreRegistered|pass|0|
|mock.TestCanvasLivePermissionsHTTP|pass|0.87|
|model.TestCanvasDirectoryPermissions|pass|0.78|
|mock.TestCanvasConfigAuditHTTP|pass|0.2|
|mock.TestCanvasReadOnlyHTTP|pass|0.2|
|model.TestCanvasMailBinding|pass|0.43|
|model.TestCanvasAccessChangeCeiling|pass|0.02|
|model.TestCanvasCatalogContract|pass|0.03|
|model.TestCanvasMixedRounding|pass|0|
|model.TestCanvasHistoricUnitMigration|pass|0.03|
|model.TestCanvasSpecificationRates|pass|0.02|
|mock.TestCanvasDesktopWorkbench|pass|0.29|
|model.TestCanvasLegacyPriceTier|pass|0.02|
|model.TestCanvasBenefitsRevision|pass|0.03|
|mock.TestCanvasStorageAdmission|pass|0.07|
|model.TestCanvasPaidPeriods|pass|0.11|
|mock.TestCanvasStorageLocalFile|pass|0.07|
|model.TestCanvasUpgradePreview|pass|0.05|
|model.TestCanvasUpgradeQuarter|pass|0.03|
|model.TestCanvasUpgradeNoGrant|pass|0.07|
|model.TestCanvasUpgradeLegacyPrice|pass|0.03|
|model.TestCanvasUpgradeRecovery|pass|0.03|
|model.TestCanvasUpgradePeriodCutoff|pass|0.02|
|model.TestCanvasUpgradeAfterDebit|pass|0.04|
|model.TestCanvasUpgradeSevenPeriods|pass|0.03|
|model.TestCanvasUpgradeHistoricalTerm|pass|0.03|
|model.TestCanvasGiftDays|pass|0.03|
|model.TestCanvasPointAllocation|pass|0.03|
|model.TestCanvasPointExpiredHistory|pass|0.02|
|model.TestCanvasPointCompetition|pass|0.02|
|model.TestCanvasGiftFailureIsolation|pass|0.16|
|mock.TestCanvasAccountVerification|pass|0.6|
|mock.TestCanvasUsageEvidence|pass|0|
|mock.TestCanvasRequestLimits|pass|0|
|model.TestCanvasPricedBatchExpiry|pass|0.04|
|model.TestCanvasPointLegacyQuote|pass|0.06|
|model.TestCanvasPriceCalculation|pass|0|
|mock.TestCanvasLegacyCancellation|pass|0.09|
|model.TestCanvasPriceRequest|pass|0.03|
|model.TestCanvasPriceLastBatch|pass|0|
|model.TestCanvasPriceVideoReload|pass|0.02|
|mock.TestCanvasMailDelivery|pass|0.06|
|model.TestCanvasPriceDynamicMixed|pass|0.04|
|model.TestCanvasSupplementLedger|pass|0.03|
|model.TestCanvasFailureAfterExpiry|pass|0.02|
|model.TestCanvasShopRenewal|pass|0.12|
|model.TestCanvasShopAdmin|pass|0.03|
|model.TestCanvasShopFreePlan|pass|0.03|
|mock.TestCanvasMailResetHTTP|pass|0.27|
|model.TestCanvasShopPriceAudit|pass|0.03|
|model.TestCanvasShopEntitlements|pass|0.05|
|model.TestCanvasShopDelegated|pass|0.03|
|model.TestCanvasShopPendingTimeoutRecovery|pass|0.02|
|model.TestCanvasShopZeroPeriodPrice|pass|0.02|
|model.TestCanvasShopEpayHistory|pass|0.03|
|model.TestCanvasShopEpayLatePayment|pass|0.03|
|model.TestCanvasShopEpayConcurrentClaims|pass|0.02|
|model.TestCanvasShopDelegatedStatus|pass|0.02|
|model.TestCanvasShopMemberDirectory|pass|0.03|
|model.TestCanvasShopMemberTimeline|pass|0.03|
|model.TestCanvasShopPurchaseHistory|pass|0.05|
|model.TestCanvasShopCards|pass|0.02|
|model.TestCanvasShopLegacyProducts|pass|0.02|
|model.TestCanvasShopConfig|pass|0.04|
|model.TestCanvasShopPayment|pass|0.04|
|model.TestCanvasShopRecovery|pass|0.03|
|model.TestCanvasShopTerminal|pass|0.03|
|model.TestCanvasShopCapacity|pass|0.02|
|model.TestCanvasStorageReservation|pass|0.02|
|model.TestCanvasStorageLegacyLocal|pass|0.02|
|model.TestCanvasStorageConcurrent|pass|0.02|
|model.TestCanvasStorageUnknown|pass|0.02|
|model.TestUpsertCreativeModelCategoryOverride|pass|0|
|model.TestUpsertCreativeModelCategoryOverrideRejectsForeignService|pass|0|
|model.TestUpsertCreativeModelCategoryOverrideRejectsInvalidCategory|pass|0|
|model.TestResolveCreativeModelForCallUsesExplicitService|pass|0|
|model.TestResolveCreativeModelForCallRejectsForeignService|pass|0|
|model.TestResolveCreativeModelForCallAutoUsesSingleService|pass|0|
|model.TestResolveCreativeModelForCallRequiresModel|pass|0|
|model.TestClearDirectorModelServiceBinding|pass|0|
|model.TestCountPendingVideoGenerationsByService|pass|0|
|model.TestCreativeModelServiceLifecycle|pass|0|
|model.TestResolveCreativeModelUsesBoundService|pass|0|
|model.TestListDirectorAssetsSceneFilterIncludesLegacyNullRows|pass|0|
|model.TestDirectorCompletion|pass|0.03|
|model.TestGrowthInvite|pass|0.03|
|model.TestGrowthRedemption|pass|0.03|
|model.TestGrowthWorkbench|pass|0.04|
|model.TestGrowthRestrictions|pass|0.03|
|model.TestLocalAccountOwnership|pass|0.46|
|model.TestLockForUpdateEmitsRowLock|pass|0|
|model.TestPointLedger|pass|0.02|
|model.TestPointCompetition|pass|0.02|
|model.TestOperationBootstrap|pass|0.14|
|Go 画布与积分覆盖率门槛|pass|0.036|
|Go 单元与回归测试命令|pass|8.604|
|前端金额、模型权限与支付表单|pass|0.045|
|前端画布回归|pass|0.046|
|前端类型|pass|1.325|
|前端生产构建|pass|14.002|
|Go 生产编译（只编译，不启动）|pass|5.438|
|QA 实例编译|pass|3.578|
|邮件验证码、跨实例注册、重置密码与防重放|pass|0.409|
|本人、跨用户、跨站与管理员权限|pass|0.017|
|初始赠礼、查询分页、CSV 与重复登录|pass|0.069|
|管理定价与用户端 66 项公开倍率同版|pass|0.004|
|五种计价模式、规格和预扣金额|pass|0.006|
|目录与周期默认值|pass|0.001|
|双实例重复生成、免费批次与利润|pass|0.023|
|渠道请求号、实收与积分流水对账，管理员日志筛选和只读限制|pass|0.004|
|易支付错签、有效签名错金额、双实例并发通知与履约后重放|pass|0.014|
|并发消费、同键回放与余额同步|pass|0.01|
|聊天实际用量与同键重放|pass|0.008|
|回查断网、视频实际用量、逆序退差、终态重放|pass|0.013|
|年付开通、升级期间退款与补发|pass|0.025|
|后台账户、会员、超市、目录与历史筛选|pass|0.013|
|跨页独立购买、充值批次与余额增量|pass|0.106|
|正常收款后模拟履约异常，等待重启补偿|pass|0.008|
|多实例同步延迟和资源采样|pass|0.071|
|验收数据一致性|pass|0.002|
|浏览器登录、调序、下载、商品、会员、权限、使用日志|pass|101.321|
|浏览器变更与后台成功审计逐项核对|pass|0.004|
|视频时长与零价校验、异常图片待核和重放|pass|0.04|
|进程重启、迁移重入与跨期清零|pass|0.341|
|账本、流水、批次及订单一致性|pass|0.006|
|双实例验收环境与清理|pass|103.87|
