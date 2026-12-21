package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

var upstreamAssetID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

var creativeAssetURI = regexp.MustCompile(`asset://[a-zA-Z0-9_-]+`)

var ErrCreativeAssetNotReady = errors.New("素材审核未完成或未通过")

type creativeAssetEnvelope struct {
	Code int `json:"code"`
	Data struct {
		ID          string `json:"Id"`
		GroupID     string `json:"GroupId"`
		ProjectName string `json:"ProjectName"`
		Status      string `json:"Status"`
		URL         string `json:"URL"`
	} `json:"data"`
}

// RegisterCreativeChannelAsset registers an owned source or explicit URL with
// a user's configured external video service using the gateway asset protocol.
func RegisterCreativeChannelAsset(ctx context.Context, userID int, cfg modelclient.Config, source *model.SourceAsset) (*model.Asset, error) {
	return registerCreativeAsset(ctx, userID, cfg, source, false)
}

// SubmitCreativeAssetReview 仅站点统一视频渠道的主动送审允许重试，生成任务与旧同步协议不自动重提。
func SubmitCreativeAssetReview(ctx context.Context, userID int, cfg modelclient.Config, source *model.SourceAsset) (*model.Asset, error) {
	if cfg.ServiceID != model.ChannelServiceID || cfg.CredentialVersion <= 0 {
		return nil, model.ErrChannelModel
	}
	return registerCreativeAsset(ctx, userID, cfg, source, true)
}

// registerCreativeAsset 复用同一原件、同一凭证的审核记录。仅明确重审时才能替换失败或失效的副本。
func registerCreativeAsset(ctx context.Context, userID int, cfg modelclient.Config, source *model.SourceAsset, manual bool) (*model.Asset, error) {
	if strings.HasSuffix(cfg.BaseURL, "/v1") {
		cfg.BaseURL = strings.TrimSuffix(cfg.BaseURL, "/v1")
	}
	if source.UserID != userID {
		return nil, gorm.ErrRecordNotFound
	}
	if source.ID == 0 {
		return registerVideoAsset(ctx, cfg, source, "web")
	}
	// 步骤1。首次送审与自动登记共用同一个请求，明确的失败重试与自动查询分开合并。
	key := fmt.Sprintf("smart/%d/%d/%d/%d", userID, cfg.ServiceID, cfg.CredentialVersion, source.ID)
	if manual {
		existing, err := model.GetAssetBySourceAndChannel(source.ID, cfg.ServiceID)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		if err == nil {
			if existing.UserID != userID {
				return nil, gorm.ErrRecordNotFound
			}
			if existing.CredentialVersion == cfg.CredentialVersion && existing.Status != model.AssetStatusFailed {
				return existing, nil
			}
			key += "/retry"
		}
	}
	// 步骤2。同一用户、凭证和原件共享一次上游登记，合并后再查一次，避免重复送审。
	value, err, _ := compatAssetUploads.Do(key, func() (any, error) {
		existing, err := model.GetAssetBySourceAndChannel(source.ID, cfg.ServiceID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return uploadCreativeAsset(ctx, userID, cfg, source, "web", nil)
		}
		if err != nil {
			return nil, err
		}
		if existing.UserID != userID {
			return nil, gorm.ErrRecordNotFound
		}
		changed := existing.CredentialVersion != cfg.CredentialVersion
		if manual && (changed || existing.Status == model.AssetStatusFailed) {
			return uploadCreativeAsset(ctx, userID, cfg, source, "web", existing)
		}
		if changed {
			return nil, errors.New("素材副本对应的服务凭证已变更，请删除原副本后重新同步")
		}
		if !manual && existing.Status == model.AssetStatusPending {
			return RefreshCreativeChannelAsset(ctx, cfg, existing)
		}
		return existing, nil
	})
	if err != nil {
		return nil, err
	}
	result := *value.(*model.Asset)
	return &result, nil
}

// RegisterCompatAsset merges concurrent retries without keeping a SQL lock
// across a network call. Repeated successful URL registrations reuse the copy.
var compatAssetUploads singleflight.Group

func RegisterCompatAsset(ctx context.Context, cfg modelclient.Config, source *model.SourceAsset) (*model.Asset, error) {
	return registerVideoAsset(ctx, cfg, source, "api")
}

