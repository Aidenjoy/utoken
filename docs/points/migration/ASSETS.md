# 文件、素材、云导演和提示词

## 当前分支的云端源素材与方舟素材库

网页入口为 `/director/source-assets`。原有 `/director/assets` 继续管理导演素材。两个素材库的管理编号不能混用。网页使用普通登录会话或新授权的桌面网页会话。

| 接口 | 行为 |
| --- | --- |
| `POST /pg/source-assets/upload?view=originals` | 表单上传图片、视频或音频至 TOS。不带 `model` 时原件直接可用。普通网页和获完整授权的桌面会话可加 `model`、`resolution`，先预查再上传，返回原件及 `review`（`channel_id`、`asset_id`、`status`）。送审失败时保留已上传的原件，错误响应含 `asset`。 |
| `GET /pg/source-assets?view=originals` | 按 `asset_type`、`keyword` 和 `start_idx` 查询，每页 24 条，返回 `assets` 和 `total`。旧原件缺少引用时使用 `yun-编号`。不带视图参数的上传和列表保留旧响应。 |
| `POST /pg/virtual-assets` | 传 `source_asset_id`，或传 `url`、`asset_type` 和可选的 `name`。后台按当前视频型号预查渠道，使用同一凭据向上游 `/v1/api/assets/upload` 登记，返回 `channel_id`、`asset_id`、`status`。 |
| `GET /pg/virtual-assets` | 按 `start_idx` 每次取 100 条，或按 `source_asset_id` 查本人原件的各渠道副本。每页预查一次。只有当前绑定渠道存在同版待审或已通过副本时才返回 `already_submitted=true`。无法新增时返回 `review_message`，历史记录仍可查看。 |
| `DELETE /pg/assets/:id`、`DELETE /pg/source-assets/:id` | 分别使用副本和原件的本地管理编号。先解除引用再移除原件。不会清除 TOS 文件。 |

- 新网页视图的管理编号 `id` 为十进制字符串。送审接受字符串或数字。复制方舟素材时使用 `asset://` 加上游 `asset_id`，要求 `usable=true` 且 `status=active`。独立签名的桌面方舟操作仍走原接口。
- 后台每 30 秒按编号轮转最多 100 条待审副本，使用登记渠道和凭证版本查询。已通过或待审的同版副本重复提交直接复用。失败或换钥后可手动重审，收到有效上游编号后在事务中替换同一原件的旧渠道副本，保留原件。自动生成不会重新提交失败项。

### 素材入库和按模型上传

- `POST /v1/api/assets/upload` 使用视频权限的 Bearer 令牌，JSON 传 `url`、`asset_type`（Image、Video 或 Audio）、可选的 `name`。受管服务不传 `model` 时只登记原件，按本人、完整地址和类型复用已有原件，返回 `data.Smart=true`、`data.Status=Active` 和原件引用 `data.Id`。将 `asset://` 与该引用拼接即可用来请求视频。
- 上传时指定 `model` 和可选的 `resolution`（默认 `720p`），服务端核验型号权限和目录，再查渠道。返回 `data.ChannelId`、`data.Id`（上游审批编号）和 `data.Status`。单独上传可返回 Pending，视频生成会等待它转为 Active。原件与渠道编号含义不同，二者均可在本站视频接口中引用。
- `GET /v1/api/assets/:id` 查询原件时不带型号返回本地原件状态。通用令牌还可在 `Channels` 读取当前凭据下的渠道快照。指定 `model` 和可选的 `resolution` 时只看对应渠道，缺少该渠道副本时返回 Pending，查询不创建副本。直接查询审批编号仍返回真实审核状态。
- `POST /pg/assets/upload` 不指定型号和服务时只登记原件，指定型号时按预查渠道登记。仅指定 `channel_id` 的旧服务直传与 `POST /pg/virtual-assets` 主动送审仍是显式渠道操作。`POST /pg/source-assets/ensure` 接收 `source_asset_id`、`model` 和可选的 `resolution`，可直接复用已有审核。
- 原件可用表示已入库，不构成上游审核通过。旧个人模型服务沿用原上传和查询协议。

