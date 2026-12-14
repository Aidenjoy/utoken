# 安装包文件管理

在系统设置 → 运维 → 文件管理登记安装包。填写平台、版本、文件名、更新说明和 HTTP/HTTPS 下载地址，支持 OSS。新增默认未发布，发布后各端可查询。每个平台最多一条生效登记，更新同一平台的版本时编辑原记录。删除会隐藏旧记录并释放该平台。

管理接口要求管理员身份和运维设置权限。成功的列表和保存响应使用 UToken 的 `{success,message,data}` 格式。

| 方法 | 路径 | 用途 |
| --- | --- | --- |
| GET | /api/v2/admin/releases | 支持 platform、q、limit 和 offset。data 含 items 和 total |
| POST | /api/v2/admin/releases | 新增，返回 201 |
| PUT | /api/v2/admin/releases/{id} | 替换资料，平台不可修改 |
| DELETE | /api/v2/admin/releases/{id} | 软删除，返回 204 |
| GET | /api/v2/releases/latest | 公开列表，支持 platform 或 type。兼容 /lates |
| GET | /api/v2/releases/check | 公开版本检查，platform 必填，currentVersion 可选 |

新增和编辑的请求体使用 `platform`、`version`、`downloadUrl`、`fileName`、`notes` 和 `published`。支持 Android、iOS、桌面 Windows、macOS M/Intel，以及对应的 YunCanvas Windows、macOS M/Intel 平台。

公开接口保持 YunControl 的响应格式。列表返回 `{"items":[...]}`，每项包含 type、platform、version、downloadUrl、fileName、notes 和 publishedAt。版本检查返回 currentVersion、latestVersion、updateAvailable 及下载元数据，未发布时最新版本和下载地址为 null。

目录使用 UToken 当前主数据库中的 options 表，无需执行额外迁移。安装包地址保存为元数据。
