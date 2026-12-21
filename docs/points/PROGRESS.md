# 实施记录

## P1 源码核对

- 原版 dac5488ad → 第三阶段 6dd97c3b5 → 运营版 c758a682f。第三阶段有 point、activity、rewards 和 service/creative_auth，未引入独立账号或商城。原版有视频工厂和三个图片工作台，独立画布消费在后续版本。
- 后续 billing、consume、canvas 与会员计价、成本、客户端会话有交叉，growth 和活动事件依赖后续业务。按职责抽取，避免合入整阶段。仅做 Git 与源码检查。

## P2 独立工作区

新分支从 6dd97c3b5 创建并挂接。原分支保持在 c758a682f。未复制 .env、数据库或本机验收启动器。未运行测试。

## P3 选择性迁移

复用运营版的账本冻结、结算和版本化定价、订单工作器、画布节点、邀请码与兑换码。保留原版 Cookie、登录和个人凭证。移除商城、成本、会员、推广身份、社区和投放依赖。首轮 Go 包编译和定向 SQLite 测试通过，整站构建及最终验证待 P5。

## P4 权限与一致性

普通用户只读写本人业务。运营可调已批准活动的积分和有效期、启停活动，预算和范围走审批。平台服务只接受明确绑定，原站调用不查积分策略。任务 ID 和素材归属校验、租约恢复、唯一核销、余额回退与到期处理已接入。修正邀请、兑换固定字段及未发布活动发码入口。增量 Lint、类型检查和生产构建通过。

## P5 隔离验证与交付

2026-12-16 在独立工作树完成定向验证。下列数字均为隔离测试值，不是默认配置。

| 检查 | 证据 |
| --- | --- |
| Go | `go build -o <临时目录>/points .` 成功。根包、model、controller、router、service、service/director、pkg/modelclient 共 92 个顶层测试通过，分别为 1、44、14、1、12、10、10 |
| 竞态 | `go test -race` 定向运行 BillingConcurrentFreeze、BillingCompetition、PointCompetition、ActivityReservation、GrowthRedemption、GrowthInvite、BillingRecovery 共 7 项通过 |
| MySQL | 临时 MySQL 8.0.46 空库，TestPointCompetition、TestGrowthRedemption、TestBillingCompetition 跨进程并发通过。容器已移除 |
| 前端 | 手写 TS/TSX 增量 oxlint 通过。生成的路由树纳入类型检查。Bun typecheck、生产构建通过 |
| 登录和权限 | 临时 SQLite、回环模拟原站和模型。普通用户管理概览、调账、定价及越权查单被拒，运营不能改全局策略。运营调整奖励至 11，尝试改预算未突破已批 300。暂停、恢复及重复签到只发一次 |
| 订单 | 200 起始余额，图片重复提交只冻结 4，成功后为 196 可用、0 冻结。模拟 422 失败释放 4。工作台 2048 规格单张扣 4，管理端未返回个人结果 |
| 重启 | 视频 5 秒冻结 20，停止测试进程，以同一数据库重启后查到上游成功，只结算一次。画布两节点预估 44，文本实扣 2，图片失败释放，重复提交复用原运行，跨用户访问拒绝。最终 170 可用、0 冻结 |
| 活动及关闭 | 重复兑换只得 8、重复邀请绑定双方只得 8 和 3、首日阶梯只得 2。人工扣减 6 后重复退回仅生效一次。关停活动和消费后目录为空，原站登录及原图片接口返回模拟结果，余额不变 |

HTTP 验证使用临时测试夹具挂接本仓路由，未向仓库添加调试接口。未修改原有 `.env`，未连接生产数据库，未调用付费模型或支付。未做全站逐页人工验收、真实上游、PostgreSQL 实库、独立客户端或全量历史项目演练。

### 浏览器复核与收尾

- 使用已有 `tests/operation-browser.mjs`，同步五组菜单定位，保留原业务断言。初次跑通后发现旧夹具未启动计费迁移，出现四条缺表日志。补齐夹具的 `StartBilling`，并在模型目录查询前检查初始化状态，未就绪时返回空列表。重新构建及运行上述 Go 用例和竞态检查，均通过。
- 最终使用全新 SQLite 与回环替身重跑无头 Chrome。活动发布和编辑、移动端签到与明细、定向手动领取、预算、到期、开关、审计、越权跳转均通过。重启后余额与活动仍在，注入一次奖励失败后人工重试只到账一次，原有视频异步生成通过。视频工厂、模特工作室、主图设计、服装设计、素材、模型设置、个人资料七个页面可打开。复跑两段日志均未出现缺表错误。页面能打开不代表所有生成组合都已实测。
- 仅纳入本次源码、复用的现有测试和四份积分文档。Git 空白检查、文件范围及敏感信息扫描完成。匹配项为测试替身用值及文档环境变量引用。构建产物和本机测试数据不入库。

## 云大师单渠道接管（2026-12-21）

### 1. 现场核对

