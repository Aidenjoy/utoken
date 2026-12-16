# 部署和授权说明
先备份并在副本验证迁移。各实例使用不同的 POINT_NODE_ID，保持时钟同步，首次升级在启动流量前完成历史用户边界初始化。若运营迁移失败，仅停用运营功能。默认总开关、分类和定时清算关闭，升级不发分。

首个超管必须先使用原站账号正常登录。可信运维独立核实本地 ID 和原站 ID，并在已完成迁移的目标环境显式设置 SQL_DSN 或 SQLITE_PATH，再执行以下命令，示例数字替换为核实值。

    go run ./cmd/operation-root -local-user 23 -utoken-user 505

仅匹配已有启用绑定，已有绑定超管或已初始化则拒绝。固定审计键 bootstrap-root。命令不读取 .env，不提供网络入口。后续在权限管理分配 1、5、10，不能网页创建或修改超管。

## 四期更新

积分消费默认关闭。启动仍会执行增量建表，先在备份副本验证。参考 [开通手册](BILLING_ADMIN_GUIDE.md) 和 [恢复流程](BILLING_RECOVERY.md)。切勿在生产执行测试夹具。

## 五期更新

数据库模型与工作台支持见 DATABASE.md。先关闭新增活动并保留未完成任务。测试夹具禁止连接真实环境。 详见 [增长与创作操作指南](GROWTH.md)。

## 六期启用前检查

1. 仅在经授权的隔离副本演练增量迁移，确认备份恢复和各实例的 POINT_NODE_ID 不冲突。保持共享的 SESSION_SECRET、CRYPTO_SECRET 稳定。启用设备会话后旧 Cookie 需要重新登录。
2. 原站默认保留。独立注册默认关闭。受控配置 SMTP 后验证真实投递，核对协议、验证码限制、管理员备用登录及身份冲突流程。详见 ACCOUNT_AUTH 与 ACCOUNT_MIGRATION。
3. 正式程序没有模拟渠道入口。禁止部署测试二进制及测试库。先核实模型采购主体、成本、对账、积分过期和退款规则，完成商户真实验签与退款验收后方可考虑销售。当前不具备正式收款条件。
4. 紧急停用优先关闭渠道和销售。保留历史查单、权益到期和补偿服务，不能直接抹除账本或活动事实。

## 十期手动发布步骤（尚未执行）

1. 确认目标是 yunb-creative-operation。第十期基线 6e85006e4 仅包含此前成果，本阶段无发布提交。人工验收后另行指定不可变版本、记录 git rev-parse HEAD、依赖锁文件及制品 SHA-256。禁止把未提交工作区当发布版本。保留上次二进制、静态文件、代理配置、启动脚本和密钥管理版本。
2. 参考 auto.sh，分步构建以保留停机检查点。在干净发布目录执行 `cd web/default`、`bun install --frozen-lockfile`、`bun run typecheck`、`bun run build`，回到项目根目录，按 go.mod 使用 Go 1.25.1 或兼容版本执行 `go build -o creative-server .`。先构建前端供 Go 嵌入。测试夹具及模拟通道不能打包入站。不要直接在运行目录覆盖旧产物。
3. 由运维注入生产专用环境。明确 SQL_DSN，SQLite 使用独立 SQLITE_PATH，禁止因变量缺失误建本地库。统一应用系统时区、库会话与驱动时间解析，MySQL 使用 parseTime 和一致 loc，核对 UTC+8 零点。每进程 POINT_NODE_ID 在 0–1023 内唯一，NTP 同步。SQL_MAX_OPEN_CONNS、SQL_MAX_IDLE_CONNS 和 SQL_MAX_LIFETIME 结合总连接数设置，给在线链路保留余量。REDIS_CONN_STRING 可空，启用时使用独立实例或专属库与 ACL，不跨测试、生产复用，不清共享缓存。
4. 逐项验证 UTOKEN_BASE_URL、UTOKEN_LOGIN_TIMEOUT_SECONDS、SESSION_SECRET、CRYPTO_SECRET，跨实例保持签名和加密密钥稳定。HTTPS 下设置 SESSION_COOKIE_SECURE=true 并配置 SESSION_COOKIE_TRUSTED_URL 为完整可信站点。显式 LISTEN_HOST 和 PORT，禁用调试。ACCOUNT_SMTP_HOST、ACCOUNT_SMTP_FROM、ACCOUNT_SMTP_USER、ACCOUNT_SMTP_PASSWORD 使用受控密钥和 TLS 465，先验证投递及退信。CREATIVE_MODEL_ALLOWED_HOSTS 与 YH_PLATFORM_BINDINGS 分别限制服务域名和主体、HTTPS 地址、密钥 SHA-256 指纹组合，旧凭证保留至在途任务清零。真实支付适配器尚缺，禁止配置模拟入口代替实付。
5. 参照 [备份与回滚](ROLLBACK.md) 执行停写、清点和恢复校验。Nginx 先进入维护模式，禁止新任务并排空请求，停掉全部写入者与调度进程。核实 creative-server.pid 确为本实例再使用 `./deploy/stop.sh`，脚本超时可能强杀，未排空要先处理。核对可用空间和 DDL 锁等待。先启一个隔离流量实例，执行 `./deploy/start.sh`。主程序启动即迁移并启动后台工作，停前必须先关闭风险开关。不能让多个版本同时迁移。
6. 核对 main.go 的创作表、积分、活动、分群、投放、通知、计费与画布、商业化、社区/模板/比赛、账户和客户端授权初始化日志，核查三条新索引和原唯一键。部分初始化失败时主站仍可访问，禁止仅凭进程存活放流。核查 creative-server.log，按日轮转、限制访问、禁止记录验证码、Cookie、模型密钥及回调正文。验证 `GET /api/status`、登录、`GET /api/user/self`、旧项目素材、福利页、管理员健康和逐户核对。异常冻结、在途交易、失败奖励、消息积压与上个检查点比对。异常时停止扩容并查 DDL、连接池、上游白名单及密钥版本。
7. Nginx 仅代理受信应用监听地址，配置 TLS、Host、X-Forwarded-Proto，覆盖不可信转发 IP；保留原始请求体和 Content-Type、X-Operation。上传上限和超时匹配应用约束。授权接口、私有媒体与 /api/ 禁用公共缓存。静态资源按版本缓存，前端深链交给应用。小流量只读检查后恢复写入，再逐个启动同版本实例并观察。首个超级管理员见文首的绑定校验命令，已初始化时切勿重复执行。

完整开关放行顺序见 [上线门禁](RELEASE_READINESS.md)。本手册用于人工发布，无自动部署作业。
