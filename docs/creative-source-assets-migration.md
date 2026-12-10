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

## 发布分支合入

- 以本地 69ab3fda0 为基线，保留此提交中的桌面 PKCE。远程 release 为 4f4b10864。精准应用 e20fd11f7 的共用素材文件，并移入 0da916a23 的共用界面和加固内容。
- 架构差异通过针对性适配处理。发布分支沿用现有内部 Relay、渠道与计费，独立创作使用现有的用户外部视频服务。release 复用 yunb 的素材协议适配器、同步与智能选路。视频引用改写只接入创作内部 Relay，素材锁定后不跨渠道重试。素材状态轮询由现有独立调度任务驱动。
- 未引入远程分支的账户、充值、支付回调、订阅或公开模型转发路由。导演素材库继续复用现有接口。TOS 源素材上传使用唯一对象路径，保留同名历史素材。渠道预览使用上游返回的 URL。
- Go 编译和相关包测试通过。隔离 SQLite、Gin 和素材协议 Mock 验证了用户归属、历史与新版引用、同步后请求改写、匹配渠道和未审核素材拦截。默认与经典前端生产构建通过。发布分支 TypeScript 全量检查仍在既有三维工作台缺少 @types/three 处失败，未出现素材页面诊断。
- release 的既有 PKCE 端点保留。素材 HTTP 鉴权复用 UserAuth，按现有协议传递登录会话及 New-Api-User。因本地 yunCanvas-yun 目录没有客户端源码，未验证当前桌面版实际发送的鉴权、参数和错误处理，也没有恢复独立的 Ark 桌面端素材 Action 协议。
- 上线前在隔离环境核验 TOS 访问、启用的渠道素材协议、上游审核与分辨率限制，分别在 MySQL 和 PostgreSQL 执行升级演练。主节点先执行迁移和审核调度，再接入其它实例。生产数据库、TOS、模型和支付均未调用。

## 素材路由

| 方法 | 路径 |
| --- | --- |
| GET | /pg/source-assets |
| POST | /pg/source-assets/upload |
| GET | /pg/source-assets/:id |
| DELETE | /pg/source-assets/:id |
| POST | /pg/source-assets/sync |
| GET | /pg/source-assets/sync/status |
| POST | /pg/source-assets/ensure |
| GET | /pg/assets/providers |
| GET | /pg/assets |
| POST | /pg/assets/upload |
| GET | /pg/assets/:id |
| DELETE | /pg/assets/:id |
| POST | /pg/files/upload |

源上传保持 multipart file、asset_type 和 name。列表继续接受 start_idx，并返回 assets。同步返回 sync_tasks，状态查询返回 channels，分别使用 source_asset_id 请求体和查询参数。渠道上传接受 channel_id、url、asset_type 和 name。

## 完整修改文件

- `controller/asset.go`
- `controller/asset_protocol_bridge.go`
- `controller/canvas.go`
- `controller/reference_file.go`
- `controller/relay.go`
- `controller/source_asset.go`
- `controller/source_asset_test.go`
- `controller/system_task_handlers.go`
- `docs/creative-source-assets-migration.md`
- `dto/channel_settings.go`
- `main.go`
- `middleware/asset_lock.go`
- `middleware/asset_lock_smart_test.go`
- `middleware/distributor.go`
- `model/asset.go`
- `model/asset_group.go`
- `model/channel_satisfy.go`
- `model/creative_migration.go`
- `model/source_asset.go`
- `model/source_asset_migration.go`
- `relay/channel/asset/ark_official.go`
- `relay/channel/asset/baidu_databuilder.go`
- `relay/channel/asset/bit_official.go`
- `relay/channel/asset/byteplus_official.go`
- `relay/channel/asset/ecloud_official.go`
- `relay/channel/asset/envelope.go`
- `relay/channel/asset/errors.go`
- `relay/channel/asset/protocol.go`
- `relay/channel/asset/qihoo360.go`
- `relay/channel/asset/relay_ct.go`
- `relay/channel/asset/sign.go`
- `relay/channel/asset/sign_verify.go`
- `relay/channel/asset/xswj_official.go`
- `relay/channel/bce/auth.go`
- `relay/channel/task/databuilder/constants.go`
- `router/api-router.go`
- `router/creative_relay.go`
- `router/source_assets.go`
- `service/asset_smart.go`
- `service/asset_sync.go`
- `service/source_asset_refs.go`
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
