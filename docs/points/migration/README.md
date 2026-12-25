# 本站账号与兼容接口

本站独立完成登录、授权、计费和订单查询。网页只接受本站账号。升级前的普通网页会话需要重新登录，历史外部授权不能自动转换为本站凭证。

- [登录与授权](AUTH.md) 包括 Web 登录、历史用户转换、凭证范围及 `compat-auth` 导入与撤销。
- [钱包和充值](WALLET.md) 区分 Web 个人账本、画布积分和兼容充值权限。
- [素材与提示词](ASSETS.md) 按本站用户、项目和模型服务核验归属。
- [模型协议与任务](RELAY.md) 说明模型目录、任务查询、幂等和积分授权。

## 兼容路由清单

表中 A 表示复用，B 表示协议适配，C 表示补充接口，D 表示消重，E 表示按本站权限及计费规则处理。服务端只开放明确注册的路径。

| 方法 | 路径 | 数量 | 处理 |
| --- | --- | ---: | --- |
| GET | /v1/models、/v1/modelsinfo/canvas | 2 | B，按授权读取本站渠道或个人服务目录，补模态、可见性和供应商响应 |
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
| POST、GET | /v1/tasks、/v1/tasks/:id | 2 | E，限定为视频提交别名、本人查询 |
| GET | /api/director/project/list、/api/director/character/list、/api/director/scene/list、/api/director/prop/list | 4 | E，已有路径与本人项目范围，项目列表消除逐行统计 |
| GET | /api/prompt/ | 1 | C，公开和本人私有模板，不继承组织权限 |
| POST、GET | /v1/api/assets/upload、/v1/api/assets/:arkAssetId | 2 | B/E，视频服务绑定与本人副本 |

## 本地存储

| 业务表 | 所属与约束 |
| --- | --- |
| compat_credential_record | 本站签发的授权与模型令牌摘要及有限权限，摘要、存量令牌号和本地 AK 唯一 |
| compat_request_record | 受理去重、结果与服务快照映射，用户和令牌范围的请求哈希唯一，用户索引支持归属核验 |
| point_topup_record | 商户订单和金额快照，用户请求键、商户单号分别唯一 |
| point_topup_receipt_record | 已验签凭证，订单、商户流水、积分入账记录防重 |
| prompt_template | 本地模板，按可见性和用户建联合索引 |

## 切流前必做

1. 先在预发备份并演练恢复本站用户、模型服务与凭证版本、积分账本、素材和导演数据。使用相同版本数据库副本执行两次迁移并核实唯一索引。保护会话密钥和加密密钥，核实入口代理的真实 IP 与请求体限制。生产数据库不由本次操作变更。
2. 核对本站用户、历史任务、提示词和素材的归属。需要保留历史账号时按 [认证说明](AUTH.md) 逐户核验并转换。只向启用中的本站用户导入核准的模型 API 令牌摘要。
3. 核对本站渠道及模型目录、计费开关、模型价格、用户授权和用量上限。切换前核对历史订单、在途任务与冻结金额。尚未确认受理结果的请求须先对账。
4. 核验方舟、TOS 权限及历史路径、回调公网证书和签名规范。支付默认关闭，待网关验签、定价、合规和退款对账都有凭据后再开启。未验证生产 ALB、PostgreSQL 实库、跨实例故障切换、真实供应商、浏览器和独立客户端，不满足直接全量上线条件。
5. 小流量核查未决订单、模型服务费用与本站扣分、上传失败及授权撤销后再放量。回退时先关新入口和支付下单，保留在途订单回调与核对能力，备份新增表，确认没有未结冻结及未入账通知再回退应用。不得直接删表、重发未知任务或用旧备份覆盖已发生的资产变动。

> 以下为历史版本的隔离验证记录，不能作为当前版本的验收结果。

## 服务端验证记录

- Go 全仓 go test -race -count=1 ./... 通过，118 个顶层用例，0 跳过。包含 44 个 model、14 个 controller、12 个 service、10 个 service/director、10 个 pkg/modelclient，其他覆盖主程序、路由、通用组件、日志、配置及历史视频任务恢复。go build .、go vet ./... 通过。测试范围不包含客户端、页面渲染、Apifox 或真实云端。
- 临时 overlay 复用 TestOperationHTTP 的登录替身、Gin 路由、服务和工作线程。独立 SQLite 文件及 MySQL 8.0.46 临时内存实例分别执行初始化、模拟登录、本人会话、权限隔离、价格配置、任务和重启。实际路由表逐项匹配，未多开 /v1 路径，未列的多级后缀返回 404。
- 通过文本三协议、SSE、图片生成和表单编辑、音频三协议、视频两种通用及两种原生协议、下载、remix、视频别名、本地任务身份隔离和 504 未知受理。模拟上游检查入站用户 Cookie 不外传，响应不含测试模型密钥。
- 两库均通过 6 路同键图片并发只派发一次、价格参数变更拒绝、个人模式积分不变、成功仅结算一次、失败返还、同键跨模式拒绝和重启恢复。另在 SQLite 上做 6 路同一积分确认，仅调用一次、只扣一次、冻结归零。隔离测试的 4 积分单价仅存在于临时测试配置。
- 桌面身份和 CLI 分别通过 30 项和 6 组隔离检查。MySQL 第二次启动在测试进程中启用临时模拟支付参数，8 路同键下单只有一个商户单，8 路混合 GET/POST 已签名通知只入账一次，错误金额、伪造签名、跨用户查单均拒绝。SQLite 额外验证事务回滚、网关流水复用与旧价快照。模拟通知不代表实际支付。
- 素材、方舟、导演和模板成功路径由独立 SQLite 与回环模拟服务验证，含 10 个 Action 真实签名算法对照、2 MiB 上传、8 个并发注册只调用一次。主路由也核验未配置云服务时安全拒绝。细节见各模块文档。
- 初验时同键并发提前占满图片槽位，改为先持久化唯一受理记录。支付同单并发发生 SQLite 写冲突后，增加同付款事实的进程内合并。修复分类代码误入单服务函数造成的编译错误。校正临时验证程序对 202 状态的预期、临时编译和脚本问题后复跑，最终无已知失败项。
- 验证未使用现有 .env、生产数据库、真实模型、支付、邮件或真实存储。测试替身和数据库均为本次临时资源。没有进行真实凭证或历史业务数据迁移。
