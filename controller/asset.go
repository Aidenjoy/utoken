package controller

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	assetrelay "github.com/QuantumNous/new-api/relay/channel/asset"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// 虚拟人像素材库用户 API（/pg/assets/*，UserAuth）。
// 素材与「用户 × 渠道」绑定：asset://<上游ID> 只在注册它的渠道上游有效。

const assetRefreshDebounceSeconds = 10

var (
	assetRefreshMu     sync.Mutex
	assetLastRefreshAt = map[int64]int64{}
)

func assetJSONError(c *gin.Context, status int, typ string, msg string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"message": msg,
			"type":    typ,
		},
	})
}

// buildAssetChannelConfig 从渠道记录构造协议适配器所需的配置。
func buildAssetChannelConfig(channel *model.Channel) assetrelay.ChannelConfig {
	return assetrelay.ChannelConfig{
		BaseURL:  channel.GetBaseURL(),
		ApiKey:   channel.Key,
		Proxy:    channel.GetSetting().Proxy,
		Settings: channel.GetOtherSettings(),
	}
}

// shouldRefreshAsset 进程内防抖：同一素材 10s 内只向上游查询一次。
func shouldRefreshAsset(id int64) bool {
	assetRefreshMu.Lock()
	defer assetRefreshMu.Unlock()
	now := time.Now().Unix()
	if last, ok := assetLastRefreshAt[id]; ok && now-last < assetRefreshDebounceSeconds {
		return false
	}
	assetLastRefreshAt[id] = now
	return true
}

// assetProtocolFor 按渠道缓存协议适配器，渠道不可用或构造失败时记入 channelErrs 避免重试。
func assetProtocolFor(channelID int, protocols map[int]assetrelay.Protocol, channelErrs map[int]bool) assetrelay.Protocol {
	if proto, ok := protocols[channelID]; ok {
		return proto
	}
	if channelErrs[channelID] {
		return nil
	}
	channel, err := model.GetChannelById(channelID, true)
	if err != nil || channel.Status != common.ChannelStatusEnabled {
		channelErrs[channelID] = true
		return nil
	}
	proto, err := assetrelay.NewProtocol(buildAssetChannelConfig(channel))
	if err != nil {
		channelErrs[channelID] = true
		return nil
	}
	protocols[channelID] = proto
	return proto
}

// refreshPendingAssets 对非终态（pending）素材向上游刷新状态，按渠道缓存协议适配器。
func refreshPendingAssets(assets []*model.Asset) {
	protocols := map[int]assetrelay.Protocol{}
	channelErrs := map[int]bool{}
	for _, a := range assets {
		if a.Status != model.AssetStatusPending {
			continue
		}
		if !shouldRefreshAsset(a.ID) {
			continue
		}
		proto := assetProtocolFor(a.ChannelID, protocols, channelErrs)
		if proto == nil {
			continue
		}
		res, err := proto.Query(a.AssetID)
		if err != nil {
			common.SysLog(fmt.Sprintf("[Asset] refresh failed (asset=%d, upstream_id=%s): %v", a.ID, a.AssetID, err))
			continue
		}
		// 预览先原样落上游链接（带签名时效）：转存自有 TOS 涉及跨境下载，
		_ = model.UpdateAssetStatus(a.ID, res.Status, res.PreviewURL, res.ErrorCode, res.ErrorMsg)
		a.Status = res.Status
		if res.PreviewURL != "" {
			a.PreviewURL = res.PreviewURL
		}
		a.ErrorCode = res.ErrorCode
		a.ErrorMsg = res.ErrorMsg
		// 终端性失败（如帧率/参数不合规）留痕，便于运维定位素材为何不再轮询。
		if res.Status == model.AssetStatusFailed {
			common.SysLog(fmt.Sprintf("[Asset] marked failed (asset=%d, upstream_id=%s): %s", a.ID, a.AssetID, res.ErrorMsg))
		}
	}
}

// backgroundRefreshAssets 值拷贝快照后在后台刷新上游状态与转存预览：
// 跨境下载（海外 TOS 预览链接）可达分钟级，不能阻塞列表/详情请求路径；
// 前端对 pending 素材有静默轮询，状态变化下一轮自然带出。
// 拷贝而非原切片：后台 goroutine 会改写 Status/PreviewURL，与响应序列化共用即数据竞争。
func backgroundRefreshAssets(assets []*model.Asset) {
	if len(assets) == 0 {
		return
	}
	cp := make([]*model.Asset, len(assets))
	for i, a := range assets {
		c := *a
		cp[i] = &c
	}
	go func() {
		refreshPendingAssets(cp)
	}()
}