### Seedance 视频与素材归属

1. 云导演及兼容接口按本次请求的真实型号、分辨率和统一凭据请求上游 `GET /api/video/channel`。即使是纯文本生成也预查。客户端无需传渠道号，不缓存上一次生成的预查结果。
2. 支持本人原件的 `asset://yun-编号`、稳定引用、已登记的审批编号、可唯一识别原件的完整媒体地址和已登记的直传链接。匹配区分类型、大小写和查询参数。普通外链和内联文件保留原协议。
3. 本次 `bound` 或 `preview` 只使用预查返回的渠道。本人同凭据、同渠道已通过的编号直接复用，待审编号不重传。不同渠道的引用回到原件重新匹配，不混用其他渠道的审批。缺少副本时才检查上传能力，已拒绝的副本须主动重审。
4. 上传使用正式视频凭据及服务端预查得到的 `model`、`resolution` 和 `channel_id`。预估渠道须由上传回包明确确认。当前原站 `yunb` 的上传接口要求 Key 绑定渠道，未绑定的通用 Key 可预查、复用已有审批，新增送审会被原站拒绝，此时不创建视频。
5. 同一次请求先登记缺失素材，再每 3 秒轮询尚未通过的副本，首次立即查询。整批最多等待 5 分钟并受原请求超时限制。全部通过后自动用对应审批编号提交一次视频。审核失败、超时或预查异常时不创建视频，已冻结积分按失败路径释放。同一幂等键只回放当前状态或已存结果。已明确失败后重试才使用新键。受理未知时查原任务，禁止盲目重发。
6. 删除副本时按本地服务核对在途任务。仅当原凭据和当前绑定渠道均匹配时才请求远端删除。其他渠道、已换凭据或渠道未知的历史记录只移除指定的本地登记，不删除原件。

## 源码对照

仅对照 yunb 提交 2bad3fb80 和 yunb-creative-points 基线 c5686e5b0。以下 11 条均无模型计费、积分扣减或专用缓存。上游存储与方舟服务的费用仍由相应服务账户承担。

|接口|分类|原实现与目标差异|
|---|---|---|
|POST /pg/files/upload|A|源 relay-router → UserAuth → playground.go，目标 source_assets.go → UserAuth → reference_file.go。均为 multipart file，model、batch_id 为查询参数，走 TOS，无库记录，返回 id、content_url。|
|POST /pg/source-assets/upload|A|同认证，file、asset_type、name，经 UploadSourceAsset 上传 TOS 后写 source_assets，返回原件，上传与写库分离。|
|GET /pg/source-assets|D|同认证，start_idx 起取 100 条原件，返回 assets 和 channels。原端逐条无用户条件查副本，目标加了用户条件仍有 N+1。|
|GET /api/director/project/list|E|UserAuth → DirectorGetProjectList → director_projects，沿用 p、page_size、关键词与分类等原有筛选及分页，不恢复旧管理员 userId 跨用户查询。|
|GET /api/director/character/list|E|同上，按本人和项目过滤 director_characters。|
|GET /api/director/scene/list|E|同上，按本人和项目过滤 director_scenes。|
|GET /api/director/prop/list|E|同上，按本人和项目过滤 director_props。|
|GET /api/prompt/|C|源 prompt-router → UserAuth 与组织上下文 → GetPromptTemplates → prompt_templates，按 keyword、tag、visibility、scope 和 p、page_size/ps/size 返回分页。目标无组织授权，保留公开、本人私有视角。|
|POST /v1/api/assets/upload|B/E|源 TokenAuth 验证视频令牌，强制使用绑定渠道。目标由本地令牌确定用户和视频服务，受管服务按是否指定型号区分原件和渠道上传，返回 code/message/data。|
|GET /v1/api/assets/:id|B|源 RelayGetAsset → assets，支持历史 yun-N、asset-时间-smNNN 引用与渠道上游 ID。目标复用本人原件、副本和 RefreshCreativeChannelAsset。|
|POST /api/desktop-auth/ark/action|C/E|源 DesktopBalanceAuth、ConversationAuth、DesktopArkAssetRequest → RelayArkAssetAction，版本 2024-01-01，10 个 Action。目标已有 assets、asset_groups 及过滤/游标方法，缺 Ark 签名、请求分发与授权衔接，不引入旧网关渠道或计费表。|

