# 指定接口迁移

## 对照基线

- 原仓本地 yunb 的 f533d1a7f 与远端分叉，缺少本次所需业务。以 GitHub yunb 的 2bad3fb80deb4900898f9146ee98806c03777b17 只读对象为准。未更新本地 yunb。
- 目标 yunb-creative-points 的 c5686e5b0881baab2717af85797657c33ef3eb59，独立工作树，开始时干净。只涉及 Go 服务端。当前站点域名由部署层配置。
- 附件 12 + 12 + 11 + 7 = 42 项描述，包含重复项与通配项。按实际方法和路径逐一核对，不将通配符直接注册。A 原样复用、B 协议适配、C 缺失迁移、D 消重、E 规则冲突以积分版为准。

## 分工和阶段记录

1. 已审阅 yunb 的 api-router、relay-router、video-router、director、source_assets、会话、模型、任务、支付和素材实现，目标的 creative_api、用户/绑定、个人模型目录、modelclient、积分计费和画布 worker。旧端依赖中转渠道、令牌额度、分组、旧账及部分 SPA 页面，目标没有这些表。采用本地身份映射、个人上游凭证和独立的显式积分结算。不得把旧站设为缺失业务的代理。
2. 会话与访问密钥见 AUTH.md。桌面、管理及模型凭证分域，禁止把接口调用者直接当作受信用户。
3. 桌面余额、网页入口和易支付见 WALLET.md。支付签名通知是履约必要依赖。真实支付默认关闭。
4. 素材、方舟、导演和提示词见 ASSETS.md。先校验本地用户及服务归属。
5. 模型目录、价格、协议和任务见 RELAY.md。只对映射成功的模型发起请求，已有积分代码仍为唯一冻结、结算和返还入口。
6. 已完成隔离服务端验证。可进入人工验收，当前不满足直接切换生产流量的条件。

## 最终清单

2026-12-17。下表按方法和具体路径计数。附件中图片与视频有重复描述，通配部分仅按下表展开。实际注册中匹配 42/42，另有同一必要通知入口的 GET 和 POST，不计入指定业务总数。注册成功不表示生产兼容验收通过。

| 方法 | 路径 | 数量 | 处理 |
| --- | --- | ---: | --- |
| GET | /v1/models、/v1/modelsinfo/canvas | 2 | B，复用个人服务目录，补模态、可见性和供应商响应 |
| POST | /api/desktop-auth/session、/api/token/:tokenID/access-key | 2 | C/E，受限会话、本地令牌 AK/SK |
| GET | /api/desktop-auth/balance、/api/pricing | 2 | B/E，本地积分和有效价目 |
| GET | /wallet、/usage-logs | 2 | B，302 至福利中心、账本和消费记录 |
| GET | /api/desktop-auth/topup/info、/api/desktop-auth/topup/:tradeNo | 2 | C/E，仅本人订单和显式配置的支付档位 |
| POST | /api/desktop-auth/pay | 1 | C/E，兼容易支付，验签后才可入账 |
| POST | /api/desktop-auth/ark/action | 1 | C/E，10 个素材与分组操作 |
| POST | /v1/images/generations、/v1/images/edits | 2 | B/C，同步保留，可选异步 |
| POST、GET | /api/v3/contents/generations/tasks、/api/v3/contents/generations/tasks/:id | 2 | C，方舟原生提交和本人查询 |
| POST、GET | /api/v1/services/aigc/video-generation/video-synthesis、/api/v1/tasks/:id | 2 | C，万相原生提交和本人查询 |
| POST、GET | /v1/videos、/v1/videos/:id | 2 | B/C，个人任务或显式积分任务 |
| POST、GET | /v1/video/generations、/v1/video/generations/:id | 2 | B/C，复用生成协议 |
| POST、GET | /v1/videos/:id/remix、/v1/videos/:id/content | 2 | C，按父任务归属和凭证版本操作 |
| POST | /pg/files/upload、/pg/source-assets/upload | 2 | A，原协议已具备，完善上传安全边界 |
| GET | /pg/source-assets | 1 | D，原查询改为批量装载副本 |
| POST | /v1/chat/completions、/v1/responses、/v1/messages | 3 | C，相同协议上游，支持 SSE |
| POST | /v1/audio/speech、/v1/audio/transcriptions、/v1/audio/translations | 3 | C，语音二进制、表单转写和翻译 |
| POST、GET | /v1/tasks、/v1/tasks/:id | 2 | E，源端没有通用任务定义，限定为视频提交别名、本人查询 |
| GET | /api/director/project/list、/api/director/character/list、/api/director/scene/list、/api/director/prop/list | 4 | E，已有路径与本人项目范围，项目列表消除逐行统计 |
| GET | /api/prompt/ | 1 | C，公开和本人私有模板，不继承组织权限 |
| POST、GET | /v1/api/assets/upload、/v1/api/assets/:arkAssetId | 2 | B/E，视频服务绑定与本人副本 |

共复用 7 条已有路由，新增或适配 35 条。无需重写协议的两个上传入口仍做了边界修复。角色、签名、参数、外部服务和错误码详见 [认证](AUTH.md)、[模型](RELAY.md)、[钱包](WALLET.md)、[素材](ASSETS.md)。

## 修改范围与数据兼容

- router/creative_api.go 接入 compat.go 和 compat_assets.go，router/main.go 更新说明。router/source_assets_test.go 两条过时的禁止注册断言改为验收所需的明确路由。没有放开 POST /、任意通配转发或其他厂商路由。common/json.go 增加 JSON 完整性检查。
- 复用用户绑定、当前登录、模型目录、工作流、素材和积分账本。middleware/logger.go 不将查询串中的签名、令牌写入访问日志。旧分支模型渠道、用户额度、订阅、组织管理和运营平台没有迁入。
- model/main.go 的 MigrateCreativeTables 增加下列五张表。未改历史用户 ID、未删除原表或自动灌入旧数据。沿用目标库，不要求新缓存或消息服务。已有创作业务仍可通过原路径调用。