// GetAssetProviders 返回开启了素材协议的启用渠道（仅 id/name/protocol，不暴露 key）。
func GetAssetProviders(c *gin.Context) {
	channels, err := availableAssetChannels(c.GetInt("id"))
	if err != nil {
		assetJSONError(c, http.StatusInternalServerError, "query_data_error", err.Error())
		return
	}
	providers := make([]gin.H, 0)
	for _, channel := range channels {
		protocol := channel.GetOtherSettings().AssetUploadProtocol
		if protocol == "" {
			continue
		}
		providers = append(providers, gin.H{
			"id":       channel.Id,
			"name":     channel.Name,
			"protocol": protocol,
		})
	}
	c.JSON(http.StatusOK, gin.H{"providers": providers})
}

type assetUploadRequest struct {
	ChannelId int    `json:"channel_id"`
	Channel   string `json:"channel"` // 渠道名称（对外 API 用名称代替数字 ID，便于记忆）
	URL       string `json:"url"`
	AssetType string `json:"asset_type"`
	Name      string `json:"name"`
}

// assetRegisterError 承载注册失败信息，管理端 API 与对外 API 各自映射响应格式。
type assetRegisterError struct {
	status int
	typ    string
	msg    string
}

// resolveAssetProtocolChannel 按 channel_id 或渠道名称（均可选）解析开启了素材协议的启用渠道；
// 均未传时仅当唯一可用渠道时自动选择，否则报错并列出可用渠道名称。
func resolveAssetProtocolChannel(userID, channelId int, channelName string) (*model.Channel, error) {
	channels, err := availableAssetChannels(userID)
	if err != nil {
		return nil, err
	}
	available := make([]*model.Channel, 0, len(channels))
	for _, channel := range channels {
		if channel.GetOtherSettings().AssetUploadProtocol != "" {
			available = append(available, channel)
		}
	}
	availableNames := make([]string, 0, len(available))
	for _, channel := range available {
		availableNames = append(availableNames, channel.Name)
	}

	if channelId > 0 {
		for _, channel := range available {
			if channel.Id == channelId {
				return channel, nil
			}
		}
		return nil, fmt.Errorf("channel %d not found or does not enable any asset upload protocol (available: %s)", channelId, strings.Join(availableNames, ", "))
	}
	if channelName != "" {
		var picked *model.Channel
		for _, channel := range available {
			if channel.Name != channelName {
				continue
			}
			if picked != nil {
				return nil, fmt.Errorf("multiple asset channels named %q, please rename one (available: %s)", channelName, strings.Join(availableNames, ", "))
			}
			picked = channel
		}
		if picked == nil {
			return nil, fmt.Errorf("no asset channel named %q (available: %s)", channelName, strings.Join(availableNames, ", "))
		}
		return picked, nil
	}
	if len(available) == 0 {
		return nil, fmt.Errorf("no available channel enables an asset upload protocol")
	}
	if len(available) > 1 {
		return nil, fmt.Errorf("multiple asset channels are available, please specify channel name (available: %s)", strings.Join(availableNames, ", "))
	}
	return available[0], nil
}

// assetRegisterResult 素材注册结果：渠道素材（Asset 非 nil，已绑定具体渠道）
// 或智能素材（SourceAsset 非 nil，不绑定渠道，提交/预热时自动路由）二者其一。
type assetRegisterResult struct {
	Asset       *model.Asset
	SourceAsset *model.SourceAsset
}