- 当前 `yunb-creative-points` 基线 `7d0e74457`，参考 `yunb-creative-release` 的 `367c2ed8a`。接管时有 37 个已修改文件和 5 个未跟踪文件，未暂存。核对了状态、差异、提交记录、既有进度和日志时间，未切换分支。
- 已有 `model/{operation_channel,channel_service}.go`、`controller/operation_channel.go`、`web/default/src/features/operation/{Channels.tsx,lib/channel.ts}` 及相关路由、订单、工作台、部署配置等接入。保留现有积分规则、报价与结算，不引入参考分支的计费数据。第三把密钥已确认为语言模型。三类初始密钥在本机被忽略的 `.env.channel.local`，不入库。
- 待处理缺配置时的个人回退、上游模型分类和协议限制、前后端入口一致性。此轮仅静态检查，未启动、测试或调用模型。上文历史验证不适用于本次变更。

### 2. 范围校正

- 用户明确本次不要计费，所有模型直接走唯一渠道。第 1 节中单渠道绑定报价、积分和订单的旧方案作废。已确认第三把用于文本对话，视频绑定非 4K 的 `doubao-seedance-2.0`。通过公开文档核对了模型清单、图片与视频协议，没有调用模型。
- 已单独保留上轮渠道计费差异，移除 `controller/billing.go`、`model/{billing,consume}.go`、`service/{billing,canvas}.go` 中与本次目标冲突的新增耦合。原分支积分功能、历史订单及其他有效修改保留。下一步改为独立渠道配置、同步和普通生成入口，防止新请求通过历史积分服务转发。

### 3. 渠道直连与界面

- `common/{init,utoken}.go`、`model/{operation_channel,channel_service,creative_model_catalog,creative_model_service,director_settings,option}.go` 和 `controller/operation_channel.go` 接入单渠道配置、按能力同步、别名和视频凭据版本。默认启用单渠道，渠道缺失、停用或分类不匹配时拒绝新调用。
- `controller/{compat_*,creative_image,creative_model_catalog,director_settings,billing,canvas}.go`、`service/{channel_protocol,compat_protocol,creative_auth}.go`、`service/director/{relay,image_gen,video_gen}.go`、`pkg/modelclient/client.go` 及创作路由接入。新生成不创建计费订单，不扣积分，旧任务仍能按原凭据查询。工作台、视频工厂、兼容 API 和素材接口按服务端配置选用密钥。
- `web/default/src/features/{operation,model-services,director,workbench}` 和七个语言包已接入渠道目录、后台配置与视频规格限制。前端 TypeScript 无输出类型检查通过。尚需收尾首次同步、工作台参数校验、配置说明及最终静态复查。未编译 Go、启动、运行测试或使用密钥请求上游。

### 4. 首次同步与调用边界

- `main.go`、`model/{main,operation_channel}.go` 在首次启动时按环境变量同步各类模型，只插入首版，不覆盖管理员已保存、停用或清空的配置。复用已有审计表，渠道写入独立于积分配置。部分失败可在后台单类重试。
- `controller/{creative_image,billing}.go`、`service/channel_protocol.go` 校验工作台请求字段和本人参考图，配置读取异常时不再返回旧报价。`model/{compat_asset,compat_identity,source_channel}.go`、`service/creative_asset_sync.go` 修复站点服务无个人记录时的凭据校验，素材接口按仓库上游路由使用 `/v1/api/assets/` 前缀。保留旧个人服务路径和归属检查。
- `web/default/src/features/{operation/index.tsx,director/director-settings-page.tsx,workbench/components/generate-bar.tsx,model-services/use-available-models.ts}` 调整空目录、下架选项和后台配置可用性。`README.md`、`.env.example`、`docker-compose.creative.yml` 更新无计费调用和密钥注入说明。
- 本阶段 Go 格式检查和 Git 空白检查通过。剩余前端最新类型、增量 lint、密钥隔离及最终变更范围复核。仍未运行或联网调用模型。

### 5. 历史隔离与最终静态检查

- 复查后台调度发现，封闭报价和下单入口后，重启仍可能派发以前排队的积分订单。已在 `service/billing.go`、`model/{billing,consume_task}.go` 隔离旧队列。没有历史订单表的单渠道部署跳过模型计费初始化。已有订单库只继续处理已提交任务及到期状态，原排队单可取消或按原规则过期，不再提交给旧上游。`controller/{billing,canvas}.go` 兼容无历史数据的查询。
- `controller/creative_channel_assets.go` 与 `service/creative_asset_sync.go` 的素材登记、查询和删除使用同一前缀。`controller/{creative_image,compat_task}.go`、`model/operation_channel.go`、`pkg/modelclient/client.go`、`service/channel_protocol.go` 补齐图片参数、模型长度、任务状态和凭证隔离检查。
- 37 个 Go 文件的 `gofmt -l` 无输出，13 个 TS/TSX 文件的 oxlint 和 `tsgo --noEmit -p tsconfig.app.json` 通过。七份语言包 JSON 可解析，核对 34 个界面文案键无缺失。Git 差异空白检查通过。三把本地密钥互不相同，文件权限为 0600，Git 和 Docker 已忽略，逐文件扫描 63 个变更未命中密钥。
- 本次开发和静态复核已完成。按要求未编译 Go、构建前端、启动服务、运行测试或用密钥访问上游。实际授权、目录内容、素材接口和生成结果未实测。部署至新机器需单独提供密钥及稳定的加密密钥，数据库已有配置时从后台维护。
