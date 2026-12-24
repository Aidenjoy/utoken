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

// compatVideoAssetService 按令牌作用域区分原件操作与模型调用。纯原件操作不需要上游凭据。
func compatVideoAssetService(c *gin.Context, requested, resolution string, original bool) (modelclient.Config, bool) {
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
	// 步骤1。直接入库和查原件不能因为视频渠道未绑定而失败。旧个人服务仍使用原来的直传协议。
	utokenID := middleware.CompatUtokenKeyID(c)
	if id == model.ChannelServiceID && original && requested == "" && middleware.CompatLibraryKey(c) {
		return modelclient.Config{ServiceID: id, CredentialVersion: utokenID}, true
	}
	// 步骤2。指定型号时使用同一令牌的目录和规格权限，不允许客户端指定真实渠道。
	if requested != "" && !middleware.CompatVideoAllowed(c, requested, resolution) {
		relayAssetJSON(c, 1, "当前密钥没有此视频模型或规格的访问权限", nil)
		return modelclient.Config{}, false
	}
	cfg, err := model.CompatCatalogConfig(c.Request.Context(), c.GetInt("id"), id, utokenID, modelclient.CategoryVideo, requested)
	if err != nil || !modelclient.CompatEndpoint(cfg.BaseURL) ||
		cfg.ServiceID == model.ChannelServiceID && requested == "" && !middleware.CompatModelAllowed(c, cfg.Model) {
		relayAssetJSON(c, 1, "video service unavailable", nil)
		return modelclient.Config{}, false
	}
	return cfg, true
}

// CompatUploadAsset 只登记无型号的库原件，指定视频型号后才预查并准备对应渠道的副本。
func CompatUploadAsset(c *gin.Context) {
	// 步骤1。仅接受公网地址和素材信息，渠道由服务端解析。
	var req struct {
		Model      string `json:"model"`
		Resolution string `json:"resolution"`
		URL        string `json:"url"`
		AssetType  string `json:"asset_type"`
		Name       string `json:"name"`
	}
	body, readErr := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if readErr != nil || common.Unmarshal(body, &req) != nil || !model.IsValidAssetType(req.AssetType) {
		relayAssetJSON(c, 1, "invalid request body or asset_type", nil)
		return
	}
	req.Model = strings.TrimSpace(cmp.Or(req.Model, c.Query("model")))
	req.Resolution = strings.TrimSpace(cmp.Or(req.Resolution, c.Query("resolution")))
	req.URL = strings.TrimSpace(req.URL)
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		req.Name = arkDeriveAssetName(req.URL)
	}
	if !validAssetURL(req.URL) || len([]rune(req.Name)) > 191 {
		relayAssetJSON(c, 1, "invalid asset url or name", nil)
		return
	}
	cfg, ok := compatVideoAssetService(c, req.Model, req.Resolution, true)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
	defer cancel()
	source := &model.SourceAsset{UserID: c.GetInt("id"), Name: req.Name, SourceURL: req.URL, AssetType: req.AssetType}
	// 步骤2。无型号直接返回本人原件的稳定引用，不将本地通过状态写入渠道审核记录。
	if cfg.ServiceID == model.ChannelServiceID && req.Model == "" {
		original, err := model.RegisterLibraryURL(ctx, source, "api")
		if err != nil {
			relayAssetJSON(c, 1, "asset registration failed", nil)
			return
		}
		relayAssetJSON(c, 0, "ok", gin.H{
			"Id": originalView(original).RefID, "Name": original.Name, "AssetType": original.AssetType, "Smart": true, "Status": "Active",
		})
		return
	}
	// 步骤3。独立送审返回真实审核状态，生成接口会等待未完成的审核。
	a, err := service.RegisterVideoModelAsset(ctx, cfg, source, req.Resolution, "api")
	if err != nil {
		relayAssetJSON(c, 1, cmp.Or(service.AssetReviewMessage(err), "asset registration failed"), nil)
		return
	}
	data := gin.H{"Id": a.AssetID, "GroupId": a.GroupID, "ProjectName": a.ProjectName, "Status": relayAssetStatus(a.Status)}
	if id := a.VideoChannelID(); id > 0 {
		data["ChannelId"] = id
	}
	relayAssetJSON(c, 0, "ok", data)
}

