package controller

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	assetrelay "github.com/QuantumNous/new-api/relay/channel/asset"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// 火山方舟官方兼容素材库 API（1:1）：POST /?Action=<Action>&Version=2024-01-01。
// 鉴权走 ArkAssetV4Auth（AK/SK V4 签名），userId 由中间件写入上下文。
//
// 两条铁律：
//  1. 归属隔离——所有 Get/Update/Delete 先按 UserID 查本地记录，未命中或不属于该用户一律
//     返回 NotFound，即使该 ID 在上游存在也不返回，杜绝跨租户读取。
//  2. 列表本地优先——List/Get 只读本站数据库；上游仅用于 Create/Update/Delete 与 pending 刷新。

// 官方状态词表（与上游一致）；本地三态经 arkOfficialStatus 映射到此。
const (
	arkStatusActive     = "Active"
	arkStatusProcessing = "Processing"
	arkStatusFailed     = "Failed"

	arkModerationStrategyDefault = "Default"
)

// 官方 Action 名称。
const (
	arkActionCreateAssetGroup = "CreateAssetGroup"
	arkActionCreateAsset      = "CreateAsset"
	arkActionListAssetGroups  = "ListAssetGroups"
	arkActionListAssets       = "ListAssets"
	arkActionGetAsset         = "GetAsset"
	arkActionGetAssetGroup    = "GetAssetGroup"
	arkActionUpdateAsset      = "UpdateAsset"
	arkActionUpdateAssetGroup = "UpdateAssetGroup"
	arkActionDeleteAsset      = "DeleteAsset"
	arkActionDeleteAssetGroup = "DeleteAssetGroup"
)

// ---- 请求 DTO（可选标量用指针 + omitempty，保留显式零值语义）----

type arkAssetFilter struct {
	GroupIds  []string `json:"GroupIds,omitempty"`
	GroupType *string  `json:"GroupType,omitempty"`
	Statuses  []string `json:"Statuses,omitempty"`
	Name      *string  `json:"Name,omitempty"`
}

type arkListReq struct {
	Filter      *arkAssetFilter `json:"Filter,omitempty"`
	MaxResults  *int            `json:"MaxResults,omitempty"`
	SortBy      *string         `json:"SortBy,omitempty"`
	SortOrder   *string         `json:"SortOrder,omitempty"`
	NextToken   *string         `json:"NextToken,omitempty"`
	PageNumber  *int            `json:"PageNumber,omitempty"`
	PageSize    *int            `json:"PageSize,omitempty"`
	ProjectName *string         `json:"ProjectName,omitempty"`
}

type arkCreateAssetGroupReq struct {
	Name        *string `json:"Name,omitempty"`
	Description *string `json:"Description,omitempty"`
	GroupType   *string `json:"GroupType,omitempty"`
	ProjectName *string `json:"ProjectName,omitempty"`
}

type arkCreateAssetReq struct {
	GroupId     *string `json:"GroupId,omitempty"`
	URL         *string `json:"URL,omitempty"`
	AssetType   *string `json:"AssetType,omitempty"`
	Name        *string `json:"Name,omitempty"`
	ProjectName *string `json:"ProjectName,omitempty"`
}

// arkIdReq 覆盖 Get/Update/Delete 六个 Action：均以 Id 定位，Update 附带可选改名/描述字段。
type arkIdReq struct {
	Id          *string `json:"Id,omitempty"`
	Name        *string `json:"Name,omitempty"`
	Description *string `json:"Description,omitempty"`
	ProjectName *string `json:"ProjectName,omitempty"`
}

// ---- 入参校验（把上游的 400/413 语义前移到网关）----

// 各文本字段的字符数上限。名称与 ID 远小于本地 varchar(191)，URL 取通用上限。
const (
	arkMaxNameRunes        = 128
	arkMaxDescriptionRunes = 1024
	arkMaxURLRunes         = 2048
	arkMaxIDRunes          = 128
	arkMaxProjectNameRunes = 64
	arkMaxGroupTypeRunes   = 32
	arkMaxStatusRunes      = 32
	arkMaxNextTokenRunes   = 512
)

// arkCheckText 校验单行文本字段的长度与字符集；空值交给各接口自己的必填/默认逻辑。
func arkCheckText(field, value string, maxRunes int) error {
	return arkCheckTextValue(field, value, maxRunes, false)
}

// arkCheckTextBlock 同 arkCheckText，但允许换行与制表符（Description 这类多行文本）。
func arkCheckTextBlock(field, value string, maxRunes int) error {
	return arkCheckTextValue(field, value, maxRunes, true)
}

// arkCheckTextValue 把超长、控制字符、双向控制符与非法 Unicode 拦在网关。上游对这类输入
// 回 400/413，若不拦就会以 502 UpstreamError 暴露，下游会把「请求本身不合法」当成网关故障。
func arkCheckTextValue(field, value string, maxRunes int, allowLineBreaks bool) error {
	if value == "" {
		return nil
	}
	if n := utf8.RuneCountInString(value); n > maxRunes {
		return fmt.Errorf("%s must be at most %d characters", field, maxRunes)
	}
	for _, r := range value {
		switch {
		case r == utf8.RuneError:
			return fmt.Errorf("%s contains invalid Unicode", field)
		case r == '\t' || r == '\n' || r == '\r':
			if !allowLineBreaks {
				return fmt.Errorf("%s must not contain line breaks", field)
			}
		case unicode.IsControl(r):
			return fmt.Errorf("%s must not contain control characters", field)
		case r >= '\u202a' && r <= '\u202e', r >= '\u2066' && r <= '\u2069', r == '\u200e', r == '\u200f':
			return fmt.Errorf("%s must not contain bidirectional control characters", field)
		}
	}
	return nil
}

func (r *arkCreateAssetGroupReq) validate() error {
	if err := arkCheckText("Name", arkDeref(r.Name), arkMaxNameRunes); err != nil {
		return err
	}
	if err := arkCheckTextBlock("Description", arkDeref(r.Description), arkMaxDescriptionRunes); err != nil {
		return err
	}
	if err := arkCheckText("GroupType", arkDeref(r.GroupType), arkMaxGroupTypeRunes); err != nil {
		return err
	}
	return arkCheckText("ProjectName", arkDeref(r.ProjectName), arkMaxProjectNameRunes)
}

