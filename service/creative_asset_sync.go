package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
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
	if strings.HasSuffix(cfg.BaseURL, "/v1") {
		cfg.BaseURL = strings.TrimSuffix(cfg.BaseURL, "/v1")
	}
	if source.UserID != userID {
		return nil, gorm.ErrRecordNotFound
	}
	if source.ID > 0 {
		existing, err := model.GetAssetBySourceAndChannel(source.ID, cfg.ServiceID)
		if err == nil {
			if existing.UserID != userID || existing.CredentialVersion != cfg.CredentialVersion {
				return nil, errors.New("素材副本对应的服务凭证已变更，请删除原副本后重新同步")
			}
			if existing.Status == model.AssetStatusPending {
				return RefreshCreativeChannelAsset(ctx, cfg, existing)
			}
			return existing, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
	}
	var response creativeAssetEnvelope
	err := modelclient.PostJSON(ctx, cfg, "/api/assets/upload", map[string]string{
		"url": source.SourceURL, "asset_type": source.AssetType, "name": source.Name,
	}, &response, "")
	if err != nil {
		return nil, err
	}
	if response.Code != 0 || !upstreamAssetID.MatchString(response.Data.ID) {
		return nil, errors.New("模型服务未返回有效素材编号")
	}
	a := &model.Asset{UserID: userID, ChannelID: cfg.ServiceID, CredentialVersion: cfg.CredentialVersion,
		AssetID: response.Data.ID, Name: source.Name, AssetType: source.AssetType,
		Status: model.AssetStatusPending, SourceURL: source.SourceURL, GroupID: response.Data.GroupID, ProjectName: response.Data.ProjectName}
	if source.ID > 0 {
		a.SourceAssetId = &source.ID
	}
	if err := a.Insert(); err != nil {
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
	if err := modelclient.GetJSON(ctx, cfg, "/api/assets/"+url.PathEscape(a.AssetID), &response); err != nil {
		return nil, err
	}
	if response.Code != 0 {
		return nil, errors.New("素材审核状态查询失败")
	}
	status := model.AssetStatusPending
	switch strings.ToLower(strings.TrimSpace(response.Data.Status)) {
	case "active", "success", "succeeded", "completed":
		status = model.AssetStatusActive
	case "failed", "error", "expired":
		status = model.AssetStatusFailed
	}
	if err := model.UpdateAssetStatus(a.ID, status, response.Data.URL, "", ""); err != nil {
		return nil, err
	}
	a.Status, a.PreviewURL = status, response.Data.URL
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
		if strings.HasPrefix(ref, "yun-") || sourceAssetURI.Match(raw) {
			var source *model.SourceAsset
			source, resolveErr = loadCreativeSourceRef(ref, userID)
			if resolveErr == nil {
				asset, resolveErr = RegisterCreativeChannelAsset(ctx, userID, cfg, source)
			}
		} else {
			asset, resolveErr = model.GetAssetByChannelAndAssetID(cfg.ServiceID, ref)
			if resolveErr == nil && (asset.UserID != userID || asset.CredentialVersion != cfg.CredentialVersion) {
				resolveErr = gorm.ErrRecordNotFound
			}
			if resolveErr == nil && asset.Status == model.AssetStatusPending {
				asset, resolveErr = RefreshCreativeChannelAsset(ctx, cfg, asset)
			}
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

func loadCreativeSourceRef(ref string, userID int) (*model.SourceAsset, error) {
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
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		assets, err := model.GetAssetsByStatus(model.AssetStatusPending, 100)
		if err != nil {
			common.SysError("query pending creative assets: " + err.Error())
			continue
		}
		for _, asset := range assets {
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
