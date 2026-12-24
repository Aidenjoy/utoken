package controller

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// virtualAssetView 区分本地管理编号与视频引用编号，不向网页暴露渠道凭证和上游错误详情。
type virtualAssetView struct {
	ID        int64  `json:"id,string"`
	AssetID   string `json:"asset_id"`
	ChannelID int    `json:"channel_id"`
	Name      string `json:"name"`
	AssetType string `json:"asset_type"`
	SourceURL string `json:"source_url"`
	Status    string `json:"status"`
	CreatedAt int64  `json:"created_at"`
	Usable    bool   `json:"usable"`
}

// virtualAssetList 保留所有审核记录，仅当前绑定渠道的有效副本阻止重复提交。
type virtualAssetList struct {
	Assets           []virtualAssetView `json:"assets"`
	AlreadySubmitted bool               `json:"already_submitted"`
	ReviewMessage    string             `json:"review_message,omitempty"`
}

// virtualAssetRequest 仅接受原件编号或公网链接，兼容数字和字符串编号。渠道由站点确定。
type virtualAssetRequest struct {
	SourceAssetID json.Number `json:"source_asset_id"`
	URL           string      `json:"url"`
	Name          string      `json:"name"`
	AssetType     string      `json:"asset_type"`
}

// virtualReviewResult 返回本次登记的上游引用和当前审核状态。
type virtualReviewResult struct {
	AssetID   string `json:"asset_id"`
	ChannelID int    `json:"channel_id"`
	Status    string `json:"status"`
}

// virtualReviewChannel 浏览和送审共用站点视频渠道的可用性条件，不回退到个人服务或旧业务入口。
func virtualReviewChannel(userID int) (modelclient.Config, bool) {
	cfg, err := model.ResolveCreativeModelForCall(userID, model.ChannelServiceID, "", modelclient.CategoryVideo)
	return cfg, err == nil && cfg.ServiceID == model.ChannelServiceID && cfg.Model != "" && modelclient.CompatEndpoint(cfg.BaseURL)
}

// matchesVideoChannel 判断托管副本能否按原渠道使用。预估渠道不限制已有素材，未知归属不自动认领。
func matchesVideoChannel(asset *model.Asset, channel *modelclient.VideoChannel) bool {
	id := asset.VideoChannelID()
	return id > 0 && channel != nil && (channel.Source == "preview" || channel.Source == "bound" && id == channel.ChannelID)
}

// ListVirtualAssets 按本人原件查询审核记录，或分页浏览本人方舟素材库。状态由后台任务刷新。
func ListVirtualAssets(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	userID := c.GetInt("id")
	var assets []*model.Asset
	var err error
	// 步骤1。按原件查询时先校验所属用户和素材库，不能通过同号导演素材读到其他记录。
	raw, bySource := c.GetQuery("source_asset_id")
	if bySource {
		id, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil || id <= 0 {
			sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "无效的素材 ID")
			return
		}
		source := ownedSourceAsset(c, id)
		if source == nil {
			return
		}
		assets, err = model.GetUserSourceAssetCopies(userID, source)
	} else {
		offset, _ := strconv.Atoi(c.Query("start_idx"))
		assets, err = model.GetUserAssets(userID, 0, max(0, offset), 100)
	}
	if err != nil {
		common.SysError(fmt.Sprintf("[VirtualAsset] list failed user=%d error_type=%T", userID, err))
		sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", "加载审核记录失败")
		return
	}
	// 步骤2。每页只预查一次。上传受限时仍可查看历史记录和使用已有的有效副本。
	cfg, available := virtualReviewChannel(userID)
	result := virtualAssetList{Assets: make([]virtualAssetView, 0, len(assets))}
	var channel *modelclient.VideoChannel
	if available {
		channel, err = service.PreflightAssetReview(c.Request.Context(), cfg)
	}
	if !available || err != nil {
		result.ReviewMessage = cmp.Or(service.AssetReviewMessage(err), "暂时无法提交审核，请联系管理员")
	}
	// 步骤3。不同渠道的同一原件分别展示，旧凭据和无法确认渠道的记录仅保留管理能力。
	for _, a := range assets {
		if a.ChannelID < 0 {
			continue
		}
		usable := matchesVideoChannel(a, channel) && a.CredentialVersion == cfg.CredentialVersion && a.AssetID != "" &&
			(a.Status == model.AssetStatusPending || a.Status == model.AssetStatusActive)
		if bySource && usable && channel.Source == "bound" {
			result.AlreadySubmitted = true
		}
		preview := a.SourceURL
		if preview == "" {
			preview = a.PreviewURL
		}
		result.Assets = append(result.Assets, virtualAssetView{
			ID: a.ID, AssetID: a.AssetID, ChannelID: a.VideoChannelID(), Name: a.Name, AssetType: a.AssetType,
			SourceURL: preview, Status: a.Status, CreatedAt: a.CreatedAt, Usable: usable,
		})
	}
	c.JSON(http.StatusOK, result)
}