func (r *arkCreateAssetReq) validate() error {
	if err := arkCheckText("GroupId", arkDeref(r.GroupId), arkMaxIDRunes); err != nil {
		return err
	}
	if err := arkCheckText("URL", arkDeref(r.URL), arkMaxURLRunes); err != nil {
		return err
	}
	if err := arkCheckText("Name", arkDeref(r.Name), arkMaxNameRunes); err != nil {
		return err
	}
	return arkCheckText("ProjectName", arkDeref(r.ProjectName), arkMaxProjectNameRunes)
}

func (r *arkIdReq) validate() error {
	if err := arkCheckText("Id", arkDeref(r.Id), arkMaxIDRunes); err != nil {
		return err
	}
	if err := arkCheckText("Name", arkDeref(r.Name), arkMaxNameRunes); err != nil {
		return err
	}
	if err := arkCheckTextBlock("Description", arkDeref(r.Description), arkMaxDescriptionRunes); err != nil {
		return err
	}
	return arkCheckText("ProjectName", arkDeref(r.ProjectName), arkMaxProjectNameRunes)
}

// ---- 响应体（Result 内的素材/组条目，字段严格按官方）----

type arkModeration struct {
	Strategy string `json:"Strategy"`
}

type arkAssetError struct {
	Code    string `json:"Code"`
	Message string `json:"Message"`
}

type arkAssetItem struct {
	Id                string         `json:"Id"`
	Name              string         `json:"Name"`
	AssetType         string         `json:"AssetType"`
	CreateTime        string         `json:"CreateTime"`
	UpdateTime        string         `json:"UpdateTime"`
	ProjectName       string         `json:"ProjectName"`
	URL               string         `json:"URL"`
	GroupId           string         `json:"GroupId"`
	Status            string         `json:"Status"`
	Moderation        arkModeration  `json:"Moderation"`
	Error             *arkAssetError `json:"Error,omitempty"`
	LastInferenceTime string         `json:"LastInferenceTime,omitempty"`
}

type arkAssetGroupItem struct {
	Id          string `json:"Id"`
	Name        string `json:"Name"`
	Description string `json:"Description"`
	GroupType   string `json:"GroupType"`
	ProjectName string `json:"ProjectName"`
	CreateTime  string `json:"CreateTime"`
	UpdateTime  string `json:"UpdateTime"`
}

// ---- 信封与工具 ----

func arkOK(c *gin.Context, action, region string, result any) {
	c.JSON(http.StatusOK, assetrelay.OfficialSuccessEnvelope(action, region, result))
}

// arkErr 以官方错误信封响应；CodeN 用 HTTP 状态码填充（本站无官方完整 CodeN 映射，
// 下游 SDK 依据 Code 字符串判定错误类型）。
func arkErr(c *gin.Context, action, region string, httpStatus int, code, msg string) {
	if _, desktop := c.Get(desktopArkChannelKey); desktop && httpStatus >= http.StatusInternalServerError {
		// Provider and database errors may include internal URLs or credentials.
		msg = http.StatusText(httpStatus)
	}
	c.JSON(httpStatus, assetrelay.OfficialErrorEnvelope(action, region, httpStatus, code, msg))
}

// arkUpstreamErr 把上游失败翻译成对外错误：瞬时故障（限流/5xx/网络抖动）回 503 且不透传
// 上游原文，让下游按可重试处理，而不是把一次抖动当成素材报废；上游明确以 4xx 拒绝请求本身
// （参数/内容不合规、请求体超长）时把语义前移成同状态码的 4xx + 上游原文；其余保持 502。
func arkUpstreamErr(c *gin.Context, action, region string, err error) {
	if assetrelay.IsTransientUpstreamFailure(err) {
		arkErr(c, action, region, http.StatusServiceUnavailable, "ServiceUnavailable",
			"upstream asset service is temporarily unavailable, please retry later")
		return
	}
	var upErr *assetrelay.UpstreamError
	if errors.As(err, &upErr) {
		if status := upErr.ClientRejectionStatus(); status != 0 {
			code := strings.TrimSpace(upErr.Code)
			if code == "" {
				code = "InvalidParameter"
			}
			arkErr(c, action, region, status, code, upErr.UserMessage())
			return
		}
	}
	arkErr(c, action, region, http.StatusBadGateway, "UpstreamError", err.Error())
}

