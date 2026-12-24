package controller

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func GetAssetProviders(c *gin.Context) {
	providers, err := model.ListCreativeModelServices(c.GetInt("id"))
	if err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", err.Error())
		return
	}
	result := make([]gin.H, 0, len(providers))
	for _, p := range providers {
		if p.VideoModel != "" {
			result = append(result, gin.H{"id": p.ID, "name": p.Name, "protocol": "relay"})
		}
	}
	c.JSON(http.StatusOK, gin.H{"providers": result})
}

// resolveAssetChannel 只接受本人的指定渠道，防止统一模型地址将旧渠道静默替换成默认服务。
func resolveAssetChannel(userID, channelID int, requested string) (modelclient.Config, error) {
	if channelID <= 0 {
		return modelclient.Config{}, errors.New("无效的素材渠道")
	}
	cfg, err := model.ResolveCreativeModelForCall(userID, channelID, requested, "video")
	if err != nil {
		return modelclient.Config{}, err
	}
	if cfg.ServiceID != channelID {
		return modelclient.Config{}, errors.New("素材渠道不可用")
	}
	return cfg, nil
}

// ListAssets 默认保留本人历史记录，指定模型时按本地服务凭证和实际视频渠道筛选副本。
func ListAssets(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	userID := c.GetInt("id")
	channel, _ := strconv.Atoi(c.Query("channel_id"))
	offset, _ := strconv.Atoi(c.Query("start_idx"))
	assets, err := model.GetUserAssets(userID, channel, max(0, offset), 100)
	if err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", err.Error())
		return
	}
	if assets == nil {
		assets = []*model.Asset{}
	}
	if requested := strings.TrimSpace(c.Query("model")); requested != "" {
		// 每个本地服务只解析一次，不按列表长度重复请求上游，也不跨请求缓存预查结果。
		type channelVersion struct {
			version int
			valid   bool
			target  *service.VideoAssetTarget
		}
		versions := make(map[int]channelVersion)
		filtered := assets[:0]
		for _, asset := range assets {
			serviceID := asset.ServiceID()
			current, found := versions[serviceID]
			if !found {
				cfg, err := resolveAssetChannel(userID, serviceID, requested)
				current = channelVersion{version: cfg.CredentialVersion, valid: err == nil}
				if current.valid && serviceID == model.ChannelServiceID {
					current.target, _ = service.PreflightVideoAsset(c.Request.Context(), cfg, c.Query("resolution"))
				}
				versions[serviceID] = current
			}
			if serviceID == model.ChannelServiceID && (current.target == nil || asset.VideoChannelID() != current.target.ChannelID()) {
				continue
			}
			if current.valid && current.version == asset.CredentialVersion {
				filtered = append(filtered, asset)
			}
		}
		assets = filtered
	}
	c.JSON(http.StatusOK, gin.H{"assets": assets})
}

// assetRegistrationMessage 旧个人服务沿用原协议，托管渠道只展示预查和送审的安全业务提示。
func assetRegistrationMessage(cfg modelclient.Config, err error) string {
	if cfg.ServiceID != model.ChannelServiceID {
		return err.Error()
	}
	return cmp.Or(service.AssetReviewMessage(err), "提交审核失败，请稍后重试")
}

