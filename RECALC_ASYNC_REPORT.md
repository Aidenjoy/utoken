# 异步重算 + 404 修复 + 任务进度 UI 交付报告

日期：2026-12-09
分支：`recalc-async`（基于 `yunb` 48032089f，提交 2a276f428，已 push）
合并：已合入 `yunb`（记录分支 8d6e6bd3c 之上），冲突解决见第六节第 5 条。
工作树：`/Users/aiden/projects/vscode/utoken-recalc-async`（linked worktree，保留待统一清理）。本分支改动曾经 stash 备份后 `stash apply` 完整恢复到该 worktree（stash 未 drop）。
范围：**只含异步重算 / 404 修复 / 任务进度 UI**。渠道优惠记录模型、列表平铺、历史档案、金额正负、迁移拆分属另一条分支（已在 yunb），本分支未触碰。
约束遵守：**未部署、未触发生产重算**。生产库仅执行只读 dry-run（写回调全部替换为计数空操作，零写入）。

## 一、404 根因与上线结论

- 前端调用路径与后端注册路由逐字一致：`POST /api/channel-discounts/recalculate`、`GET /api/channel-discounts/recalculate/jobs`、`POST /api/channel-discounts/recalculate/control`、`GET /api/channel-discounts/credit-status`（`router/api-router.go:524-530`）。代码层不存在路由缺失或拼写不一致。
- 根因：**生产运行的是旧二进制**。渠道折扣改造已合入并 push 到 `yunb`，但生产未重新部署，旧进程里没有这些路由，因此每个请求都返回 404。
- 刷屏机制：axios 全局拦截器对每个 HTTP/业务错误都弹 toast，而余额状态是无条件 5s 轮询、任务查询默认重试 3 次 → 404 每 5s 弹一次并伴随重试，最终拖垮页面。
- **上线结论：必须重启 / 重新部署后端**（并同步前端产物）。只发前端不重启后端，404 依旧。
- 本次同时做了防御性修复：即使后端仍是旧版本，前端也只会提示一次并停止轮询，不再刷屏（见第三节）。

## 二、异步重算设计

### 接口与任务

- `POST /recalculate` 只创建任务行并立即返回 **202 Accepted** + 任务 id，请求内绝不处理数据。
- 任务表复用 `system_tasks`：`active_key = channel_recalc:<id>` 唯一索引保证同渠道同时只有一个活动任务，重复点击幂等返回同一任务。
- 独立状态字段（`state`/`result`）：`channel_id`、`phase`、`last_id`（游标）、`source_max_id`（发起时刻 cutoff）、`total`（进度分母）、`processed`、`updated`、`tasks_updated`、`stats_updated`、`receivable_cum`、`deducted_cum`、`skipped`/`skipped_total`、`progress`、`last_error`、`created_by`、`started_at`、`finished_at`。
- 写回范围由 `start_at`/`end_at` 限制；**累计始终从渠道第一条日志起**，范围外行照常推进累计但不写回。

### 后台执行

- id keyset 分批：`id > cursor ORDER BY id LIMIT 250`，批间 100ms 节流。选 id 而非 `(created_at,id)`：主键聚簇范围扫描、无 filesort，且余额按序重放本身要求 id 升序。
- **移除单次 5000 行上限**：一次运行连续重放到渠道最后一条日志，不再需要管理端反复点「续跑」。
- 每批落库断点（游标 + 累计值），暂停/取消在每批开头重读 payload 控制位后立即响应。
- 并发：新增 `SystemTaskParallelHandler`（`MaxRunning()` + `LockGroupForTask()`）。跨渠道全局最多同时 **2** 个重算；同渠道由 `active_key` + 每渠道锁组双重互斥。其余任务类型仍是每类型每轮一个，行为不变。
- 崩溃/重启恢复：租约过期时 `MarkSystemTaskLeaseExpired` 对重算任务**重排队为 pending**（保留 `active_key` 与 `state` 游标），runner 下一轮认领后从断点续跑；其他类型仍标记 failed。
- 进度：`processed * 100 / total`，`total` 为发起时刻 cutoff 内行数（续跑保持原值）；无 total 时回落 id 比例。
- cutoff 后追赶：收尾在渠道行锁内重置计数器 = 本次按序重建累计 + 宽限 2s 后重读游标之后新增行快照合计，运行期间热路径写入的行不重不漏。

## 三、前端改动

