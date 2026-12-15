# 友画独立账户与登录安全

第六阶段复用 users.id、现有签名 Cookie、实时角色和启用状态。账户策略保存在 account_policy_config，初始仅开放原站登录。独立账户没有原站 Key。独立登录不调用原站，模型消费使用已开放的独立积分通道。

## 启用与安全边界

1. 启动时在现有迁移之后调用 InitAccounts。首次升级要求现有 Cookie 重新登录，以便为每台设备签发可撤销的随机令牌。多实例须共享强随机 SESSION_SECRET、CRYPTO_SECRET 及同一主库。线上通过已有安全 Cookie 设置与 HTTPS 提供服务，反向代理应覆盖未经信任的转发地址。
2. 通过进程密钥管理配置 ACCOUNT_SMTP_HOST、ACCOUNT_SMTP_USER、ACCOUNT_SMTP_PASSWORD、ACCOUNT_SMTP_FROM。使用隐式 TLS 465、校验证书，发件地址需为纯邮箱地址。配置存在只表示适配器就绪，正式开放前需在受控测试邮箱完成投递验证。没有配置时无法开启注册、绑定或邮件找回。测试使用进程内发件器，正式接口没有查码功能。
3. 超级管理员在运营控制台「账户管理」开启独立登录，配置注册协议和隐私说明。开启邮箱注册后可选公开注册或仅限有效活动邀请注册。注册、绑定、找回始终要求邮箱验证，控制台可调整有效期 60–1800 秒、尝试次数 1–10 和每分钟上限 1–60。可填写已发布新人活动 ID，将独立注册的首登限定到该新人活动。其他活动仍按原规则匹配。
4. 动态变更需当前版本、原因、确认和唯一请求号。关闭注册不影响现有独立登录。关闭任一登录方式前检查在用管理员、超级管理员是否都已关联剩余方式。关闭独立登录还会检查原站登录系统开关与地址格式。超级管理员不可禁用自己或其他同级用户。

## 数据与行为

| 表 | 职责 |
| --- | --- |
| account_policy_config | 全局版本、开关、协议文本、限流、验证码策略及新人活动 |
| account_credential_info | 本地用户、用户名、已验证邮箱均唯一，bcrypt 哈希、注册同意的策略版本。以后新增登录提供方仍映射本地用户 |
| account_code_record | 按用途、邮箱和绑定用户派生 HMAC 标识，存 HMAC 摘要、到期秒、剩余次数。重发替换旧码，验证成功立即消费 |
| account_session_info | 用户、设备摘要、方式、令牌 HMAC、撤销状态、最长 30 天。Cookie 自身到期可能更早 |
| account_security_log | 操作结果、用户、来源和主体的 HMAC，供安全查询和跨实例限频。运营管理变更另记 operation_audit_log |

注册使用小写用户名和邮箱。用户名以英文字母或数字开头，可含点、下划线、连字符，共 3–32 字符，保留 utoken_ 前缀。密码要求 12–72 字节。注册在同一事务创建用户、独立凭证、空积分账户、首登事实、会话及可选邀请关系。邀请无效时业务回滚，验证码已消费，重试需重新申请。后续欢迎奖励走既有事件任务与预算控制。修改、重置密码或绑定后撤销所有设备会话。请求限流在高成本校验前登记，按动作和来源或主体统计，独立登录仅计失败及进行中的请求。安全事件和设备各展示最近 50 项。

## 接口

所有写请求使用 JSON，新增账户写接口携带 X-Operation 头，值为 1，接受同源检查。成功沿用 success、data，登录身份结构兼容原站。

| 路径 | 权限及参数 |
| --- | --- |
| GET /api/account/config | 公开策略、MailReady 与 VerifyEmail，不返回邮件凭据 |
| POST /api/account/code | Email、Purpose 取 register、reset、bind。bind 需要当前有效会话 |
| POST /api/account/register | Username、Password、Email、Code、Accept 为 true、可选 Invite。成功直接登录 |
| POST /api/account/login | Username 可传用户名或邮箱、Password |
| POST /api/account/reset | Email、Code、Password |
| POST /api/account/bind | 当前会话、Original、OriginalPassword、Username、Email、Code、Password |
| POST /api/account/change | 当前会话、Current、Password |
| GET /api/account/security | 当前用户的登录状态、会话及安全事件 |
| POST /api/account/revoke | 当前用户，SessionID 为十进制字符串 |
| GET /api/operation/accounts?user=3 | 管理员及以上按本地用户 ID 查询，积分和会员状态由已有查询单独读取 |
| POST /api/operation/accounts/policy | 超级管理员。Legacy、Local、Register、Public、Terms、Privacy、Rate、TTL、Attempts、Welcome、Revision，另传 Reason、Confirm、RequestID |
| POST /api/operation/accounts/enable、disable、revoke | 超级管理员。UserID、Reason、Confirm、RequestID。revoke 可传 SessionID，否则撤销全部设备 |
| POST /api/user/login、/api/user/logout | 兼容原站登录及统一退出。旧 /api/user/register 保持关闭 |

## 验证

TestAccountLifecycle、TestAccountRateAndExpiry 与 TestAccountUpgrade 在临时 SQLite 通过，覆盖策略、邮件缺失、关闭原站保护、验证码限制、邀请码回滚、首登、双方式登录、跨用户会话、改密与找回、注册冲突、错误原站身份拒绝、历史升级保留 ID 和 37 积分。TestLogin 和 TestRepeatedLogin 使用回环原站替身。tests/account-browser.mjs 由第六阶段验收入口调用，模拟邮件和历史绑定，执行结果见 TEST_REPORT.md。未测试真实 SMTP。

## 收口补充

- 已启用设备会话后，旧签名 Cookie 含本地 ID 但没有设备令牌，访问受保护接口返回 401 和 ACCOUNT_SESSION_UPGRADE。登录页显示一次升级提示。绑定与改密提交时再次核对当前设备，确认撤销后不能继续修改。
- 空库 root 仅为初始化占位，无默认可用密码。登录策略复核只排除从未登录、无原站绑定、无独立凭证且并非当前操作人的 root 占位记录。所有在用管理员仍需有可用的剩余登录方式。首位运营超管须按 [授权步骤](DEPLOYMENT.md) 离线核验。
