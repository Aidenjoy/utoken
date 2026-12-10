package service

import (
	"fmt"
	"gorm.io/gorm"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// 智能素材引用解析：把 asset://<智能素材引用> 转换为「当前模型可用渠道」上
// 的真实上游素材 ID。上传时素材只落自有 TOS（source_assets），不绑定渠道；
// 视频提交（Distribute）或预热（/pg/source-assets/ensure）时按所选模型挑选
// 渠道、确保副本存在，再由中间件把引用改写为上游 ID 并锁定渠道。
// 两条路径共用本文件的解析逻辑，避免两套实现漂移。

// LegacySmartAssetRefPrefix 旧版智能素材引用前缀（asset://yun-<源素材ID>）。
// 新版引用改为 asset-<年月日时分秒>-sm<三位数字>（与官方渠道素材同构，见
// model.SourceAsset.RefID）；历史 yun- 引用仍可能存在于客户系统或在途请求中，
// 故保留解析能力，只是不再生成。
const LegacySmartAssetRefPrefix = "yun-"

// smartAssetRefPattern 匹配新版智能素材引用：asset-<14位年月日时分秒>-sm<3位数字>。
// 官方渠道素材后缀是随机字母数字串，sm+纯数字后缀用于与之区分。
var smartAssetRefPattern = regexp.MustCompile(`^asset-\d{14}-sm\d{3}$`)

// IsSmartAssetRef 判断一个 asset:// 引用是否为智能素材（新版格式或旧版 yun- 前缀）。
func IsSmartAssetRef(id string) bool {
	return strings.HasPrefix(id, LegacySmartAssetRefPrefix) || smartAssetRefPattern.MatchString(id)
}

// ResolveSourceAssetRef 按引用加载源素材：旧版 yun-<id> 解析为主键，新版按 ref_id 查。
// 格式非法或未命中返回错误（gorm.ErrRecordNotFound / gorm record-not-found）。
func ResolveSourceAssetRef(ref string) (*model.SourceAsset, error) {
	if strings.HasPrefix(ref, LegacySmartAssetRefPrefix) {
		id, err := strconv.ParseInt(strings.TrimPrefix(ref, LegacySmartAssetRefPrefix), 10, 64)
		if err != nil || id <= 0 {
			return nil, gorm.ErrRecordNotFound
		}
		return model.GetSourceAssetById(id)
	}
	return model.GetSourceAssetByRefId(ref)
}

// SmartAssetErrorKind 智能素材解析失败类型（middleware/controller 据此翻译用户文案）。
type SmartAssetErrorKind string

const (
	SmartAssetNotFound          SmartAssetErrorKind = "not_found"
	SmartAssetNoModelChannel    SmartAssetErrorKind = "no_model_channel"
	SmartAssetNoProtocolChannel SmartAssetErrorKind = "no_protocol_channel"
	SmartAssetSyncFailed        SmartAssetErrorKind = "sync_failed"
	// SmartAssetChannelUnavailable 用户显式指定的渠道不在候选集（模型/分辨率/素材协议不满足）。
	SmartAssetChannelUnavailable SmartAssetErrorKind = "channel_unavailable"
)

// SmartAssetError 带类型的解析失败错误。
type SmartAssetError struct {
	Kind      SmartAssetErrorKind
	Ref       string
	Detail    string
	ChannelId int // channel_unavailable 时为用户指定的渠道 ID
}

func (e *SmartAssetError) Error() string {
	return fmt.Sprintf("smart asset resolve failed (%s): ref=%s detail=%s", e.Kind, e.Ref, e.Detail)
}

// SmartAssetResolution 单个智能素材引用的解析结果。
type SmartAssetResolution struct {
	Ref             string `json:"ref"`
	SourceAssetId   int64  `json:"source_asset_id"`
	ChannelId       int    `json:"channel_id"`
	UpstreamAssetId string `json:"upstream_asset_id"`
	Status          string `json:"status"` // active / pending / failed
}

// ResolveSmartAssetRefs 解析全部 yun 引用并收敛到同一渠道
// （asset:// 引用会把整个请求锁定到单一渠道，多引用必须同渠道）。
//
// 候选集 = 分组下启用该模型的渠道 ∩ 支持 requiredResolution 的渠道 ∩ 已配置素材
// 协议的渠道，按渠道优先级降序（同级按 ID 升序）排列；requiredResolution 为空时
// 不按分辨率过滤。
//
// 选渠道严格按优先级：只在候选中优先级最高的那一层内挑选，低优先级渠道即使已
// 有现成副本也不会被选中——否则带素材的请求会长期绕过优先级调度，与不带素材
// 的请求走出两套渠道分布。层内挑选顺序：
//  1. 所有引用都有 active 副本的渠道，直接复用；
//  2. 所有引用都已有副本的渠道（pending/failed 交由提交预检以既有文案拦截，不重复上传）；
//  3. 否则取层内首个（即 ID 最小的）渠道，缺副本的引用现场调用 syncToChannel 上传，
//     转为 pending，本次提交随后被预检以「审核中」拦截，轮询转 active 后重试即成功。
func ResolveSmartAssetRefs(userId int, refs []string, modelName string, groups []string, requiredResolution string) ([]*SmartAssetResolution, int, error) {
	return ResolveSmartAssetRefsOnChannel(userId, refs, modelName, groups, requiredResolution, 0)
}

// ResolveSmartAssetRefsOnChannel 与 ResolveSmartAssetRefs 相同，但 preferredChannelId > 0 时
// 收敛到用户显式指定的渠道（体验页渠道选择器）：该渠道必须在候选集内（分组启用模型、
// 支持分辨率、已配素材协议），否则报 SmartAssetChannelUnavailable，不静默回落其他渠道；
// 命中时跳过优先级分层——手动指定渠道本身就是对优先级调度的显式覆盖。
func ResolveSmartAssetRefsOnChannel(userId int, refs []string, modelName string, groups []string, requiredResolution string, preferredChannelId int) ([]*SmartAssetResolution, int, error) {
	if len(refs) == 0 {
		return nil, 0, nil
	}
	sources := make([]*model.SourceAsset, 0, len(refs))
	for _, ref := range refs {
		source, err := loadOwnedSourceAsset(userId, ref)
		if err != nil {
			return nil, 0, err
		}
		sources = append(sources, source)
	}

	candidates, priorities := smartAssetCandidateChannels(modelName, groups, requiredResolution)
	if len(candidates) == 0 {
		return nil, 0, &SmartAssetError{Kind: SmartAssetNoModelChannel, Ref: refs[0],
			Detail: fmt.Sprintf("no enabled channel serves model %s in groups %v (resolution %q)", modelName, groups, requiredResolution)}
	}
	protocolChannels := filterAssetProtocolChannels(candidates)
	if len(protocolChannels) == 0 {
		return nil, 0, &SmartAssetError{Kind: SmartAssetNoProtocolChannel, Ref: refs[0],
			Detail: fmt.Sprintf("none of channels %v enabled the asset upload protocol", candidates)}
	}

	// copies[i][channelId] = 第 i 个源素材在该渠道的副本
	copies := make([]map[int]*model.Asset, len(sources))
	for i, source := range sources {
		copies[i] = map[int]*model.Asset{}
		rows, err := model.GetUserSourceAssetCopies(userId, source.ID)
		if err != nil {
			rows = nil
		}
		for _, row := range rows {
			copies[i][row.ChannelID] = row
		}
	}

	tier := highestPriorityTier(protocolChannels, priorities)
	if preferredChannelId > 0 {
		if !slices.Contains(protocolChannels, preferredChannelId) {
			return nil, 0, &SmartAssetError{Kind: SmartAssetChannelUnavailable, Ref: refs[0], ChannelId: preferredChannelId,
				Detail: fmt.Sprintf("preferred channel %d not eligible for model %s (resolution %q, asset protocol)", preferredChannelId, modelName, requiredResolution)}
		}
		tier = []int{preferredChannelId}
	}
	channelId, needSyncIdx := chooseSmartAssetChannel(tier, copies)
	resolutions := make([]*SmartAssetResolution, 0, len(sources))
	for i, source := range sources {
		res := &SmartAssetResolution{Ref: refs[i], SourceAssetId: source.ID, ChannelId: channelId}
		if row := copies[i][channelId]; row != nil && !needSyncIdx[i] {
			res.UpstreamAssetId = row.AssetID
			res.Status = row.Status
			resolutions = append(resolutions, res)
			continue
		}
		if AssetProtocolFactoryFunc == nil {
			return nil, 0, &SmartAssetError{Kind: SmartAssetSyncFailed, Ref: refs[i], Detail: "素材协议未初始化"}
		}
		result := syncToChannel(source, channelId)
		switch result.Status {
		case "failed":
			return nil, 0, &SmartAssetError{Kind: SmartAssetSyncFailed, Ref: refs[i], Detail: result.Error}
		case "skipped":
			// 并发同步竞态：他处已建 active 副本
			res.Status = model.AssetStatusActive
		default:
			res.Status = result.Status // pending
		}
		res.UpstreamAssetId = result.AssetID
		resolutions = append(resolutions, res)
	}

	common.SysLog(fmt.Sprintf("[SmartAsset] user=%d model=%s refs=%v candidates=%d chosen_channel=%d",
		userId, modelName, refs, len(candidates), channelId))
	return resolutions, channelId, nil
}

// loadOwnedSourceAsset 按引用（新版 ref_id 或旧版 yun-<id>）加载源素材并校验归属。
// 不存在与非本人返回同一错误，避免泄露他人素材的存在性。
func loadOwnedSourceAsset(userId int, ref string) (*model.SourceAsset, error) {
	notFound := &SmartAssetError{Kind: SmartAssetNotFound, Ref: ref, Detail: "source asset missing or not owned"}
	source, err := ResolveSourceAssetRef(ref)
	if err != nil || source == nil || source.UserID != userId {
		return nil, notFound
	}
	return source, nil
}

// channelPriority 读取渠道优先级，渠道读不到时按 0 处理（与 GetPriority 对 nil
// 的口径一致），避免因单个渠道缺失就把整批候选的排序打乱。
func channelPriority(channelId int) int64 {
	channel, err := model.CacheGetChannel(channelId)
	if err != nil || channel == nil {
		return 0
	}
	return channel.GetPriority()
}

// smartAssetCandidateChannels 枚举候选渠道：各分组下启用该模型的渠道并集，剔除
// 不支持本次请求分辨率的渠道，再按渠道优先级降序（同级按 ID 升序）排列，并
// 返回排序用的优先级快照（避免下游分层时重复查渠道）。
// 副本会被同步到挑中的渠道，因此候选顺序直接决定素材落到哪个上游账号；
// 与无素材请求的选路语义保持一致，避免两条路径挑出不同渠道而重复上传。
func smartAssetCandidateChannels(modelName string, groups []string, requiredResolution string) ([]int, map[int]int64) {
	seen := map[int]bool{}
	var ids []int
	for _, g := range groups {
		for _, id := range model.GetEnabledChannelIdsForGroupModel(g, modelName) {
			if seen[id] {
				continue
			}
			seen[id] = true
			// 把素材同步到不支持该分辨率的渠道，只会在上游被拒且白花一次上传+审核。
			if !model.ChannelSupportsResolution(id, modelName, requiredResolution) {
				continue
			}
			ids = append(ids, id)
		}
	}
	priorities := make(map[int]int64, len(ids))
	for _, id := range ids {
		priorities[id] = channelPriority(id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if priorities[ids[i]] != priorities[ids[j]] {
			return priorities[ids[i]] > priorities[ids[j]]
		}
		return ids[i] < ids[j]
	})
	return ids, priorities
}

// highestPriorityTier 截取候选中优先级最高的那一层。candidates 已按优先级降序
// 排列，因此只需取首部优先级相同的连续段。必须在协议过滤之后调用：最高层可能
// 整层都没配素材上传协议，那时应在剩下的渠道里重新取最高层。
//
// 素材副本的「现成可用」不能跨层压过优先级：低优先级渠道上有 active 副本就选中
// 它，等于带素材的请求永远绕过优先级调度，与不带素材的请求走出两套渠道分布。
func highestPriorityTier(candidates []int, priorities map[int]int64) []int {
	if len(candidates) == 0 {
		return candidates
	}
	top := priorities[candidates[0]]
	tier := make([]int, 0, len(candidates))
	for _, id := range candidates {
		if priorities[id] != top {
			break
		}
		tier = append(tier, id)
	}
	return tier
}

// filterAssetProtocolChannels 只保留启用且已配置素材上传协议的渠道
// （协议配置判断与 SyncSourceAssetToChannels 一致）。
func filterAssetProtocolChannels(channelIds []int) []int {
	var result []int
	for _, id := range channelIds {
		channel, err := model.GetChannelById(id, true)
		if err != nil || channel == nil || channel.Status != common.ChannelStatusEnabled {
			continue
		}
		if channel.GetOtherSettings().AssetUploadProtocol == "" {
			continue
		}
		result = append(result, id)
	}
	return result
}

// chooseSmartAssetChannel 在同一优先级层内把所有引用收敛到同一渠道：优先全 active，
// 其次全有副本；都没有时取层内首个渠道，返回值中 needSync[i]=true 表示第 i 个引用
// 在该渠道缺副本、需现场同步。tier 必须是 highestPriorityTier 的结果。
func chooseSmartAssetChannel(tier []int, copies []map[int]*model.Asset) (int, map[int]bool) {
	for _, ch := range tier {
		allActive := true
		for _, byChannel := range copies {
			row := byChannel[ch]
			if row == nil || row.Status != model.AssetStatusActive {
				allActive = false
				break
			}
		}
		if allActive {
			return ch, nil
		}
	}
	for _, ch := range tier {
		allCopied := true
		for _, byChannel := range copies {
			if byChannel[ch] == nil {
				allCopied = false
				break
			}
		}
		if allCopied {
			return ch, nil
		}
	}
	ch := tier[0]
	needSync := map[int]bool{}
	for i, byChannel := range copies {
		if byChannel[ch] == nil {
			needSync[i] = true
		}
	}
	return ch, needSync
}
