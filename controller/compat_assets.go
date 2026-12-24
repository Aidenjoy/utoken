package controller

import (
	"cmp"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// relayAssetJSON 保持原素材协议的业务状态和 HTTP 状态分离。
func relayAssetJSON(c *gin.Context, code int, msg string, data any) {
	body := gin.H{"code": code, "message": msg}
	if data != nil {
		body["data"] = data
	}
	c.JSON(http.StatusOK, body)
}

// relayAssetTime 按上游时间格式输出 UTC 秒。
func relayAssetTime(ts int64) string { return time.Unix(ts, 0).UTC().Format(time.RFC3339) }

// relayAssetStatus 将本地审核状态还原为视频素材状态。
func relayAssetStatus(status string) string {
	if status == model.AssetStatusActive {
		return "Active"
	}
	if status == model.AssetStatusFailed {
		return "Failed"
	}
	return "Pending"
}

// Only forward public URLs. The service never downloads arbitrary client URLs.
func validAssetURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Fragment != "" {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast()
	}
	return strings.Contains(host, ".") && !strings.ContainsAny(host, ":%\\") &&
		!strings.HasSuffix(host, ".localhost") && !strings.HasSuffix(host, ".local") && !strings.HasSuffix(host, ".internal")
}

// compatVideoAssetService 托管时只使用唯一视频服务，不扩大已有令牌的模型或服务范围。
func compatVideoAssetService(c *gin.Context) (modelclient.Config, bool) {
	if !middleware.CompatKindAllowed(c, "video") {
		relayAssetJSON(c, 1, "当前密钥没有视频素材库访问权限", nil)
		return modelclient.Config{}, false
	}
	scope := middleware.CompatServiceID(c)
	if scope == "" {
		channel, err := model.ReadChannel(c.Request.Context())
		if err != nil {
			relayAssetJSON(c, 1, "video service unavailable", nil)
			return modelclient.Config{}, false
		}
		if channel.Managed() {
			scope = strconv.Itoa(model.ChannelServiceID)
		}
	}
	id, err := strconv.Atoi(scope)
	if err != nil || id <= 0 {
		relayAssetJSON(c, 1, "video service binding required", nil)
		return modelclient.Config{}, false
	}
	cfg, err := model.CompatChannelConfig(c.Request.Context(), c.GetInt("id"), id, middleware.CompatUtokenKeyID(c), modelclient.CategoryVideo, "")
	if err != nil || !modelclient.CompatEndpoint(cfg.BaseURL) ||
		cfg.ServiceID == model.ChannelServiceID && !middleware.CompatModelAllowed(c, cfg.Model) {
		relayAssetJSON(c, 1, "video service unavailable", nil)
		return modelclient.Config{}, false
	}
	return cfg, true
}

// CompatUploadAsset 只允许当前模型令牌在绑定的服务注册远程 URL 素材。
func CompatUploadAsset(c *gin.Context) {
	cfg, ok := compatVideoAssetService(c)
	if !ok {
		return
	}
	var req struct {
		URL       string `json:"url"`
		AssetType string `json:"asset_type"`
		Name      string `json:"name"`
	}
	body, readErr := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if readErr != nil || common.Unmarshal(body, &req) != nil || !model.IsValidAssetType(req.AssetType) {
		relayAssetJSON(c, 1, "invalid request body or asset_type", nil)
		return
	}
	req.URL = strings.TrimSpace(req.URL)
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		req.Name = arkDeriveAssetName(req.URL)
	}
	if !validAssetURL(req.URL) || len([]rune(req.Name)) > 191 {
		relayAssetJSON(c, 1, "invalid asset url or name", nil)
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
	defer cancel()
	owner := c.GetInt("id")
	a, err := service.RegisterCompatAsset(ctx, cfg, &model.SourceAsset{UserID: owner, Name: req.Name, SourceURL: req.URL, AssetType: req.AssetType})
	if err != nil {
		relayAssetJSON(c, 1, cmp.Or(service.AssetReviewMessage(err), "asset registration failed"), nil)
		return
	}
	data := gin.H{"Id": a.AssetID, "GroupId": a.GroupID, "ProjectName": a.ProjectName}
	if id := a.VideoChannelID(); id > 0 {
		data["ChannelId"] = id
	}
	relayAssetJSON(c, 0, "ok", data)
}