- `recalculate-dialog.tsx`：只创建任务，成功后 toast + 关闭弹窗；进度不在弹窗内。
- `recalc-progress.tsx`（新）：面板内联活动任务进度条 + `processed/total` + 暂停/取消/续跑；活动任务全部结束后刷新优惠余额、记录清单与日志。
- `recalc-history-dialog.tsx`（新）：「重算历史」弹窗，逐条展示状态/进度/计数/失败原因/跳过清单，paused/incomplete 可续跑。
- `recalc-job-card.tsx`：状态徽标始终展示，新增发起人、完成时间、`processed/total`。
- 轮询纪律：任务查询 `retry: false`，`refetchInterval` 回调在有活动任务时 2.5s、终态或**出错即停**；余额轮询同样出错即停。
- 单次提示：轮询/控制接口加 `skipErrorHandler`/`skipBusinessError` 绕过全局拦截器，组件用 `shouldToastQueryError` 只在「正常→出错」跳变时弹一次。
- 崩溃兜底：根路由已有 `RootError` 错误边界（自动刷新一次），无需新增。
- i18n：7 语言包（en/zh/zh-TW/fr/ru/ja/vi）各补 5 键，`new\u0061pi` 保护转义每文件恰 1 处，组件用到的 43 个键全部存在且无英文回落。

## 四、验证结果

分支 `recalc-async`（提交前）：

| 项 | 结果 |
|---|---|
| 后端 `go build ./...` | ✅ 通过 |
| 后端全量 `go test ./... -count=1` | ✅ 全部通过（25 包 ok，0 FAIL；一次性演练测试已删除） |
| 前端 typecheck（tsgo） | ✅ 通过 |
| 前端单测（bun test） | ✅ 254 通过 / 0 失败（含新增重算轮询/状态/单次提示 8 项） |
| 前端生产构建（rsbuild） | ✅ 通过 |
| 前端 lint（oxlint，upstream-discounts 全目录 17 文件） | ✅ 0 警告 0 错误 |
| 前端格式（oxfmt，本次 9 个文件，保护头安全） | ✅ 已格式化，许可头完整 |
| gofmt（本次后端文件） | ✅ 本次改动无差异；`controller/channel_discount.go` 余 1 处既有 `discountView` 对齐差异属记录分支范围，按提交范围规则未动 |
| 7 语言包 | ✅ 各 +5 键、键集一致、保护转义各 1 处 |
| #46 只读 dry-run | ✅ 零生产写入；部分轮次实测 + 生产耗时推算，见第五节 |

合并后 `yunb`（冲突解决 + `i18n:sync` 之后复跑）：

| 项 | 结果 |
|---|---|
| 后端 `go build ./...` | ✅ 通过 |
| 后端全量 `go test ./... -count=1` | ✅ **40 包 ok，0 FAIL**（model 14.6s、service 40.4s） |
| 前端 typecheck（tsgo） | ✅ 通过 |
| 前端单测（bun test） | ✅ **261 通过 / 0 失败**（本线 254 + 记录线 7，两侧用例全部保留） |
| 前端生产构建（rsbuild） | ✅ 通过 |
| 前端 lint（oxlint，upstream-discounts 16 文件） | ✅ 0 警告 0 错误 |
| 前端格式（oxfmt --check，3 个冲突解决文件） | ✅ 全部符合格式，许可头完整 |
| 7 语言包（`bun run i18n:sync`） | ✅ 各 8552 键、missing/extras 均 0、保护转义各 1 处 |
| 保护标识 | ✅ 合并 diff 中 `QuantumNous`/`new-api` 只有新增（新文件许可头），无删改 |
| 重算专属文件一致性 | ✅ `service/channel_recalc.go`、`service/system_task.go`、`model/system_task.go` 及三个测试文件、两个新组件与已验证分支版本逐字节一致 |

新增/替换的后端回归测试：`TestChannelRecalcContinuousRun`（5100 行一次跑完）、`TestChannelRecalcPauseResumeFromCursor`、`TestChannelRecalcCancelPreservesCounters`、`TestChannelRecalcDuplicateActiveIdempotent`、`TestChannelRecalcPostCutoffRowsCountedOnce`、`TestExpireStaleSystemTaskLockRequeuesChannelRecalc`、`TestSystemTaskClaimPassParallelRespectsMaxRunning`。

## 五、渠道 #46 只读 dry-run（新连续 worker）

方式：一次性 Go 测试（`DRYRUN_SQL_DSN` 环境变量门控，跑完即删）直连生产 MySQL 作为 `LOG_DB`，Create/Update/Delete 回调全部替换为计数空操作；任务行/渠道计数器/聚合写入只落本地 SQLite 夹具；渠道优惠配置与 options 定价从生产只读复制到夹具。**全程零生产写入**，未创建任何生产任务。

### 实测（部分轮次，按指示提前终止）

