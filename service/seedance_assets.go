package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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
	errReviewPending    = errors.New("素材正在审核，审核通过后请重新发起生成")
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
	copies map[int]*model.Asset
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

	// 步骤3。绑定渠道只能用本渠道记录。通用 Key 必须由全部已有素材的共同归属决定渠道。
	channel := route.ChannelID
	if route.Source == "preview" {
		channel, err = commonApprovedChannel(refs, route.ChannelID)
		if err != nil {
			return nil, err
		}
	}
	common.SysLog(fmt.Sprintf("Seedance 素材校验 user=%d channel=%d source=%s count=%d", userID, channel, route.Source, len(refs)))
	// 步骤4。一次送审所有缺失的原件，待审和失败都不提交视频。仅复用已通过的上游编号。
	var blocked error
	bySource := make(map[int64]*model.Asset)
	byRecord := make(map[int64]*model.Asset)
	for _, ref := range refs {
		a := ref.copies[channel]
		// 同一原件可同时出现为 yun-ID、稳定引用、审批编号和精确链接。本次使用同一份审核结果。
		switch {
		case a != nil && byRecord[a.ID] != nil:
			a = byRecord[a.ID]
		case ref.source != nil && ref.source.ID > 0 && bySource[ref.source.ID] != nil:
			a = bySource[ref.source.ID]
		case a == nil:
			a, err = registerCreativeAsset(ctx, userID, cfg, ref.source, route, "web", false)
		case a.Status == model.AssetStatusPending:
			a, err = RefreshCreativeChannelAsset(ctx, cfg, a)
		}
		if err != nil {
			return nil, err
		}
		if a == nil || a.VideoChannelID() != channel || a.UserID != userID || a.CredentialVersion != cfg.CredentialVersion ||
			len(a.AssetID) > 191 || !upstreamAssetID.MatchString(a.AssetID) {
			return nil, errReviewChannel
		}
		if ref.source != nil && (a.AssetType != ref.source.AssetType || a.SourceURL != ref.source.SourceURL) {
			return nil, errReviewSource
		}
		byRecord[a.ID] = a
		if a.SourceAssetId != nil {
			bySource[*a.SourceAssetId] = a
		}
		if a.Status != model.AssetStatusActive {
			if a.Status == model.AssetStatusFailed {
				blocked = errReviewFailed
			} else if blocked == nil {
				blocked = errReviewPending
			}
			continue
		}
		ref.url = "asset://" + a.AssetID
		for _, media := range ref.media {
			media["url"] = ref.url
		}
	}
	if blocked != nil {
		return nil, fmt.Errorf("%w: %w", ErrCreativeAssetNotReady, blocked)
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
			return nil, nil
		}
	case IsCreativeSourceRef(id):
		source, err = LoadCreativeSourceRef(id, user)
	default:
		// 步骤1。显式审批号只查本人本凭据的记录。已绑定其他渠道时，从有凭据的原件重新匹配。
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
			channel := a.VideoChannelID()
			if channel == 0 || route.Source == "bound" && channel != route.ChannelID {
				continue
			}
			if route.Source == "preview" && len(rows) != 1 {
				return nil, errReviewChannel
			}
			if !model.IsValidAssetType(a.AssetType) || kind != "" && a.AssetType != kind {
				return nil, errReviewSource
			}
			return &seedanceReference{copies: map[int]*model.Asset{channel: a}}, nil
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
	copies, err := model.ManagedSourceCopies(ctx, user, version, source)
	if err != nil {
		return nil, err
	}
	ref := &seedanceReference{source: source, copies: make(map[int]*model.Asset)}
	for _, a := range copies {
		channel := a.VideoChannelID()
		if channel == 0 || a.AssetType != source.AssetType || a.SourceURL != source.SourceURL {
			continue
		}
		// 查询按时间倒序，直传重试成功的记录优先于旧失败记录。
		old := ref.copies[channel]
		if old == nil || old.Status == model.AssetStatusFailed && a.Status != model.AssetStatusFailed {
			ref.copies[channel] = a
		}
	}
	return ref, nil
}

// commonApprovedChannel 通用 Key 优先选择所有素材已通过的共同渠道，其次允许刷新同渠道待审记录。
// 预估编号既不能证明素材归属，也不能用于登记新素材。
func commonApprovedChannel(refs []*seedanceReference, preview int) (int, error) {
	for _, ref := range refs {
		if len(ref.copies) == 0 {
			return 0, errReviewBinding
		}
		allFailed := true
		for _, a := range ref.copies {
			if a.Status != model.AssetStatusFailed {
				allFailed = false
				break
			}
		}
		if allFailed {
			return 0, errReviewFailed
		}
	}
	var active, pending int
	for channel := range refs[0].copies {
		ready, usable := true, true
		for _, ref := range refs {
			a := ref.copies[channel]
			if a == nil || a.Status == model.AssetStatusFailed {
				usable = false
				break
			}
			ready = ready && a.Status == model.AssetStatusActive
		}
		if !usable {
			continue
		}
		if ready {
			// 只有所有素材均能证明属于该渠道，才优先选用恰好命中的预估渠道。
			if channel == preview {
				return channel, nil
			}
			if active == 0 || channel < active {
				active = channel
			}
		} else if pending == 0 || channel < pending {
			pending = channel
		}
	}
	if active != 0 {
		return active, nil
	}
	if pending != 0 {
		return pending, nil
	}
	return 0, errReviewChannel
}
