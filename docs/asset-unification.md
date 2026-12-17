# 素材库兼容与隔离说明

适用分支 `yunb-creative-points`。当前共享库必须保留原表和原业务读写。**禁止迁移历史数据、补写来源、复制旧素材、清空表或执行结构变更。** 旧版离线切换步骤已作废，没有需要执行的迁移命令。

## 1. 默认共享模式

- 线上不需要新增配置。`YH_ASSET_MODE` 未设置或为 `shared` 时固定使用原布局。无论旧表是否为空、另一分支是否增加了字段，都不自动切换。没有使用现有数据库或修改 .env。
- `director_assets` 使用原 id、url、type 和原有项目、分集、分镜、场景、分类、收藏等字段。旧 ID 与智能素材 ID 相同也指向各自原表。继续通过 /api/director/asset 和原分类、上传、列表接口操作。
- `source_assets` 只保存智能素材原件。新增时仅写原有列，原表有 ref_id 列才给新原件分配引用。旧行缺失 ref_id 时不补写，已有 asset://yun-编号 仍可按本人原主键解析。`assets`、`asset_groups`、`assets.source_asset_id`、`director_asset_categories` 保持原用途。现有代码没有 director_entity_assets 自动建表或业务读写。
- 视频工厂的生成成功回调与剪辑导出仍在原导演表登记。工作台沿用 /pg/images/generations、/api/billing/quote、/api/billing/submit 和原前端保存流程。跨功能引用、渠道直传、积分订单结算不会额外向智能素材库写入原件。不会批量处理历史工程、文件、订单或 TOS 对象来构建统一素材。
- 共享模式不注册统一工作台专属接口，不展示来源筛选。客户端即使伪造来源字段也不能开启统一模式。用户正常的上传、生成、编辑、收藏、删除及原有任务处理仍可改变各自业务数据。共享库并非只读库，原有业务任务也没有分支归属标识。

## 2. 启动及部署约束

- main.go、model/main.go、model/source_asset_migration.go 负责连接和只读核验。运行时没有自动建表、扩列、变更索引、旧表核对、历史引用补发或自动写入 root、setup 的步骤。SQLite 须已有数据库文件。部署前应确认原有表、登录账号和配置齐备。不要用启动服务的方式初始化空库。
- model/{point,activity,billing,canvas}.go 在实际服务连接上仅检查已有表和所需配置。缺少依赖时相关能力降级，日志可见原因，不自动创建表或补默认记录。测试夹具仅在自行注入的临时库准备测试结构。
- 已移除本轮新建的旧表迁移、回滚和清表实现。原有 cmd/creative-migrate、cmd/director-migrate 不属于应用启动链路，其写入模式在共享库被禁止，预览不再调用自动建表。**共享库无需执行任何工具或 SQL**。
- 回退应用时使用原版本及其原配置，不对共享库执行数据回滚。更新时先构建前端，再编译嵌入前端资源的 Go 程序。未更新任何运行站点。

## 3. 仅限另行准备的独立库

只有运维确认独占且结构已完备的数据库才能启用。不得在共用的 SQL_DSN 上尝试开启。配置不切换连接，专用环境必须原本就指向独立库。

1. 仅在独立环境同时指定 `YH_ASSET_MODE=isolated` 和 `YH_ISOLATED_DB_NAME`。后者须与连接实际数据库名相同，SQLite 使用绝对文件路径。
2. 只读检查库身份、没有 director_assets、source_assets 的统一字段及必须的唯一索引和渠道、分类表。不满足则拒绝启动，不补结构、不自动切库、不建议删除旧表。程序无法证明另一应用未使用同一数据库，仍须由部署方核实独占性。
3. GET /api/status 的 `data.unified_assets` 明确为 true 才启用统一入口。状态缺失、请求失败或仅有浏览器旧缓存时回到原入口。原协议由前端保存工作台结果，避免与服务端重复登记。

### 独立模式覆盖清单