风险与后续工作：上传边界、TOS 对象路径及错误脱敏，副本批量查询；模板移植及权限收敛；令牌绑定与旧域名拦截；签名请求只允许明确配置的上游，变更前先验证本地归属。已完成源码审查，运行证据见本页下方。

## 上传与导演列表已改

- controller/reference_file.go 和 source_asset.go 复用 MAX_REQUEST_BODY_MB 总上限，1 MiB 以上的文件内容转入临时文件，关闭文件并清理 multipart 临时资源。校验批次与文件路径，提前拒绝超长名称，错误与日志不回显云服务原文、文件名、对象 URL。普通文件沿用日期、用户、批次和文件名构成的对象键，重复同键覆盖语义未变。原件上传仍按每次独立上传创建独立记录，不在不同用户之间做内容去重。TOS 成功后登记失败仍需对账清理孤立对象。
- model/source_asset.go 按本人及本页 ID 一次查全副本，未同步返回空数组。service/director/project.go 将项目列表每项目 3 次 COUNT 改为每页最多 3 次按 project_id 聚合。角色、场景、道具沿用 projectId 归属校验，场景保留 episodeId 筛选。静态检查完成，未对真实 TOS 发起请求。

## 提示词列表已迁入

- router/compat_assets.go、controller/prompt_template.go、model/prompt_template.go 和集中迁移列表。只接 GET /api/prompt/，按可见范围过滤后再做总数和分页；LIKE 元字符转义，标签按逗号边界匹配。组织视角没有可信身份，scope=org 回落本人可读范围，visibility=org 无结果。响应 org_id 恒为 0。
- 新表 prompt_template 使用既有 PointAudit 雪花 ID、审计与逻辑删除，索引 visibility、user_id。发布前由授权数据迁移过程将旧 prompt_templates 的公开内容及已核对归属的私有内容导入，保留原字段语义、转换时间戳并重映射本地用户，未映射和组织数据不得直接复制。没有自动读取原站数据库，未扩展写接口。

## 视频令牌素材协议已迁入

- controller/compat_assets.go、service/creative_asset_sync.go、model/compat_asset.go。仅本人有效视频权限且绑定 ServiceCode 的令牌可注册与查询，不接受客户端改选 channel_id。服务地址排除旧业务域名和新入口自循环。复用现有 /api/assets/upload 与 /api/assets/{id} 模型服务协议，外层按 yunb 兼容 HTTP 200、code/message/data。
- 支持两种智能素材引用，Channels 仅列当前凭证的本人副本。并发同名同 URL 直接注册在进程内合并，对已登记副本优先复用。上游调用结束后短事务检查凭证版本及上游 ID，避免等待网络时锁库。不同实例同时向上游申请不同 ID 仍依赖上游去重。审核结果按 pending 条件更新，避免晚到的处理中状态覆盖终态。

## 方舟操作已迁入

