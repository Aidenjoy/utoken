# 积分分支缺陷同步

目标 `yunb-creative-points` 起点 d175be84d，初始工作区与暂存区干净。只读对照本地 U = `uyaogui` 84fed1735（共同祖先 22f54b73a，目标之外 86 个提交），R = `yunb-creative-release` 367c2ed8a（共同祖先 e802632a4，目标之外 37 个提交）。提交数包含合并与双方共有记录，按问题合并计数。先比变更文件、提交差异，再跟进对应的服务、路由和消费者。工作树的 .env 不用于验证。

范围为目标缺陷和两项明确追加，分别是 /operation 超管配置易支付发起和回调、引入 release 配置化首页。保留本地积分账本、模型主体和素材共享模式。后续追加的启动自动补表补列见文末，仍禁止自动迁移历史数据。参考分支只读。

## 修复与进度

- F01 必须迁移，U 4b5e0d930。web/default/src/lib/api.ts 的 getSelf 和个人页同 URL GET 共用 inFlightGet。模拟适配器复现两处超时均为 0，请求挂起时登录或守卫一直等。只给该 URL 的 GET 缺省 10 秒超时，保持 401 处理、管理员再校验、模型调用不变。
- F02 必须迁移，R bd18eaf8f。web/default/src/features/model-services/api.ts → use-available-models.ts 以前把业务失败及异常目录作为成功缓存，后续 map/filter 可能报错。按当前接口检查 success、models 和 services，只有正常空数组作为空目录。已用模拟响应复现，等待修复后验证。
- 进行中：模型目录和协议、素材渠道、错误脱敏、超管支付配置。尚未执行最终回归。
- F01/F02 初测通过。临时 Bun + Axios 适配器验证共享 self 请求只发一次、默认 10000ms、任务仍为原超时、失败和畸形目录抛错、合法空目录正常。两文件 oxlint 无错误。F02 收紧为显式 true，最终再跑。
- F03 必须迁移，U ed76e6039。middleware/compat_auth.go 将 4K 能力视为上限，能用低规格，普通 Key 不可请求 4K。精确模型校验不变。临时 SQLite 与模拟请求 16/16。
- F10 必须迁移，R 531a7727b 与 U c6de62523。service/director/llm.go 对 HTTP 200 内嵌错误返回通用错误，结构化失败日志只记模型、重试序号、错误类型和字节数，避免错误正文和生成内容泄漏。保留原重试范围与次数。静态检查通过，待隔离验证。
- F11 用户指定例外，U ac704a739。web/default/src/features/operation/{index.tsx,Epay.tsx,lib/epay.ts} 和 7 个 i18n/locales 文件加入只面向超管的易支付配置表单。密钥用临时输入，回调地址预览与跳转地址分离。翻译检查已完成，正在接入后端。
- F05 必须迁移，R bd18eaf8f、fbcf274e9 与 U a3ae74469。pkg/modelclient/catalog.go、model/creative_model_catalog.go 原先仅兼容目录部分识别专用端点。三条目录改为同一优先顺序，人工设置、上游类型、专用端点、名称依次决定。三条路径 30 项和 8 项别名断言通过。
- F07 必须迁移，R 47da01a8a。controller/creative_channel_assets.go 显式上传与同步必须解析到同一正渠道 ID，防止全局地址使错误或越权选择静默落到默认渠道。保留自动选择与按项失败。gofmt 和差异检查通过，待隔离验证。
- F08 建议迁移，R 47da01a8a。同文件按模型查询时，成功和失败的渠道版本判断都限定在单次请求内复用，不缓存密钥、不改变不带模型的历史列表。静态检查通过，待模拟验证。
- F04 必须迁移，U a3ae74469。controller/compat_catalog.go 的 /v1/modelsinfo/canvas 解除单个固定视频型号的二次拦截，仍按授权凭证、模型与类别返回。模拟请求 8 项通过，含旧型号、其他已授权型号、空白名单、能力限制和未授权。未恢复网页画布。
- F09 必须迁移，R 887f81fba。web/default/src/features/director/director-assets-page.tsx 删除末行改为成功后再退页，失败不退页，提交时防重复。独立副本 typecheck 和 oxlint 通过，尚无浏览器证据。
- F01/F02 复跑模拟适配器结果符合预期。当前六个前端变更源码的增量 oxlint 0 错误 0 警告。
- F06 必须迁移，R fbcf274e9。pkg/modelclient/client.go 防止原生 Ark/Wan 提交与查询路径出现重复版本段。保留代理前缀及主机校验。12 条路径断言全部通过。F03–F06 临时脚本修复前已复现，完成后 109 条断言通过，其中模拟视频提交、幂等、跨令牌隔离及终态重放 35 条。使用 Gin、内存 SQLite、回环上游。
- 当前前端隔离副本 bun run typecheck 和 bun run build 退出 0。剩余为后端支付接入、隔离回归和候选复核。
- F07/F08 隔离 SQLite 模拟两种地址模式。本人历史均保留 7 条，带 model 分别返回 3/2 条，每个正渠道只查一次。拒绝负数、0、他人、不存在和不匹配的显式渠道，混合同步按项返回，自动同步可用。源素材双格式和视频授权副本两条原有测试通过。F09 提取真实 mutation 回调验证成功、业务失败、网络异常等 6 个分支通过，未做浏览器点击。
- F11 后端接入。参考 U e054fc4a2、R f7e47bf13、共同 5010f2d00 与 19f1821fc 的支付地址、商户和回调配置。router/creative_api.go 注册 GET/POST /api/operation/billing/epay，controller/compat_wallet.go、model/{compat_epay,option}.go、service/compat_wallet.go 复用超管、同源写入、加密、乐观版本和事务审计。首次保存前沿用 POINTS_EPAY_*，保存后以 options 的独立加密项为准。回调独立基址可空，默认沿用站点地址。保留原签名、订单和积分结算，未改表。待编译和离线验证。
- F11 隔离实测通过。临时 Go 程序使用真实 router、签名会话、模拟桌面授权、内存 SQLite 和 .invalid 地址，禁用对外请求。默认关闭、环境回退、匿名 401、普通/运营/管理员读写 403、写入同源限制、权限重验、无效地址与金额、密钥保留与更换、修订冲突、加密落库、审计脱敏、表单签名、回调和返回地址、跨用户查单、重复下单、签名或金额错误、GET/POST 通知仅入账一次以及显式关闭均符合预期。未调用真实网关。
- 后端隔离副本 go build、go test -count=1 ./...、go test -race -count=1 ./... 均通过，11 个有测试的包。首次网络沙箱阻断了 localhost 解析，服务包 TestProtectedFetchRoundTripperRejectsPrivateTargetBeforeProxy 未到 IP 校验即失败。仅允许本机 mDNSResponder 套接字和回环后单测、全仓与竞态通过，未更改测试或宿主机配置。
- F10 回环模拟 HTTP 200 业务错误实测，Chat 仅发一次，错误与日志无模拟正文。原有 TestRetryStructuredDecode 日志核对重试次数、字节数保留且不含内容。
- F12 用户追加首页。R f1db5e1d6、bb8488f35、3603c294b。router/creative.go、web/default/src/routes/{index,__root}.tsx 放行 /，/index.html 保留参数转 /，/console 与登录后默认工作台保留。迁入首页单页结构、下载清单、六张站内 WebP 及页面组件。controller/misc.go 与 use-system-config.ts、system-config-store.ts 继续使用 /api/status 的 Logo 与站点名，可选 company_name 来自 CREATIVE_COMPANY_NAME，留空用站点名。仅更新 .env.example 和 docker-compose.creative.yml 示例透传，不动 .env。下载地址沿用 release 原清单，未验证第三方安装包。待组件、翻译与回归。
- F12 长页组件与七种语言已接入，工作台链接走原有登录守卫。下载按钮由静态清单驱动，原页面的安装提示改为平台选择说明，未搬入旧公司备案信息。首轮增量 Lint 报平台识别与 Promise 两个错误及 Logo 预载已有四处事件监听警告，已调整移动端判断、卸载中止及监听清理，待复跑。
- F12 初版 25 个变更前端源文件增量 Lint、类型检查和生产构建通过。首屏图自带旧标，在其对应位置使用可缩放的配置 Logo 和站点名。F11 补充防护，数据库不可用时拒绝回退，超管启用前检查积分账本和订单、回执表是否存在，仅做读取。待最终复验。
- F12 已完成。独立副本重新构建后，用只读回环临时站点和测试品牌执行 19 个检查，包含 /、/index.html 参数、/console、工作台、登录、福利、运营、旧画布 404、状态接口、下载清单和六张图。桌面 1280 和窄屏 375 实际浏览器核验首屏、菜单展开及收起、#video、#downloads、页脚公司名与三处 Logo，六张图有解码尺寸。未登录点击工作台进入 /sign-in?redirect=%2Fdirector%2Fdrama。临时服务已关闭。
- F11 追加隔离验证通过。空回调基址沿用站点地址，换错加密密钥时无法发起支付且不退回环境配置，通用 OptionMap 不含加密项。另一内存库缺回执表时启用被拒绝，不保存配置和审计。

