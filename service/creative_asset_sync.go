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

// creativeAssetEnvelope 保留业务码是否存在，以便严格校验托管协议并兼容旧个人服务。
type creativeAssetEnvelope struct {
	Code *int `json:"code"`
	Data struct {
		ID          string `json:"Id"`
		ChannelID   int    `json:"ChannelId"`
		Channel     int    `json:"channel_id"`
		GroupID     string `json:"GroupId"`
		ProjectName string `json:"ProjectName"`
		Status      string `json:"Status"`
		URL         string `json:"URL"`
	} `json:"data"`
}

// accepted 仅托管协议要求显式成功码。上游若返回了渠道号，必须与本次登记或查询一致。
func (r creativeAssetEnvelope) accepted(serviceID, channel int) bool {
	if serviceID != model.ChannelServiceID {
		return r.Code == nil || *r.Code == 0
	}
	return r.Code != nil && *r.Code == 0 && (r.Data.ChannelID == 0 || r.Data.ChannelID == channel) &&
		(r.Data.Channel == 0 || r.Data.Channel == channel)
}

// PreflightAssetReview 使用当前视频型号查询手动送审资格。不可上传时仍返回渠道供列表判断已审副本。
func PreflightAssetReview(ctx context.Context, cfg modelclient.Config) (*modelclient.VideoChannel, error) {
	if cfg.ServiceID != model.ChannelServiceID || cfg.CredentialVersion <= 0 || !modelclient.IsSeedanceModel(cfg.Model) {
		return nil, model.ErrChannelModel
	}
	route, err := modelclient.PreflightVideoChannel(ctx, cfg, "")
	if err != nil {
		return nil, err
	}
	return route, canRegisterAsset(route)
}

// canRegisterAsset 预估渠道不锁定上游。仅已绑定且支持上传的渠道可以新增或重审。
func canRegisterAsset(route *modelclient.VideoChannel) error {
	if route == nil || route.Source != "bound" || route.BindingRequired || route.ChannelID <= 0 || route.ChannelID == model.ChannelServiceID {
		return errReviewBinding
	}
	if !route.AssetUploadEnabled {
		return errReviewDisabled
	}
	return nil
}

// RegisterCreativeChannelAsset 用当前服务登记本人原件或直传地址，旧同步入口不自动重试失败的副本。
func RegisterCreativeChannelAsset(ctx context.Context, userID int, cfg modelclient.Config, source *model.SourceAsset) (*model.Asset, error) {
	return registerCreativeAsset(ctx, userID, cfg, source, nil, "web", false)
}

// SubmitCreativeAssetReview 仅站点统一视频渠道的主动送审允许重试失败或失效的副本。
func SubmitCreativeAssetReview(ctx context.Context, userID int, cfg modelclient.Config, source *model.SourceAsset) (*model.Asset, error) {
	if cfg.ServiceID != model.ChannelServiceID || cfg.CredentialVersion <= 0 {
		return nil, model.ErrChannelModel
	}
	return registerCreativeAsset(ctx, userID, cfg, source, nil, "web", true)
}

// RegisterCompatAsset 只接受兼容接口已验证的直传链接，保留首次登记的客户端来源。
func RegisterCompatAsset(ctx context.Context, cfg modelclient.Config, source *model.SourceAsset) (*model.Asset, error) {
	if source == nil || source.ID != 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return registerCreativeAsset(ctx, source.UserID, cfg, source, nil, "api", false)
}

var compatAssetUploads singleflight.Group

