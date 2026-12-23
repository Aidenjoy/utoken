# 存量授权与会话迁移

## 当前单渠道桌面登录

- 授权确认页展示本地登录名或本人绑定的原站账号名，另列不同的个人昵称。原站名称为空时展示原站账号 ID。此处只改展示，换码和身份接口保留本地用户编号和用户名。
- 授权页 GET 使用 `Referrer-Policy: same-origin`，允许局域网 HTTP 下的同源表单保留 Origin。POST 和回环跳转继续使用 `no-referrer`。代理需保留浏览器访问的 Host 和端口。授权被拒时可按日志 `desktop authorization denied` 区分会话、来源、CSRF、账号绑定或授权码校验失败。重新从桌面应用打开授权页才能使用新策略。
- 本地账号和原站绑定账号完成新一轮授权后，`POST /api/desktop-auth/token` 仍返回 90 天有效的 `access_token`、`token_type`、`expires_in` 和 `user`。原有 Bearer 和 Cookie 保留原权限。升级前打开的确认页或尚未兑换的授权码需要重新发起授权。
- 渠道已启用且有可用模型时，仅换码响应附带一把本站用户专属的 `api_key`。无可用渠道、未同步模型或凭据不可用时仍可登录，响应省略该字段。桌面端重新授权后使用通用 Key，原分项 Key 不能登录或调用模型。
- 访问 `GET /v1/models`、文本、图片、视频及任务查询时，统一使用 `Authorization: Bearer <api_key>`。型号与能力按当前目录核对，视频仍限非 4K 的 `doubao-seedance-2.0`。实际渠道密钥仅供服务端调用。账号、绑定和扣费授权相同的重登复用有效 Key。
- 每次新生成使用独立的 `Idempotency-Key`，不同能力也不要共用同一请求号。原任务重试必须沿用原参数和请求号。服务升级会清除旧桌面分项密文，只保留历史归属、授权与防重放摘要。同一账号、绑定和有效授权下可查询或复用原任务，已撤销凭证不能恢复。
- 使用桌面登录 Bearer 调用 `POST /api/desktop-auth/session` 建立 Cookie。新授权可使用普通用户功能，`/dashboard` 打开创作首页，`/wallet` 保留积分入口。桌面会话不能获得运营管理权限或代签新的桌面授权。
- `POST /api/desktop-auth/revoke` 撤销本次登录和派生的网页会话。个人模型 Key 独立长期有效，账号禁用后不可用。运维可通过下文的 `compat-auth revoke` 单独撤销对应摘要。独立撤销后，再次授权时为可用的渠道签发新的通用 Key。
- 服务启动为 `compat_credential_record` 补充可空列 `encrypted_model_key`。保留稳定的加密配置以便重登时读取密文。新授权类型 `desktop_web` 和模型凭证类型 `desktop_api` 仅由本站签发，不接受离线导入。