| 新表 | 所属与约束 |
| --- | --- |
| compat_credential_record | 桌面、管理和模型令牌摘要及有限权限，摘要、存量令牌号和本地 AK 唯一 |
| compat_request_record | 受理去重、结果与服务快照映射，用户和令牌范围的请求哈希唯一，用户索引支持归属核验 |
| point_topup_record | 商户订单和金额快照，用户请求键、商户单号分别唯一 |
| point_topup_receipt_record | 已验签凭证，订单、商户流水、积分入账记录防重 |
| prompt_template | 本地模板，按可见性和用户建联合索引 |

## 服务端验证记录

- Go 全仓 go test -race -count=1 ./... 通过，118 个顶层用例，0 跳过。包含 44 个 model、14 个 controller、12 个 service、10 个 service/director、10 个 pkg/modelclient，其他覆盖主程序、路由、通用组件、日志、配置及历史视频任务恢复。go build .、go vet ./... 通过。测试范围不包含客户端、页面渲染、Apifox 或真实云端。
- 临时 overlay 复用 TestOperationHTTP 的登录替身、Gin 路由、服务和工作线程。独立 SQLite 文件及 MySQL 8.0.46 临时内存实例分别执行初始化、模拟登录、本人会话、权限隔离、价格配置、任务和重启。实际路由表逐项匹配，未多开 /v1 路径，未列的多级后缀返回 404。
- 通过文本三协议、SSE、图片生成和表单编辑、音频三协议、视频两种通用及两种原生协议、下载、remix、视频别名、本地任务身份隔离和 504 未知受理。模拟上游检查入站用户 Cookie 不外传，响应不含测试模型密钥。
- 两库均通过 6 路同键图片并发只派发一次、价格参数变更拒绝、个人模式积分不变、成功仅结算一次、失败返还、同键跨模式拒绝和重启恢复。另在 SQLite 上做 6 路同一积分确认，仅调用一次、只扣一次、冻结归零。隔离测试的 4 积分单价仅存在于临时测试配置。
- 桌面身份和 CLI 分别通过 30 项和 6 组隔离检查。MySQL 第二次启动在测试进程中启用临时模拟支付参数，8 路同键下单只有一个商户单，8 路混合 GET/POST 已签名通知只入账一次，错误金额、伪造签名、跨用户查单均拒绝。SQLite 额外验证事务回滚、网关流水复用与旧价快照。模拟通知不代表实际支付。
- 素材、方舟、导演和模板成功路径由独立 SQLite 与回环模拟服务验证，含 10 个 Action 真实签名算法对照、2 MiB 上传、8 个并发注册只调用一次。主路由也核验未配置云服务时安全拒绝。细节见各模块文档。
- 初验时同键并发提前占满图片槽位，改为先持久化唯一受理记录。支付同单并发发生 SQLite 写冲突后，增加同付款事实的进程内合并。修复分类代码误入单服务函数造成的编译错误。校正临时验证程序对 202 状态的预期、临时编译和脚本问题后复跑，最终无已知失败项。
- 验证未使用现有 .env、生产数据库、真实模型、支付、邮件或真实存储。测试替身和数据库均为本次临时资源。没有进行真实凭证或历史业务数据迁移。

## 切流前必做

1. 先在预发备份并演练恢复用户、绑定、模型服务与凭证版本、积分账本、素材和导演数据。使用相同版本数据库副本执行两次迁移并核实唯一索引。保护会话密钥和加密密钥，核实入口代理的真实 IP 与请求体限制。生产数据库不由本次操作变更。
2. 按 AUTH.md 审核用户映射、旧令牌剩余额度及作用域，未确认可转个人计费或独立积分的令牌不导入。使用离线命令导入有限期摘要，落实增量撤销，核实历史提示词、素材、渠道和项目归属。原业务的 UTOKEN_BASE_URL 登录及模型凭证同步仍需合法身份源，本次未替换外部身份系统。新接口无旧域名兜底。
3. 明确为每一用户配置支持相同协议的合法模型服务和凭证。原生视频须支持对应协议、目录、状态及内容接口。需要积分时另行配置平台凭证指纹、用户范围、有效画布价和明确授权。旧任务号、旧订单与未完成的旧站扣费未自动转换，切换前需清点、排空或按归属核对。无稳定请求键、未取得上游 ID 的超时不能承诺自动消歧。
4. 核验方舟、TOS 权限及历史路径、回调公网证书和签名规范。支付默认关闭，待网关验签、定价、合规和退款对账都有凭据后再开启。未验证生产 ALB、PostgreSQL 实库、跨实例故障切换、真实供应商、浏览器和独立客户端，不满足直接全量上线条件。
5. 小流量核查未决订单、原站与本地实际费用、上传失败及授权撤销后再放量。回退时先关新入口和支付下单，保留在途订单回调与核对能力，备份新增表，确认没有未结冻结及未入账通知再回退应用。不得直接删表、重发未知任务或用旧备份覆盖已发生的资产变动。

## 最终工作树

目标分支保持 c5686e5b0，20 个已有文件变更，27 个新增文件，暂存区为空。git diff --check、Go 格式及新增文件空白检查通过。按新增内容检查了密钥模式、数据库连接、日志、测试替身标识、临时文件及旧业务域名。未发现需要随改动移除的密钥或测试文件。旧域名只出现在个人模型与易支付配置的拒绝判断中。没有修改来源分支或客户端，没有提交、推送、合并或部署。
