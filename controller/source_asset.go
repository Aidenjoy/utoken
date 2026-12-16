package controller

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// 源素材库管理 API（/pg/source-assets/*，UserAuth）。
//
// 源素材是用户上传到自有 TOS 的原件，不绑定渠道；渠道副本由
// service.SyncSourceAssetToChannels 按需同步（见 assets 表的 source_asset_id）。
// 这一层把「一份原件 → N 个渠道副本」的同步关系显式暴露给用户与管理员。

// sourceAssetJSONError 统一的错误响应格式。
func sourceAssetJSONError(c *gin.Context, status int, typ string, msg string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"message": msg,
			"type":    typ,
		},
	})
}

// UploadSourceAsset 上传源素材：文件落到自有 TOS 后登记 source_assets。
// 不做任何渠道上传，渠道副本由后续同步（自动或手动）创建。
func UploadSourceAsset(c *gin.Context) {
	if _, ok := common.GetTOSUploadConfig(); !ok {
		sourceAssetJSONError(c, http.StatusInternalServerError, "tos_not_configured",
			"TOS 未配置，无法上传素材；请设置 TOS_ACCESS_KEY/TOS_SECRET_KEY/TOS_BUCKET")
		return
	}

	file, fileHeader, err := c.Request.FormFile("file")
	if err != nil {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "读取文件失败: "+err.Error())
		return
	}
	defer file.Close()

	assetType := strings.TrimSpace(c.PostForm("asset_type"))
	assetType = normalizeAssetType(assetType, fileHeader.Filename)
	if !model.IsValidAssetType(assetType) {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "asset_type 必须为 Image/Video/Audio")
		return
	}

	userId := c.GetInt("id")
	publicURL, objectKey, err := common.UploadReaderToTOS(file, fileHeader.Filename, userId, "source_assets_"+uuid.NewString())
	if err != nil {
		common.SysError(fmt.Sprintf("[SourceAsset] TOS upload failed (user=%d, file=%s): %v", userId, fileHeader.Filename, err))
		sourceAssetJSONError(c, http.StatusInternalServerError, "internal_error", "上传到 TOS 失败: "+err.Error())
		return
	}

	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		name = fileHeader.Filename
	}
	asset := &model.SourceAsset{
		UserID:    userId,
		Name:      name,
		AssetType: assetType,
		SourceURL: publicURL,
		FileSize:  fileHeader.Size,
		Status:    model.AssetStatusActive,
	}
	if err := asset.Insert(); err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "insert_error", "登记源素材失败: "+err.Error())
		return
	}
	common.SysLog(fmt.Sprintf("[SourceAsset] user %d uploaded source asset %d (%s)", userId, asset.ID, objectKey))
	c.JSON(http.StatusOK, asset)
}

// normalizeAssetType 未显式指定时按文件扩展名推断素材类型。
func normalizeAssetType(assetType string, filename string) string {
	if assetType != "" {
		return assetType
	}
	lower := strings.ToLower(filename)
	switch {
	case strings.HasSuffix(lower, ".mp4"), strings.HasSuffix(lower, ".mov"), strings.HasSuffix(lower, ".webm"):
		return model.AssetTypeVideo
	case strings.HasSuffix(lower, ".mp3"), strings.HasSuffix(lower, ".wav"), strings.HasSuffix(lower, ".m4a"):
		return model.AssetTypeAudio
	default:
		return model.AssetTypeImage
	}
}

// ListSourceAssets 按 start_idx 列出当前用户的源素材。仅 view=originals 查询原件，
// 其他请求保留原有的每页 100 条及渠道同步状态。
func ListSourceAssets(c *gin.Context) {
	userId := c.GetInt("id")
	startIdx, _ := strconv.Atoi(c.Query("start_idx"))
	if startIdx < 0 {
		startIdx = 0
	}
	if c.Query("view") == "originals" {
		assetType := strings.TrimSpace(c.Query("asset_type"))
		if assetType != "" && !model.IsValidAssetType(assetType) {
			sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "asset_type 必须为 Image/Video/Audio")
			return
		}
		keyword := strings.TrimSpace(c.Query("keyword"))
		page, err := model.ListOriginalSourceAssets(c.Request.Context(), userId, startIdx, assetType, keyword)
		if err != nil {
			common.SysError(fmt.Sprintf("[SourceAsset] originals query failed user_id=%d start_idx=%d error_type=%T", userId, startIdx, err))
			sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", "查询原始素材失败")
			return
		}
		c.JSON(http.StatusOK, page)
		return
	}
	assets, err := model.GetUserSourceAssets(userId, startIdx, 100)
	if err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", err.Error())
		return
	}

	type sourceAssetWithChannels struct {
		*model.SourceAsset
		Channels []*model.Asset `json:"channels"`
	}
	result := make([]sourceAssetWithChannels, 0, len(assets))
	for _, a := range assets {
		channels, err := model.GetUserSourceAssetCopies(userId, a.ID)
		if err != nil {
			channels = nil
		}
		result = append(result, sourceAssetWithChannels{SourceAsset: a, Channels: channels})
	}
	c.JSON(http.StatusOK, gin.H{"assets": result})
}

// GetSourceAsset 查询单个源素材及其渠道副本。
func GetSourceAsset(c *gin.Context) {
	userId := c.GetInt("id")
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "无效的素材 ID")
		return
	}
	asset, err := model.GetSourceAssetById(id)
	if err != nil || asset.UserID != userId {
		sourceAssetJSONError(c, http.StatusNotFound, "not_found", "素材不存在")
		return
	}
	channels, _ := model.GetUserSourceAssetCopies(userId, asset.ID)
	c.JSON(http.StatusOK, gin.H{"asset": asset, "channels": channels})
}