## 最终筛选结论

两参考分支相对目标的非合并提交去重后 105 个。以下按独立问题组计数，不把每个提交、每个路由或浏览器断言单独计为修复。共 25 组候选，必须迁移 9 组（F01–F07、F09、F10）、建议迁移并已完成 1 组（F08）、已具备 5 组、不适用 9 组、待确认 1 组。F11、F12 是用户另行指定的两项，不计入 25 组。

| 分组 | 来源 | 目标代码核对与决定 |
| --- | --- | --- |
| 已具备 A1 同名覆盖 | U 84fed1735 | controller/source_asset.go 的 TOS 目录和 common/local_upload.go 文件名已经使用 UUID。 |
| 已具备 A2 图生图参考图 | U 9e19aa059 | controller/creative_image.go 的 JSON 仍走 generations，兼容个人模式按原路径与载荷转发，不转成 edits。未扩大积分编辑协议。 |
| 已具备 A3 视频媒体引用 | R e8097b74f | service/director/video_gen.go 已按所有者解析 asset:// 图片、视频、音频并由 service/creative_asset_sync.go 解析授权副本。 |
| 已具备 A4 同步重复登记 | R 47da01a8a、b328054dc | service/creative_asset_sync.go 已按用户、服务、凭证版本合并并发请求和查找已有副本。未引入虚拟真人送审业务。 |
| 已具备 A5 废弃网页画布 | R 34cbcc517 | 现有 pages.json 和工作区路由未开放网页画布。新首页只有产品说明和下载，旧画布路径仍 404。 |
| 不适用 N1 登录发 Key 和 PKCE | R 69ab3fda0、59d808b04、517c98af2、af72dfb89，U 54808310a、4ec48926b | model/compat_identity.go 使用已授权的凭证，目标无相同上游渠道签发器，不新增发行、登录和原模型名降级。 |
| 不适用 N2 跨 Key 汇总 | U 94f120017，R 7e30fecf7 | 目标接受本次令牌的权限范围。保留逐 Key 授权，拒绝跨凭证扩展和旧版固定型号白名单。 |
| 不适用 N3 原站日志导出 | U 6ab9052e5、82a42e76f、38c4645e0 | router/creative_api.go 无原站报表下载，积分审计不是该导出入口。 |
| 不适用 N4 无斜杠路由 | U 5aa916cc1 | router/main.go 不开放原站 /api/log 或 /api/channel，不能为补重定向引回已删除后台。 |
| 不适用 N5 渠道计价和 SQL 聚合 | U 588427a8d、9d5e0c76f、e957190ac、79cd6a1bc | 积分使用自己的定价、冻结和结算，目标没有渠道应收反推和十万行账单汇总调用链。 |
| 不适用 N6 日志冷热迁移 | U 48feeffce、beb65bc30、c6de62523 | 没有对应完整中转快照和冷库定时任务，仅在 F10 落实日志最小化，不做表或历史数据处理。 |
| 不适用 N7 企业权限及用户筛选 | U 16bf3f3fa、055aaa35f、baca7ec3b | middleware/auth.go 和运营后台是本地四级权限，无相应原站用户管理枚举和订阅菜单。 |
| 不适用 N8 新视频适配器与渠道配置 | R fbcf274e9、bd18eaf8f | 目标通过 pkg/modelclient 直连，保留 F05/F06 的共用部分，不加入原站渠道分发、额外模型协议或采购计费。 |
| 不适用 N9 企业钱包及其他渠道 | U e054fc4a2、R f7e47bf13、共同 19f1821fc | 仅 F11 借鉴商户与回调配置，未复制企业充值、订阅、其他支付渠道或原站额度到账。 |
| 待确认 C1 进程日志分流 | U cde1d31f7 | deploy/start.sh 当前收集 stdout 和 stderr。未经确认每个部署都另有完整日志文件，直接丢弃 stdout 存在丢失记录风险，保留现状。 |

