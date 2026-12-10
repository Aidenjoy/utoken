# 创作平台素材库迁移

- 参考分支 origin/yunb 为 e98fca51fad15eb25c0be51e08fdbf22d31a615c。创作分支基线为 cae5994857eddb668890757655411b01629bfdff。发布远程基线为 4f4b108642b84f99a592c606031e7c4d228a1471，本地另有桌面 PKCE 提交 69ab3fda0。
- 两个目标分支均已有导演素材库及 TOS 接口。独立创作分支使用用户外部模型服务，缺少网关 Channel、Ability 和 Relay。发布分支已有内部创作 Relay 和渠道数据。不能直接移植网关的渠道管理、认证或计费代码到独立创作分支。
- 先迁移两端可共用的源素材、渠道副本数据结构、独立 TOS 上传及用户鉴权路由。发布分支渠道同步依赖现有渠道配置，需单独适配。独立创作侧的渠道管理没有现成等价入口。
- 复用历史表名、字段和索引，迁移保留原始数据。历史 RefID 为空需回填，已有重复 RefID 或重复渠道副本会阻断唯一索引建立。
- 本地 yunCanvas-yun 目录只有 IDE 文件，协议核对以参考分支为准，桌面客户端联调待补。

## 独立创作分支

- 已迁移 TOS 源素材上传、查询、删除、引用 ID 回填、通用参考文件上传和源素材页面。服务调用按用户归属将两种智能引用转换为原件 URL，沿用用户原有的模型服务和凭证选择。
- 隔离 SQLite 与 Gin Mock 验证源素材归属、禁止跨用户删除、历史和当前引用格式解析。Go 相关包测试、主程序构建、Rsbuild 构建和 TypeScript 类型检查通过。
- 剩余工作为原生渠道副本同步、审核状态和视频素材锁定。独立创作分支没有本地网关渠道，渠道模式的接入留待明确兼容方案。发布分支单独对接现有渠道。

## 渠道同步和界面

- 独立创作使用现有的用户视频服务作为渠道。同步使用参考分支的 Bearer /api/assets/upload 与 /api/assets/{id} 协议，支持该协议的服务才能登记渠道副本。提交视频沿用已绑定服务与凭证，素材未通过审核时在模型调用前返回错误。副本绑定用户、服务和凭证版本。审核轮询复用创作执行器租约。专有的官方 AK/SK 渠道适配器只在 release 的网关架构运行。
- 两种引用格式均保留。图片调用解析为本人源素材 URL，视频调用解析为选定服务已通过审核的上游素材编号。频道副本登记、查询和删除限定本人。源素材上传使用唯一对象路径，避免同名文件覆盖。
- 增加源素材页面的图片、视频和音频预览，源引用复制，选择渠道同步，状态查看，已审核副本复制和删除。导演素材库原有路由和表继续使用。
- 13 个 /pg 素材接口均由独立路由注册。素材操作沿用分支现有 UserAuth。独立创作仅接受本地会话。桌面端 API Key 或 PKCE 扩展不在本次迁移内。
- Go 测试和主程序构建通过。额外使用 SQLite 和回环 HTTP Mock 验证源素材归属、两种引用、首次同步、审核通过后的复用和凭证变更拦截。默认前端生产构建与类型检查通过。
- SQLite 已验证。MySQL 和 PostgreSQL 尚未执行迁移联测。部署前检查 TOS_ACCESS_KEY、TOS_SECRET_KEY、TOS_BUCKET、TOS_ENDPOINT、TOS_REGION 与上游访问素材 URL 的能力。历史创作副本没有凭证版本时不自动归属到当前服务，保留记录并重新同步。
- 现有工作树未提交改动保留。共用素材实现提交为 e20fd11f7，后续另有独立创作的渠道协议适配提交。没有触发线上模型、数据库、存储或支付。

## 提示词中的素材引用

- 导演与画布视频提交会把粘贴的素材引用按图片、视频和音频分别附加到模型的结构化媒体输入。引用继续沿用所选服务的审核和归属校验。
- 隔离 SQLite Mock 覆盖新版和历史引用、多媒体分类、重复引用和跨用户拒绝。Go 构建通过。

- 从应用入口注册路由的 Mock 检查通过。公共模型提交路由及根路径方舟签名入口保持关闭。

## 完整修改文件

- `controller/canvas.go`
- `controller/creative_channel_assets.go`
- `controller/creative_image.go`
- `controller/reference_file.go`
- `controller/source_asset.go`
- `controller/source_asset_test.go`
- `creative_runtime.go`
- `docs/creative-source-assets-migration.md`
- `model/asset.go`
- `model/asset_group.go`
- `model/main.go`
- `model/source_asset.go`
- `model/source_asset_migration.go`
- `router/creative_api.go`
- `router/source_assets.go`
- `router/source_assets_test.go`
- `service/creative_asset_sync.go`
- `service/creative_asset_sync_test.go`
- `service/director/relay.go`
- `service/director/video_gen.go`
- `service/director/video_prompt_asset_test.go`
- `service/source_asset_refs.go`
- `web/default/creative/pages.json`
- `web/default/src/features/director/source-assets-page.tsx`
- `web/default/src/hooks/use-sidebar-data.ts`
- `web/default/src/i18n/locales/en.json`
- `web/default/src/i18n/locales/fr.json`
- `web/default/src/i18n/locales/ja.json`
- `web/default/src/i18n/locales/ru.json`
- `web/default/src/i18n/locales/vi.json`
- `web/default/src/i18n/locales/zh-TW.json`
- `web/default/src/i18n/locales/zh.json`
- `web/default/src/routeTree.gen.ts`
- `web/default/src/routes/_authenticated/director/source-assets.tsx`