func arkDeref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// officialQuery 校验并转换官方列表参数；allowGroupIDSort 仅 ListAssets 开启。
func (r *arkListReq) officialQuery(allowGroupIDSort bool, deepPageLimit int) (model.AssetListQuery, error) {
	if r.Filter == nil {
		return model.AssetListQuery{}, errors.New("Filter is required")
	}
	groupType := strings.TrimSpace(arkDeref(r.Filter.GroupType))
	if groupType == "" {
		return model.AssetListQuery{}, errors.New("Filter.GroupType is required")
	}
	if groupType != model.AssetGroupTypeDefault && groupType != model.AssetGroupTypeLivenessFace {
		return model.AssetListQuery{}, errors.New("Filter.GroupType must be AIGC or LivenessFace")
	}
	if err := arkCheckText("Filter.Name", arkDeref(r.Filter.Name), arkMaxNameRunes); err != nil {
		return model.AssetListQuery{}, err
	}
	for _, groupID := range r.Filter.GroupIds {
		if err := arkCheckText("Filter.GroupIds", groupID, arkMaxIDRunes); err != nil {
			return model.AssetListQuery{}, err
		}
	}
	for _, status := range r.Filter.Statuses {
		if err := arkCheckText("Filter.Statuses", status, arkMaxStatusRunes); err != nil {
			return model.AssetListQuery{}, err
		}
	}

	sortBy := strings.TrimSpace(arkDeref(r.SortBy))
	if sortBy == "" {
		sortBy = "CreateTime"
	}
	if sortBy != "CreateTime" && (!allowGroupIDSort || sortBy != "GroupId") {
		return model.AssetListQuery{}, errors.New("unsupported SortBy")
	}
	sortOrder := strings.TrimSpace(arkDeref(r.SortOrder))
	if sortOrder == "" {
		sortOrder = "Desc"
	}
	if sortOrder != "Desc" && sortOrder != "Asc" {
		return model.AssetListQuery{}, errors.New("SortOrder must be Desc or Asc")
	}
	projectName := strings.TrimSpace(arkDeref(r.ProjectName))
	if projectName == "" {
		projectName = model.AssetProjectNameDefault
	}
	if err := arkCheckText("ProjectName", projectName, arkMaxProjectNameRunes); err != nil {
		return model.AssetListQuery{}, err
	}
	if err := arkCheckText("NextToken", arkDeref(r.NextToken), arkMaxNextTokenRunes); err != nil {
		return model.AssetListQuery{}, err
	}
	query := model.AssetListQuery{
		GroupIDs:    r.Filter.GroupIds,
		Statuses:    arkLocalStatuses(r.Filter.Statuses),
		NameFuzzy:   arkDeref(r.Filter.Name),
		GroupType:   groupType,
		ProjectName: projectName,
		SortBy:      sortBy,
		SortOrder:   sortOrder,
		NextToken:   arkDeref(r.NextToken),
	}

	pageMode := r.PageNumber != nil || r.PageSize != nil
	cursorMode := r.MaxResults != nil || r.NextToken != nil
	if pageMode && cursorMode {
		return model.AssetListQuery{}, errors.New("page pagination and cursor pagination are mutually exclusive")
	}
	if pageMode {
		if r.PageNumber == nil || r.PageSize == nil {
			return model.AssetListQuery{}, errors.New("PageNumber and PageSize must be provided together")
		}
		if *r.PageNumber < 1 {
			return model.AssetListQuery{}, errors.New("PageNumber must be at least 1")
		}
		if *r.PageSize < 1 || *r.PageSize > 100 {
			return model.AssetListQuery{}, errors.New("PageSize must be between 1 and 100")
		}
		if *r.PageNumber > deepPageLimit/(*r.PageSize) {
			return model.AssetListQuery{}, errors.New("page pagination exceeds the deep paging limit")
		}
		query.PageNumber = *r.PageNumber
		query.PageSize = *r.PageSize
		return query, nil
	}
	if r.MaxResults != nil {
		if *r.MaxResults < 1 || *r.MaxResults > 100 {
			return model.AssetListQuery{}, errors.New("MaxResults must be between 1 and 100")
		}
		query.MaxResults = *r.MaxResults
	}
	return query, nil
}

// arkOfficialStatus 本地三态 → 官方词表（active→Active、pending→Processing、failed→Failed）。
func arkOfficialStatus(status string) string {
	switch status {
	case model.AssetStatusActive:
		return arkStatusActive
	case model.AssetStatusFailed:
		return arkStatusFailed
	default:
		return arkStatusProcessing
	}
}

// arkLocalStatuses 官方词表 → 本地态，供 ListAssets 的 Statuses 过滤入参转换。
func arkLocalStatuses(official []string) []string {
	if len(official) == 0 {
		return nil
	}
	local := make([]string, 0, len(official))
	for _, s := range official {
		switch strings.ToLower(strings.TrimSpace(s)) {
		case "active":
			local = append(local, model.AssetStatusActive)
		case "failed":
			local = append(local, model.AssetStatusFailed)
		case "processing", "pending":
			local = append(local, model.AssetStatusPending)
		}
	}
	return local
}

// arkAssetURL 素材可访问地址：优先上游返回（可能已转存 TOS）的 PreviewURL，缺失时回落用户注册 URL。
func arkAssetURL(a *model.Asset) string {
	if a.PreviewURL != "" {
		return a.PreviewURL
	}
	return a.SourceURL
}

func newArkAssetItem(a *model.Asset) arkAssetItem {
	item := arkAssetItem{
		Id:          a.AssetID,
		Name:        a.Name,
		AssetType:   a.AssetType,
		CreateTime:  relayAssetTime(a.CreatedAt),
		UpdateTime:  relayAssetTime(a.UpdatedAt),
		ProjectName: a.ProjectName,
		URL:         arkAssetURL(a),
		GroupId:     a.GroupID,
		Status:      arkOfficialStatus(a.Status),
		Moderation:  arkModeration{Strategy: arkModerationStrategyDefault},
	}
	if a.Status == model.AssetStatusFailed {
		code := a.ErrorCode
		if code == "" {
			code = "AssetProcessingFailed"
		}
		item.Error = &arkAssetError{Code: code, Message: a.ErrorMsg}
	}
	if a.LastInferenceAt > 0 {
		item.LastInferenceTime = relayAssetTime(a.LastInferenceAt)
	}
	return item
}

func newArkAssetGroupItem(g *model.AssetGroup) arkAssetGroupItem {
	return arkAssetGroupItem{
		Id:          g.GroupID,
		Name:        g.Name,
		Description: g.Description,
		GroupType:   g.GroupType,
		ProjectName: g.ProjectName,
		CreateTime:  relayAssetTime(g.CreatedAt),
		UpdateTime:  relayAssetTime(g.UpdatedAt),
	}
}

// arkDeriveAssetName 未显式传 Name 时，从 URL 末段推导素材名（与快速接口一致），仍为空则用时间戳兜底。
func arkDeriveAssetName(rawURL string) string {
	name := ""
	if i := strings.LastIndex(rawURL, "/"); i+1 < len(rawURL) {
		name = rawURL[i+1:]
	}
	if q := strings.IndexByte(name, '?'); q >= 0 {
		name = name[:q]
	}
	if name == "" {
		name = fmt.Sprintf("asset-%d", time.Now().Unix())
	}
	return name
}

// ---- 上游渠道解析 ----

// assetManagementForChannel 由渠道构造协议适配器并断言 AssetManagement 能力。
// 不支持完整官方管理的协议返回明确错误。
func assetManagementForChannel(channel *model.Channel) (assetrelay.AssetManagement, error) {
	proto, err := assetrelay.NewProtocol(buildAssetChannelConfig(channel))
	if err != nil {
		return nil, err
	}
	mgmt, ok := proto.(assetrelay.AssetManagement)
	if !ok {
		return nil, fmt.Errorf("channel %q protocol does not support the official asset management API", channel.Name)
	}
	return mgmt, nil
}

