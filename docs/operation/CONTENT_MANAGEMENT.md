# 运营内容管理

- 平台采用单个内容模型和不可修改的版本快照。依次初始化 InitPoints、InitOperations、InitSegments、InitReach。新库只有一行所有开关关闭的 reach_config。策略变更通过超级管理员提交，推广公告与维护、故障公告分别启用。内容投放还需要已发布、独立开关开启、当前时刻在 [Start,End)（Unix 秒，0 表示无界）及分群命中。
- 进入 /operation 选择内容管理或 Banner、弹窗、公告、活动专题。运营人员可预览、新建、编辑草稿、编辑已暂停版本、复制为关闭的草稿、提交审批。管理员及以上可发布、退回、暂停、恢复、归档。变更使用 Revision 乐观校验、RequestID 去重、Confirm 和原因，按管理事务串行写 reach_content_info、reach_content_snapshot 与 operation_audit_log。审批分角色，管理员也可提交并审批自己的草稿。
- GET /api/operation/content 读取当前版本，POST 同根 create、edit、copy、submit、publish、reject、pause、resume、archive、policy、image。上传仅接受 2 MiB 以内 PNG/JPEG，单边不超过 4096，总像素不超过 8388608。服务端重新编码后按摘要去重落 reach_image_info。GET /api/reach/image/:digest 仅工作人员预览或命中引用内容的当前登录用户可读。图片不可引用任意 URI。公告只解释行首小标题、列表与加粗，文本通过 React 渲染，禁止尖括号、站外链接、协议相对链接、编码跳转与任意脚本。
- GET /api/reach?page=home&visit=<随机访问号> 用于首页。canvas、director、tryon、hero、design、rewards、member 分别对应画布、视频工厂、穿搭、主图、设计、福利与会员。首页也接收视频工厂内容。置顶公告优先，其次优先级降序、排序值升序、ID 升序。投放 top 或 bottom。关闭开关或撤稿后服务端立即停止新投放，已打开页面按轮询刷新。
- 弹窗列表仅返回触发提示。进入、空闲 5 秒或滚动过半时请求 POST /api/reach/open。按触发器选首条可投内容，同一用户锁内检查历史与频率。北京时间日限、累计次数、最短 60 秒间隔跨版本计数，未允许重复的关闭后不再显示。同次导航互斥或尚未关闭时不能再开。先记 open 后返回，网络丢失也占用频次，实际曝光另计。行为写入 reach_event_record，公告 read 按用户、内容和版本保存。展示频控和阅读状态不依赖分析开关。
- 图片使用数据库二进制存储，运营应控制存量并备份，暂不自动清除旧素材，以保证历史快照可追溯。
