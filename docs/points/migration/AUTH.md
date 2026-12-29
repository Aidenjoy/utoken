# 本站登录、会话和模型令牌

## Web 登录

- 新库通过 `/setup` 初始化首位管理员。用 `GET /api/status` 查看 `password_login`、`local_login_enabled`、`register_enabled` 和 `password_register`。普通注册仅在系统已初始化且允许密码登录和注册时开放。
- `POST /api/user/register` 和 `POST /api/user/login` 接收同源 JSON 请求，字段为 `username`、`password`。可省略 `provider` 或传 `local`，其他值一律拒绝。启用人机验证时还需提交 `turnstile` 查询参数。
- 用户名为 3–32 个字符，允许字母、数字、点、下划线和短横线，至少含一个字母或数字。密码为 8–64 个字符且最多 72 个 UTF-8 字节，不能全为空白。管理员保留名不可用于普通注册。
- 注册或登录成功后，服务端建立本站会话并返回 `data.id`、`username`、`display_name`、`role`、`status`。网页通过 `GET /api/user/self` 复核当前身份，通过 `POST /api/user/logout` 退出。旧版网页 Cookie 缺少本站登录标记，升级后需要重新登录。
- 历史用户不会因同名注册自动认领数据。经独立核实归属后，运维可用 `cmd/local-account` 逐户转换，显式指定 `SQL_DSN` 或 `SQLITE_PATH`，传入 `-local-user`、`-username`（库中当前用户名）、`-new-username`，通过受保护的标准输入提供新密码。保留原用户 ID 和业务归属。已注册本站账号与停用账号不得通过此命令转换。

## 兼容授权接口

| 接口 | 身份及范围 |
| --- | --- |
| `GET /api/desktop-auth/authorize`、`POST /api/desktop-auth/authorize` | 本站网页登录后，由本人确认授权。服务端复核会话、同源及 CSRF，授权码一次有效，60 秒过期。 |
| `POST /api/desktop-auth/token` | 表单换码时校验客户端、回调地址和 PKCE S256。成功返回 `access_token`、非空的 `api_key`、`token_type`、`expires_in`、`user` 及[本站积分](WALLET.md)。登录令牌有效期 90 天。本站用户模型密钥独立于渠道状态签发，校验或签发失败则回滚换码并返回 500。 |
| `GET /api/desktop-auth/me`、`POST /api/desktop-auth/session` | 只接受本站授权的登录 Bearer。响应 `data` 与换码的 `user` 均含会员信息。仅授予普通用户角色。派生 Cookie 每次复核凭证，不能进入运营后台、代签授权或延长有效期。历史本站受限授权仍按原清单放行。 |
| `GET /api/desktop-auth/models` | 使用 `Authorization: Bearer <access_token>` 查询[本人会员模型目录](../../canvas-membership-points/前端接口文档.md#desktop-models)。按生效方案的购买快照与统一渠道开放模型取交集。仅有积分、无有效会员或方案未限制模型时返回全部开放模型。 |
| `POST /api/desktop-auth/revoke` | 撤销当前登录 Bearer 及其派生 Cookie，成功返回 204。独立模型 Key 须单独撤销。 |
| `POST /api/token/:tokenID/access-key` | 本站 Cookie 只能读取本人有效且符合 IP 范围的导入 API 令牌的 AK/SK。其他用户、过期或不存在的令牌统一返回 404。 |

- 保持独立稳定的 `SESSION_SECRET` 与 `CRYPTO_SECRET`。授权页代理保留外部 Host 和端口。升级前的待确认页面或授权码需要重新申请，历史外部凭证即使账号转换后也不能复用。
- 换码的 `user.is_member` 为 `true` 时，`user.membership` 返回 `plan_id`、`name`、`rank`、`cycle` 和 `expires_at`（Unix 秒）。未开通或已过期时两者为 `false` 和 `null`。会员服务未就绪或读取失败时两者均为 `null`，不影响换码、资料和会话。此时会员模型目录返回 503。
- 模型请求使用 `Authorization: Bearer <api_key>`。模型 Key 不能登录或交换 Cookie。`/v1/models`、`/v1/modelsinfo/canvas` 与 `/v1/messages` 也接受 `X-Api-Key`，`/v1/models` 还接受 `X-Goog-Api-Key`。拒绝重复或冲突的认证头，不从查询串认证。可选的桌面 `New-Api-User` 必须为本人本站 ID。
- 本站通用模型 Key 仅授权文本、图片、视频，按当前渠道目录复核。每次独立生成使用新的 `Idempotency-Key`，同一任务重试沿用相同参数和请求号。是否允许扣画布积分取决于本人授权和服务端计费配置，详见[模型协议](RELAY.md)。

## 离线导入与撤销

`cmd/compat-auth` 只允许向启用中的本站账号导入 `api` 类型的模型令牌摘要。登录凭证、管理授权和本站自动签发的模型 Key 均不能离线导入。导入不会创建用户、授予运营角色或变更积分。

1. 使用已经完成迁移的数据库，显式注入 `COMPAT_IMPORT_DSN`。支持 MySQL DSN、PostgreSQL URL、`sqlite:/数据库绝对路径`。工具不读取 `.env`，不创建数据库文件、表或管理员。
2. 在仓库外受限目录准备固定列序的 CSV。每批少于 16 MiB，含 1–10000 条数据，单事务提交。格式错误、用户无效、摘要或令牌编号冲突均整批回滚。以命令最终提交结果为准。
3. 经授权后从仓库根目录执行相应命令。不要在参数、文件或日志中放入明文令牌、Cookie、模型服务密钥或支付密钥。

```sh
go run ./cmd/compat-auth import < /受控目录/approved.csv
go run ./cmd/compat-auth revoke < /受控目录/revoked.csv
```

导入 CSV 示意，尖括号为待替换的核准值。

```csv
kind,user_id,digest,expires_at,token_id,key_type,model_limits,video_model,is_video_4k,allow_ips,service_id,allow_points
api,<本站用户ID>,<摘要>,<到期秒>,<令牌ID>,language,"<模型名1>,<模型名2>",,0,<CIDR>,<本人服务ID>,0
```

- `user_id`、`token_id` 为正整数，使用本站用户 ID 和唯一令牌编号。`digest` 为去掉 Bearer 及可选 `sk-` 前缀后令牌原值的 SHA-256 小写十六进制摘要。`expires_at` 为未来 Unix 秒。
- `key_type` 取 `language`（文本和音频）、`image`、`video` 或显式的 `legacy`（全部已支持类型）。视频须指定 `video_model` 或单一服务，其他类型的 `video_model` 留空。`is_video_4k` 填 0 或 1，仅指定视频型号时可填 1 额外允许 4K，仍受渠道能力限制。
- `model_limits` 按完整模型名匹配，`allow_ips` 按 TCP 对端 IP 或 CIDR 核验。多值用逗号分隔，CSV 字段加双引号。反向代理部署需核对实际连接来源。
- `service_id` 填本人有效服务的十进制 ID，或已接管的本站渠道保留 ID `2147483647`。模型、IP 和服务范围均不可留空，只有确实不限该项时才填 `*`。`allow_points` 必填 0 或 1，仅已核准积分权限且 `service_id=*` 时可填 1。
- 撤销文件只有一列表头 `digest`，一行一个摘要。已撤销记录可重复撤销，未知摘要拒绝整批。撤销后原摘要不能再次导入，轮换时须换新摘要。