// assetProtocolForChannel 由渠道构造协议适配器，仅要求 Protocol（Upload/Query），
// 不断言 AssetManagement。用于 relay 协议渠道的降级路径。
func assetProtocolForChannel(channel *model.Channel) (assetrelay.Protocol, error) {
	return assetrelay.NewProtocol(buildAssetChannelConfig(channel))
}

// assetManagementByChannelID 按已记录的 ChannelID 取渠道并断言管理能力，
// 保证 CreateAsset/Update/Delete 与建组时命中同一上游账号。
func assetManagementByChannelID(channelID int) (*model.Channel, assetrelay.AssetManagement, error) {
	channel, err := model.GetChannelById(channelID, true)
	if err != nil {
		return nil, nil, err
	}
	if channel.Status != common.ChannelStatusEnabled {
		return nil, nil, fmt.Errorf("channel %d is not enabled", channelID)
	}
	mgmt, err := assetManagementForChannel(channel)
	if err != nil {
		return nil, nil, err
	}
	return channel, mgmt, nil
}

// bestEffortDeleteUpstreamAsset 删除联动上游：best-effort 调上游 DeleteAsset，
// 渠道不支持/上游故障仅记日志，不阻断本地删除（避免上游故障导致用户无法清理）。
func bestEffortDeleteUpstreamAsset(a *model.Asset) {
	channel, err := model.GetChannelById(a.ChannelID, true)
	if err != nil {
		common.SysLog(fmt.Sprintf("[ArkAsset] skip upstream delete (asset=%d, channel=%d): %v", a.ID, a.ChannelID, err))
		return
	}
	if channel.Status != common.ChannelStatusEnabled {
		common.SysLog(fmt.Sprintf("[ArkAsset] skip upstream delete on disabled channel (asset=%d, channel=%d)", a.ID, a.ChannelID))
		return
	}
	proto, err := assetrelay.NewProtocol(buildAssetChannelConfig(channel))
	if err != nil {
		common.SysLog(fmt.Sprintf("[ArkAsset] skip upstream delete (asset=%d, channel=%d): %v", a.ID, a.ChannelID, err))
		return
	}
	deleter, ok := proto.(assetrelay.AssetDeleter)
	if !ok {
		common.SysLog(fmt.Sprintf("[ArkAsset] protocol has no upstream delete (asset=%d, channel=%d)", a.ID, a.ChannelID))
		return
	}
	if derr := deleter.DeleteAsset(a.AssetID, a.ProjectName); derr != nil {
		common.SysError(fmt.Sprintf("[ArkAsset] upstream DeleteAsset failed (asset=%d, upstream_id=%s): %v", a.ID, a.AssetID, derr))
	}
}

// ---- 分发器 ----

// arkAssetQueryActions 查询类 Action（客户端高频轮询），审计日志受
// LogQueryApiCallEnabled 开关门控；写类 Action 始终记录。
var arkAssetQueryActions = map[string]bool{
	arkActionListAssetGroups: true,
	arkActionListAssets:      true,
	arkActionGetAsset:        true,
	arkActionGetAssetGroup:   true,
}

// DesktopArkAssetRequest prepares the authenticated desktop request for the shared Ark handler.
// The creation channel is a server setting, never a value supplied by the client.
func DesktopArkAssetRequest() gin.HandlerFunc {
	channelID := common.GetEnvOrDefault("DESKTOP_ARK_ASSET_CHANNEL_ID", 0)
	const maxBodyBytes = 1 << 20 // JSON metadata only; media is passed by URL.
	return func(c *gin.Context) {
		action := c.Query("Action")
		if c.Query("Version") != "2024-01-01" {
			arkErr(c, action, common.ArkAssetSignRegion, http.StatusBadRequest, "InvalidParameter", "Version must be 2024-01-01")
			c.Abort()
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes))
		if err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				arkErr(c, action, common.ArkAssetSignRegion, http.StatusRequestEntityTooLarge, "InvalidRequest", "request body exceeds 1 MiB")
			} else {
				arkErr(c, action, common.ArkAssetSignRegion, http.StatusBadRequest, "InvalidRequest", "failed to read request body")
			}
			c.Abort()
			return
		}
		c.Set(middleware.ArkRawBodyKey, body)
		c.Set(desktopArkChannelKey, channelID)
		c.Next()
	}
}

const desktopArkChannelKey = "desktop_ark_asset_channel_id"

// resolveArkCreationChannel applies the channel policy of the authenticated entry point.
// Creating in an existing owned group instead uses that group's original channel.
func resolveArkCreationChannel(c *gin.Context) (*model.Channel, error) {
	if _, desktop := c.Get(desktopArkChannelKey); !desktop {
		return service.ResolveTokenBoundChannel(c.GetInt("token_channel_id"))
	}
	channel, err := service.ResolveTokenBoundChannel(c.GetInt(desktopArkChannelKey))
	if err != nil || channel.GetOtherSettings().AssetUploadProtocol != dto.AssetUploadProtocolArkOfficial {
		return nil, errors.New("desktop Ark asset creation channel is not configured or unavailable; contact the administrator")
	}
	if _, err := assetManagementForChannel(channel); err != nil {
		return nil, errors.New("desktop Ark asset creation channel has invalid settings; contact the administrator")
	}
	return channel, nil
}