// registerCreativeAsset 使用本次生成已预查的渠道。独立送审自行预查，个人服务维持原服务号。
func registerCreativeAsset(ctx context.Context, userID int, cfg modelclient.Config, source *model.SourceAsset, route *modelclient.VideoChannel, client string, manual bool) (*model.Asset, error) {
	if source == nil || userID <= 0 || source.UserID != userID || source.ID < 0 {
		return nil, gorm.ErrRecordNotFound
	}
	// 步骤1。渠道必须来自使用本次服务凭据的预查，不能从请求参数指定或用服务号代替。
	channel := cfg.ServiceID
	if cfg.ServiceID == model.ChannelServiceID {
		if !model.IsValidAssetType(source.AssetType) || source.ID > 0 && source.Status != model.AssetStatusActive ||
			!channelMediaURL(source.SourceURL, strings.ToLower(source.AssetType), false) || strings.HasPrefix(source.SourceURL, "data:") ||
			model.ValidateAssetOwnerURL(userID, source.SourceURL) != nil {
			return nil, errReviewSource
		}
		if route == nil {
			var err error
			route, err = PreflightAssetReview(ctx, cfg)
			if err != nil {
				return nil, err
			}
		} else if err := canRegisterAsset(route); err != nil {
			return nil, err
		}
		channel = route.ChannelID
	}
	cfg.BaseURL = strings.TrimSuffix(strings.TrimRight(cfg.BaseURL, "/"), "/v1")

	// 步骤2。合并同一原件的并发登记。仅明确重审失败或失效的记录时，避免与普通生成共用结果。
	key := fmt.Sprintf("%d/%d/%d/%d/%d", userID, cfg.ServiceID, channel, cfg.CredentialVersion, source.ID)
	if source.ID == 0 {
		key += fmt.Sprintf("/%s/%x", source.AssetType, sha256.Sum256([]byte(source.SourceURL)))
		if cfg.ServiceID != model.ChannelServiceID {
			key += fmt.Sprintf("/%x", sha256.Sum256([]byte(source.Name)))
		}
	} else if manual {
		old, err := model.GetManagedSourceCopy(ctx, userID, source.ID, channel)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		if old != nil && (old.Status == model.AssetStatusFailed || old.CredentialVersion != cfg.CredentialVersion) {
			key += "/retry"
		}
	}
	value, err, _ := compatAssetUploads.Do(key, func() (any, error) {
		var existing *model.Asset
		var err error
		switch {
		case source.ID == 0:
			existing, err = model.FindRegisteredVideoAsset(ctx, userID, cfg.ServiceID, channel, cfg.CredentialVersion, source)
		case cfg.ServiceID == model.ChannelServiceID:
			existing, err = model.GetManagedSourceCopy(ctx, userID, source.ID, channel)
		default:
			existing, err = model.GetAssetBySourceAndChannel(source.ID, channel)
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return uploadCreativeAsset(ctx, userID, cfg, channel, source, client, nil)
		}
		if err != nil {
			return nil, err
		}
		if existing.UserID != userID || existing.ServiceID() != cfg.ServiceID || existing.ChannelID != channel {
			return nil, gorm.ErrRecordNotFound
		}
		if cfg.ServiceID == model.ChannelServiceID && (existing.AssetType != source.AssetType || existing.SourceURL != source.SourceURL) {
			return nil, errReviewSource
		}
		// 步骤3。普通生成复用待审记录。原件的凭据发生变化或被拒绝时仅允许主动重审。
		changed := existing.CredentialVersion != cfg.CredentialVersion
		if manual && (changed || existing.Status == model.AssetStatusFailed) {
			return uploadCreativeAsset(ctx, userID, cfg, channel, source, client, existing)
		}
		if changed {
			return nil, errReviewCredential
		}
		if source.ID > 0 && !manual && existing.Status == model.AssetStatusPending {
			return RefreshCreativeChannelAsset(ctx, cfg, existing)
		}
		return existing, nil
	})
	if err != nil {
		return nil, err
	}
	result := *value.(*model.Asset)
	if cfg.ServiceID == model.ChannelServiceID && (result.AssetType != source.AssetType || result.SourceURL != source.SourceURL) {
		return nil, errReviewSource
	}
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
func uploadCreativeAsset(ctx context.Context, userID int, cfg modelclient.Config, channel int, source *model.SourceAsset, client string, previous *model.Asset) (*model.Asset, error) {
	var response creativeAssetEnvelope
	err := modelclient.PostJSON(ctx, cfg, CreativeAssetPath(cfg)+"upload", map[string]string{
		"url": source.SourceURL, "asset_type": source.AssetType, "name": source.Name,
	}, &response, "")
	if err != nil {
		if cfg.ServiceID == model.ChannelServiceID {
			return nil, errReviewUpload
		}
		return nil, err
	}
	if !response.accepted(cfg.ServiceID, channel) || len(response.Data.ID) > 191 || !upstreamAssetID.MatchString(response.Data.ID) {
		if cfg.ServiceID == model.ChannelServiceID {
			return nil, errReviewUpload
		}
		return nil, errors.New("模型服务未返回有效素材编号")
	}
	a := &model.Asset{UserID: userID, ChannelID: channel, CredentialVersion: cfg.CredentialVersion,
		AssetID: response.Data.ID, Name: source.Name, AssetType: source.AssetType,
		Status: model.AssetStatusPending, SourceURL: source.SourceURL, GroupID: response.Data.GroupID, ProjectName: response.Data.ProjectName}
	if cfg.ServiceID == model.ChannelServiceID {
		a.ModelServiceID = cfg.ServiceID
	}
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
	if a.ServiceID() != cfg.ServiceID || a.CredentialVersion != cfg.CredentialVersion ||
		cfg.ServiceID == model.ChannelServiceID && a.VideoChannelID() == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var response creativeAssetEnvelope
	if err := modelclient.GetJSON(ctx, cfg, CreativeAssetPath(cfg)+url.PathEscape(a.AssetID), &response); err != nil {
		if cfg.ServiceID == model.ChannelServiceID {
			return nil, errReviewQuery
		}
		return nil, err
	}
	if !response.accepted(cfg.ServiceID, a.ChannelID) || (response.Data.ID != "" && response.Data.ID != a.AssetID) {
		return nil, errReviewQuery
	}
	status := model.AssetStatusPending
	switch strings.ToLower(strings.TrimSpace(response.Data.Status)) {
	case "active":
		status = model.AssetStatusActive
	case "success", "succeeded", "completed":
		if cfg.ServiceID != model.ChannelServiceID {
			status = model.AssetStatusActive
		}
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
	if cfg.ServiceID == model.ChannelServiceID {
		return resolveSeedanceAssets(ctx, userID, cfg, body)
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
	if cfg.ServiceID == model.ChannelServiceID {
		assets, err := model.OwnedManagedAssets(ctx, userID, cfg.CredentialVersion, ref)
		if err != nil {
			return nil, err
		}
		if len(assets) == 0 {
			return nil, gorm.ErrRecordNotFound
		}
		// 裸编号可能在多个渠道重复。绑定时按实际渠道查，未绑定时只接受唯一且可确认的归属。
		route, err := PreflightAssetReview(ctx, cfg)
		if route == nil {
			return nil, err
		}
		var a *model.Asset
		for _, row := range assets {
			if row.VideoChannelID() == 0 || route.Source == "bound" && row.ChannelID != route.ChannelID {
				continue
			}
			if a != nil {
				return nil, errReviewChannel
			}
			a = row
		}
		if a == nil {
			return nil, errReviewChannel
		}
		if a.Status == model.AssetStatusPending {
			return RefreshCreativeChannelAsset(ctx, cfg, a)
		}
		return a, nil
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
	if err != nil || source == nil || source.UserID != userID || !strings.HasPrefix(ref, "yun-") && source.RefID != ref {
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
		// 同一轮仅核对一次托管凭据的绑定。渠道变化后不能把同号的其他渠道审核结果写回旧副本。
		var route *modelclient.VideoChannel
		checkedVersion := 0
		for _, asset := range assets {
			if asset.ChannelID < 0 {
				if asset.ChannelID == ArkChannelID() {
					_ = RefreshArkAsset(context.Background(), asset)
				}
				continue
			}
			if asset.ServiceID() == model.ChannelServiceID && asset.VideoChannelID() == 0 {
				continue
			}
			cfg, err := model.CreativeModelServiceConfig(asset.UserID, asset.ServiceID())
			if err != nil || cfg.CredentialVersion != asset.CredentialVersion {
				continue
			}
			if cfg.ServiceID == model.ChannelServiceID {
				if checkedVersion != cfg.CredentialVersion {
					route, _ = PreflightAssetReview(context.Background(), cfg)
					checkedVersion = cfg.CredentialVersion
				}
				if route == nil || route.Source == "bound" && route.ChannelID != asset.ChannelID {
					continue
				}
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