生产只读事实：渠道 #46 消费+退款日志 **326,453** 行，退款 **0** 行，优惠记录 **1** 条、调整链 **0** 条，余额 **B = 100,000,000 quota（¥200）**，未优惠窗口 1 段、配置进货折扣模型 8 个，cutoff `id = 345591`。

连续 worker 实跑 **9 分 46 秒**后按指示终止（未跑完整轮），断点计数：

| 项 | 值 |
|---|---|
| processed | 21,750 / 326,453（6.7%） |
| would_update_logs（写回被拦截计数） | 16,750 |
| skipped | 0 |
| last_id（游标） | 39,630 |
| receivable_cum | 175,697,760 |
| deducted_cum | 100,000,000（= B，余额已抵满，其后行实收=应收） |
| 生产写入 | **0**（Create/Update/Delete 回调全部为计数空操作） |

进度分母、游标推进、按序累计、余额抵满后不再抵扣的行为均与单测一致；`processed` 每 15s 稳定 +250~500，无跳变、无重复计数。

### 吞吐与生产耗时推算

- 批量 keyset 查询实测 **144~230ms / 250 行**，`EXPLAIN` 为 `type=range key=PRIMARY`，无 filesort；索引齐备（`PRIMARY`、`idx_logs_channel_id`、`idx_created_at_id`）。
- 退款回补的 `LIKE` 查找**不会触发**：#46 退款行 0、`upstream_official_quota` 为负的消费行 0（全表 `LIKE` 计数耗时 1.9s，仅一次性排查用）。
- 演练整体吞吐仅 **~38 行/秒**（250 行/批约 6.5s），瓶颈**不在 worker**：演练从本机跨网连生产 MySQL，而写回是逐行 `Update`，GORM 默认事务使每行额外产生 `BEGIN`/`COMMIT` 两次广域网往返（约 26ms/行）。生产进程与 MySQL 同机/同内网，该往返成本可忽略。
- 据此推算生产本机全量重算 #46：1,306 批 × (约 200ms 查询 + 100ms 节流 + 本地写回) ≈ **6~10 分钟**，一次运行跑完，无需反复续跑。**该推算未在生产本机实测**，上线后首次重算应以任务进度条实际耗时为准。
- 可选优化（本次未做，避免扩大改动面）：把逐行写回改为每批一个事务，可显著降低生产事务数与 binlog 压力。

## 六、上线步骤与残余风险

1. **重启 / 重新部署后端**（旧二进制是 404 根因），同时发布本次前端产物。
2. 部署后渠道累计应收/已抵扣在显式重算完成前不含历史；对有大额优惠的渠道（如 #46）在管理端发起一次全量重算即可对齐，一次运行跑完，无需反复续跑。
3. 重算期间跨渠道最多 2 个并发、批间 100ms 节流；#46（32.6 万行）生产本机全量重算推算约 **6~10 分钟**（第五节，未在生产本机实测），建议避开业务高峰，并以任务进度条实际耗时为准。
4. ClickHouse 日志库无稳定主键，发起时直接拒绝；当前生产为 MySQL，不受影响。
5. **合并记录（recalc-async → yunb）**：在记录分支合并 8d6e6bd3c 之上合并本分支。自动合并成功：`controller/channel_discount.go`（记录互斥校验 + 重算 202/发起人共存）、`upstream-discounts/api.ts`（历史档案接口下线 + 轮询跳过全局拦截器共存）、`types.ts`（`record_type`/带符号金额 + 重算 `total`/`created_by`/`finished_at` 共存，`UpstreamAdjustmentRecord` 仅 1 份）、7 个语言包（新增键区段不重叠）。手工解决 3 处冲突，一律保留 yunb 的记录侧结构、只叠加重算/404/进度代码：
   - `channel-credit-panel.tsx`：保留互斥两类入口（`addingKind`/`record_type`）与「Offer Balance」口径，删除历史档案按钮/弹窗/`Archive` 图标与 `archiveOpen`；叠加「重算历史」按钮、`historyOpen`、余额轮询出错即停 + 单次提示、`<RecalcProgress>` 与 `<RecalcHistoryDialog>`。
   - `lib.ts`：保留 `formatSignedAmount`/`offerAmountInputError`/`offerWindowInputError`，追加重算轮询/展示状态/单次提示纯函数。
   - `lib.test.ts`：两侧用例全部保留（导入按字母序合并），合并后 261 项全过。
   - 语言包合并后跑 `bun run i18n:sync`：7 文件各 8552 键、missing/extras 均 0、`new\u0061pi` 保护转义各恰 1 处，本次 5 个新键在 6 个非英语言均已翻译。
6. 既有 gofmt 漂移：`controller/channel_discount.go` 的 `discountView` 结构体对齐差异在 yunb（记录分支）即已存在，按「只提交自己改动」规则未动。