// RelayArkAssetAction 官方兼容素材库 API 的统一入口：按 ?Action= 分发到 10 个处理函数。
func RelayArkAssetAction(c *gin.Context) {
	action := c.Query("Action")
	startTime := time.Now()
	// 协议快照：本入口不经 Relay()，需单独旁路捕获请求/响应，与审计行同 request_id
	// 关联，否则使用日志的协议详情恒为空。
	requestId := c.GetString(common.RequestIdKey)
	bw := newRelayBodyWriter(c)
	defer func() { saveApiCallBodySnapshot(c, requestId, arkAssetQueryActions[action], bw) }()
	// 统一审计：无论成功/失败（含 Key 类型不符、无效 Action）都落一条
	// type=API 调用日志，展示于「使用日志-通用日志」。
	defer func() {
		model.RecordApiCallLog(c, c.GetInt("id"), model.RecordApiCallLogParams{
			ModelName:      action,
			Content:        fmt.Sprintf("素材库接口 %s 调用，状态码 %d", action, c.Writer.Status()),
			TokenName:      c.GetString("token_name"),
			TokenId:        c.GetInt("token_id"),
			ChannelId:      c.GetInt("token_channel_id"),
			UseTimeSeconds: int(time.Since(startTime).Seconds()),
			IsQuery:        arkAssetQueryActions[action],
			Other: map[string]interface{}{
				"api":         "ark_asset",
				"action":      action,
				"http_status": c.Writer.Status(),
			},
		})
	}()
	region := c.GetString(middleware.ArkRegionKey)
	if region == "" {
		region = common.ArkAssetSignRegion
	}
	if keyErr := videoAssetKeyError(c); keyErr != "" {
		arkErr(c, action, region, http.StatusForbidden, "AccessDenied", keyErr)
		return
	}
	userId := c.GetInt("id")
	raw, _ := c.Get(middleware.ArkRawBodyKey)
	body, _ := raw.([]byte)

	switch action {
	case arkActionCreateAssetGroup:
		arkCreateAssetGroup(c, action, region, userId, body)
	case arkActionCreateAsset:
		arkCreateAsset(c, action, region, userId, body)
	case arkActionListAssetGroups:
		arkListAssetGroups(c, action, region, userId, body)
	case arkActionListAssets:
		arkListAssets(c, action, region, userId, body)
	case arkActionGetAsset:
		arkGetAsset(c, action, region, userId, body)
	case arkActionGetAssetGroup:
		arkGetAssetGroup(c, action, region, userId, body)
	case arkActionUpdateAsset:
		arkUpdateAsset(c, action, region, userId, body)
	case arkActionUpdateAssetGroup:
		arkUpdateAssetGroup(c, action, region, userId, body)
	case arkActionDeleteAsset:
		arkDeleteAsset(c, action, region, userId, body)
	case arkActionDeleteAssetGroup:
		arkDeleteAssetGroup(c, action, region, userId, body)
	default:
		arkErr(c, action, region, http.StatusBadRequest, "InvalidAction", fmt.Sprintf("the action %q is not supported", action))
	}
}

// arkCursorErr 把游标/查询错误映射为官方错误响应，返回是否已处理。
func arkCursorErr(c *gin.Context, action, region string, err error) bool {
	if errors.Is(err, model.ErrInvalidCursor) {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", "invalid NextToken")
		return true
	}
	return false
}

// ---- 10 个处理函数 ----

