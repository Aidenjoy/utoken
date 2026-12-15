# 友画智能画布桌面授权与会话

## 适用范围

本仓实现友画服务端、Web 确认页、个人撤销页和运营控制台。目标协议来自只读核查的 `yun` 分支 `af57a778`，对应 `backend/internal/yundashi/bridge_auth.go`、`bridge.go` 和 `bridge_catalog.go`。本地配对和浏览器回环监听仍由桌面桥处理。友画只认服务器已验证的本地用户和第六阶段设备会话。原站登录、已绑定邮箱、独立邮箱登录均可使用，无额外用户或积分账户。登录功能不依赖桌面开关。

旧桥还读取原币余额、额度和模型 Key。此处只保留授权、换票、会话和注销的协议形态。桌面端需要将目标站切至友画，按下文读取积分与会员，并按 [画布接入说明](CANVAS_INTEGRATION.md) 适配创作接口。平台模型凭证、内部计费和支付密钥始终保留在服务端。本次未改动桌面仓库，未以桌面实体应用联调。

## 开启与关闭

1. 在已有的账户表初始化完成后调用 `model.InitClientAuth()`。新增 `client_auth_config` 与 `client_auth_record` 两表。前者以公开客户端标识唯一，首次启动默认关闭、令牌时长 12 小时，后续启动保留策略。后者按授权记录关联本地用户、来源会话和策略版本，分别约束 state、授权码、令牌摘要唯一。
2. 多实例共享稳定的 `SESSION_SECRET`、`CRYPTO_SECRET` 及同一主库，各自使用不冲突的 `POINT_NODE_ID`，保持时钟同步。站点使用 HTTPS，反向代理终止 TLS 时按账户部署要求开启安全 Cookie。停用代理和访问日志中对凭证、请求正文和回环查询串的记录。
3. 超级管理员进入“运营管理 → 账户管理 → 桌面端授权”，勾选启用，设置 1–24 小时的令牌时长，填写原因并确认。任何策略修改都会提升版本，使原申请、待兑换码、令牌及短会话失效。重新开启后需重新授权。该开关与画布价格和模型消费开关独立。
4. 用户在个人页查看授权和最近使用时间，可单独断开设备。退出授权时所用的网页会话、撤销该会话或会话过期，相关客户端下次鉴权即失败。用户被禁用或删除也无法继续访问。撤销不删除历史记录或改写既有创作订单。

## 授权协议

所有站点路径以下均相对友画根地址。示例中的 state、verifier 仅供对照，实际每次必须独立安全随机生成。

### 1. 桌面桥打开浏览器

桥先监听本机回环端口并在本地保留 state 和 verifier。提交的 challenge 为 verifier 的 SHA-256 结果，采用无填充 Base64URL 编码。仅接受以下六个参数各一次，state 为 16–128 位字母、数字、下划线或短横线。回调必须精确匹配 `http://127.0.0.1:{1024–65535}/desktop-auth/callback`。

```http
GET /api/desktop-auth/authorize?response_type=code&client_id=yun-token-desktop&state=d308376c446fe08416469c7334a76929&code_challenge=E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM&code_challenge_method=S256&redirect_uri=http%3A%2F%2F127.0.0.1%3A38942%2Fdesktop-auth%2Fcallback
```

响应 302 跳转到 `/profile?desktop=<签名申请>`，签名申请最长有效 10 分钟。未登录者先通过原有登录页返回。用户需核对账户、权限和积分消费提示，再主动确认。取消时不发码。站内通过网页 Cookie 同源提交以下请求。

```http
POST /api/desktop-auth/approve
Content-Type: application/json
X-Operation: 1

{"Request":"<签名申请>","Confirm":true}
```

前端只跳转到服务端返回的 `data.Redirect` 回环地址，携带 `code` 和 `state`。桥应核对 state 与本机尚未消费的配对请求一致。授权码最长有效 90 秒，且受来源会话到期时间限制。同一 state 再次确认失败。

### 2. 桌面桥换取凭证

仅接收表单正文中的五个参数，禁止 URL 查询串。verifier 为 43–128 位 RFC 7636 非保留字符，回调和申请时逐字相同。

```http
POST /api/desktop-auth/token
Content-Type: application/x-www-form-urlencoded

grant_type=authorization_code&client_id=yun-token-desktop&code=<一次性码>&redirect_uri=http%3A%2F%2F127.0.0.1%3A38942%2Fdesktop-auth%2Fcallback&code_verifier=dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk
```

