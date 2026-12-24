package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
)

var (
	errReviewBinding    = errors.New("新素材送审需要先在上游绑定视频渠道，请联系管理员")
	errReviewDisabled   = errors.New("当前视频渠道未开启素材上传，请联系管理员")
	errReviewSource     = errors.New("素材不存在、不可用或与输入类型不符，请重新选择")
	errReviewChannel    = errors.New("无法确认素材属于同一视频渠道，请重新选择素材或按渠道送审")
	errReviewCredential = errors.New("视频渠道凭据已变更，请在素材库重新送审")
	errReviewFailed     = errors.New("素材未通过当前渠道审核，请在素材库检查后重新送审")
	errReviewPending    = errors.New("等待素材审核超时，本次未提交视频，请稍后查看审核状态")
	errReviewUpload     = errors.New("素材送审未获确认，请先在素材库检查审核记录")
	errReviewQuery      = errors.New("素材审核状态查询失败")
)

// AssetReviewMessage 只返回本站可展示的预查和审核提示，不透出上游响应、链接及凭据。
func AssetReviewMessage(err error) string {
	for _, known := range []error{
		modelclient.ErrVideoChannelPreflight, modelclient.ErrVideoChannelUnavailable, modelclient.ErrVideoChannelRateLimited,
		errReviewBinding, errReviewDisabled, errReviewSource, errReviewChannel, errReviewCredential,
		errReviewFailed, errReviewPending, errReviewUpload, errReviewQuery, ErrCreativeAssetNotReady,
	} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	return ""
}

// seedanceReference 关联一个媒体输入和它可用的渠道副本。多次引用只登记、刷新一次。
type seedanceReference struct {
	source *model.SourceAsset
	asset  *model.Asset
	media  []map[string]any
	url    string
}