func arkCreateAssetGroup(c *gin.Context, action, region string, userId int, body []byte) {
	var req arkCreateAssetGroupReq
	if err := common.Unmarshal(body, &req); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidRequest", "invalid request body: "+err.Error())
		return
	}
	if err := req.validate(); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", err.Error())
		return
	}
	name := strings.TrimSpace(arkDeref(req.Name))
	if name == "" {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", "Name is required")
		return
	}
	groupType := strings.TrimSpace(arkDeref(req.GroupType))
	if groupType == "" {
		groupType = model.AssetGroupTypeDefault
	}
	projectName := strings.TrimSpace(arkDeref(req.ProjectName))
	if projectName == "" {
		projectName = model.AssetProjectNameDefault
	}
	description := arkDeref(req.Description)

	channel, err := resolveArkCreationChannel(c)
	if err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "ChannelBindingRequired", err.Error())
		return
	}

	// 尝试上游建组；relay 协议不支持 AssetManagement 时降级为本地记录。
	var groupID string
	mgmt, mgmtErr := assetManagementForChannel(channel)
	if mgmtErr == nil {
		groupID, err = mgmt.CreateAssetGroup(name, description, groupType, projectName)
		if err != nil {
			common.SysError(fmt.Sprintf("[ArkAsset] CreateAssetGroup upstream failed (user=%d, channel=%d): %v", userId, channel.Id, err))
			arkUpstreamErr(c, action, region, err)
			return
		}
	} else {
		// relay 协议（天翼云 ctaigw 等）无上游组管理，生成本地 GroupID 供后续 CreateAsset 引用。
		groupID = "group-" + common.GetUUID()[:16]
		common.SysLog(fmt.Sprintf("[ArkAsset] CreateAssetGroup local-only (user=%d, channel=%d, group=%s): %v", userId, channel.Id, groupID, mgmtErr))
	}
	group := &model.AssetGroup{
		UserID:      userId,
		ChannelID:   channel.Id,
		GroupID:     groupID,
		Name:        name,
		Description: description,
		GroupType:   groupType,
		ProjectName: projectName,
	}
	if err := group.Insert(); err != nil {
		common.SysError(fmt.Sprintf("[ArkAsset] CreateAssetGroup persist failed (user=%d, group=%s): %v", userId, groupID, err))
		arkErr(c, action, region, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	arkOK(c, action, region, gin.H{"Id": groupID})
}

func arkCreateAsset(c *gin.Context, action, region string, userId int, body []byte) {
	var req arkCreateAssetReq
	if err := common.Unmarshal(body, &req); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidRequest", "invalid request body: "+err.Error())
		return
	}
	if err := req.validate(); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", err.Error())
		return
	}
	groupID := strings.TrimSpace(arkDeref(req.GroupId))
	assetURL := strings.TrimSpace(arkDeref(req.URL))
	if !strings.HasPrefix(assetURL, "http://") && !strings.HasPrefix(assetURL, "https://") {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", "URL must be a public http(s) URL")
		return
	}
	assetType := strings.TrimSpace(arkDeref(req.AssetType))
	if !model.IsValidAssetType(assetType) {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", "AssetType must be one of Image/Video/Audio")
		return
	}
	name := strings.TrimSpace(arkDeref(req.Name))
	if name == "" {
		name = arkDeriveAssetName(assetURL)
		// 推导名只用于展示：截断到字段上限，避免长文件名把上游打成 400/413 再以 502 暴露。
		if runes := []rune(name); len(runes) > arkMaxNameRunes {
			name = string(runes[:arkMaxNameRunes])
		}
	}
	projectName := strings.TrimSpace(arkDeref(req.ProjectName))

	// GroupId 非空时锁定到建组时的渠道；否则按入口的创建渠道策略解析。
	var channel *model.Channel
	var res *assetrelay.UploadResult

	if groupID != "" {
		// 路径 A：归属校验——组必须属于该用户。
		group, err := model.GetAssetGroupByUserAndGroupID(userId, groupID)
		if err != nil {
			arkErr(c, action, region, http.StatusNotFound, "NotFound", "asset group not found")
			return
		}
		if projectName == "" {
			projectName = group.ProjectName
		}
		var ch *model.Channel
		ch, mgmt, mgmtErr := assetManagementByChannelID(group.ChannelID)
		if mgmtErr == nil {
			// 渠道支持完整官方管理 API：走 CreateAssetInGroup。
			res, err = mgmt.CreateAssetInGroup(groupID, assetURL, assetType, name, projectName)
			if err != nil {
				common.SysError(fmt.Sprintf("[ArkAsset] CreateAsset upstream failed (user=%d, channel=%d, group=%s): %v", userId, group.ChannelID, groupID, err))
				arkUpstreamErr(c, action, region, err)
				return
			}
		} else {
			// relay 协议降级：用 Protocol.Upload 直接上传，GroupId 仅作为本地组织单元。
			ch, err = model.GetChannelById(group.ChannelID, true)
			if err != nil {
				arkErr(c, action, region, http.StatusInternalServerError, "NoAvailableChannel", err.Error())
				return
			}
			proto, perr := assetProtocolForChannel(ch)
			if perr != nil {
				arkErr(c, action, region, http.StatusBadRequest, "ChannelUnavailable", perr.Error())
				return
			}
			res, err = proto.Upload(assetrelay.UploadRequest{URL: assetURL, AssetType: assetType, Name: name})
			if err != nil {
				common.SysError(fmt.Sprintf("[ArkAsset] CreateAsset upload failed (user=%d, channel=%d): %v", userId, ch.Id, err))
				arkUpstreamErr(c, action, region, err)
				return
			}
		}
		channel = ch
	} else {
		// 路径 B：GroupId 为空——仅桌面入口允许。对外 V4 入口强制必填：缺 GroupId 时上游会
		// 按渠道兜底组（管理员共享组）落素材，本地登记与否都改变不了「素材归属不由调用方
		// 决定」这一事实，且历史上因此产生过查不到、删不掉的幽灵组。对外契约要求显式归属，
		// 故直接 400，与「组不存在返回 404」同属入口校验。
		if _, desktop := c.Get(desktopArkChannelKey); !desktop {
			arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", "GroupId is required")
			return
		}
		var err error
		channel, err = resolveArkCreationChannel(c)
		if err != nil {
			arkErr(c, action, region, http.StatusBadRequest, "ChannelBindingRequired", err.Error())
			return
		}
		if projectName == "" {
			projectName = model.AssetProjectNameDefault
		}
		proto, perr := assetProtocolForChannel(channel)
		if perr != nil {
			arkErr(c, action, region, http.StatusBadRequest, "ChannelUnavailable", perr.Error())
			return
		}
		res, err = proto.Upload(assetrelay.UploadRequest{URL: assetURL, AssetType: assetType, Name: name})
		if err != nil {
			common.SysError(fmt.Sprintf("[ArkAsset] CreateAsset upload failed (user=%d, channel=%d): %v", userId, channel.Id, err))
			arkUpstreamErr(c, action, region, err)
			return
		}
		// 未指定组时用上游返回的 GroupId（可能为空）。
		if res.GroupID != "" {
			groupID = res.GroupID
		}
		// 桌面入口必须把上游实际使用的组登记到本地，否则素材引用的组在 ListAssetGroups /
		// GetAssetGroup 里查不到、DeleteAssetGroup 也无法级联清理（幽灵组）。既登记本次
		// 自动新建的组，也登记渠道预置的共享组——后者被多个用户共用，登记后由
		// isChannelPresetAssetGroup 在 Update/Delete 时拦下上游组改动，杜绝跨租户影响。
		if groupID != "" {
			if _, err := model.GetAssetGroupByUserAndGroupID(userId, groupID); errors.Is(err, gorm.ErrRecordNotFound) {
				groupName := res.CreatedGroupName
				if groupName == "" {
					groupName = groupID
				}
				groupProject := res.ProjectName
				if groupProject == "" {
					groupProject = projectName
				}
				group := &model.AssetGroup{
					UserID:      userId,
					ChannelID:   channel.Id,
					GroupID:     groupID,
					Name:        groupName,
					GroupType:   model.AssetGroupTypeDefault,
					ProjectName: groupProject,
				}
				// 登记失败不阻断素材落库：素材已在上游创建成功，丢弃会让用户既拿不到
				// 素材也拿不到组；缺口由存量回填脚本补齐。
				if err := group.Insert(); err != nil {
					common.SysError(fmt.Sprintf("[ArkAsset] register asset group failed (user=%d, channel=%d, group=%s): %v", userId, channel.Id, groupID, err))
				}
			}
		}
	}

	a := &model.Asset{
		UserID:      userId,
		ChannelID:   channel.Id,
		AssetID:     res.AssetID,
		GroupID:     groupID,
		Name:        name,
		AssetType:   assetType,
		Status:      model.AssetStatusPending,
		SourceURL:   assetURL,
		ProjectName: projectName,
	}
	if err := a.Insert(); err != nil {
		common.SysError(fmt.Sprintf("[ArkAsset] CreateAsset persist failed (user=%d, upstream_id=%s): %v", userId, res.AssetID, err))
		arkErr(c, action, region, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	arkOK(c, action, region, gin.H{"Id": res.AssetID})
}

func arkListAssetGroups(c *gin.Context, action, region string, userId int, body []byte) {
	var req arkListReq
	if len(body) > 0 {
		if err := common.Unmarshal(body, &req); err != nil {
			arkErr(c, action, region, http.StatusBadRequest, "InvalidRequest", "invalid request body: "+err.Error())
			return
		}
	}
	query, err := req.officialQuery(false, 10000)
	if err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", err.Error())
		return
	}
	groups, meta, err := model.GetUserAssetGroups(userId, query)
	if err != nil {
		if arkCursorErr(c, action, region, err) {
			return
		}
		arkErr(c, action, region, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	items := make([]arkAssetGroupItem, 0, len(groups))
	for _, g := range groups {
		items = append(items, newArkAssetGroupItem(g))
	}
	result := gin.H{"Items": items}
	if meta.NextToken != "" {
		result["NextToken"] = meta.NextToken
	}
	if meta.PageNumber > 0 {
		result["PageNumber"] = meta.PageNumber
		result["PageSize"] = meta.PageSize
		result["TotalCount"] = meta.TotalCount
	}
	arkOK(c, action, region, result)
}

func arkListAssets(c *gin.Context, action, region string, userId int, body []byte) {
	var req arkListReq
	if len(body) > 0 {
		if err := common.Unmarshal(body, &req); err != nil {
			arkErr(c, action, region, http.StatusBadRequest, "InvalidRequest", "invalid request body: "+err.Error())
			return
		}
	}
	query, err := req.officialQuery(true, 20000)
	if err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", err.Error())
		return
	}
	assets, meta, err := model.GetUserAssetsFiltered(userId, query)
	if err != nil {
		if arkCursorErr(c, action, region, err) {
			return
		}
		arkErr(c, action, region, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	// 本地优先：只对结果里的 pending 项（10s 防抖）与 failed 项（10 分钟低频复查）向上游刷新，
	// 见 refreshAssetStatuses。
	refreshAssetStatuses(assets)
	// 预览转存涉及跨境下载，走后台不阻塞列表响应。
	backgroundRefreshAssets(assets)
	items := make([]arkAssetItem, 0, len(assets))
	for _, a := range assets {
		items = append(items, newArkAssetItem(a))
	}
	result := gin.H{"Items": items}
	if meta.NextToken != "" {
		result["NextToken"] = meta.NextToken
	}
	if meta.PageNumber > 0 {
		result["PageNumber"] = meta.PageNumber
		result["PageSize"] = meta.PageSize
		result["TotalCount"] = meta.TotalCount
	}
	arkOK(c, action, region, result)
}

func arkGetAsset(c *gin.Context, action, region string, userId int, body []byte) {
	var req arkIdReq
	if err := common.Unmarshal(body, &req); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidRequest", "invalid request body: "+err.Error())
		return
	}
	if err := req.validate(); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", err.Error())
		return
	}
	id := strings.TrimSpace(arkDeref(req.Id))
	if id == "" {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", "Id is required")
		return
	}
	assets, err := model.GetUserAssetsByAssetIDs(userId, []string{id})
	if err != nil {
		arkErr(c, action, region, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if len(assets) == 0 {
		arkErr(c, action, region, http.StatusNotFound, "NotFound", "asset not found")
		return
	}
	a := assets[0]
	refreshAssetStatuses([]*model.Asset{a})
	backgroundRefreshAssets([]*model.Asset{a})
	arkOK(c, action, region, newArkAssetItem(a))
}

func arkGetAssetGroup(c *gin.Context, action, region string, userId int, body []byte) {
	var req arkIdReq
	if err := common.Unmarshal(body, &req); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidRequest", "invalid request body: "+err.Error())
		return
	}
	if err := req.validate(); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", err.Error())
		return
	}
	id := strings.TrimSpace(arkDeref(req.Id))
	if id == "" {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", "Id is required")
		return
	}
	group, err := model.GetAssetGroupByUserAndGroupID(userId, id)
	if err != nil {
		arkErr(c, action, region, http.StatusNotFound, "NotFound", "asset group not found")
		return
	}
	arkOK(c, action, region, newArkAssetGroupItem(group))
}

func arkUpdateAsset(c *gin.Context, action, region string, userId int, body []byte) {
	var req arkIdReq
	if err := common.Unmarshal(body, &req); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidRequest", "invalid request body: "+err.Error())
		return
	}
	if err := req.validate(); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", err.Error())
		return
	}
	id := strings.TrimSpace(arkDeref(req.Id))
	if id == "" {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", "Id is required")
		return
	}
	assets, err := model.GetUserAssetsByAssetIDs(userId, []string{id})
	if err != nil {
		arkErr(c, action, region, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if len(assets) == 0 {
		arkErr(c, action, region, http.StatusNotFound, "NotFound", "asset not found")
		return
	}
	a := assets[0]
	name := strings.TrimSpace(arkDeref(req.Name))
	projectName := strings.TrimSpace(arkDeref(req.ProjectName))
	if projectName == "" {
		projectName = a.ProjectName
	}
	_, mgmt, mgmtErr := assetManagementByChannelID(a.ChannelID)
	if mgmtErr == nil {
		if err := mgmt.UpdateAsset(id, name, projectName); err != nil {
			common.SysError(fmt.Sprintf("[ArkAsset] UpdateAsset upstream failed (user=%d, upstream_id=%s): %v", userId, id, err))
			arkUpstreamErr(c, action, region, err)
			return
		}
	} else {
		// relay 协议无上游 UpdateAsset，仅更新本地记录。
		common.SysLog(fmt.Sprintf("[ArkAsset] UpdateAsset local-only (user=%d, asset=%s): %v", userId, id, mgmtErr))
	}
	if err := model.UpdateAssetName(a.ID, userId, name); err != nil {
		common.SysError(fmt.Sprintf("[ArkAsset] UpdateAsset persist failed (asset=%d): %v", a.ID, err))
	}
	arkOK(c, action, region, gin.H{"Id": id})
}

// isChannelPresetAssetGroup 判断组是否为渠道预置的共享组（渠道 asset_group_id）。
// 共享组被该渠道下的所有用户共用：本地登记只为让素材有归属可查，任何用户都不得
// 改名或删除上游组本身，否则会连带影响其他用户。
func isChannelPresetAssetGroup(channel *model.Channel, groupID string) bool {
	if channel == nil || groupID == "" {
		return false
	}
	return strings.TrimSpace(channel.GetOtherSettings().AssetGroupID) == groupID
}

func arkUpdateAssetGroup(c *gin.Context, action, region string, userId int, body []byte) {
	var req arkIdReq
	if err := common.Unmarshal(body, &req); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidRequest", "invalid request body: "+err.Error())
		return
	}
	if err := req.validate(); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", err.Error())
		return
	}
	id := strings.TrimSpace(arkDeref(req.Id))
	if id == "" {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", "Id is required")
		return
	}
	group, err := model.GetAssetGroupByUserAndGroupID(userId, id)
	if err != nil {
		arkErr(c, action, region, http.StatusNotFound, "NotFound", "asset group not found")
		return
	}
	name := strings.TrimSpace(arkDeref(req.Name))
	description := arkDeref(req.Description)
	projectName := strings.TrimSpace(arkDeref(req.ProjectName))
	if projectName == "" {
		projectName = group.ProjectName
	}
	groupChannel, mgmt, mgmtErr := assetManagementByChannelID(group.ChannelID)
	if mgmtErr == nil && !isChannelPresetAssetGroup(groupChannel, id) {
		if err := mgmt.UpdateAssetGroup(id, name, description, projectName); err != nil {
			common.SysError(fmt.Sprintf("[ArkAsset] UpdateAssetGroup upstream failed (user=%d, group=%s): %v", userId, id, err))
			arkUpstreamErr(c, action, region, err)
			return
		}
	} else {
		// relay 协议无上游组管理，或该组是渠道预置的共享组（改名会影响其他用户），仅更新本地记录。
		common.SysLog(fmt.Sprintf("[ArkAsset] UpdateAssetGroup local-only (user=%d, group=%s, shared=%t): %v", userId, id, isChannelPresetAssetGroup(groupChannel, id), mgmtErr))
	}
	// 本地更新：未提供的字段保留原值（空 Name 不改名，空 Description 不清空）。
	newName := group.Name
	if name != "" {
		newName = name
	}
	newDescription := group.Description
	if description != "" {
		newDescription = description
	}
	if err := model.UpdateAssetGroupFields(userId, id, newName, newDescription); err != nil {
		common.SysError(fmt.Sprintf("[ArkAsset] UpdateAssetGroup persist failed (user=%d, group=%s): %v", userId, id, err))
	}
	arkOK(c, action, region, gin.H{"Id": id})
}

