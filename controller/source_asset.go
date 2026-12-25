package controller

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// originalAssetView 是云端原件的网页视图。管理编号按字符串传给浏览器，避免 int64 精度丢失。
type originalAssetView struct {
	ID        int64  `json:"id,string"`
	RefID     string `json:"ref_id"`
	Name      string `json:"name"`
	AssetType string `json:"asset_type"`
	SourceURL string `json:"source_url"`
	FileSize  int64  `json:"file_size"`
	Status    string `json:"status"`
	CreatedAt int64  `json:"created_at"`
}

// originalView 让新上传与历史原件使用相同的引用规则，不回填旧库。
func originalView(a *model.SourceAsset) originalAssetView {
	ref := a.RefID
	if ref == "" {
		ref = "yun-" + strconv.FormatInt(a.ID, 10)
	}
	return originalAssetView{
		ID: a.ID, RefID: ref, Name: a.Name, AssetType: a.AssetType, SourceURL: a.SourceURL,
		FileSize: a.FileSize, Status: a.Status, CreatedAt: a.CreatedAt,
	}
}

// sourceAssetJSONError 统一的错误响应格式。
func sourceAssetJSONError(c *gin.Context, status int, typ string, msg string) {
	c.JSON(status, gin.H{
		"error": gin.H{
			"message": msg,
			"type":    typ,
		},
	})
}

// UploadSourceAsset 普通文件直接入库。指定视频型号时先预查，原件保存后额外返回对应渠道的送审结果。
func UploadSourceAsset(c *gin.Context) {
	if _, ok := common.GetTOSUploadConfig(); !ok {
		sourceAssetJSONError(c, http.StatusInternalServerError, "tos_not_configured",
			"TOS 未配置，无法上传素材；请设置 TOS_ACCESS_KEY/TOS_SECRET_KEY/TOS_BUCKET")
		return
	}

	file, fileHeader := readAssetUpload(c)
	if file == nil {
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	defer file.Close()

	assetType := strings.TrimSpace(c.PostForm("asset_type"))
	assetType = normalizeAssetType(assetType, fileHeader.Filename)
	if !model.IsValidAssetType(assetType) {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "asset_type 必须为 Image/Video/Audio")
		return
	}

	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		name = fileHeader.Filename
	}
	if len([]rune(name)) > 191 {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "素材名称过长")
		return
	}
	userId := c.GetInt("id")
	// 步骤1。历史桌面和管理令牌只有原件权限，不能借上传文件调用模型服务。
	var target *service.VideoAssetTarget
	if requested := strings.TrimSpace(cmp.Or(c.PostForm("model"), c.Query("model"))); requested != "" {
		if c.GetBool("use_access_token") || c.GetInt64("compat_credential_id") > 0 && !c.GetBool("creative_session") ||
			http.NewCrossOriginProtection().Check(c.Request) != nil {
			sourceAssetJSONError(c, http.StatusForbidden, "access_denied", "当前会话不能提交视频素材审核")
			return
		}
		cfg, err := model.ResolveCreativeModelForCall(userId, model.ChannelServiceID, requested, modelclient.CategoryVideo)
		if err != nil || cfg.ServiceID != model.ChannelServiceID {
			sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "视频型号不可用")
			return
		}
		target, err = service.PreflightVideoAsset(c.Request.Context(), cfg, cmp.Or(c.PostForm("resolution"), c.Query("resolution")))
		if err != nil {
			sourceAssetJSONError(c, http.StatusBadGateway, "review_unavailable", assetRegistrationMessage(cfg, err))
			return
		}
	}
	// 步骤2。原件与渠道审批分别保存，原件入库后始终可按原引用访问。
	origin := model.AssetOrigin{Module: "smart-assets", Type: "upload", Action: "source_upload", Client: authenticatedAssetClient(c), Key: c.GetHeader("Idempotency-Key")}
	asset, err := service.StoreAssetUpload(model.SourceAsset{
		Library: "smart", UserID: userId, Name: name, AssetType: assetType, FileSize: fileHeader.Size,
	}, origin, func() (string, error) {
		return model.StoreCanvasFile(userId, fileHeader.Size, func() (string, error) {
			publicURL, _, err := common.UploadReaderToTOS(file, fileHeader.Filename, userId, "source_assets_"+uuid.NewString())
			return publicURL, err
		})
	})
	if errors.Is(err, model.ErrCanvasStorageFull) || errors.Is(err, model.ErrCanvasStorageUnknown) {
		sourceAssetJSONError(c, http.StatusConflict, "storage_limit", err.Error())
		return
	}
	if errors.Is(err, service.ErrAssetStorage) {
		common.SysError(fmt.Sprintf("[SourceAsset] TOS upload failed (user=%d, error=%T)", userId, err))
		sourceAssetJSONError(c, http.StatusInternalServerError, "internal_error", "上传到 TOS 失败")
		return
	}
	if err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "insert_error", "登记源素材失败")
		return
	}
	common.SysLog(fmt.Sprintf("[SourceAsset] user %d uploaded source asset %d", userId, asset.ID))
	// 步骤3。送审失败仍返回已保存的原件，调用方可按原件编号继续处理，避免重复上传文件。
	if target != nil {
		ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
		defer cancel()
		copy, err := target.Register(ctx, asset, origin.Client)
		if err != nil {
			c.JSON(http.StatusBadGateway, gin.H{
				"asset": originalView(asset),
				"error": gin.H{"type": "review_failed", "message": cmp.Or(service.AssetReviewMessage(err), "提交审核失败")},
			})
			return
		}
		review := virtualReviewResult{AssetID: copy.AssetID, ChannelID: copy.ChannelID, Status: copy.Status}
		if c.Query("view") == "originals" {
			c.JSON(http.StatusOK, struct {
				originalAssetView
				Review virtualReviewResult `json:"review"`
			}{originalView(asset), review})
			return
		}
		c.JSON(http.StatusOK, struct {
			*model.SourceAsset
			Review virtualReviewResult `json:"review"`
		}{asset, review})
		return
	}
	if c.Query("view") == "originals" {
		c.JSON(http.StatusOK, originalView(asset))
		return
	}
	c.JSON(http.StatusOK, asset)
}