// CompatGetAsset 返回令牌授权范围内的原件或指定服务副本。
func CompatGetAsset(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	cfg, ok := compatVideoAssetService(c)
	if !ok {
		return
	}
	owner := c.GetInt("id")
	ref := c.Param("arkAssetId")
	ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
	defer cancel()
	if service.IsCreativeSourceRef(ref) {
		// 步骤1。先验证原件归属，托管服务只查本人当前凭据下明确记录过上游渠道的副本。
		source, err := service.LoadCreativeSourceRef(ref, owner)
		if err != nil {
			relayAssetJSON(c, 1, "asset not found", nil)
			return
		}
		var copies []*model.Asset
		if cfg.ServiceID == model.ChannelServiceID {
			copies, err = model.ManagedSourceCopies(ctx, owner, cfg.CredentialVersion, source)
		} else {
			copies, err = model.GetUserSourceAssetCopies(owner, source.ID)
		}
		if err != nil {
			relayAssetJSON(c, 1, "asset query failed", nil)
			return
		}
		// 步骤2。绑定渠道只展示匹配的审核结果，未绑定时允许按已有素材归属查询，不能按预估值筛掉其他副本。
		var channel *modelclient.VideoChannel
		if cfg.ServiceID == model.ChannelServiceID && len(copies) > 0 {
			channel, err = service.PreflightAssetReview(ctx, cfg)
			if channel == nil {
				relayAssetJSON(c, 1, cmp.Or(service.AssetReviewMessage(err), "asset query failed"), nil)
				return
			}
		}
		// 步骤3。多渠道按已通过、待审、失败的顺序汇总，避免数据库返回顺序决定原件状态。
		status := "Pending"
		channels := make([]gin.H, 0, len(copies))
		for _, a := range copies {
			if a.ServiceID() != cfg.ServiceID || a.CredentialVersion != cfg.CredentialVersion {
				continue
			}
			if cfg.ServiceID == model.ChannelServiceID && !matchesVideoChannel(a, channel) {
				continue
			}
			if a.Status == model.AssetStatusPending {
				_, _ = service.RefreshCreativeChannelAsset(ctx, cfg, a)
			}
			current := relayAssetStatus(a.Status)
			if len(channels) == 0 || current == "Active" || status == "Failed" {
				status = current
			}
			channels = append(channels, gin.H{"ChannelId": a.ChannelID, "AssetId": a.AssetID, "Status": current})
		}
		// 原件可能来自未设置 ref_id 的旧库。仅在响应中复用已鉴权的旧编号。
		publicRef := source.RefID
		if publicRef == "" {
			publicRef = ref
		}
		relayAssetJSON(c, 0, "ok", gin.H{
			"Id": publicRef, "Name": source.Name, "AssetType": source.AssetType, "Status": status, "Smart": true,
			"URL": source.SourceURL, "CreateTime": relayAssetTime(source.CreatedAt), "UpdateTime": relayAssetTime(source.UpdatedAt), "Channels": channels,
		})
		return
	}
	a, err := service.OwnedVideoAsset(ctx, owner, cfg, ref)
	if a == nil {
		relayAssetJSON(c, 1, cmp.Or(service.AssetReviewMessage(err), "asset not found"), nil)
		return
	}
	data := gin.H{
		"Id": a.AssetID, "Name": a.Name, "GroupId": a.GroupID, "ProjectName": a.ProjectName,
		"AssetType": a.AssetType, "Status": relayAssetStatus(a.Status), "URL": a.PreviewURL,
		"CreateTime": relayAssetTime(a.CreatedAt), "UpdateTime": relayAssetTime(a.UpdatedAt),
	}
	if id := a.VideoChannelID(); id > 0 {
		data["ChannelId"] = id
	}
	relayAssetJSON(c, 0, "ok", data)
}