// registerAssetForUser 素材注册核心流程：校验 →（指定渠道）上游注册 /（未指定渠道）登记智能素材。
func registerAssetForUser(userId int, req assetUploadRequest) (*assetRegisterResult, *assetRegisterError) {
	req.URL = strings.TrimSpace(req.URL)
	if !model.IsValidAssetType(req.AssetType) {
		return nil, &assetRegisterError{http.StatusBadRequest, "invalid_request", "asset_type must be one of Image/Video/Audio"}
	}
	if !strings.HasPrefix(req.URL, "http://") && !strings.HasPrefix(req.URL, "https://") {
		return nil, &assetRegisterError{http.StatusBadRequest, "invalid_request", "url must be a public http(s) URL"}
	}
	// 上游要求素材名称非空：未传时取 URL 末段作为默认名，仍为空则用时间戳兜底
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		if i := strings.LastIndex(req.URL, "/"); i+1 < len(req.URL) {
			req.Name = req.URL[i+1:]
		}
		if q := strings.IndexByte(req.Name, '?'); q >= 0 {
			req.Name = req.Name[:q]
		}
	}
	if req.Name == "" {
		req.Name = fmt.Sprintf("asset-%d", time.Now().Unix())
	}
	// 未指定渠道（channel_id 与 channel 均为空）→ 登记为智能素材：
	// 不绑定渠道，返回 asset-<时间戳>-sm<三位数字> 稳定引用，视频提交/预热时自动路由到服务该模型的渠道并按需同步。
	if req.ChannelId <= 0 && strings.TrimSpace(req.Channel) == "" {
		source, regErr := registerSourceAssetFromURL(userId, req.URL, req.AssetType, req.Name)
		if regErr != nil {
			return nil, regErr
		}
		return &assetRegisterResult{SourceAsset: source}, nil
	}
	channel, err := resolveAssetProtocolChannel(userId, req.ChannelId, req.Channel)
	if err != nil {
		return nil, &assetRegisterError{http.StatusBadRequest, "invalid_request", err.Error()}
	}
	asset, regErr := registerAssetToChannel(userId, channel, req.URL, req.AssetType, req.Name)
	if regErr != nil {
		return nil, regErr
	}
	return &assetRegisterResult{Asset: asset}, nil
}

// registerSourceAssetFromURL 以远程 URL 登记智能素材（源素材，不绑定渠道）。
// 与文件上传路径不同，这里不写 TOS——SourceURL 直接指向调用方提供的公网地址；
// 渠道副本在视频提交/预热时按需通过该 URL 同步（见 service.syncToChannel）。
// 同一用户重复登记同一 URL 幂等复用，避免产生多份智能素材。
func registerSourceAssetFromURL(userId int, url, assetType, name string) (*model.SourceAsset, *assetRegisterError) {
	if existing, err := model.GetSourceAssetByUserAndURL(userId, url); err == nil && existing.ID > 0 {
		return existing, nil
	}
	asset := &model.SourceAsset{
		UserID:    userId,
		Name:      name,
		AssetType: assetType,
		SourceURL: url,
		Status:    model.AssetStatusActive,
	}
	if err := asset.Insert(); err != nil {
		return nil, &assetRegisterError{http.StatusInternalServerError, "insert_error", err.Error()}
	}
	common.SysLog(fmt.Sprintf("[SourceAsset] user %d registered smart asset %d from URL (type=%s)", userId, asset.ID, assetType))
	return asset, nil
}

// registerAssetToChannel 向指定渠道注册素材：上游注册 → 组 ID 回写 → 复用/落库。
// 调用方需已完成 URL/类型/名称校验与渠道选择。
func registerAssetToChannel(userId int, channel *model.Channel, url, assetType, name string) (*model.Asset, *assetRegisterError) {
	proto, err := assetrelay.NewProtocol(buildAssetChannelConfig(channel))
	if err != nil {
		return nil, &assetRegisterError{http.StatusBadRequest, "invalid_request", err.Error()}
	}

	res, err := proto.Upload(assetrelay.UploadRequest{
		URL:       url,
		AssetType: assetType,
		Name:      name,
	})
	if err != nil {
		common.SysError(fmt.Sprintf("[Asset] upload failed (user=%d, channel=%d): %v", userId, channel.Id, err))
		return nil, &assetRegisterError{http.StatusBadGateway, "upstream_error", err.Error()}
	}

	// 渠道未配置素材组时适配器会自动创建默认组，这里把组 ID 回写渠道配置以便后续复用
	if res.CreatedGroupID != "" {
		if err := persistAssetGroupID(channel, res.CreatedGroupID); err != nil {
			common.SysError(fmt.Sprintf("[Asset] persist auto-created asset group failed (channel=%d, group=%s): %v", channel.Id, res.CreatedGroupID, err))
		}
	}

	// 同一渠道的上游 ID 全局唯一：重复注册直接复用已有记录
	if existing, err := model.GetAssetByChannelAndAssetID(channel.Id, res.AssetID); err == nil && existing.ID > 0 {
		if existing.UserID != userId {
			return nil, &assetRegisterError{http.StatusConflict, "conflict", "this asset is already registered by another user"}
		}
		return existing, nil
	}

	asset := &model.Asset{
		UserID:      userId,
		ChannelID:   channel.Id,
		AssetID:     res.AssetID,
		Name:        name,
		AssetType:   assetType,
		Status:      model.AssetStatusPending,
		SourceURL:   url,
		GroupID:     res.GroupID,
		ProjectName: res.ProjectName,
	}
	if err := asset.Insert(); err != nil {
		return nil, &assetRegisterError{http.StatusInternalServerError, "insert_error", err.Error()}
	}
	common.SysLog(fmt.Sprintf("[Asset] user %d registered asset %s (channel=%d, type=%s)", userId, res.AssetID, channel.Id, assetType))
	return asset, nil
}