// normalizeAssetType 未显式指定时按文件扩展名推断素材类型。
func normalizeAssetType(assetType string, filename string) string {
	if assetType != "" {
		return model.CanonicalAssetType(assetType)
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

// ListSourceAssets 仅在网页原件视图分页筛选，其他调用保留每页 100 条及渠道同步状态。
func ListSourceAssets(c *gin.Context) {
	userId := c.GetInt("id")
	startIdx, _ := strconv.Atoi(c.Query("start_idx"))
	if startIdx < 0 {
		startIdx = 0
	}
	if c.Query("view") == "originals" {
		assetType := strings.TrimSpace(c.Query("asset_type"))
		keyword := strings.TrimSpace(c.Query("keyword"))
		if assetType != "" && !model.IsValidAssetType(assetType) || len([]rune(keyword)) > 191 {
			sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "素材类型或关键词无效")
			return
		}
		rows, total, err := model.ListOriginalSourceAssets(c.Request.Context(), userId, startIdx, assetType, keyword)
		if err != nil {
			common.SysError(fmt.Sprintf("[SourceAsset] originals query failed user=%d error_type=%T", userId, err))
			sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", "查询原件失败")
			return
		}
		page := make([]originalAssetView, len(rows))
		for i := range rows {
			page[i] = originalView(&rows[i])
		}
		c.JSON(http.StatusOK, struct {
			Assets []originalAssetView `json:"assets"`
			Total  int64               `json:"total"`
		}{page, total})
		return
	}
	assets, err := model.GetUserSourceAssets(userId, startIdx, 100)
	if err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", "查询源素材失败")
		return
	}

	type sourceAssetWithChannels struct {
		*model.SourceAsset
		Channels []*model.Asset `json:"channels"`
	}
	copies, err := model.GetUserSourceCopiesByAsset(userId, assets)
	if err != nil {
		sourceAssetJSONError(c, http.StatusInternalServerError, "query_data_error", "查询渠道副本失败")
		return
	}
	result := make([]sourceAssetWithChannels, 0, len(assets))
	for _, a := range assets {
		result = append(result, sourceAssetWithChannels{SourceAsset: a, Channels: copies[a.ID]})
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
	channels, _ := model.GetUserSourceAssetCopies(userId, asset)
	c.JSON(http.StatusOK, gin.H{"asset": asset, "channels": channels})
}

// DeleteSourceAsset 仅移除没有副本和衍生引用的本人原件登记，保留存储文件。
func DeleteSourceAsset(c *gin.Context) {
	userId := c.GetInt("id")
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "无效的素材 ID")
		return
	}
	if err := model.DeleteSourceAssetById(id, userId); err != nil {
		if errors.Is(err, model.ErrAssetReferenced) {
			sourceAssetJSONError(c, http.StatusConflict, "asset_in_use", err.Error())
			return
		}
		sourceAssetJSONError(c, http.StatusNotFound, "not_found", "素材不存在")
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}

// authenticatedAssetClient 仅供网页、受限管理和桌面凭证共用的上传接口使用。
// 记录认证入口，不依据设备或用户传来的来源声明判断。
func authenticatedAssetClient(c *gin.Context) string {
	if c.GetBool("use_access_token") {
		return "api"
	}
	if c.GetInt64("compat_credential_id") > 0 {
		return "desktop"
	}
	return "web"
}