func arkDeleteAsset(c *gin.Context, action, region string, userId int, body []byte) {
	var req arkIdReq
	if err := common.Unmarshal(body, &req); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidRequest", "invalid request body: "+err.Error())
		return
	}
	if err := req.validate(); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", err.Error())
		return
	}
	id := strings.TrimSpace(arkDeref(req.Id))
	if id == "" {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", "Id is required")
		return
	}
	assets, err := model.GetUserAssetsByAssetIDs(userId, []string{id})
	if err != nil {
		arkErr(c, action, region, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if len(assets) == 0 {
		arkErr(c, action, region, http.StatusNotFound, "NotFound", "asset not found")
		return
	}
	// 删除联动上游：对每个匹配副本 best-effort 删除，再删本地记录。
	for _, a := range assets {
		bestEffortDeleteUpstreamAsset(a)
	}
	deleted, err := model.DeleteAssetsByUserAndAssetID(userId, id)
	if err != nil {
		arkErr(c, action, region, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if deleted == 0 {
		arkErr(c, action, region, http.StatusNotFound, "NotFound", "asset not found")
		return
	}
	arkOK(c, action, region, gin.H{})
}

func arkDeleteAssetGroup(c *gin.Context, action, region string, userId int, body []byte) {
	var req arkIdReq
	if err := common.Unmarshal(body, &req); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidRequest", "invalid request body: "+err.Error())
		return
	}
	if err := req.validate(); err != nil {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", err.Error())
		return
	}
	id := strings.TrimSpace(arkDeref(req.Id))
	if id == "" {
		arkErr(c, action, region, http.StatusBadRequest, "InvalidParameter", "Id is required")
		return
	}
	group, err := model.GetAssetGroupByUserAndGroupID(userId, id)
	if err != nil {
		arkErr(c, action, region, http.StatusNotFound, "NotFound", "asset group not found")
		return
	}
	// 组内素材 best-effort 上游删除 → 组 best-effort 上游删除 → 删本地素材 → 删本地组。
	if assets, aerr := model.GetUserAssetsByGroupID(userId, id); aerr == nil {
		for _, a := range assets {
			bestEffortDeleteUpstreamAsset(a)
		}
	} else {
		common.SysError(fmt.Sprintf("[ArkAsset] DeleteAssetGroup list assets failed (user=%d, group=%s): %v", userId, id, aerr))
	}
	groupChannel, mgmt, merr := assetManagementByChannelID(group.ChannelID)
	if merr == nil && !isChannelPresetAssetGroup(groupChannel, id) {
		if derr := mgmt.DeleteAssetGroup(id, group.ProjectName); derr != nil {
			common.SysError(fmt.Sprintf("[ArkAsset] upstream DeleteAssetGroup failed (group=%s): %v", id, derr))
		}
	} else {
		// relay 协议无上游组管理，或该组是渠道预置的共享组（删掉会让其他用户的素材失去归属），
		// 只清理本地登记与本人素材。
		common.SysLog(fmt.Sprintf("[ArkAsset] skip upstream group delete (group=%s, channel=%d, shared=%t): %v", id, group.ChannelID, isChannelPresetAssetGroup(groupChannel, id), merr))
	}
	if _, derr := model.DeleteAssetsByUserAndGroupID(userId, id); derr != nil {
		common.SysError(fmt.Sprintf("[ArkAsset] DeleteAssetGroup cascade local assets failed (user=%d, group=%s): %v", userId, id, derr))
	}
	deleted, err := model.DeleteAssetGroupByUserAndGroupID(userId, id)
	if err != nil {
		arkErr(c, action, region, http.StatusInternalServerError, "InternalError", err.Error())
		return
	}
	if deleted == 0 {
		arkErr(c, action, region, http.StatusNotFound, "NotFound", "asset group not found")
		return
	}
	arkOK(c, action, region, gin.H{})
}
