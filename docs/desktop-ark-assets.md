# yunCanvas ↔ UToken：桌面端方舟素材库 API

## 请求与鉴权

`POST /api/desktop-auth/ark/action?Action=<Action>&Version=2024-01-01`

- 请求体为 JSON（最多 1 MiB），素材文件通过 `URL` 传递。`Action` 区分大小写。
- 桌面端：发送 `Authorization: Bearer <desktop_token>`，其中 `desktop_token` 为 `/api/desktop-auth/token` 返回的 `access_token`，不会因调用而被消费。无需 `New-Api-User`。
- 登录网页：发送会话 Cookie 和 `New-Api-User: <会话用户ID>`。存在登录会话时优先使用 Cookie；请求头不匹配时不回退至 Bearer。模型 API Key 或管理 access token 不能代替这两类凭证。
- Action 响应沿用 Ark 的 `ResponseMetadata`、`Result` 或 `ResponseMetadata.Error`；认证失败沿用 UToken 桌面或网页登录响应格式。客户端不要发送火山 AK/SK；上游签名由 UToken 处理。

```sh
curl --request POST "$UTOKEN_URL/api/desktop-auth/ark/action?Action=ListAssets&Version=2024-01-01" \
  --header "Authorization: Bearer $DESKTOP_TOKEN" \
  --header 'Content-Type: application/json' \
  --data '{"Filter":{"GroupType":"AIGC"},"PageNumber":1,"PageSize":20}'
```

| 用途 | Action | 关键字段 |
|---|---|---|
| 列表 | `ListAssets`、`ListAssetGroups` | `Filter.GroupType`，分页用 `PageNumber` / `PageSize` |
| 创建组 | `CreateAssetGroup` | `Name`，可选 `Description`、`GroupType`、`ProjectName` |
| 创建素材并绑定组 | `CreateAsset` | `URL`、`AssetType`（`Image`/`Video`/`Audio`），可选 `Name`、`GroupId`、`ProjectName` |
| 查询 | `GetAsset`、`GetAssetGroup` | `Id` |
| 更新 | `UpdateAsset`、`UpdateAssetGroup` | `Id`，可修改名称，素材组还可修改描述 |
| 删除 | `DeleteAsset`、`DeleteAssetGroup` | `Id`；删组也会清理本地组内素材 |

这里只提供创建时绑定，不提供重新绑定现有素材的独立 Action。列表、查询和变更均以当前登录用户为边界；其他用户的素材、素材组不能跨账号访问。

## 部署与联调验收

1. 由管理员配置服务端环境变量 `DESKTOP_ARK_ASSET_CHANNEL_ID`，指向一个启用且已正确配置的 `ark_official` 素材渠道，然后重启 UToken。此配置将已有渠道开放给可调用此入口的登录用户，用于新建组和无 `GroupId` 的素材创建；测试环境应使用专用渠道。未配置或渠道不可用时，这两种操作返回 `ChannelBindingRequired`。本地查询及指定本人已有组的创建不依赖该配置；已有组继续使用登记时的渠道。
2. 在 UToken 的渠道配置中填写具备方舟私有素材权限的上游凭据。客户端、请求参数和示例中均不放置上游凭据。此变量不改变原 `POST /?Action=…` 的 V4 验签或 Key 绑定规则；无需新增 `/api/yundashi/ark/action` 别名。
3. 用测试租户执行 `CreateAssetGroup` → `CreateAsset`（传返回的 `GroupId`）→ `GetAsset`（查询至 `Active` 或 `Failed`）→ `ListAssets`，确认后清理测试数据。再用另一账号尝试 `GetAsset` / `GetAssetGroup`，应返回 `NotFound`。

**真实上游权限目前未核实。** 私有素材权限取决于渠道使用的火山账号、凭据及项目；仅在 UToken 登录成功、或收到本地空列表，均不能证明上游权限已开通。须在部署环境完成第 3 步才能确认。
