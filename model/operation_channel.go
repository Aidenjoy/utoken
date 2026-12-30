package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
)

// ChannelServiceID 是站点唯一渠道的保留编号，兼容已有正整数服务选择器和任务记录。
const (
	defaultChannelURL = "https://token.yundashi.com"
	channelOption     = "CreativeUpstreamChannelV1"
	ChannelServiceID  = modelclient.ChannelServiceID
	channelVideoModel = "doubao-seedance-2.0"
)

var (
	channelAlias      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,119}$`)
	channelVideo4K    = regexp.MustCompile(`(?i)(^|[-_./:])(4k|2160p|3840x2160|2160x3840)([-_./:]|$)`)
	channelKinds      = []string{modelclient.CategoryText, modelclient.CategoryImage, modelclient.CategoryVideo}
	ErrChannelConfig  = errors.New("请检查渠道名称、地址和统一密钥，更换地址请重新配置密钥")
	ErrChannelMapping = errors.New("模型映射须从本地别名指向已获取的上游模型，请检查别名或已下架的目标")
	ErrChannelCatalog = errors.New("未能获取该类模型，请检查上游地址、密钥及 /v1/models 接口，原清单已保留")
	ErrChannelSize    = errors.New("渠道配置或模型清单过大，未覆盖原配置")
	ErrChannelOnly    = errors.New("本站只使用统一模型渠道，请从渠道目录选择可用模型")
	ErrChannelModel   = errors.New("渠道未启用或模型不可用，请检查已同步的模型和能力类型")
)

// ChannelFields 为单渠道可编辑项。模型清单、同步时间和凭据状态只由服务端生成。
type ChannelFields struct {
	Name, BaseURL, Remark string
	Enabled               bool
	ModelMapping          map[string]string
}

// ChannelCatalog 只记录能力目录及版本，密钥状态由渠道统一维护。
type ChannelCatalog struct {
	Models            []string
	SyncedAt          int64
	CredentialVersion int
}

// ChannelView 为控制台与审计共用的脱敏视图。
type ChannelView struct {
	ChannelFields
	Revision int64
	HasKey   bool
	NeedsKey bool
	Catalogs map[string]ChannelCatalog
}

// ChannelChange 使用单一修订号保护整套配置，Key 留空表示同地址继续使用统一密钥。
type ChannelChange struct {
	ChannelFields
	Revision                    int64
	Key                         string
	LegacyKeys                  json.RawMessage `json:"Keys,omitempty"` // 识别旧版表单，避免误报换钥成功
	Category, Reason, RequestID string
	Confirm                     bool
}

// channelRecord 只用于加密存储，不得直接返回给客户端或传入审计。
type channelRecord struct {
	ChannelView
	Key        string
	LegacyKeys map[string]string `json:"Keys,omitempty"` // 仅解码旧配置，禁止作为新请求的凭据
}

// initialChannel 仅从本机配置读取统一密钥，固定发往默认云大师地址。
func initialChannel() (channelRecord, error) {
	var record channelRecord
	record.Name, record.BaseURL = "云大师", defaultChannelURL
	key := os.Getenv("YUNDASHI_API_KEY")
	if key != "" && !validChannelKey(key) {
		return channelRecord{}, ErrChannelConfig
	}
	record.Enabled = key != ""
	record.setKey(key)
	return record, nil
}

// setKey 更换统一凭据后所有类别都须重新获取。旧视频若确实沿用同一凭据，保留其素材与任务版本。
func (r *channelRecord) setKey(key string) {
	var videoVersion int
	if key != "" && key == r.LegacyKeys[modelclient.CategoryVideo] {
		videoVersion = r.Catalogs[modelclient.CategoryVideo].CredentialVersion
	}
	r.Key, r.LegacyKeys = key, nil
	r.HasKey, r.NeedsKey = key != "", false
	r.Catalogs = make(map[string]ChannelCatalog, len(channelKinds))
	for _, kind := range channelKinds {
		catalog := ChannelCatalog{}
		if kind == modelclient.CategoryVideo {
			catalog.CredentialVersion = videoVersion
		}
		r.Catalogs[kind] = catalog
	}
}

// readChannel 在同步前读取快照，写事务中加锁复核。清空、解密失败时都不回退到初始密钥。
func readChannel(db *gorm.DB) (channelRecord, error) {
	var row Option
	if err := db.Where(&Option{Key: channelOption}).Limit(1).Find(&row).Error; err != nil {
		return channelRecord{}, err
	}
	if row.Key == "" {
		return initialChannel()
	}
	return decodeChannel(row.Value)
}

// decodeChannel 校验统一凭据状态与目录完整性。旧格式在迁移前禁止使用。
func decodeChannel(sealed string) (channelRecord, error) {
	raw, err := decryptModelKey(sealed)
	var record channelRecord
	if err != nil || common.UnmarshalJsonStr(raw, &record) != nil || record.Revision < 1 || record.Revision > maxSiteChannelVersion {
		return channelRecord{}, ErrOperation
	}
	// 旧库配置仅供迁移，清除旧密钥后保留待配置标志，区分主动清空的渠道。
	record.NeedsKey = record.NeedsKey || len(record.LegacyKeys) > 0
	if record.HasKey != (record.Key != "") || record.HasKey && (!validChannelKey(record.Key) || record.NeedsKey) {
		return channelRecord{}, ErrOperation
	}
	for _, kind := range channelKinds {
		catalog, ok := record.Catalogs[kind]
		if !ok {
			return channelRecord{}, ErrOperation
		}
		if record.NeedsKey {
			record.Catalogs[kind] = ChannelCatalog{CredentialVersion: catalog.CredentialVersion}
		}
	}
	return record, nil
}

// ReadChannel 只读取配置，不访问上游。
func ReadChannel(ctx context.Context) (ChannelView, error) {
	record, err := readChannel(DB.WithContext(ctx))
	return record.ChannelView, err
}

// Managed 在默认部署、已注入密钥或已保存渠道时接管模型。停用、清空后仍不回退个人服务。
func (v ChannelView) Managed() bool {
	return common.CreativeChannelOnly || v.Revision > 0 || v.Enabled
}

// RequirePersonalModels 限制旧的个人配置和独立计费服务入口。渠道读取失败时也不允许切换到其他上游。
func RequirePersonalModels(ctx context.Context) error {
	if common.CreativeChannelOnly {
		return ErrChannelOnly
	}
	channel, err := ReadChannel(ctx)
	if err != nil {
		return ErrChannelConfig
	}
	if channel.Managed() {
		return ErrChannelOnly
	}
	return nil
}

// validChannelKey 仅接收可以直接用于 Bearer 请求头的单个密钥。
func validChannelKey(key string) bool {
	return len(key) >= 12 && len(key) <= 4096 && strings.IndexFunc(key, func(c rune) bool { return c < 33 || c > 126 }) < 0
}

// applySettings 同一地址留空沿用统一密钥。换地址不带走任何旧密钥。
func (r *channelRecord) applySettings(in ChannelChange) error {
	base, err := modelclient.NormalizeBaseURL(in.BaseURL)
	in.Name, in.Remark = strings.TrimSpace(in.Name), strings.TrimSpace(in.Remark)
	// 语言、图片使用 /v1，视频使用 /api/v3，地址必须位于两者共同的根路径。
	base = strings.TrimSuffix(base, "/v1")
	if err != nil || !modelclient.CompatEndpoint(base) || len(base) > 512 || strings.ContainsAny(in.BaseURL, "?#\\") || in.Name == "" ||
		utf8.RuneCountInString(in.Name) > 128 || utf8.RuneCountInString(in.Remark) > 255 {
		return ErrChannelConfig
	}
	key := in.Key
	if key == "" && base == r.BaseURL {
		key = r.Key
	}
	if !validChannelKey(key) || base != r.BaseURL && (key == r.Key || slices.Contains(slices.Collect(maps.Values(r.LegacyKeys)), key)) {
		return ErrChannelConfig
	}
	if key != r.Key {
		r.setKey(key)
		in.ModelMapping = nil
	}
	in.BaseURL = base
	r.ChannelFields = in.ChannelFields
	return nil
}

// validChannelModel 禁止把凭据回显、控制字符或超长模型名写入目录。
func validChannelModel(id string, keys []string) bool {
	if id == "" || utf8.RuneCountInString(id) > 191 || strings.TrimSpace(id) != id || strings.IndexFunc(id, unicode.IsControl) >= 0 {
		return false
	}
	for _, key := range keys {
		if key != "" && strings.Contains(id, key) {
			return false
		}
	}
	return true
}

// fetchCatalogs 使用同一把密钥一次获取目录，按实际协议分类，不向客户端暴露上游凭据。
func (record channelRecord) fetchCatalogs(ctx context.Context) (map[string][]string, error) {
	if !record.Enabled || !record.HasKey || !validChannelKey(record.Key) {
		return nil, ErrOperation
	}
	timeout, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// catalogModel 只解析同步所需信息，忽略上游报价等其他字段。
	type catalogModel struct {
		ID        string   `json:"id"`
		Type      string   `json:"type"`
		Endpoints []string `json:"supported_endpoint_types"`
	}
	var response struct {
		Success *bool           `json:"success"`
		Error   json.RawMessage `json:"error"`
		Data    []catalogModel  `json:"data"`
	}
	cfg := modelclient.Config{ServiceID: ChannelServiceID, BaseURL: record.BaseURL, APIKey: record.Key}
	err := modelclient.GetJSON(timeout, cfg, "/v1/models", &response)
	if err != nil || response.Success != nil && !*response.Success || len(response.Error) != 0 && string(response.Error) != "null" {
		return nil, ErrChannelCatalog
	}
	// 步骤1：分组目录可能不含类型。仅在缺少类型时补充查询，失败仍可按端点和名称分类。
	types := make(map[string]string)
	if slices.ContainsFunc(response.Data, func(row catalogModel) bool { return row.Type == "" && len(row.Endpoints) == 0 }) {
		infoCtx, stop := context.WithTimeout(timeout, 3*time.Second)
		infos, _ := modelclient.ListModelsInfo(infoCtx, cfg)
		stop()
		for _, info := range infos {
			types[info.ID] = info.Type
		}
	}
	// 步骤2：保留原视频型号的识别规则，其他视频须在上游授权清单中且属于支持的 Seedance 系列。
	models := make(map[string][]string, len(channelKinds))
	for _, row := range response.Data {
		id := strings.TrimSpace(row.ID)
		if !validChannelModel(id, []string{record.Key}) {
			return nil, ErrChannelCatalog
		}
		if strings.EqualFold(id, "happywan") {
			continue
		}
		if id == channelVideoModel {
			models[modelclient.CategoryVideo] = append(models[modelclient.CategoryVideo], id)
			continue
		}
		if row.Type == "" && len(row.Endpoints) == 0 {
			row.Type = types[id]
		}
		kind, _ := modelclient.Categorize(id, &modelclient.ModelInfo{Type: row.Type}, row.Endpoints...)
		switch kind {
		case modelclient.CategoryText:
			if len(row.Endpoints) != 0 && !slices.Contains(row.Endpoints, "openai") && !slices.Contains(row.Endpoints, "/v1/chat/completions") {
				continue
			}
		case modelclient.CategoryImage:
			if utf8.RuneCountInString(id) > 128 {
				continue
			}
		case modelclient.CategoryVideo:
			if !supportedChannelVideoModel(id) {
				continue
			}
		default:
			continue
		}
		models[kind] = append(models[kind], id)
	}
	if response.Data == nil {
		return nil, ErrChannelCatalog
	}
	for kind, ids := range models {
		slices.Sort(ids)
		models[kind] = slices.Compact(ids)
	}
	return models, nil
}

// validate 拒绝会泄露新旧密钥的可读字段，以及缺失目标或覆盖真实模型名的别名。
func (r channelRecord) validate(in ChannelChange, before channelRecord) error {
	address, _ := url.PathUnescape(r.BaseURL)
	keys := append(slices.Collect(maps.Values(before.LegacyKeys)), before.Key, r.Key)
	for _, key := range keys {
		if key == "" {
			continue
		}
		for _, value := range []string{r.Name, r.BaseURL, address, r.Remark, in.Reason, in.RequestID} {
			if strings.Contains(value, key) {
				return ErrChannelConfig
			}
		}
	}
	ids := make(map[string]bool)
	for _, catalog := range r.Catalogs {
		for _, id := range catalog.Models {
			if !validChannelModel(id, keys) || ids[id] {
				return ErrChannelConfig
			}
			ids[id] = true
		}
	}
	for alias, target := range r.ModelMapping {
		if alias == channelVideoModel || !channelAlias.MatchString(alias) || !validChannelModel(alias, keys) || !ids[target] || ids[alias] {
			return ErrChannelMapping
		}
	}
	return nil
}

// ChangeChannel 在事务外获取清单，事务内复核超管、版本和密钥，保证配置与审计同时生效。
func ChangeChannel(ctx context.Context, actor *User, action string, in ChannelChange) (ChannelView, error) {
	if actor == nil || actor.Role != common.RoleRootUser || !in.Confirm || !validOperationRequest(in.RequestID, in.Reason) || common.CryptoSecret == "" ||
		(os.Getenv("CRYPTO_SECRET") == "" && os.Getenv("SESSION_SECRET") == "") {
		return ChannelView{}, ErrOperation
	}
	if len(in.LegacyKeys) != 0 || action != "save" && in.Key != "" || action == "sync" && !slices.Contains(channelKinds, in.Category) {
		return ChannelView{}, ErrChannelConfig
	}
	// 步骤1：先取模型，避免在等待上游期间持有本站的配置锁。
	var source channelRecord
	var models []string
	auditAction := "channel." + action
	if action == "sync" {
		var err error
		source, err = readChannel(DB.WithContext(ctx))
		if err != nil {
			return ChannelView{}, err
		}
		if source.Revision != in.Revision {
			return ChannelView{}, ErrRevision
		}
		catalogs, err := source.fetchCatalogs(ctx)
		models = catalogs[in.Category]
		if err == nil && len(models) == 0 {
			err = ErrChannelCatalog
		}
		if err != nil {
			if errors.Is(err, ErrChannelCatalog) {
				common.SysError(fmt.Sprintf("channel sync failed actor=%d category=%s revision=%d", actor.Id, in.Category, in.Revision))
			}
			return ChannelView{}, err
		}
		auditAction += "." + in.Category
	}
	var result ChannelView
	// 步骤2：锁定当前操作者和渠道配置并复核权限及版本，不依赖运营策略或计费表。
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := operationActor(tx, actor, common.RoleRootUser); err != nil {
			return err
		}
		before, err := readChannel(lockForUpdate(tx))
		if err != nil {
			return err
		}
		if before.Revision != in.Revision {
			return ErrRevision
		}
		next := before
		next.Catalogs = maps.Clone(before.Catalogs)
		switch action {
		case "save":
			if err := next.applySettings(in); err != nil {
				return err
			}
		case "sync":
			if source.BaseURL != before.BaseURL || source.Key != before.Key {
				return ErrRevision
			}
			// 下架型号的别名同步失效，不能因为遗留映射使整个旧目录继续生效。
			next.ModelMapping = maps.Clone(before.ModelMapping)
			for alias, target := range before.ModelMapping {
				if slices.Contains(before.Catalogs[in.Category].Models, target) && !slices.Contains(models, target) {
					delete(next.ModelMapping, alias)
				}
			}
			catalog := before.Catalogs[in.Category]
			catalog.Models, catalog.SyncedAt = models, time.Now().Unix()
			next.Catalogs[in.Category] = catalog
		case "clear":
			next = channelRecord{}
			next.setKey("")
		default:
			return ErrOperation
		}
		next.Revision = before.Revision + 1
		if err := next.validate(in, before); err != nil {
			return err
		}
		// 步骤3：配置密文、任务版本和脱敏审计原子发布。
		if err := next.publish(tx); err != nil {
			return err
		}
		result = next.ChannelView
		after := struct {
			ChannelView
			KeyReplaced bool `json:",omitempty"`
		}{result, before.HasKey && next.HasKey && before.Key != next.Key}
		return auditOperation(tx, actor, auditAction, channelOption, in.Reason, in.RequestID, before.ChannelView, after)
	})
	if err == nil {
		common.SysLog(fmt.Sprintf("channel action=%s actor=%d revision=%d enabled=%t synced=%d", auditAction, actor.Id, result.Revision, result.Enabled, len(models)))
	}
	return result, err
}

// publish 将已校验的新版本写入调用方事务。首次只能插入，不能覆盖其他实例或管理员刚写入的配置。
func (next *channelRecord) publish(tx *gorm.DB) error {
	if len(next.LegacyKeys) != 0 || next.Revision > maxSiteChannelVersion {
		return ErrChannelConfig
	}
	if err := clearChannelKeyCopies(tx); err != nil {
		return err
	}
	// 仅在更换凭据时更新版本。目录同步不影响已提交视频和素材。
	for _, kind := range channelKinds {
		catalog := next.Catalogs[kind]
		if !next.HasKey || catalog.CredentialVersion > 0 {
			continue
		}
		catalog.CredentialVersion = int(next.Revision)
		next.Catalogs[kind] = catalog
		if kind != modelclient.CategoryVideo {
			continue
		}
		// 历史视频只需验证提交时的地址，密钥仅随当前渠道配置保存。
		credential := CreativeModelCredential{ServiceID: ChannelServiceID, Version: catalog.CredentialVersion,
			BaseURL: next.BaseURL, CreatedAt: time.Now().Unix()}
		if err := tx.Create(&credential).Error; err != nil {
			return err
		}
	}
	return next.saveChannel(tx, next.Revision == 1)
}

// saveChannel 将可调用目录和模型状态放在同一事务中保存。
func (next *channelRecord) saveChannel(tx *gorm.DB, create bool) error {
	plain, err := common.Marshal(next)
	if err != nil {
		return err
	}
	sealed, err := encryptModelKey(string(plain))
	if err != nil {
		return err
	}
	// 兼容已有 MySQL TEXT 列，超限时保留完整的旧版本。
	if len(sealed) > 65535 {
		return ErrChannelSize
	}
	if err := next.saveModelStates(tx); err != nil {
		return err
	}
	row := Option{Key: channelOption, Value: sealed}
	if create {
		return tx.Create(&row).Error
	}
	return tx.Model(&row).Update("value", sealed).Error
}

// SyncInitialChannel 在恢复任务前移除受管渠道旧密文。只有首次配置或已启用的旧默认地址可导入本机统一密钥。
func SyncInitialChannel() {
	// 步骤1：锁定渠道后只清理保留服务编号的历史密文。清空、停用或已经换钥的站点也执行清理。
	var source channelRecord
	var upgraded bool
	persistent := common.CryptoSecret != "" && (os.Getenv("CRYPTO_SECRET") != "" || os.Getenv("SESSION_SECRET") != "")
	err := DB.Transaction(func(tx *gorm.DB) error {
		before, err := readChannel(lockForUpdate(tx))
		if err != nil {
			return err
		}
		if len(before.LegacyKeys) == 0 {
			source = before
			return clearChannelKeyCopies(tx)
		}
		if !persistent {
			return ErrChannelConfig
		}

		// 步骤2：不可信地址、停用或缺少新密钥时保留基本设置并停用，等待超管显式配置。
		var key string
		if before.Enabled && before.BaseURL == defaultChannelURL {
			if env := os.Getenv("YUNDASHI_API_KEY"); validChannelKey(env) {
				key = env
			}
		}
		next := before
		next.setKey(key)
		next.Enabled, next.NeedsKey = next.HasKey, !next.HasKey
		next.ModelMapping = nil
		next.Revision++
		if err := next.validate(ChannelChange{}, before); err != nil {
			return err
		}
		if err := next.publish(tx); err != nil {
			return err
		}
		if err := auditOperation(tx, &User{}, "channel.upgrade", channelOption, "清除旧版分类密钥和历史密钥副本",
			fmt.Sprintf("channel-upgrade-v%d", next.Revision), before.ChannelView, next.ChannelView); err != nil {
			return err
		}
		source, upgraded = next, true
		// 旧映射仅在新目录验证通过后恢复，不在等待上游期间开放旧目录。
		source.ModelMapping = before.ModelMapping
		return nil
	})
	if err != nil {
		common.SysError("channel initialization failed: unable to prepare shared credentials")
		return
	}
	if upgraded {
		common.SysLog(fmt.Sprintf("channel upgraded revision=%d enabled=%t needs_key=%t", source.Revision, source.Enabled, source.NeedsKey))
	}
	if !source.Enabled {
		return
	}
	if !persistent {
		common.SysError("channel initialization requires a persistent CRYPTO_SECRET or SESSION_SECRET")
		return
	}
	go syncChannelCatalogs(context.Background(), source)
}

// clearChannelKeyCopies 只清空受管服务的历史密钥列。启动迁移和后台发布均在锁定渠道的事务中执行。
func clearChannelKeyCopies(tx *gorm.DB) error {
	return tx.Model(&CreativeModelCredential{}).Where("service_id = ? AND encrypted_key <> ?", ChannelServiceID, "").
		UpdateColumn("encrypted_key", "").Error
}

// syncChannelCatalogs 一次获取所有分类，空分类也覆盖旧目录。
func syncChannelCatalogs(ctx context.Context, before channelRecord) {
	next := before
	next.Catalogs = maps.Clone(before.Catalogs)
	catalogs, err := next.fetchCatalogs(ctx)
	if err != nil {
		common.SysError("channel sync failed: model catalog unavailable")
		return
	}
	now := time.Now().Unix()
	changed := before.Revision == 0
	available := make(map[string]bool)
	for _, kind := range channelKinds {
		models := catalogs[kind]
		for _, name := range models {
			available[name] = true
		}
		if !slices.Equal(before.Catalogs[kind].Models, models) {
			changed = true
		}
		catalog := next.Catalogs[kind]
		catalog.Models, catalog.SyncedAt = models, now
		next.Catalogs[kind] = catalog
	}
	// 过期别名和与新型号重名的别名都不能阻断其他型号下架。
	next.ModelMapping = maps.Clone(before.ModelMapping)
	for alias, target := range next.ModelMapping {
		if !available[target] || available[alias] {
			delete(next.ModelMapping, alias)
			changed = true
		}
	}
	if changed {
		next.Revision++
	}
	if err := next.validate(ChannelChange{}, before); err != nil {
		common.SysError("channel sync failed: invalid model catalog")
		return
	}

	// 步骤2：事务内重新核对源版本，避免覆盖其他实例或后台的并发操作。
	err = DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := readChannel(lockForUpdate(tx))
		if err != nil {
			return err
		}
		if current.Revision != before.Revision || current.BaseURL != before.BaseURL || current.Key != before.Key {
			return ErrRevision
		}
		if !changed {
			// 仅刷新同步时间，避免干扰正在编辑配置的管理员。
			return next.saveChannel(tx, false)
		}
		if err := next.publish(tx); err != nil {
			return err
		}
		return auditOperation(tx, &User{}, "channel.auto_sync", channelOption, "自动同步统一渠道模型", fmt.Sprintf("channel-shared-v%d", next.Revision), current.ChannelView, next.ChannelView)
	})
	if err == nil && changed {
		common.SysLog(fmt.Sprintf("channel synchronized revision=%d categories=%d", next.Revision, len(catalogs)))
	} else if err != nil && !errors.Is(err, ErrRevision) {
		common.SysError("channel sync failed: unable to save configuration")
	}
}