// resolveSeedanceAssets 在发出生成请求前，按正式型号与分辨率预查，仅改写已识别的媒体 URL。
func resolveSeedanceAssets(ctx context.Context, userID int, cfg modelclient.Config, body []byte) (json.RawMessage, error) {
	// 步骤1。两个生成入口均已通过 ChannelVideoRequest.Payload 规范化，预查使用相同的请求快照。
	var payload map[string]any
	if userID <= 0 || cfg.CredentialVersion <= 0 || !modelclient.IsSeedanceModel(cfg.Model) ||
		common.UnmarshalUseNumber(body, &payload) != nil || payload["model"] != cfg.Model {
		return nil, modelclient.ErrVideoChannelPreflight
	}
	resolution, ok := payload["resolution"].(string)
	content, hasContent := payload["content"].([]any)
	if !ok || !hasContent || len(content) == 0 {
		return nil, errProtocol
	}
	route, err := modelclient.PreflightVideoChannel(ctx, cfg, resolution)
	if err != nil {
		return nil, err
	}

	// 步骤2。先核对所有输入的归属和类型，再做有副作用的送审。提示词只解析显式引用，不匹配普通链接。
	seen := make(map[string]*seedanceReference)
	var refs []*seedanceReference
	var prompt map[string]any
	for _, item := range content {
		part, _ := item.(map[string]any)
		kind, _ := part["type"].(string)
		if kind == "text" {
			prompt = part
			text, _ := part["text"].(string)
			// 与方舟 content 的项数上限保持一致，避免用超长提示词触发无界查库和送审。
			uris := creativeAssetURI.FindAllString(text, maxChannelVideoContent+1)
			if len(uris) > maxChannelVideoContent {
				return nil, errProtocol
			}
			for _, uri := range uris {
				if seen[uri] != nil {
					continue
				}
				ref, err := loadSeedanceReference(ctx, userID, cfg.CredentialVersion, route, uri, "")
				if err != nil {
					return nil, err
				}
				seen[uri] = ref
				refs = append(refs, ref)
			}
			continue
		}
		media, _ := part[kind].(map[string]any)
		raw, _ := media["url"].(string)
		assetType := model.CanonicalAssetType(strings.TrimSuffix(kind, "_url"))
		if raw == "" || !model.IsValidAssetType(assetType) {
			return nil, errReviewSource
		}
		if strings.HasPrefix(raw, "data:") {
			continue
		}
		key := kind + "/" + raw
		ref, found := seen[key]
		if !found {
			ref, err = loadSeedanceReference(ctx, userID, cfg.CredentialVersion, route, raw, assetType)
			if err != nil {
				return nil, err
			}
			seen[key] = ref
			if ref != nil {
				refs = append(refs, ref)
			}
		}
		if ref != nil {
			ref.media = append(ref.media, media)
		}
	}
	if len(refs) == 0 {
		return body, nil
	}

	// 步骤3。预查只做一次。先登记本次渠道缺少的原件，再一起等审核，避免多份素材串行等待。
	common.SysLog(fmt.Sprintf("Seedance 素材校验 user=%d channel=%d source=%s count=%d", userID, route.ChannelID, route.Source, len(refs)))
	bySource := make(map[int64]*model.Asset)
	byRecord := make(map[int64]*model.Asset)
	var pending []*model.Asset
	for _, ref := range refs {
		a := ref.asset
		// 同一原件可同时出现为 yun-ID、稳定引用、审批编号和精确链接。
		if a == nil {
			a = bySource[ref.source.ID]
			if a == nil {
				a, err = registerCreativeAsset(ctx, userID, cfg, ref.source, route, "web", false)
				if err != nil {
					return nil, err
				}
			}
		}
		if a == nil || a.ID <= 0 || a.VideoChannelID() != route.ChannelID || a.UserID != userID || a.CredentialVersion != cfg.CredentialVersion ||
			len(a.AssetID) > 191 || !upstreamAssetID.MatchString(a.AssetID) {
			return nil, errReviewChannel
		}
		if ref.source != nil && (a.AssetType != ref.source.AssetType || a.SourceURL != ref.source.SourceURL) {
			return nil, errReviewSource
		}
		if current := byRecord[a.ID]; current != nil {
			a = current
		} else {
			byRecord[a.ID] = a
			if a.Status == model.AssetStatusPending {
				pending = append(pending, a)
			} else if a.Status != model.AssetStatusActive {
				return nil, fmt.Errorf("%w: %w", ErrCreativeAssetNotReady, errReviewFailed)
			}
		}
		if ref.source != nil && ref.source.ID > 0 {
			bySource[ref.source.ID] = a
		} else if a.SourceAssetId != nil {
			bySource[*a.SourceAssetId] = a
		}
		ref.asset = a
	}

	// 步骤4。只轮询待审编号，全部通过后才把同一批编号写回提示词与结构化媒体。
	if len(pending) > 0 {
		if err := waitSeedanceReviews(ctx, cfg, pending); errors.Is(err, context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %w", ErrCreativeAssetNotReady, errReviewPending)
		} else if err != nil {
			return nil, err
		}
		// 等待期间可能停用或轮换凭据。只复核本地快照，不重新选路或换用其他账户。
		utokenID := 0
		if model.IsUtokenChannel(cfg.ServiceID, cfg.CredentialVersion) {
			utokenID = cfg.CredentialVersion
		}
		current, err := model.CompatChannelConfig(ctx, userID, cfg.ServiceID, utokenID, modelclient.CategoryVideo, cfg.Model)
		if err != nil || current != cfg {
			return nil, errReviewCredential
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, ref := range refs {
		ref.url = ref.asset.RefURI()
		for _, media := range ref.media {
			media["url"] = ref.url
		}
	}
	if prompt != nil {
		text, _ := prompt["text"].(string)
		prompt["text"] = creativeAssetURI.ReplaceAllStringFunc(text, func(uri string) string {
			return seen[uri].url
		})
	}
	return common.Marshal(payload)
}

// loadSeedanceReference 解析本人库的原件、审批编号或精确链接。普通链接未命中返回 nil，不据此创建原件。
func loadSeedanceReference(ctx context.Context, user, version int, route *modelclient.VideoChannel, raw, kind string) (*seedanceReference, error) {
	id, explicit := strings.CutPrefix(raw, "asset://")
	var source *model.SourceAsset
	var err error
	switch {
	case !explicit:
		source, err = model.FindOwnedSourceByURL(ctx, user, raw, kind)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// 已经按链接直传的素材也属于素材库。未登记的普通外链继续沿用视频原协议。
			source = &model.SourceAsset{UserID: user, SourceURL: raw, AssetType: kind}
			copies, lookupErr := model.ManagedSourceCopies(ctx, user, version, 0, source)
			if lookupErr != nil || len(copies) == 0 {
				return nil, lookupErr
			}
			source.Name, err = copies[0].Name, nil
		}
	case IsCreativeSourceRef(id):
		source, err = LoadCreativeSourceRef(id, user)
	default:
		// 步骤1。显式审批号只查本人本凭据的记录。其他渠道的编号必须回到原件重新匹配。
		if len(id) > 191 || !upstreamAssetID.MatchString(id) {
			return nil, errReviewSource
		}
		rows, lookupErr := model.OwnedManagedAssets(ctx, user, version, id)
		if lookupErr != nil {
			return nil, lookupErr
		}
		if len(rows) == 0 {
			return nil, errReviewSource
		}
		for _, a := range rows {
			if a.VideoChannelID() != route.ChannelID {
				continue
			}
			if !model.IsValidAssetType(a.AssetType) || kind != "" && a.AssetType != kind {
				return nil, errReviewSource
			}
			return &seedanceReference{asset: a}, nil
		}
		if len(rows) != 1 || kind != "" && rows[0].AssetType != kind {
			return nil, errReviewChannel
		}
		a := rows[0]
		kind = a.AssetType
		if a.SourceAssetId != nil {
			source, err = model.GetSourceAssetById(*a.SourceAssetId)
		} else {
			source = &model.SourceAsset{UserID: user, Name: a.Name, SourceURL: a.SourceURL, AssetType: a.AssetType}
		}
	}

	// 步骤2。原件查重以本人原件编号为准，直传素材在各渠道按完整链接和媒体类型查重。
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err != nil || source == nil || source.UserID != user || !model.IsValidAssetType(source.AssetType) ||
		kind != "" && source.AssetType != kind || source.SourceURL == "" ||
		source.ID > 0 && source.Status != model.AssetStatusActive {
		return nil, errReviewSource
	}
	return &seedanceReference{source: source}, nil
}

// waitSeedanceReviews 在同一次生成中等待全部渠道副本通过。超时或取消只结束等待，不重传原件或提交视频。
func waitSeedanceReviews(ctx context.Context, cfg modelclient.Config, pending []*model.Asset) error {
	// 步骤1。限制整批等待时间，并服从更短的调用方截止时间。首次立即查询，已通过的副本不再轮询。
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	for {
		remaining := pending[:0]
		for _, a := range pending {
			_, err := RefreshCreativeChannelAsset(ctx, cfg, a)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil {
				return err
			}
			switch a.Status {
			case model.AssetStatusActive:
				common.SysLog(fmt.Sprintf("Seedance 素材审核通过 user=%d channel=%d record=%d", a.UserID, a.ChannelID, a.ID))
			case model.AssetStatusPending:
				remaining = append(remaining, a)
			default:
				return fmt.Errorf("%w: %w", ErrCreativeAssetNotReady, errReviewFailed)
			}
		}
		// 步骤2。整轮结束后再等待，避免慢查询积压或每个引用分别休眠。
		pending = remaining
		if len(pending) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}