// CompatGetAsset 返回令牌授权范围内的原件或指定服务副本。
func CompatGetAsset(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	ref := c.Param("arkAssetId")
	requested := strings.TrimSpace(c.Query("model"))
	resolution := strings.TrimSpace(c.Query("resolution"))
	cfg, ok := compatVideoAssetService(c, requested, resolution, service.IsCreativeSourceRef(ref))
	if !ok {
		return
	}
	owner := c.GetInt("id")
	ctx, cancel := context.WithTimeout(c.Request.Context(), modelclient.Timeout())
	defer cancel()
	var target *service.VideoAssetTarget
	if requested != "" {
		var err error
		target, err = service.PreflightVideoAsset(ctx, cfg, resolution)
		if err != nil {
			relayAssetJSON(c, 1, cmp.Or(service.AssetReviewMessage(err), "asset query failed"), nil)
			return
		}
	}
	if service.IsCreativeSourceRef(ref) {
		// 步骤1。先验证原件归属，托管服务只查本人当前凭据下明确记录过上游渠道的副本。
		source, err := service.LoadCreativeSourceRef(ref, owner)
		if err != nil {
			relayAssetJSON(c, 1, "asset not found", nil)
			return
		}
		// 步骤2。原件在入库后即为可用。只有明确按型号查询时才用预查渠道的审核状态作为顶层状态。
		var copies []*model.Asset
		status := relayAssetStatus(source.Status)
		switch {
		case cfg.ServiceID != model.ChannelServiceID:
			copies, err = model.GetUserSourceAssetCopies(owner, source)
			status = "Pending"
		case target != nil:
			var a *model.Asset
			a, err = model.FindManagedVideoCopy(ctx, owner, cfg.CredentialVersion, target.ChannelID(), source)
			if a != nil {
				copies = append(copies, a)
			}
			status = "Pending"
		case middleware.CompatLibraryKey(c):
			// 无型号只读本人当前凭据下的本地快照，不触发远程查询或送审。
			if cfg.CredentialVersion == 0 {
				if channel, readErr := model.ReadChannel(ctx); readErr == nil {
					cfg.CredentialVersion = channel.Catalogs[modelclient.CategoryVideo].CredentialVersion
				}
			}
			if cfg.CredentialVersion > 0 {
				copies, err = model.ManagedSourceCopies(ctx, owner, cfg.CredentialVersion, 0, source)
			}
		}
		if err != nil {
			relayAssetJSON(c, 1, "asset query failed", nil)
			return
		}
		// 步骤3。只刷新指定模型的副本或旧个人服务副本，避免待审和失败覆盖原件的可用状态。
		channels := make([]gin.H, 0, len(copies))
		for _, a := range copies {
			if a.ServiceID() != cfg.ServiceID || a.CredentialVersion != cfg.CredentialVersion {
				continue
			}
			if requested != "" || cfg.ServiceID != model.ChannelServiceID {
				if a.Status == model.AssetStatusPending {
					_, _ = service.RefreshCreativeChannelAsset(ctx, cfg, a)
				}
				status = relayAssetStatus(a.Status)
			}
			channels = append(channels, gin.H{"ChannelId": a.ChannelID, "AssetId": a.AssetID, "Status": relayAssetStatus(a.Status)})
		}
		relayAssetJSON(c, 0, "ok", gin.H{
			"Id": originalView(source).RefID, "Name": source.Name, "AssetType": source.AssetType, "Status": status, "Smart": true,
			"URL": source.SourceURL, "CreateTime": relayAssetTime(source.CreatedAt), "UpdateTime": relayAssetTime(source.UpdatedAt), "Channels": channels,
		})
		return
	}
	a, err := service.OwnedVideoAsset(ctx, owner, cfg, ref, target)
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