| 路径 | 处理 |
|---|---|
| model/source_registry.go、source_asset.go、director_asset.go | source_assets 为原件表。library 隔离范围，director_asset_id 是导演接口编号，保留小写 type 和 url 投影。source_module、source_type、source_action、source_client 由服务器判定。不能核实的客户端记 unknown。|
| model/director_media.go、director_completion.go、service/director/{asset,project,edit,edit_render}.go | 封面、角色、场景、道具、分镜、图片、视频、时间轴片段、BGM、贴纸、视频导出。原片复用，复制和编码分别记录，原件唯一可辨时关联 parent_asset_id。内联字幕和临时文件不登记。|
| controller/creative_image.go、service/{asset_upload,director/workbench}.go | POST /pg/workbench/:module/generations、/api/director/workbench/:module/upload。支持 try-on、viral-hero、viral-design。按真实产物位置登记，内联图按需落盘。个人模型归档失败保留结果并告警。|
| model/{consume,source_order,billing}.go | POST /api/billing/workbench/:module/{quote,submit}。使用现有订单 Terms JSON 快照记录服务端识别的功能，不新增订单列。已确认媒体随结算登记，失败或纯文本不登记。|
| model/source_channel.go、service/creative_asset_sync.go、controller/{source_asset,compat_ark,compat_assets}.go | 智能原件、虚拟人像、渠道直传、桌面及开放协议。保留用户、服务、凭证版本校验及 asset:// 路由。渠道同步复用原件引用。|
| web/default/src 下 director、workbench、lib/api.ts、stores/system-config-store.ts | 仅独立库显示素材来源、组合筛选和服务端归档。移除废弃网页 /canvas 页面、组件、路由、轮询和引导。保留桌面兼容、/api/canvas 的目录、节点、音频与计费任务，以及 /v1/modelsinfo/canvas。未发现 canvas_projects、canvas_generations 的业务依赖，不处理其历史表。|

独立模式下按用户、库、动作、任务和产物位置判重。上传有 Idempotency-Key 时复用原件，不按 URL 合并不同任务。个人模型请求仍按原上游协议执行，不能将登记幂等视为供应商调用幂等。数据库与文件存储之间没有分布式事务。物理文件不随库记录自动清除。

## 4. 验证记录

- 使用临时副本、模拟返回和独立 SQLite，不加载项目 .env。共享旧结构以只读连接执行两次数据库及业务依赖初始化，文件摘要不变。旧表同号不同用户、历史空 ref_id、已有引用、旧时间及无 setup 行状态保留。实际服务连接调用测试建表入口被拒。
- 另用可写临时副本验证原表新增、旧编号查询、收藏、分页、按本人删除、智能原件上传、渠道登记和工程引用。未额外写入统一原件或新增订单字段。
- 独立模式缺少指定库名、库名不一致、目标仍有旧表时被拦截。已准备的独立 SQLite 只读初始化通过，文件摘要不变。通过真实 Gin 路由检查两种模式的状态输出，统一专属路由数分别为 0 和 4。
- 使用模拟结果检查两种模式的工作台报价、冻结、异步领单与结算。测试余额 30 → 23，旧库不产生新归档，独立库从订单 JSON 快照恢复 try-on 并登记对应原件。测试首次因模拟凭证长度不合规被拒，仅修正临时夹具后通过。
- 前端隔离类型检查、26 个文件增量 oxlint、28 项工作台测试及生产构建通过。后端全仓测试、编译及五个重点包竞态检测通过。此前独立模式还完成过素材 CRUD、回调幂等、并发、剪辑导出模拟和渠道同步验证；这些结果不替代真实共享环境验证。
- 未连接现有共享库、未实测 MySQL/PostgreSQL 实例、浏览器或桌面实机、真实 TOS、外部模型和真实 FFmpeg。共享库历史表不会因缺少字段被自动修复。两个分支同时运行时应按已有部署职责明确后台任务执行器的归属。