// SubmitVirtualAsset 只在用户主动送审时允许重试失败的原件，复用统一视频渠道和原有审核任务。
func SubmitVirtualAsset(c *gin.Context) {
	if http.NewCrossOriginProtection().Check(c.Request) != nil {
		sourceAssetJSONError(c, http.StatusForbidden, "access_denied", "请求来源无效")
		return
	}
	// 步骤1。来源二选一。原件的名称、类型与地址只从本人已有记录读取。
	var req virtualAssetRequest
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if err != nil || c.ContentType() != "application/json" || common.Unmarshal(body, &req) != nil ||
		(req.SourceAssetID != "") == (strings.TrimSpace(req.URL) != "") {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "请提供一份原件或一个素材链接")
		return
	}
	userID := c.GetInt("id")
	var source *model.SourceAsset
	if req.SourceAssetID != "" {
		id, parseErr := req.SourceAssetID.Int64()
		if parseErr != nil || id <= 0 {
			sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "无效的素材 ID")
			return
		}
		source = ownedSourceAsset(c, id)
		if source == nil {
			return
		}
	} else {
		source = &model.SourceAsset{UserID: userID, SourceURL: strings.TrimSpace(req.URL),
			AssetType: model.CanonicalAssetType(req.AssetType), Name: strings.TrimSpace(req.Name)}
		if !validAssetURL(source.SourceURL) || model.ValidateAssetOwnerURL(userID, source.SourceURL) != nil {
			sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "请使用公开的 HTTP 或 HTTPS 素材链接")
			return
		}
		if source.Name == "" {
			source.Name = arkDeriveAssetName(source.SourceURL)
		}
	}
	if !model.IsValidAssetType(source.AssetType) || source.SourceURL == "" || len([]rune(source.Name)) > 191 {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "素材类型、名称或地址无效")
		return
	}
	// 步骤2。只向已启用且同步过目录的统一视频渠道发送，不接受浏览器指定渠道或跨渠道重试。
	cfg, available := virtualReviewChannel(userID)
	if !available {
		common.SysLog(fmt.Sprintf("[VirtualAsset] review unavailable user=%d source=%d", userID, source.ID))
		sourceAssetJSONError(c, http.StatusServiceUnavailable, "review_unavailable", "暂时无法提交审核，请联系管理员")
		return
	}
	// 步骤3。只返回审核结果和引用，日志不包含地址、密钥或上游原文。
	ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
	defer cancel()
	a, err := service.SubmitCreativeAssetReview(ctx, userID, cfg, source)
	if err != nil || a == nil || a.VideoChannelID() == 0 || a.AssetID == "" || (a.Status != model.AssetStatusPending && a.Status != model.AssetStatusActive) {
		common.SysError(fmt.Sprintf("[VirtualAsset] review failed user=%d source=%d error_type=%T", userID, source.ID, err))
		status, kind := http.StatusBadGateway, "review_failed"
		if errors.Is(err, modelclient.ErrVideoChannelRateLimited) {
			status, kind = http.StatusTooManyRequests, "review_unavailable"
		} else if errors.Is(err, modelclient.ErrVideoChannelUnavailable) {
			status, kind = http.StatusServiceUnavailable, "review_unavailable"
		}
		sourceAssetJSONError(c, status, kind, cmp.Or(service.AssetReviewMessage(err), "提交审核失败，请稍后重试"))
		return
	}
	common.SysLog(fmt.Sprintf("[VirtualAsset] submitted user=%d source=%d record=%d channel=%d status=%s", userID, source.ID, a.ID, a.VideoChannelID(), a.Status))
	c.JSON(http.StatusOK, virtualReviewResult{AssetID: a.AssetID, ChannelID: a.VideoChannelID(), Status: a.Status})
}