成功时直接返回以下结构，示例有效期以实际 `expires_in` 秒数为准。

```json
{"access_token":"<仅返回一次>","token_type":"Bearer","expires_in":43200,"user":{"id":3,"username":"member","display_name":"测试用户"}}
```

服务端同事务校验策略、来源会话、用户、回调、时限及 S256 证明，将 `pending` 变为 `active` 并记录审计。并发兑换最多成功一次，过期、错误证明及重放返回 HTTP 400。服务端只保留授权码和令牌的带密钥摘要。桥应安全保存令牌，严禁写入网页存储、URL 或日志。令牌截止时间取策略与来源会话中较早者，无自动续期。

### 3. 本人与画布接口

以下路径均使用 `Authorization: Bearer <access_token>`，普通成功响应为 `{"success":true,"data":...}`。无效或失效凭证返回 HTTP 401，显式指定其他用户返回 HTTP 403。

| 方法与地址 | 用途和字段 |
| --- | --- |
| GET `/api/desktop-auth/me` | 本地 `id`、`username`、`display_name` |
| GET `/api/desktop-auth/balance` | `balance` 为十进制整数字符串，表示本地可用积分 |
| GET `/api/desktop-auth/membership` | `active`、`level`、`badge`、`expires_at`、`rate`、`jobs`、`models`、`activities`。仅 active 时应用当前权益，费率按万分比解释，实际消费以服务端报价为准 |
| POST `/api/desktop-auth/session` | 签发 `yh_canvas`，最长 900 秒且不超过令牌期限，HttpOnly、SameSite=Strict、Path=/api/canvas。返回 `expires_in` |
| POST `/api/desktop-auth/revoke` | 撤销当前令牌及其派生短会话 |

画布请求优先校验显式 Bearer，其次校验画布专用 Cookie。两者都未提交时复用真实 Web 会话。提交无效桌面凭证时拒绝访问，不降级切换账户。桌面授权只能作为普通用户访问限定接口，不能代替网页管理员会话。公开客户端标识、设备号、请求头用户编号均不能证明账户归属或可信安装。授权和活跃记录不触发奖励。

## 查询、管理与审计

以下接口使用网页会话。POST 需 JSON、同源和 `X-Operation: 1`。客户端授权记录 ID 以字符串传递，业务时间为 Unix 秒。

| 权限 | 接口 | 参数 |
| --- | --- | --- |
| 用户本人 | GET `/api/desktop-auth/authorizations?page=1` | 只列本人，每页 20 条 |
| 用户本人 | POST `/api/desktop-auth/disconnect` | `{"ID":"<授权记录ID>"}` |
| 管理员、超级管理员 | GET `/api/operation/clients?user=0&page=1&days=7` | user 为本地用户 ID，0 表示全部。返回 Policy、Rows、Total、Usage |
| 超级管理员 | POST `/api/operation/clients/policy` | Enabled、Hours 及下述公共字段 |
| 超级管理员 | POST `/api/operation/clients/revoke` | ID 及下述公共字段 |

管理写操作需提供当前 `Revision`、非空 `Reason`、唯一 `RequestID` 和 `Confirm:true`。策略变更和强制撤销写运营审计，授权签发、换票、撤销写账户日志。列表展示 `pending`、`active`、`expired`、`revoked`，查询时结合实时策略、会话和账户状态推导。

统计按所有成功换票的本地用户去重，用户筛选只影响授权记录。累计 Users 为历史授权人数。NewUsers 为滚动 1、7 或 30 天内首次换票人数。ActiveUsers 为窗口内换票或使用有效桌面凭证的人数，每条授权最多每分钟刷新一次使用时间。历史撤销不会抹去窗口内已发生的使用。该口径不代表安装量、原站注册数或付费人数。

## 隔离验证

- 内存 SQLite 集成已检查默认关闭、权限、会话归属、重复确认、错误 verifier、重复换票、短会话、本人撤销、原会话失效、策略关闭再开、过期及多条授权按用户去重。
- `tests/client-browser.mjs` 的 `clientSuite` 供本地 TestOperationHTTP 浏览器环境调用，管理员先登录，使用模拟原站用户，回环落地页由 Playwright 代理，实际走站内登录、确认、换票和权限校验。包含并发换票、跨用户、伪造身份、撤销及积分查询。整体验证结果见 [测试报告](TEST_REPORT.md)。