## 配置、验证边界与交接

- 首页在 /，工作台仍为 /director/drama。CREATIVE_SITE_NAME 和 CREATIVE_LOGO_URL 按原规则优先于站点配置，新增可选 CREATIVE_COMPANY_NAME 仅用于公司名称，未设置时取站点名。页脚已有 Footer 按文本展示，不执行 HTML。环境变量变化需重启服务。web/default/public/downloads.json 沿用 R 的三个 1.0.0 地址，发布前核对目标包与签名。未下载、安装或验证客户端。
- 超管进入 /operation → 系统管理 → 易支付配置。首次保存前沿用既有环境配置。使用稳定且各实例一致的 CRYPTO_SECRET 或现有 SESSION_SECRET 回退，站点 HTTPS，网关填写根地址，支付方式英文逗号分隔，充值档位为正整数积分对应人民币分。旧密钥不回显，留空保留，变更商户或网关须重新输入。需合规确认，变更自动写入操作日志。保存后 options.CreativePointsEpayV1 加密项优先，重载环境变量不会覆盖已保存设置。无新表、字段、自动迁移、数据回填或启动写入。
- 发起沿用 POST /api/desktop-auth/pay，通知为 GET/POST /api/user/epay/notify，未填通知基址时使用公网基址，前台返回 /wallet?show_history=true。仍按当前启用状态和商户密钥验签，切换商户、密钥、关闭支付前应先核清在途单。未开通真实支付。
- 本轮最终隔离复跑通过 Go 编译、全仓普通与竞态测试（11 个有测试的包）、前端类型检查、25 个文件增量 oxlint 零错零警告和生产构建。验证使用临时副本、内存 SQLite、模拟授权、回环模型及本机预览，不加载 .env。未测真实 MySQL/PostgreSQL、生产库、付费模型、真实支付网关、独立客户端、Apifox 或超管页面人工保存。未改动现有测试文件。
- 变更合计 57 个文件（30 个已跟踪修改、27 个新增，含本记录）。首页文件为 web/default/src/features/home 下入口和页面组件、web/default/public/{downloads.json,youhua/}，其余见 F01–F12。已完成本轮适用项，无分支合并、提交、推送或部署。
- 最终 git diff --check、暂存区检查、Go 格式、未跟踪文本空白与 JSON 校验均通过。除文档和未复制的 .env.example 外，全部变更逐字节比对隔离构建副本一致。新增内容检查无常见明文密钥、带密码连接串、临时数据库或日志。目标 HEAD 和两个参考分支未变，暂存区为空。原工作树的前端 dist 未替换，使用嵌入式 Go 前需在 web/default 构建新前端。