// DeleteSourceAsset 删除源素材登记（渠道副本与上游素材保留）。
func DeleteSourceAsset(c *gin.Context) {
	userId := c.GetInt("id")
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "无效的素材 ID")
		return
	}
	if err := model.DeleteSourceAssetById(id, userId); err != nil {
		sourceAssetJSONError(c, http.StatusNotFound, "not_found", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

type syncSourceAssetRequest struct {
	SourceAssetId int64 `json:"source_asset_id"`
	ChannelIds    []int `json:"channel_ids"` // 空 = 全部启用素材协议的渠道
}

// SyncSourceAsset 将源素材同步到指定渠道（空数组 = 全部渠道）。
// 用户可同步自己的素材；重复同步已 active 的渠道会被幂等跳过。
func SyncSourceAsset(c *gin.Context) {
	userId := c.GetInt("id")
	var req syncSourceAssetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "请求体无效: "+err.Error())
		return
	}
	if req.SourceAssetId <= 0 {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "source_asset_id 必填")
		return
	}

	asset, err := model.GetSourceAssetById(req.SourceAssetId)
	if err != nil {
		sourceAssetJSONError(c, http.StatusNotFound, "not_found", "源素材不存在")
		return
	}
	// 所有权校验：非管理员只能同步自己的素材
	if asset.UserID != userId {
		sourceAssetJSONError(c, http.StatusForbidden, "forbidden", "无权操作他人素材")
		return
	}

	channels, err := availableAssetChannels(userId)
	if err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", err.Error())
		return
	}
	allowed := make([]int, 0, len(channels))
	for _, ch := range channels {
		allowed = append(allowed, ch.Id)
	}
	if len(req.ChannelIds) == 0 {
		req.ChannelIds = allowed
	}
	for _, id := range req.ChannelIds {
		if !slices.Contains(allowed, id) {
			sourceAssetJSONError(c, http.StatusForbidden, "forbidden", "渠道不可用")
			return
		}
	}
	results := make([]service.SyncResult, 0)
	if len(req.ChannelIds) > 0 {
		results = service.SyncSourceAssetToChannels(req.SourceAssetId, req.ChannelIds)
	}
	c.JSON(http.StatusOK, gin.H{"sync_tasks": results})
}

type ensureSourceAssetRequest struct {
	SourceAssetId int64  `json:"source_asset_id"`
	Model         string `json:"model"`
	Group         string `json:"group"`
	// Resolution 可选：与视频提交保持同一套挑渠道语义，让预热把副本同步到
	// 提交时真正会选中的渠道；为空时不按分辨率过滤。
	Resolution string `json:"resolution"`
}

// EnsureSourceAsset 智能素材预热：按视频提交同一套解析逻辑挑选渠道，
// 必要时现场触发同步，返回副本当前状态（active/pending/failed）。
// 前端在 @ 选中 yun 素材、或切换模型/分组后调用，让提交前副本尽量已过审。
func EnsureSourceAsset(c *gin.Context) {
	userId := c.GetInt("id")
	var req ensureSourceAssetRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "请求体无效: "+err.Error())
		return
	}
	if req.SourceAssetId <= 0 || strings.TrimSpace(req.Model) == "" {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "source_asset_id 与 model 必填")
		return
	}

	// 内部解析引用：沿用旧版 yun-<id> 即可（ResolveSourceAssetRef 兼容），无需查 ref_id。
	groups := ensureCandidateGroups(userId, req.Group)
	if len(groups) == 0 {
		sourceAssetJSONError(c, http.StatusForbidden, "forbidden", "分组不可用")
		return
	}
	ref := service.LegacySmartAssetRefPrefix + strconv.FormatInt(req.SourceAssetId, 10)
	resolutions, channelId, err := service.ResolveSmartAssetRefs(userId, []string{ref}, req.Model, groups, req.Resolution)
	if err != nil {
		status := http.StatusBadRequest
		var smartErr *service.SmartAssetError
		if errors.As(err, &smartErr) && smartErr.Kind == service.SmartAssetNotFound {
			status = http.StatusNotFound
		}
		sourceAssetJSONError(c, status, "ensure_failed", err.Error())
		return
	}
	res := resolutions[0]
	c.JSON(http.StatusOK, gin.H{
		"status":            res.Status,
		"channel_id":        channelId,
		"upstream_asset_id": res.UpstreamAssetId,
	})
}

// ensureCandidateGroups 展开预热的候选分组：显式分组直接用；
// 空或 auto 按用户自动分组列表（与 Distribute 的选择语义一致）。
func ensureCandidateGroups(userId int, group string) []string {
	userGroup, err := model.GetUserGroup(userId, false)
	if err != nil || userGroup == "" {
		return nil
	}
	if group == "" {
		group = userGroup
	}
	if group == "auto" {
		return service.GetUserAutoGroup(userGroup)
	}
	if group != userGroup && !service.GroupInUserUsableGroups(userGroup, group) {
		return nil
	}
	return []string{group}
}

// GetSourceAssetSyncStatus 查询源素材在各渠道的同步状态汇总。
func GetSourceAssetSyncStatus(c *gin.Context) {
	id, err := strconv.ParseInt(c.Query("source_asset_id"), 10, 64)
	if err != nil || id <= 0 {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "source_asset_id 必填")
		return
	}
	if asset, err := model.GetSourceAssetById(id); err != nil || asset.UserID != c.GetInt("id") {
		sourceAssetJSONError(c, http.StatusNotFound, "not_found", "源素材不存在")
		return
	}
	channels, err := model.GetUserSourceAssetCopies(c.GetInt("id"), id)
	if err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"channels": channels})
}