// UploadAsset 支持按视频型号预查后登记，显式指定个人服务时仍沿用原服务的上传协议。
func UploadAsset(c *gin.Context) {
	var req struct {
		Channel    int    `json:"channel_id"`
		Model      string `json:"model"`
		Resolution string `json:"resolution"`
		URL        string `json:"url"`
		Name       string `json:"name"`
		AssetType  string `json:"asset_type"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Channel < 0 || !model.IsValidAssetType(req.AssetType) {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "素材类型或渠道无效")
		return
	}
	target, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || target.Host == "" || target.User != nil || (target.Scheme != "http" && target.Scheme != "https") {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "url must be a public http(s) URL")
		return
	}
	owner := c.GetInt("id")
	req.Model = strings.TrimSpace(cmp.Or(req.Model, c.Query("model")))
	req.Resolution = strings.TrimSpace(cmp.Or(req.Resolution, c.Query("resolution")))
	source := &model.SourceAsset{
		UserID: owner, Name: cmp.Or(strings.TrimSpace(req.Name), "asset-"+req.AssetType),
		SourceURL: target.String(), AssetType: req.AssetType,
	}
	if (req.Channel == 0 || req.Model != "") && (!validAssetURL(source.SourceURL) || len([]rune(source.Name)) > 191) {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "素材地址或名称无效")
		return
	}
	// 步骤1。未选择模型和渠道时只登记原件，保留真实的渠道审核状态。
	if req.Channel == 0 && req.Model == "" {
		original, err := model.RegisterLibraryURL(c.Request.Context(), source, authenticatedAssetClient(c))
		if err != nil {
			sourceAssetJSONError(c, http.StatusBadRequest, "upload_error", "登记源素材失败")
			return
		}
		c.JSON(http.StatusOK, originalView(original))
		return
	}
	// 步骤2。服务号只选取本人的凭据，实际的上游渠道由预查确定。
	if req.Channel == 0 {
		req.Channel = model.ChannelServiceID
	}
	cfg, err := resolveAssetChannel(owner, req.Channel, req.Model)
	if err != nil {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
	defer cancel()
	var asset *model.Asset
	if req.Model == "" {
		asset, err = service.RegisterCreativeChannelAsset(ctx, owner, cfg, source)
	} else {
		asset, err = service.RegisterVideoModelAsset(ctx, cfg, source, req.Resolution, "web")
	}
	if err != nil {
		sourceAssetJSONError(c, http.StatusBadGateway, "upload_error", assetRegistrationMessage(cfg, err))
		return
	}
	c.JSON(http.StatusOK, asset)
}

func GetAsset(c *gin.Context) {
	asset := ownedChannelAsset(c)
	if asset == nil {
		return
	}
	c.JSON(http.StatusOK, asset)
}

// DeleteAsset 先按本地服务检查在途任务，只有能确认原凭据和绑定渠道时才请求上游删除。
func DeleteAsset(c *gin.Context) {
	asset := ownedChannelAsset(c)
	if asset == nil {
		return
	}
	// 步骤1。任务记录保存本地服务编号，不能用上游渠道号判断引用关系。
	serviceID := asset.ServiceID()
	if err := model.CheckChannelRemoval(asset.UserID, serviceID); err != nil {
		sourceAssetJSONError(c, http.StatusConflict, "asset_in_use", "无法排除进行中的任务引用，暂不能删除")
		return
	}
	// 步骤2。换钥、未知归属和其他渠道的历史记录仅删除本地登记，预估结果不能作为远端删除依据。
	cfg, err := model.CreativeModelServiceConfig(asset.UserID, serviceID)
	remote := err == nil && cfg.ServiceID == serviceID && cfg.CredentialVersion == asset.CredentialVersion
	if remote && serviceID == model.ChannelServiceID {
		remote = false
		if id := asset.VideoChannelID(); id > 0 {
			channel, err := service.PreflightAssetReview(c.Request.Context(), cfg)
			if channel == nil {
				sourceAssetJSONError(c, http.StatusBadGateway, "delete_error", cmp.Or(service.AssetReviewMessage(err), "无法确认删除渠道，已保留本地登记"))
				return
			}
			remote = channel.Source == "bound" && channel.ChannelID == id
		}
	}
	if remote {
		cfg.BaseURL = strings.TrimSuffix(cfg.BaseURL, "/v1")
		ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
		response, err := modelclient.Do(ctx, cfg, http.MethodDelete, service.CreativeAssetPath(cfg)+url.PathEscape(asset.AssetID), nil, "", "")
		if response != nil {
			_ = response.Body.Close()
		}
		cancel()
		if err != nil || response == nil || response.StatusCode >= 300 && response.StatusCode != http.StatusNotFound {
			common.SysLog("上游素材删除状态未确认 id=" + strconv.FormatInt(asset.ID, 10))
			sourceAssetJSONError(c, http.StatusBadGateway, "delete_error", "未确认上游删除，已保留本地登记")
			return
		}
	}
	// 步骤3。只删除请求指定的本人管理编号，其他渠道登记和原件均保留。
	if _, err := model.DeleteAssetById(asset.ID, asset.UserID); err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "delete_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func ownedChannelAsset(c *gin.Context) *model.Asset {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "无效的素材 ID")
		return nil
	}
	asset, err := model.GetAssetById(id)
	if err != nil || asset.UserID != c.GetInt("id") || asset.ChannelID < 0 {
		sourceAssetJSONError(c, http.StatusNotFound, "not_found", "素材不存在")
		return nil
	}
	return asset
}

// SyncSourceAsset 为本人原件逐渠道登记副本，空列表自动选择，失败项不影响其他渠道。
func SyncSourceAsset(c *gin.Context) {
	var req struct {
		ID       int64 `json:"source_asset_id"`
		Channels []int `json:"channel_ids"`
	}
	if c.ShouldBindJSON(&req) != nil || req.ID <= 0 {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "source_asset_id 必填")
		return
	}
	source := ownedSourceAsset(c, req.ID)
	if source == nil {
		return
	}
	if len(req.Channels) == 0 {
		providers, err := model.ListCreativeModelServices(source.UserID)
		if err != nil {
			sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", err.Error())
			return
		}
		for _, p := range providers {
			if p.VideoModel != "" {
				req.Channels = append(req.Channels, p.ID)
			}
		}
	}
	result := make([]gin.H, 0, len(req.Channels))
	for _, id := range req.Channels {
		cfg, err := resolveAssetChannel(source.UserID, id, "")
		if err != nil {
			result = append(result, gin.H{"channel_id": id, "status": "failed", "error": err.Error()})
			continue
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
		copy, err := service.RegisterCreativeChannelAsset(ctx, source.UserID, cfg, source)
		cancel()
		if err != nil {
			result = append(result, gin.H{"channel_id": id, "status": "failed", "error": assetRegistrationMessage(cfg, err)})
			continue
		}
		result = append(result, gin.H{"channel_id": copy.ChannelID, "status": copy.Status, "asset_id": copy.AssetID, "asset_db_id": copy.ID})
	}
	c.JSON(http.StatusOK, gin.H{"sync_tasks": result})
}

func GetSourceAssetSyncStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Query("source_asset_id"), 10, 64)
	if err != nil || id <= 0 {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "source_asset_id 必填")
		return
	}
	source := ownedSourceAsset(c, id)
	if source == nil {
		return
	}
	copies, err := model.GetUserSourceAssetCopies(source.UserID, source)
	if err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"channels": copies})
}

// EnsureSourceAsset 按本人原件、实际型号和分辨率预查一次，返回匹配渠道的审核编号和状态。
func EnsureSourceAsset(c *gin.Context) {
	var req struct {
		ID         int64  `json:"source_asset_id"`
		Model      string `json:"model"`
		Resolution string `json:"resolution"`
	}
	if c.ShouldBindJSON(&req) != nil || req.ID <= 0 || strings.TrimSpace(req.Model) == "" {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "source_asset_id 与 model 必填")
		return
	}
	source := ownedSourceAsset(c, req.ID)
	if source == nil {
		return
	}
	cfg, err := model.ResolveCreativeModelForCall(source.UserID, 0, req.Model, "video")
	if err != nil {
		sourceAssetJSONError(c, http.StatusBadRequest, "ensure_failed", err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
	defer cancel()
	asset, err := service.RegisterVideoModelAsset(ctx, cfg, source, req.Resolution, "web")
	if err != nil {
		sourceAssetJSONError(c, http.StatusBadGateway, "ensure_failed", assetRegistrationMessage(cfg, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"channel_id": asset.ChannelID, "status": asset.Status, "upstream_asset_id": asset.AssetID})
}

func ownedSourceAsset(c *gin.Context, id int64) *model.SourceAsset {
	source, err := model.GetSourceAssetById(id)
	if err != nil || source.UserID != c.GetInt("id") {
		sourceAssetJSONError(c, http.StatusNotFound, "not_found", "素材不存在")
		return nil
	}
	return source
}