## 追加修复 · 启动时自动补齐数据库结构

- 原因和范围。积分分支 d175be84d 取消了 c5686e5b0 的启动建表逻辑，仅检查表是否存在。旧库有 point_account_info 但缺 frozen，钱包及流水初始化账户时报 MySQL 1054。按最新要求恢复所有环境的服务启动补全，包括共享库。开发机、服务器、go run . 和编译后程序共用同一入口，连接已存在的数据库即可，无需额外环境变量或手工 SQL。
- 代码。main.go 在 InitDB 之后、CheckSetup 和后台任务之前调用 model.MigrateCreativeTables。model/main.go 按当前素材布局列出创作、用户、模型和兼容接口依赖。model/{point,activity,billing,canvas}.go 和创作模块统一调用 model/schema.go 的 prepareTables。model/compat_epay.go 仅更新注释。直接使用 InitDB 的离线工具不执行启动补全。
- 边界。只按当前模型创建缺表及其原生索引、增加缺列，不修改已有列及索引，不搬运或回填数据，不自动创建账号、安装记录、活动和计费配置。共享库继续使用原始两张素材表，缺少可选 ref_id 的旧表维持原读写方式。显式独立素材库继续执行原身份与结构校验。需要新增键约束、历史行缺少必填值且无默认值时记录表和字段，交由维护者处理。需要数据库账户具备相应的 CREATE、ALTER 权限。缺少 global 或 platform 业务配置时相关能力仍不可用。
- 本机操作记录。在用户进一步说明只需要改启动代码前，已先核实本机 MySQL 与 3001 的连接、备份 24 张相关表，并在该本机库一次性增加 point_account_info.frozen 和 compat_credential_record、compat_request_record、point_topup_record、point_topup_receipt_record、prompt_template。复核 29 张相关表无缺列，原有 366 列及 84 个索引组成项不变。未执行历史记录更新、回滚或远端操作。未重启用户进程。随后观察到钱包与流水请求，日志未再出现 1054，未读取用户会话或断言其响应正文。
- 验证。无 .env 的临时副本完成 go build、go test -count=1 ./...（11 个有测试的包，含模拟登录后钱包和流水）。临时 SQLite 实跑 go run .，独立 MySQL 8.2 以私有套接字实跑编译后程序。分别从两张旧表起步，首次补 49 表和 8 列，包括 frozen，再次启动新增 0 表 0 列，历史余额、素材引用、额外列和索引保留。另验 SQLite 缺少可选 ref_id 时仍可启动，缺少退款唯一键列时账本按预期拒绝启用。未实测 PostgreSQL，未提交、推送或部署。