// registerVideoAsset 的客户端来自受理入口；复用已有副本时不重写原始来源。
func registerVideoAsset(ctx context.Context, cfg modelclient.Config, source *model.SourceAsset, client string) (*model.Asset, error) {
	key := fmt.Sprintf("%d/%d/%d/%s/%x/%x", source.UserID, cfg.ServiceID, cfg.CredentialVersion, source.AssetType, sha256.Sum256([]byte(source.SourceURL)), sha256.Sum256([]byte(source.Name)))
	value, err, _ := compatAssetUploads.Do(key, func() (any, error) {
		a, err := model.FindRegisteredVideoAsset(ctx, source.UserID, cfg.ServiceID, cfg.CredentialVersion, source)
		if err == nil {
			return a, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		cfg.BaseURL = strings.TrimSuffix(cfg.BaseURL, "/v1")
		return uploadCreativeAsset(ctx, source.UserID, cfg, source, client, nil)
	})
	if err != nil {
		return nil, err
	}
	result := *value.(*model.Asset)
	return &result, nil
}

// CreativeAssetPath 统一站点渠道的素材注册和查询前缀，保留旧个人服务的原有路径。
func CreativeAssetPath(cfg modelclient.Config) string {
	if cfg.ServiceID == model.ChannelServiceID {
		return "/v1/api/assets/"
	}
	return "/api/assets/"
}

// uploadCreativeAsset 使用视频凭据登记素材，取得有效上游编号后才落库或替换指定的旧审核记录。
func uploadCreativeAsset(ctx context.Context, userID int, cfg modelclient.Config, source *model.SourceAsset, client string, previous *model.Asset) (*model.Asset, error) {
	var response creativeAssetEnvelope
	err := modelclient.PostJSON(ctx, cfg, CreativeAssetPath(cfg)+"upload", map[string]string{
		"url": source.SourceURL, "asset_type": source.AssetType, "name": source.Name,
	}, &response, "")
	if err != nil {
		return nil, err
	}
	if response.Code != 0 || len(response.Data.ID) > 191 || !upstreamAssetID.MatchString(response.Data.ID) {
		return nil, errors.New("模型服务未返回有效素材编号")
	}
	a := &model.Asset{UserID: userID, ChannelID: cfg.ServiceID, CredentialVersion: cfg.CredentialVersion,
		AssetID: response.Data.ID, Name: source.Name, AssetType: source.AssetType,
		Status: model.AssetStatusPending, SourceURL: source.SourceURL, GroupID: response.Data.GroupID, ProjectName: response.Data.ProjectName}
	if source.ID > 0 {
		a.SourceAssetId = &source.ID
	} else {
		return model.SaveRegisteredVideoAsset(ctx, a, client)
	}
	if previous != nil {
		err = model.RetrySourceReview(ctx, previous, a)
	} else {
		err = a.Insert()
	}
	if err != nil {
		return nil, err
	}
	return a, nil
}

// RefreshCreativeChannelAsset retrieves current review status from the service
// account that registered the copy.
func RefreshCreativeChannelAsset(ctx context.Context, cfg modelclient.Config, a *model.Asset) (*model.Asset, error) {
	if strings.HasSuffix(cfg.BaseURL, "/v1") {
		cfg.BaseURL = strings.TrimSuffix(cfg.BaseURL, "/v1")
	}
	if a.ChannelID != cfg.ServiceID || a.CredentialVersion != cfg.CredentialVersion {
		return nil, gorm.ErrRecordNotFound
	}
	var response creativeAssetEnvelope
	if err := modelclient.GetJSON(ctx, cfg, CreativeAssetPath(cfg)+url.PathEscape(a.AssetID), &response); err != nil {
		return nil, err
	}
	if response.Code != 0 || (response.Data.ID != "" && response.Data.ID != a.AssetID) {
		return nil, errors.New("素材审核状态查询失败")
	}
	status := model.AssetStatusPending
	switch strings.ToLower(strings.TrimSpace(response.Data.Status)) {
	case "active", "success", "succeeded", "completed":
		status = model.AssetStatusActive
	case "failed", "error", "expired":
		status = model.AssetStatusFailed
	}
	if err := model.CompleteAssetReview(a, status, response.Data.URL, "", ""); err != nil {
		return nil, err
	}
	return a, nil
}

// ResolveCreativeVideoAssets keeps video generation on the configured model
// service and uses only active copies belonging to that user and credential.
func ResolveCreativeVideoAssets(ctx context.Context, userID int, cfg modelclient.Config, input any) (json.RawMessage, error) {
	body, err := common.Marshal(input)
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	var resolveErr error
	body = creativeAssetURI.ReplaceAllFunc(body, func(raw []byte) []byte {
		ref := strings.TrimPrefix(string(raw), "asset://")
		if resolveErr != nil {
			return raw
		}
		if value, found := refs[ref]; found {
			return []byte("asset://" + value)
		}
		var asset *model.Asset
		if IsCreativeSourceRef(ref) {
			var source *model.SourceAsset
			source, resolveErr = LoadCreativeSourceRef(ref, userID)
			if resolveErr == nil {
				asset, resolveErr = RegisterCreativeChannelAsset(ctx, userID, cfg, source)
			}
		} else {
			asset, resolveErr = OwnedVideoAsset(ctx, userID, cfg, ref)
		}
		if resolveErr != nil {
			return raw
		}
		if !upstreamAssetID.MatchString(asset.AssetID) {
			resolveErr = errors.New("上游素材编号无效")
			return raw
		}
		if asset.Status != model.AssetStatusActive {
			resolveErr = ErrCreativeAssetNotReady
			return raw
		}
		refs[ref] = asset.AssetID
		return []byte("asset://" + asset.AssetID)
	})
	return body, resolveErr
}

// IsCreativeSourceRef 精确识别源素材，不将匹配前缀的普通渠道 ID 误判为源素材。
func IsCreativeSourceRef(ref string) bool {
	return sourceAssetURI.FindString("asset://"+ref) == "asset://"+ref
}

// OwnedVideoAsset only accepts the caller's service and current credential.
// Independent Ark assets require an explicit video-service mapping.
func OwnedVideoAsset(ctx context.Context, userID int, cfg modelclient.Config, ref string) (*model.Asset, error) {
	if !upstreamAssetID.MatchString(ref) || len(ref) > 191 {
		return nil, gorm.ErrRecordNotFound
	}
	a, err := model.GetAssetByChannelAndAssetID(cfg.ServiceID, ref)
	if errors.Is(err, gorm.ErrRecordNotFound) && ArkVideoServiceAllowed(cfg) {
		a, err = model.GetAssetByChannelAndAssetID(ArkChannelID(), ref)
		if err != nil || a.UserID != userID || a.AssetID != ref {
			return nil, gorm.ErrRecordNotFound
		}
		if a.Status == model.AssetStatusPending {
			err = RefreshArkAsset(ctx, a)
		}
		return a, err
	}
	if err != nil || a.UserID != userID || a.AssetID != ref || a.CredentialVersion != cfg.CredentialVersion {
		return nil, gorm.ErrRecordNotFound
	}
	if a.Status == model.AssetStatusPending {
		_, err = RefreshCreativeChannelAsset(ctx, cfg, a)
	}
	return a, err
}

// LoadCreativeSourceRef 解析旧数字和新稳定引用，隐藏他人素材是否存在。
func LoadCreativeSourceRef(ref string, userID int) (*model.SourceAsset, error) {
	var source *model.SourceAsset
	var err error
	if id, legacy := strings.CutPrefix(ref, "yun-"); legacy {
		var number int64
		number, err = strconv.ParseInt(id, 10, 64)
		if err == nil {
			source, err = model.GetSourceAssetById(number)
		}
	} else {
		source, err = model.GetSourceAssetByRefId(ref)
	}
	if err != nil || source == nil || source.UserID != userID {
		return nil, gorm.ErrRecordNotFound
	}
	return source, nil
}

// PollCreativeAssetStatuses updates pending copies using the existing creative worker lease.
func PollCreativeAssetStatuses() {
	const batch = 100
	var afterID int64
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		assets, err := model.PendingAssetsAfter(afterID, batch)
		if err != nil {
			common.SysError("query pending creative assets: " + err.Error())
			continue
		}
		afterID = 0
		if len(assets) == batch {
			afterID = assets[len(assets)-1].ID
		}
		for _, asset := range assets {
			if asset.ChannelID < 0 {
				if asset.ChannelID == ArkChannelID() {
					_ = RefreshArkAsset(context.Background(), asset)
				}
				continue
			}
			cfg, err := model.CreativeModelServiceConfig(asset.UserID, asset.ChannelID)
			if err != nil || cfg.CredentialVersion != asset.CredentialVersion {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			_, err = RefreshCreativeChannelAsset(ctx, cfg, asset)
			cancel()
			if err != nil {
				common.SysLog("creative asset review pending id=" + strconv.FormatInt(asset.ID, 10))
			}
		}
	}
}
