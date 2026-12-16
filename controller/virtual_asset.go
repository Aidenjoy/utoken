package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// virtualAssetView 只公开素材库所需的预览和审核结果，隐藏内部绑定、项目及上游原始错误。
type virtualAssetView struct {
	ID        int64  `json:"id"`
	AssetID   string `json:"asset_id"`
	Name      string `json:"name"`
	AssetType string `json:"asset_type"`
	SourceURL string `json:"source_url"`
	Status    string `json:"status"`
	CreatedAt int64  `json:"created_at"`
}

// ListVirtualAssets 列出本人历史虚拟素材，或仅查看本人指定原件的审核记录。浏览不依赖当前密钥。
func ListVirtualAssets(c *gin.Context) {
	userID := c.GetInt("id")
	var assets []*model.Asset
	var err error
	raw, bySource := c.GetQuery("source_asset_id")
	if bySource {
		sourceID, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil || sourceID <= 0 {
			assetJSONError(c, http.StatusBadRequest, "invalid_request", "无效的素材 ID")
			return
		}
		assets, err = model.GetUserSourceAssetCopies(userID, sourceID)
	} else {
		offset, _ := strconv.Atoi(c.Query("start_idx"))
		assets, err = model.GetUserAssets(userID, 0, max(0, offset), 100)
	}
	if err != nil {
		common.SysError(fmt.Sprintf("[VirtualAsset] list failed user_id=%d error_type=%T", userID, err))
		assetJSONError(c, http.StatusInternalServerError, "query_data_error", "加载素材失败")
		return
	}
	backgroundRefreshAssets(assets)
	views := make([]virtualAssetView, 0, len(assets))
	for _, a := range assets {
		url := a.SourceURL
		if url == "" {
			url = a.PreviewURL
		}
		views = append(views, virtualAssetView{
			ID: a.ID, AssetID: a.AssetID, Name: a.Name, AssetType: a.AssetType,
			SourceURL: url, Status: a.Status, CreatedAt: a.CreatedAt,
		})
	}
	response := gin.H{"assets": views}
	// 旧审核记录继续展示。只有当前有效绑定下的待审或已通过记录才阻止重复提交。
	if bySource && len(assets) > 0 {
		if current, lookupErr := service.ResolveVideoAssetChannel(userID, c.ClientIP()); lookupErr == nil && current > 0 {
			for _, a := range assets {
				if a.ChannelID == current && (a.Status == model.AssetStatusPending || a.Status == model.AssetStatusActive) {
					response["already_submitted"] = true
					break
				}
			}
		}
	}
	c.JSON(http.StatusOK, response)
}

// virtualAssetRequest 支持已入库的原件或公网链接，绑定信息只能由后台从本人视频密钥解析。
type virtualAssetRequest struct {
	SourceAssetID int64  `json:"source_asset_id"`
	URL           string `json:"url"`
	Name          string `json:"name"`
	AssetType     string `json:"asset_type"`
}

// SubmitVirtualAsset 由用户主动送审，复用原件同步与链接登记逻辑，不改变旧接口的入参和返回值。
func SubmitVirtualAsset(c *gin.Context) {
	userID := c.GetInt("id")
	var req virtualAssetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		assetJSONError(c, http.StatusBadRequest, "invalid_request", "素材参数无效")
		return
	}
	// 步骤1：校验唯一来源，避免将他人的原件或非预期链接发送给上游。
	req.URL = strings.TrimSpace(req.URL)
	if req.SourceAssetID < 0 || (req.SourceAssetID > 0) == (req.URL != "") {
		assetJSONError(c, http.StatusBadRequest, "invalid_request", "请提供一份原件或一个素材链接")
		return
	}
	var source *model.SourceAsset
	if req.SourceAssetID > 0 {
		var err error
		source, err = model.GetSourceAssetById(req.SourceAssetID)
		if err != nil || source == nil || source.UserID != userID {
			assetJSONError(c, http.StatusNotFound, "not_found", "素材不存在")
			return
		}
	} else if !model.IsValidAssetType(req.AssetType) || (!strings.HasPrefix(req.URL, "https://") && !strings.HasPrefix(req.URL, "http://")) {
		assetJSONError(c, http.StatusBadRequest, "invalid_request", "素材类型或链接无效")
		return
	}

	// 步骤2：没有唯一有效绑定时中止，不能回退到全量同步或将路由信息带给客户端。
	channelID, err := service.ResolveVideoAssetChannel(userID, c.ClientIP())
	if err != nil || channelID <= 0 {
		status, reason := http.StatusForbidden, "no_binding"
		if errors.Is(err, service.ErrMultipleAssetBindings) {
			status, reason = http.StatusConflict, "multiple_bindings"
		} else if err != nil {
			status, reason = http.StatusInternalServerError, "lookup_error"
		}
		common.SysLog(fmt.Sprintf("[VirtualAsset] review unavailable user_id=%d reason=%s error_type=%T", userID, reason, err))
		assetJSONError(c, status, "review_unavailable", "暂时无法提交审核，请联系管理员")
		return
	}

	// 步骤3：已入库素材复用原审核记录，链接沿用已有登记逻辑。只返回审核状态和素材引用。
	var assetID, status string
	if source != nil {
		result := service.ReviewSourceAsset(source, channelID)
		assetID, status = result.AssetID, result.Status
		if status == "skipped" {
			status = model.AssetStatusActive
		}
	} else {
		result, regErr := registerAssetForUser(userID, assetUploadRequest{
			ChannelId: channelID, URL: req.URL, AssetType: req.AssetType, Name: req.Name,
		})
		if regErr == nil && result != nil && result.Asset != nil {
			assetID, status = result.Asset.AssetID, result.Asset.Status
		}
	}
	if assetID == "" || (status != model.AssetStatusActive && status != model.AssetStatusPending) {
		common.SysError(fmt.Sprintf("[VirtualAsset] review failed user_id=%d source_id=%d channel_id=%d", userID, req.SourceAssetID, channelID))
		assetJSONError(c, http.StatusBadGateway, "review_failed", "提交审核失败，请稍后重试")
		return
	}
	c.JSON(http.StatusOK, gin.H{"asset_id": assetID, "status": status})
}