## 追加修复 · 本地注册和桌面登录

- 范围为 yunb-creative-points 的 d175be84d 工作树。根据后续要求补齐桌面登录。对照 uyaogui 的 84fed1735 和 yunb-creative-release 的 367c2ed8a，两者 electron/desktop-auth.js 内容相同，electron/main.js 在建会话后打开 /dashboard。未改客户端和其他分支。
- 页面在 /sign-in 选择原站账号或本地账号，可进入 /sign-up，/register 仍跳转注册页。登录、注册、个人设置和协议页均可进入公开的 /about，集中查看完整署名、项目链接及许可文件。未改 LICENSE、NOTICE 和原署名原文。
- POST /api/user/register 使用 JSON 的 username、password。完成站点初始化且 PasswordLoginEnabled、RegisterEnabled 和 PasswordRegisterEnabled 均开启时可注册。注册后直接建立普通用户会话。POST /api/user/login 省略 provider 或指定 utoken 保持原站流程，指定 local 只验证本地密码。切换方式清空表单，失败不回退。原站认证、绑定及模型凭证同步沿用原链路，本地账号不申请原站密钥。用户名 3–32 个字符，密码 8–64 个字符且最多 72 个 UTF-8 字节。已有用户名不能被注册认领。不启用独立找回密码或新的模型授权。
- 用户身份复用 users 和本地 ID。新账号密码使用专属标记和 bcrypt，禁止原站绑定认领这些账号，也不能把历史口令当成本地注册口令。服务启动通过原有结构补全增加 creative_desktop_auth_code_record，授权码及令牌仅落摘要。复用 compat_credential_record，desktop_local 仅用于本地独立账号。无历史回填和旧表清理。
- GET /api/desktop-auth/authorize 展示登录或确认页。新窗口登录后返回并点击“我已登录，继续授权”，POST 同路径同意或取消。仅接受 yun-token-desktop、S256、有效 state 和 http://127.0.0.1:<端口>/desktop-auth/callback。授权码有效 60 秒，POST /api/desktop-auth/token 以表单携带 verifier 等参数，仅可成功兑换一次。Bearer 有效 90 天，GET /api/desktop-auth/me、GET /api/desktop-auth/balance、POST /api/desktop-auth/session、POST /api/desktop-auth/revoke。只给普通权限，撤销同时使派生会话失效。/dashboard 和 /dashboard/ 兼容跳转到受限桌面会话可读的 /rewards?tab=ledger。不要重用旧授权链接，要由桌面端重新发起并监听回调端口。
- 接入位置包括 controller/{user,misc,desktop_auth}.go、service/creative_auth.go、model/{local_account,utoken_binding,desktop_auth,compat_identity,main,option,rewards}.go、middleware/{compat_auth,turnstile-check}.go、router/compat.go、前端路由、auth、legal、profile、Turnstile、rewards 和 i18n。切换登录方式时复用加载中的验证脚本，失败后获取新挑战。读取共享库既有 Turnstile 开关和公私钥，状态接口只给公钥。无 global 策略时钱包按上海业务日读取真实账本，活动保持关闭，未写默认策略。HTTP 局域网环境缺少 randomUUID 时，福利操作改用 getRandomValues 构造请求标识。
- 验证均在无 .env 的隔离副本完成。Go 构建和 go test -race -count=1 ./... 通过，11 个有测试的包。前端类型检查、31 个改动文件的增量 oxlint 零错误零警告、生产构建通过。SQLite 和禁用 TCP 的独立 MySQL 8.2 实测初始化前关闭注册、并发同名注册只成功一笔、原站模拟用户和同名本地用户身份分离、无策略钱包、回调参数与跨用户和跨源拒绝、取消授权、错误 verifier、四路并发换码仅一次成功、过期、撤销、重启、禁用账号、私钥不随状态接口返回。
- 临时 Chrome 验证登录与注册、移动宽度切换、注册后返回福利中心、公开许可页与三个文件。通过原版桌面 JS 模块实际建立本机回环监听，验证本地及模拟原站的授权与回调、会话、/dashboard、钱包和明细，另验证未登录的新窗口流程及仅有派生 Cookie 的入口。初次空库钱包错误和缺少 randomUUID 时的页面错误已修复复测。多上下文密集加载曾触发静态资源 429，仅在临时测试进程提高限额后复跑。人机验证用本地模拟组件检验连续失败更新，未调用真实供应商。未验证真实原站、真实模型、PostgreSQL、实体桌面安装包或其他电脑的局域网连接。
- 只改工作树源码，未重启 3001、替换原 dist、修改 .env、提交或推送。使用新界面时在本工作树运行 (cd web/default && bun run build)，停掉旧进程后再从工作树根目录执行 go run .。正常启动会读取原有配置并按既有规则补结构，启动前确认目标数据库。