请求字段、响应示例和错误处理见[桌面换码接口](../../canvas-membership-points/前端接口文档.md#desktop-token)。

## 源码对照

基线为 yunb 2bad3fb80 和 yunb-creative-points c5686e5b0。以下对照只涉及用户指定的迁移接口。

| 入口 | yunb 调用链与数据 | 积分分支现状及分类 |
| --- | --- | --- |
| POST /api/desktop-auth/session | api-router → CriticalRateLimit → DesktopCreateDashboardSession → desktopAuthenticatedUser → GetDesktopAuthUser → setupLogin。32 字节随机数的无填充 base64url Bearer，desktop_auth_sessions 按 SHA-256 十六进制摘要、过期秒和原站 ID 读取，检查 users 后建立 Cookie，响应 success/message/data 含 id、username、display_name、role、status、group。不会消费或延长凭证。 | C、E。目标只有原站登录后的本地 Cookie，需复用 utoken_bindings 严格映射，禁止按用户名或同值 ID 回退。 |
| GET /api/desktop-auth/balance、POST /api/desktop-auth/ark/action、使用记录 | DesktopBalanceAuth 有 Cookie 时调用 authHelper，否则 DesktopBalance 或 ConversationAuth 校验桌面令牌。原使用记录数据入口为 /api/desktop/usage-logs。Ark 根据服务端配置选择渠道。 | B、C。Cookie 或独立桌面 Bearer，排除管理令牌与模型 Key。 |
| GET /api/desktop-auth/topup/info、POST /api/desktop-auth/pay、GET /api/desktop-auth/topup/:trade_no | DesktopPaymentAuth → 桌面凭证 → 企业策略 → 充值处理器 | C、E。只接受桌面 Bearer，支付资格必须继续由支付入口校验。 |
| POST /api/token/:id/access-key | UserAuth、CriticalRateLimit、DisableCache → GetTokenAccessKey → readableToken → tokens.EnsureAccessKey。本人或原站管理员读取，缺失时创建 AKUT + 20 位 AK 与 40 位 SK。返回 success/message/data.access_key、secret_key。 | C、E。目标无 tokens，不恢复管理员跨账户取密权限，受限于本人已导入的有效 API 令牌。 |
| 导演四个 list、GET /api/prompt/、PG 上传和源素材列表 | UserAuth → Cookie 或 users.access_token，核对 New-Api-User，检查状态、角色。 | B、E。目标已有 Cookie 保护，管理令牌仅可补充在本次清单内，不能开通后台。 |
| /v1/models、/v1/modelsinfo/canvas、模型调用、任务及 /v1/api/assets | TokenAuth → ValidateUserToken → tokens、用户缓存和组策略 → IP、类型、模型白名单和视频模型/4K。部分路径支持 x-api-key。 | C、E。目标无旧令牌、组织、分组、渠道管理，按明确授权映射到本地模型服务和积分规则。 |

- 原站会话建立后与桌面撤销脱钩，需在目标端复查。原站 AK/SK 明文存储，首次并发签发存在后写覆盖风险，目标采用本地加密和条件更新。
- 目标 Cookie 默认签名、HttpOnly、SameSite Strict，主会话为 30 天。迁移不得复用原站的 Cookie 签名密钥。新认证不依赖旧站 HTTP、Redis 或第二数据库。上线前必须同步当前有效的绑定和授权，备妥撤销渠道。
- 源码对照、认证与本地验证已完成。正式环境的授权数据同步和切流前提见后文。

## 数据与授权实现进度

- 已完成 `model/compat_identity.go`。通过启动迁移添加 `compat_credential_record`，复用 PointAudit 雪花主键和审计字段。摘要、原站 Token ID、AK 各有唯一索引，按本地用户 ID 建立索引。无外键，无历史表改写。
- `ImportCompatCredential` 只信任离线核准的原站 ID 和摘要，以 `utoken_bindings` 绑定到活动本地用户。授予具体创作服务时校验其归属。只插入，不覆盖。摘要跨用途唯一。撤销后永不重新启用相同摘要。
- `ResolveCompatIdentity` 在一次查询内核对本地账户状态、双向绑定和到期秒，鉴权读不使用 Redis。AK/SK 只针对本人有效 API Token，首次生成通过条件更新保证并发读取稳定。SK 使用创作模型服务现有 AES-GCM 组件加密。导入和签发日志只含内部编号，凭证 SQL 关闭参数日志。

## 请求链实现进度

- `middleware/compat_auth.go` 实现桌面、网页/桌面、API 和视频内容凭证校验。管理令牌仅限表列四个导演接口、提示词、三个 PG 接口和本人 AK，必须携带与原站用户匹配的 New-Api-User。模型 Key 只在注册的 API 接口鉴权，不可交换 Cookie。
- `controller/compat_session.go` 从通过校验的桌面 Bearer 保存两个签名字段，不写普通会话 id。每次重建都受原授权剩余寿命约束，不增加登录次数或领取奖励。历史授权仅允许兼容的 Cookie 入口、本人资料、余额和流水查询。桌面不能调用后台，不可用 Cookie 发起支付。
- `middleware/auth.go` 在没有网页身份时检查上述受限身份。`controller/user.go` 在原生登录时清除桌面标记。`controller/creative_auth.go` 展示中间件实际授予的角色。`middleware/logger.go` 不再记录 URL 查询串。

## 阶段验证

- 内存 SQLite、Gin httptest、随机本地凭证和签名 Cookie 隔离验证完成。首次编译时其他并行开发的控制器尚缺两个函数，临时排除未完成文件定位后，已使用完整源码重新运行并通过 30 项断言，无临时代码覆盖。
- 断言覆盖原站 ID 41 映射到本地 ID 1、禁止同号回退、禁用用户、过期、撤销、拒绝重导、角色降权、跨用户 AK 拒绝、8 个并发读取返回同一组加密保存的 AK/SK、令牌类型、模型、4K、服务、积分授权、转发 IP 伪造、日志无敏感查询参数。数据库只有单连接，验证的是并发请求与条件更新，未验证多实例争用。
- 该脚本仅使用实际桌面 session、个人资料、令牌 AK 处理器与认证中间件。其余 URL 用最小处理器确认权限边界，不把它们计作支付、素材或模型端到端验收。

## 离线导入与撤销

1. 用目标程序正常迁移空的新表，历史用户必须已经有唯一的 `utoken_bindings`。仅信任原站用户 ID，不以用户姓名或同值本地 ID 补绑。未完成绑定时先使用已有受控绑定流程。
2. 在可信数据整理环境筛选启用且未删除、未撤销、用户有效、未过期的授权。原站定额已耗尽、受企业限制、绑定设备或渠道未明确转换等无法在积分版安全继承的记录，禁止导入。桌面会话直接取 `desktop_auth_sessions.digest`，不重复哈希。管理授权对旧站 `users.access_token` 原值、API 授权对 `tokens.key` 原值（去掉展示用 sk-）分别取 SHA-256 小写十六进制。不要传入明文令牌、原站 AK/SK、Cookie、模型平台 Key 或支付签名密钥。
3. 将已核准 CSV 存放在仓库外的受限目录。为当前命令显式注入 `COMPAT_IMPORT_DSN`。支持 MySQL DSN、PostgreSQL URL、`sqlite:/数据库绝对路径`，拒绝创建 SQLite 文件。工具不读取 .env，不调用 InitDB，不建表，不创建 root。只向 `compat_credential_record` 写入。运行时只启动一个导入进程。
4. 先在快照副本核对导入结果，核对后再由授权运维执行目标切换。每批少于 16 MiB，1 至 10000 条记录，固定列序，批次使用同一事务。重复摘要或令牌编号冲突整批回滚，不能覆盖已撤销记录。以命令结束状态和最终提交统计为准，日志 staged 表示事务内步骤。
5. 原站撤销、用户注销、绑号变更、密钥轮换必须同步撤销。新库会即时校验本地绑定、有效期、用户状态和撤销记录，但不会自动得知源站的新撤销。切流前需冻结源端变更或建立可靠的增量同步，尚无同步时不能宣称自动跨库失效。

```sh
go run ./cmd/compat-auth import < /受控目录/approved.csv
go run ./cmd/compat-auth revoke < /受控目录/revoked.csv
```

导入表头和占位示意如下，尖括号必须替换为真实核准数据。

```csv
kind,utoken_user_id,digest,expires_at,token_id,key_type,model_limits,video_model,is_video_4k,allow_ips,service_id,allow_points
desktop,<原站用户ID>,<摘要>,<原始到期秒>,,,,,,,,
management,<原站用户ID>,<摘要>,<核准到期秒>,,,,,,,,
api,<原站用户ID>,<摘要>,<核准到期秒>,<原站令牌ID>,language,"<模型名1>,<模型名2>",,0,<CIDR>,<本地服务ID>,0
```

- 撤销文件只含一列 `digest` ，一行一个摘要。重复撤销同一记录安全。未导入的摘要、错误格式会拒绝整批。轮换需先撤销旧摘要，再导入新摘要。
- 到期时间用未来 Unix 秒。桌面沿用原站时间且不超过 90 天，旧站长期授权也必须指定有限截止时间。不得延长原有期限。
- `key_type` 允许 language、image、video，旧空类型仅可显式填 legacy。video 须指定单一视频模型或本地服务。绑定具体模型时 is_video_4k 为 1 代表仅限 4K，为 0 则禁止 4K。未绑定模型的渠道型令牌规格由实际服务能力约束。
- `model_limits` 和 `allow_ips` 支持逗号分隔的精确模型及 IP/CIDR 名单。服务端取 TCP 对端 IP，不信任自报转发头。反向代理部署要单独核对该策略，不得将整个共享代理地址作为所有终端的放行依据。
- `service_id` 为该用户 `creative_model_services.id` 的规范十进制数，不能直接填原站 channel_id。上述两项名单和服务范围仅在确实无对应限制时填星号。服务范围星号允许该用户现有服务。allow_points 默认按 0 导入，仅在明确授权的独立积分规则下可填 1，且此时 service_id 必须是星号。金额、原站余额和旧额度不通过授权记录迁移。
- 本地重新签发的 AK/SK 仅保持指定读取协议。原站根路径签名入口、OAuth 授权码交换、刷新、在线撤销等不在清单内。必须配置稳定的 SESSION_SECRET 和 CRYPTO_SECRET，禁止与旧站共用会话签名密钥。

## 交付边界与补充证据

- `cmd/compat-auth/main.go` 已在离线模式编译至临时目录。使用独立 SQLite 文件重复执行 30 项 HTTP 和授权检查。另通过 6 组工具校验，覆盖拒绝新建文件和隐式连接、整批导入回滚、三类凭证批量导入、未知摘要撤销回滚、重复撤销和禁止重导、输出无摘要。未访问原站、真实模型、邮件或支付。检查通过后清理临时文件。
- 保留标准 Authorization 头，桌面凭证必须使用 Bearer。模型调用还可使用原站风格的 sk- 前缀、messages 与模型目录的 x-api-key、models 的 x-goog-api-key。拒绝重复或冲突的认证头。URL query 不作鉴权，避免在中间设备中留下密钥。
- 无效凭证返回 401，授权范围不足返回 403，本人不可见的 Token 返回统一 404。数据库异常脱敏返回 500。成功响应保留用户字段和 AK/SK 读取结构。没有导入真实用户凭证、未做真实双站切流、未验收跨库增量撤销或代理后的 IP 限制，不能据此认定旧凭证可无准备切换。