- controller/compat_ark.go 移植原请求筛选、排序、深分页限制、游标、三态和时间映射。支持 Create、List、Get、Update、Delete 的 Asset 与 AssetGroup 共 10 个操作。读取限制在本人名下，历史素材即使尚未配置上游也能读。写入严格校验当前账号、项目及本地归属，客户端不得选择签名渠道，未绑定不得写入。沿用 ResponseMetadata/Result 信封，限制 1 MiB 元数据，异常不回显凭据或上游原文。
- service/compat_ark.go 将 yunb relay/channel/asset/sign.go 的 V4 实现缩减到固定 POST /、service=ark 和明确动作。仅使用服务器提供的 DESKTOP_ARK_ACCESS_KEY、DESKTOP_ARK_SECRET_KEY、DESKTOP_ARK_REGION（默认 cn-beijing）以及正数 DESKTOP_ARK_ASSET_CHANNEL_ID。默认请求 https://open.volcengineapi.com，禁止重定向，超时 20 秒，响应上限 1 MiB。只有 CREATIVE_MODEL_ALLOW_LOOPBACK=true 才允许用 DESKTOP_ARK_ENDPOINT 指定本机回环 IP 的 HTTP Mock。生产禁止开启回环。
- model/asset.go、model/compat_asset.go 和 controller/creative_channel_assets.go 将签名渠道按负数写入既有 channel_id，防止与个人服务 ID 撞号。普通个人服务素材入口不能删除官方资产。导入历史数据前需核实 user_id、channel_id、project_name、来源和 credential_version，保留来源 URL 可读性及原有素材稳定引用，不要仅凭用户名或同号 ID 导入。切换签名账户必须更换频道编号。视频生成复用官方副本须显式设置 DESKTOP_ARK_VIDEO_SERVICE_BINDINGS，格式为逗号分隔的个人模型服务 ID:凭证版本（例如 1:1,2:3），同时校验用户归属和素材审核状态，未配置或凭证已轮换拒绝使用。
- 列表只读本地，不对每个结果远程轮询。pending 由既有审核任务及 Get 按需刷新。素材组删除先请求官方成功再事务清理同用户同渠道本地记录，官方拒绝删除非空组时需先逐项删除。上游成功后本地入库失败、写请求超时、跨进程同时建立默认组仍需人工对账，未做分布式重试。

## 隔离验证结果

2026-12-17 11:04（本机），临时 Go 程序、SQLite 内存库、Gin httptest、仅回环模型/TOS/方舟服务。清空进程环境后显式设置模拟参数，未读取 .env，未发送真实云请求。导入两名模拟用户的本地绑定和三类凭证，经过实际授权中间件与 controller。独立程序自行挂载这 11 条路由，主路由树检查由总报告记录。临时程序、签名对照文件与二进制已清理。

|结果|实测场景|
|---|---|
|通过|Cookie 普通文件上传与同批次文件键，错误路径 400，管理令牌禁止普通上传 403；2 MiB 原件经过 TOS SDK 写入本地 Mock，限制为 1 MiB 时返回 413，完成后 multipart 临时文件已清理。|
|通过|素材列表不返回他人原件和他人副本。8 个并发相同 URL 注册只产生 1 次上游请求，客户端指定错误频道不改变绑定；本人查询刷新为 Active，其他用户不可见。旧数字引用及新稳定引用均返回 Smart。|
|通过|方舟全部 10 个 Action，使用 yunb 原签名函数对本机 Mock 收到的实际请求重算并比对 Authorization。越权查询、删除和错误参数均未触达上游。两条显式服务绑定、不同账号归属及凭证轮换限制生效。关闭频道后可查历史，不可建组。|
|通过|四个导演列表与正确聚合数量，他人不可读取项目成员；提示词逗号标签边界、本人私有/公开范围、无组织回落及分页计数。|

补测期间测试器曾在完整注册动态路由前提前请求临时 Cookie，触发 Gin 复用的上下文无路径参数。修正测试器初始化顺序，重新完整执行通过。该程序未覆盖 MySQL/PostgreSQL 实库、跨实例上传去重、真实方舟租户及真实 TOS 策略。部署前需核实对象访问策略和 URL 生命周期，并由实际下载端实施 DNS、重定向和出口网段限制。