## 追加修复 · 独立库首次启动的运营与计费策略

- 3001 的启动日志同时出现 operations unavailable 和 billing unavailable，原因均为 record not found。随后 GET /api/operation/admin/settings 已通过鉴权，查询空配置表时失败。后台依赖该请求成功后才渲染各菜单。本项更新前文“仅建表和列，不自动初始化策略”的约定。按当前独立库场景，服务启动时只补缺失的两条基础策略。
- model/activity.go 和 model/billing.go 复用既有初始化流程及雪花 ID。operation_config 的 global 首次以当时最大用户 ID 固定历史用户边界，model_billing_config 的 platform 初始无开放模型，两项均为版本 1、默认关闭。先查后补，利用 scope 唯一约束处理并发并复读有效行。已有配置不覆盖，已删除配置不复活，读取失败时不使用其他范围的策略。不自动新增活动、定价、管理员或支付设置，不调整素材表布局。
- controller/{operation,billing}.go 和 model/{activity,activity_reward,billing,consume,director_activity,growth,operation_query,rewards}.go 统一按指定 scope 和 deleted=0 读取。model/main.go 更新连接模式注释。未增加数据库表、列和 API。重启后原有活动和计费任务按既有恢复逻辑运行，如库内有待处理任务应关注历史任务状态。
- 隔离副本 Go 构建及 go test -count=1 ./... 通过，11 个有测试的包。临时 SQLite 和独立 MySQL 8.2 测试空库、有历史用户但缺策略、存在其他范围的策略、未登录 401、普通用户 403、超管读取 /api/operation/admin/settings 和 /api/operation/billing/settings、概览、钱包、空模型目录、两项保存、旧运营版本拒绝、审计和重启保留。临时 MySQL 双实例启动读取到相同运营策略 ID，两个 scope 各一行，已删除策略保持停用。未测试 PostgreSQL。未加载现有 .env 或访问现有业务库，未重启 3001。
- 生效方式为停止旧进程，在积分工作树重新执行 go run . 并刷新 /operation。本次只涉及 Go，无需重建前端或手工插入 SQL。