// UploadAsset 管理端（会话鉴权）注册素材入口，channel_id 必填。
func UploadAsset(c *gin.Context) {
	userId := c.GetInt("id")
	var req assetUploadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		assetJSONError(c, http.StatusBadRequest, "invalid_request", "invalid request body: "+err.Error())
		return
	}
	if req.ChannelId <= 0 {
		assetJSONError(c, http.StatusBadRequest, "invalid_request", "channel_id is required")
		return
	}
	result, regErr := registerAssetForUser(userId, req)
	if regErr != nil {
		assetJSONError(c, regErr.status, regErr.typ, regErr.msg)
		return
	}
	// 管理端入口 channel_id 必填，恒为渠道素材。
	c.JSON(http.StatusOK, result.Asset)
}

func persistAssetGroupID(channel *model.Channel, groupID string) error {
	settings := channel.GetOtherSettings()
	settings.AssetGroupID = groupID
	channel.SetOtherSettings(settings)
	return model.DB.Model(&model.Channel{}).Where("id = ?", channel.Id).
		Updates(map[string]interface{}{"settings": channel.OtherSettings}).Error
}

// GetAsset 获取单个素材详情（校验归属），立即返回本地快照，刷新/转存走后台。
func GetAsset(c *gin.Context) {
	userId := c.GetInt("id")
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		assetJSONError(c, http.StatusBadRequest, "invalid_request", "invalid asset id")
		return
	}
	asset, err := model.GetAssetById(id)
	if err != nil || asset.UserID != userId {
		assetJSONError(c, http.StatusNotFound, "not_found", "asset not found")
		return
	}
	backgroundRefreshAssets([]*model.Asset{asset})
	c.JSON(http.StatusOK, asset)
}

// DeleteAsset 删除素材：删除联动上游——先 best-effort 调上游 DeleteAsset（不阻断），再删本地登记记录。
// 超管可删除任意用户的素材；其他角色仅限本人。
func DeleteAsset(c *gin.Context) {
	userId := c.GetInt("id")
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		assetJSONError(c, http.StatusBadRequest, "invalid_request", "invalid asset id")
		return
	}
	if existing, err := model.GetAssetById(id); err == nil && existing.UserID == userId {
		bestEffortDeleteUpstreamAsset(existing)
	}
	if _, err := model.DeleteAssetById(id, userId); err != nil {
		assetJSONError(c, http.StatusNotFound, "not_found", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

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

func availableAssetChannels(userID int) ([]*model.Channel, error) {
	channels, err := model.GetEnabledChannels()
	if err != nil {
		return nil, err
	}
	group, err := model.GetUserGroup(userID, false)
	if err != nil {
		return nil, err
	}
	usable := service.GetUserUsableGroups(group)
	result := make([]*model.Channel, 0, len(channels))
	for _, channel := range channels {
		if channel.GetOtherSettings().AssetUploadProtocol == "" {
			continue
		}
		if slices.ContainsFunc(channel.GetGroups(), func(value string) bool {
			_, ok := usable[value]
			return ok || value == group
		}) {
			result = append(result, channel)
		}
	}
	return result, nil
}

func ListAssets(c *gin.Context) {
	channelID, _ := strconv.Atoi(c.Query("channel_id"))
	offset, _ := strconv.Atoi(c.Query("start_idx"))
	assets, err := model.GetUserAssets(c.GetInt("id"), channelID, max(0, offset), 100)
	if err != nil {
		assetJSONError(c, http.StatusInternalServerError, "query_data_error", err.Error())
		return
	}
	groups := ensureCandidateGroups(c.GetInt("id"), c.Query("group"))
	result := make([]*model.Asset, 0, len(assets))
	for _, asset := range assets {
		if name := c.Query("model"); name != "" && !model.IsChannelEnabledForAnyGroupModel(groups, name, asset.ChannelID) {
			continue
		}
		result = append(result, asset)
	}
	backgroundRefreshAssets(result)
	c.JSON(http.StatusOK, gin.H{"assets": result})
}
