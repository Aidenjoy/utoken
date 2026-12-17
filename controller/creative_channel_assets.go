package controller

import (
	"context"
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

func ListAssets(c *gin.Context) {
	channel, _ := strconv.Atoi(c.Query("channel_id"))
	offset, _ := strconv.Atoi(c.Query("start_idx"))
	assets, err := model.GetUserAssets(c.GetInt("id"), channel, max(0, offset), 100)
	if err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", err.Error())
		return
	}
	if assets == nil {
		assets = []*model.Asset{}
	}
	if requested := strings.TrimSpace(c.Query("model")); requested != "" {
		filtered := assets[:0]
		for _, asset := range assets {
			if _, err := model.ResolveCreativeModelForCall(c.GetInt("id"), asset.ChannelID, requested, "video"); err == nil {
				filtered = append(filtered, asset)
			}
		}
		assets = filtered
	}
	c.JSON(http.StatusOK, gin.H{"assets": assets})
}

func UploadAsset(c *gin.Context) {
	var req struct {
		Channel   int    `json:"channel_id"`
		URL       string `json:"url"`
		Name      string `json:"name"`
		AssetType string `json:"asset_type"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Channel <= 0 || !model.IsValidAssetType(req.AssetType) {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "channel_id、url 和 asset_type 必填")
		return
	}
	target, err := url.Parse(strings.TrimSpace(req.URL))
	if err != nil || target.Host == "" || target.User != nil || (target.Scheme != "http" && target.Scheme != "https") {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "url must be a public http(s) URL")
		return
	}
	owner := c.GetInt("id")
	cfg, err := model.ResolveCreativeModelForCall(owner, req.Channel, "", "video")
	if err != nil {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "asset-" + req.AssetType
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
	defer cancel()
	asset, err := service.RegisterCreativeChannelAsset(ctx, owner, cfg, &model.SourceAsset{
		UserID: owner, Name: name, SourceURL: target.String(), AssetType: req.AssetType,
	})
	if err != nil {
		sourceAssetJSONError(c, http.StatusBadGateway, "upload_error", err.Error())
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

func DeleteAsset(c *gin.Context) {
	asset := ownedChannelAsset(c)
	if asset == nil {
		return
	}
	if err := model.CheckChannelRemoval(asset.UserID, asset.ChannelID); err != nil {
		sourceAssetJSONError(c, http.StatusConflict, "asset_in_use", "无法排除进行中的任务引用，暂不能删除")
		return
	}
	if cfg, err := model.CreativeModelServiceConfig(asset.UserID, asset.ChannelID); err == nil && cfg.CredentialVersion == asset.CredentialVersion {
		cfg.BaseURL = strings.TrimSuffix(cfg.BaseURL, "/v1")
		ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
		response, err := modelclient.Do(ctx, cfg, http.MethodDelete, "/api/assets/"+url.PathEscape(asset.AssetID), nil, "", "")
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
		cfg, err := model.ResolveCreativeModelForCall(source.UserID, id, "", "video")
		if err != nil {
			result = append(result, gin.H{"channel_id": id, "status": "failed", "error": err.Error()})
			continue
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
		copy, err := service.RegisterCreativeChannelAsset(ctx, source.UserID, cfg, source)
		cancel()
		if err != nil {
			result = append(result, gin.H{"channel_id": id, "status": "failed", "error": err.Error()})
			continue
		}
		result = append(result, gin.H{"channel_id": id, "status": copy.Status, "asset_id": copy.AssetID, "asset_db_id": copy.ID})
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
	copies, err := model.GetUserSourceAssetCopies(source.UserID, source.ID)
	if err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"channels": copies})
}

func EnsureSourceAsset(c *gin.Context) {
	var req struct {
		ID    int64  `json:"source_asset_id"`
		Model string `json:"model"`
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
	asset, err := service.RegisterCreativeChannelAsset(ctx, source.UserID, cfg, source)
	if err != nil {
		sourceAssetJSONError(c, http.StatusBadGateway, "ensure_failed", err.Error())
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
