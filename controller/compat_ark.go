package controller

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// 复用 yunb 官方资产的 DTO、过滤、双分页及三态映射，不引入旧渠道和网关计费。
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
	if a.Status == model.AssetStatusFailed || a.ErrorMsg != "" {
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

type arkCommand struct {
	arkListReq
	ID          string `json:"Id"`
	Name        string `json:"Name"`
	Description string `json:"Description"`
	GroupID     string `json:"GroupId"`
	GroupType   string `json:"GroupType"`
	URL         string `json:"URL"`
	AssetType   string `json:"AssetType"`
}

type arkRequest struct {
	c             *gin.Context
	user, channel int
	action        string
	meta          gin.H
}

// fail 输出带 RequestId 的方舟错误信封。
func (r arkRequest) fail(status int, code, msg string) {
	r.meta["Error"] = gin.H{"CodeN": status, "Code": code, "Message": msg}
	r.c.JSON(status, gin.H{"ResponseMetadata": r.meta})
}

// finish 映射查询结果，禁止回显数据库、密钥和上游错误原文。
func (r arkRequest) finish(result any, err error) {
	switch {
	case err == nil:
		r.c.JSON(http.StatusOK, gin.H{"ResponseMetadata": r.meta, "Result": result})
	case errors.Is(err, gorm.ErrRecordNotFound):
		r.fail(http.StatusNotFound, "NotFound", "asset or group not found")
	case errors.Is(err, model.ErrInvalidCursor):
		r.fail(http.StatusBadRequest, "InvalidParameter", "invalid NextToken")
	case errors.Is(err, service.ErrArkUnconfigured):
		r.fail(http.StatusBadRequest, "ChannelBindingRequired", err.Error())
	case errors.Is(err, service.ErrArkUpstream):
		r.fail(http.StatusBadGateway, "UpstreamError", "Ark upstream request failed")
	default:
		common.SysError(fmt.Sprintf("[Ark] user=%d action=%s request=%s error=%T", r.user, r.action, r.meta["RequestId"], err))
		r.fail(http.StatusInternalServerError, "InternalError", "asset operation failed")
	}
}

// CompatArkAction 校验桌面素材请求的版本、来源、JSON 大小和显式操作清单。
func CompatArkAction(c *gin.Context) {
	// 步骤1。服务端选定签名渠道，客户端只能指定官方动作和版本。
	action := c.Query("Action")
	r := arkRequest{c: c, user: c.GetInt("id"), channel: service.ArkChannelID(), action: action, meta: gin.H{
		"RequestId": uuid.NewString(), "Action": action, "Version": service.ArkVersion, "Service": "ark", "Region": service.ArkRegion(),
	}}
	if c.Query("Version") != service.ArkVersion {
		r.fail(http.StatusBadRequest, "InvalidParameter", "Version must be "+service.ArkVersion)
		return
	}
	if c.GetHeader("Authorization") == "" && http.NewCrossOriginProtection().Check(c.Request) != nil {
		r.fail(http.StatusForbidden, "AccessDenied", "cross-origin request denied")
		return
	}
	// 步骤2。仅接收 JSON 元数据，拒绝任意大请求和越界字段。
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if common.IsRequestBodyTooLargeError(err) {
		r.fail(http.StatusRequestEntityTooLarge, "InvalidRequest", "request body exceeds 1 MiB")
		return
	}
	var cmd arkCommand
	if err != nil || (len(body) > 0 && common.Unmarshal(body, &cmd) != nil) {
		r.fail(http.StatusBadRequest, "InvalidRequest", "invalid request body")
		return
	}
	cmd.ID, cmd.Name, cmd.GroupID = strings.TrimSpace(cmd.ID), strings.TrimSpace(cmd.Name), strings.TrimSpace(cmd.GroupID)
	if len(cmd.ID) > 191 || len(cmd.GroupID) > 191 || len([]rune(cmd.Name)) > 191 || len([]rune(arkDeref(cmd.ProjectName))) > 191 || len(cmd.Description) > 65535 {
		r.fail(http.StatusBadRequest, "InvalidParameter", "field exceeds size limit")
		return
	}
	// 步骤3。只分发已支持的十种动作，未知操作不会到达方舟。
	switch action {
	case arkActionListAssets, arkActionListAssetGroups:
		r.list(cmd.arkListReq)
	case arkActionCreateAsset, arkActionCreateAssetGroup:
		r.create(cmd)
	case arkActionGetAsset, arkActionGetAssetGroup, arkActionUpdateAsset, arkActionUpdateAssetGroup, arkActionDeleteAsset, arkActionDeleteAssetGroup:
		if cmd.ID == "" {
			r.fail(http.StatusBadRequest, "InvalidParameter", "Id is required")
			return
		}
		r.byID(cmd)
	default:
		r.fail(http.StatusBadRequest, "InvalidAction", "unsupported action")
	}
}

// list 使用公开分页协议查询当前用户的本地素材或素材组，不逐条请求上游。
func (r arkRequest) list(req arkListReq) {
	assets := r.action == arkActionListAssets
	limit := 10000
	if assets {
		limit = 20000
	}
	query, err := req.officialQuery(assets, limit)
	if err != nil {
		r.fail(http.StatusBadRequest, "InvalidParameter", err.Error())
		return
	}
	if len(query.GroupIDs) > 500 || len(query.Statuses) > 100 || len(query.NextToken) > 128 {
		r.fail(http.StatusBadRequest, "InvalidParameter", "filter exceeds size limit")
		return
	}
	var meta model.AssetListMeta
	items := make([]any, 0)
	if assets {
		var rows []*model.Asset
		rows, meta, err = model.GetUserAssetsFiltered(r.user, query)
		for _, a := range rows {
			items = append(items, newArkAssetItem(a))
		}
	} else {
		var rows []*model.AssetGroup
		rows, meta, err = model.GetUserAssetGroups(r.user, query)
		for _, g := range rows {
			items = append(items, newArkAssetGroupItem(g))
		}
	}
	result := gin.H{"Items": items}
	if meta.NextToken != "" {
		result["NextToken"] = meta.NextToken
	}
	if meta.PageNumber > 0 {
		result["PageNumber"], result["PageSize"], result["TotalCount"] = meta.PageNumber, meta.PageSize, meta.TotalCount
	}
	r.finish(result, err)
}

// create 校验组归属、项目、素材类型后调用方舟并登记本地记录。
func (r arkRequest) create(cmd arkCommand) {
	project := strings.TrimSpace(arkDeref(cmd.ProjectName))
	if project == "" {
		project = model.AssetProjectNameDefault
	}
	if r.action == arkActionCreateAssetGroup {
		groupType := strings.TrimSpace(cmd.GroupType)
		if groupType == "" {
			groupType = model.AssetGroupTypeDefault
		}
		if cmd.Name == "" || (groupType != model.AssetGroupTypeDefault && groupType != model.AssetGroupTypeLivenessFace) {
			r.fail(http.StatusBadRequest, "InvalidParameter", "invalid Name or GroupType")
			return
		}
		id, err := service.CreateArkGroup(r.c.Request.Context(), r.user, r.channel, cmd.Name, cmd.Description, groupType, project)
		r.finish(gin.H{"Id": id}, err)
		return
	}
	cmd.URL = strings.TrimSpace(cmd.URL)
	cmd.AssetType = strings.TrimSpace(cmd.AssetType)
	if cmd.Name == "" {
		cmd.Name = arkDeriveAssetName(cmd.URL)
	}
	if !validAssetURL(cmd.URL) || !model.IsValidAssetType(cmd.AssetType) || len([]rune(cmd.Name)) > 191 {
		r.fail(http.StatusBadRequest, "InvalidParameter", "invalid URL, Name or AssetType")
		return
	}
	var err error
	if cmd.GroupID == "" {
		cmd.GroupID, err = service.DefaultArkGroup(r.c.Request.Context(), r.user, r.channel, project)
		if err != nil {
			r.finish(nil, err)
			return
		}
	} else {
		group, err := model.OwnedArkGroup(r.user, r.channel, cmd.GroupID)
		if err != nil {
			r.finish(nil, err)
			return
		}
		if strings.TrimSpace(arkDeref(cmd.ProjectName)) != "" && project != group.ProjectName {
			r.fail(http.StatusBadRequest, "InvalidParameter", "ProjectName does not match the asset group")
			return
		}
		project = group.ProjectName
	}
	result, err := service.CallArkAsset(r.c.Request.Context(), r.channel, r.action, service.ArkPayload{
		GroupID: cmd.GroupID, Name: cmd.Name, URL: cmd.URL, ProjectName: project, AssetType: cmd.AssetType,
	})
	if err != nil {
		r.finish(nil, err)
		return
	}
	a := model.Asset{UserID: r.user, ChannelID: r.channel, AssetID: result.ID, GroupID: cmd.GroupID, Name: cmd.Name, SourceURL: cmd.URL,
		ProjectName: project, AssetType: cmd.AssetType, Status: model.AssetStatusPending}
	r.finish(gin.H{"Id": a.AssetID}, model.InsertOwnedArkAsset(&a, authenticatedAssetClient(r.c)))
}

// Resolve ownership before making any upstream call. The request cannot replace
// ProjectName, ChannelID or Id after the server has verified the local binding.
func (r arkRequest) byID(cmd arkCommand) {
	// 步骤1。未配置方舟上游仍允许本人读取历史记录，仅刷新当前签名账号的 pending 项。
	if r.action == arkActionGetAssetGroup {
		group, err := model.GetAssetGroupByUserAndGroupID(r.user, cmd.ID)
		if err != nil {
			r.finish(nil, err)
			return
		}
		if group.GroupID != cmd.ID {
			r.finish(nil, gorm.ErrRecordNotFound)
			return
		}
		r.finish(newArkAssetGroupItem(group), nil)
		return
	}
	if r.action == arkActionGetAsset {
		assets, err := model.GetUserAssetsByAssetIDs(r.user, []string{cmd.ID})
		if err != nil {
			r.finish(nil, err)
			return
		}
		if len(assets) == 0 || assets[0].AssetID != cmd.ID {
			r.finish(nil, gorm.ErrRecordNotFound)
			return
		}
		a := assets[0]
		if a.ChannelID < 0 && a.ChannelID == r.channel && a.Status == model.AssetStatusPending {
			_ = service.RefreshArkAsset(r.c.Request.Context(), a)
		}
		r.finish(newArkAssetItem(a), nil)
		return
	}

	// 步骤2。增删改不允许使用历史数据里的正数渠道作为官方签名账号。

	var a *model.Asset
	var g *model.AssetGroup
	var err error
	var project string
	if strings.HasSuffix(r.action, "Group") {
		g, err = model.OwnedArkGroup(r.user, r.channel, cmd.ID)
		if err != nil {
			r.finish(nil, err)
			return
		}
		project = g.ProjectName
	} else {
		a, err = model.GetAssetByChannelAndAssetID(r.channel, cmd.ID)
		if err != nil {
			r.finish(nil, err)
			return
		}
		if a.UserID != r.user || a.AssetID != cmd.ID {
			r.finish(nil, gorm.ErrRecordNotFound)
			return
		}
		project = a.ProjectName
	}
	if p := strings.TrimSpace(arkDeref(cmd.ProjectName)); p != "" && p != project {
		r.fail(http.StatusBadRequest, "InvalidParameter", "ProjectName does not match")
		return
	}
	if r.action == arkActionDeleteAsset || r.action == arkActionDeleteAssetGroup {
		if err := model.CheckChannelRemoval(r.user, r.channel); err != nil {
			r.fail(http.StatusConflict, "AssetInUse", "无法排除在途任务引用")
			return
		}
	}
	// 步骤3。仅重建操作允许的参数。上游成功后再处理本地记录。
	payload := service.ArkPayload{ID: cmd.ID, ProjectName: project}
	if strings.HasPrefix(r.action, "Update") {
		if cmd.Name != "" {
			payload.Name = cmd.Name
		}
		if g != nil && cmd.Description != "" {
			payload.Description = cmd.Description
		}
	}
	if _, err = service.CallArkAsset(r.c.Request.Context(), r.channel, r.action, payload); err != nil {
		r.finish(nil, err)
		return
	}
	switch r.action {
	case arkActionUpdateAsset:
		r.finish(gin.H{"Id": cmd.ID}, model.UpdateAssetName(a.ID, r.user, cmd.Name))
	case arkActionUpdateAssetGroup:
		r.finish(gin.H{"Id": cmd.ID}, model.UpdateOwnedArkGroup(g, cmd.Name, cmd.Description))
	case arkActionDeleteAsset:
		_, err = model.DeleteAssetById(a.ID, r.user)
		r.finish(gin.H{}, err)
	case arkActionDeleteAssetGroup:
		r.finish(gin.H{}, model.DeleteOwnedArkGroup(g))
	}
}
