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
	channelOption     = "CreativeUpstreamChannelV1"
	ChannelServiceID  = modelclient.ChannelServiceID
	channelVideoModel = "doubao-seedance-2.0"
)

var (
	channelAlias      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,119}$`)
	channelKinds      = []string{modelclient.CategoryText, modelclient.CategoryImage, modelclient.CategoryVideo}
	ErrChannelConfig  = errors.New("请检查渠道名称、地址和密钥。不同类别须使用不同密钥，更换地址请重新配置密钥")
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

// ChannelCatalog 记录对应凭据下获取的模型，不代表生成授权。
type ChannelCatalog struct {
	HasKey            bool
	Models            []string
	SyncedAt          int64
	CredentialVersion int
}

// ChannelView 为控制台与审计共用的脱敏视图。
type ChannelView struct {
	ChannelFields
	Revision int64
	Catalogs map[string]ChannelCatalog
}

// ChannelChange 使用单一修订号保护整套配置，客户端只提交要替换的密钥。
type ChannelChange struct {
	ChannelFields
	Revision                    int64
	Keys                        map[string]string
	Category, Reason, RequestID string
	Confirm                     bool
}

// channelRecord 只用于加密存储，不得直接返回给客户端或传入审计。
type channelRecord struct {
	ChannelView
	Keys map[string]string
}

// initialChannel 仅在数据库从未保存配置时读取启动环境。初始密钥只能发往云大师。
func initialChannel() (channelRecord, error) {
	record := channelRecord{Keys: make(map[string]string)}
	record.Name, record.BaseURL = "云大师", "https://token.yundashi.com"
	record.Catalogs = make(map[string]ChannelCatalog)
	for _, kind := range channelKinds {
		key := os.Getenv("YUNDASHI_" + strings.ToUpper(kind) + "_KEY")
		if key == "" {
			record.Catalogs[kind] = ChannelCatalog{}
			continue
		}
		if !validChannelKey(key) || slices.Contains(slices.Collect(maps.Values(record.Keys)), key) {
			return channelRecord{}, ErrChannelConfig
		}
		record.Keys[kind] = key
		record.Catalogs[kind] = ChannelCatalog{HasKey: true}
		record.Enabled = true
	}
	return record, nil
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

// decodeChannel 校验已保存的渠道配置，任何类别的密钥状态不一致都停止解析。
func decodeChannel(sealed string) (channelRecord, error) {
	raw, err := decryptModelKey(sealed)
	var record channelRecord
	if err != nil || common.UnmarshalJsonStr(raw, &record) != nil || record.Revision < 1 {
		return channelRecord{}, ErrOperation
	}
	for _, kind := range channelKinds {
		catalog, ok := record.Catalogs[kind]
		if !ok || catalog.HasKey != (record.Keys[kind] != "") {
			return channelRecord{}, ErrOperation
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

// applySettings 同一地址留空沿用原密钥，换地址不带走任何旧密钥。仅重置受影响的目录及别名。
func (r *channelRecord) applySettings(in ChannelChange) error {
	base, err := modelclient.NormalizeBaseURL(in.BaseURL)
	in.Name, in.Remark = strings.TrimSpace(in.Name), strings.TrimSpace(in.Remark)
	// 语言、图片使用 /v1，视频使用 /api/v3，地址必须位于两者共同的根路径。
	base = strings.TrimSuffix(base, "/v1")
	if err != nil || !modelclient.CompatEndpoint(base) || len(base) > 512 || strings.ContainsAny(in.BaseURL, "?#\\") || in.Name == "" ||
		utf8.RuneCountInString(in.Name) > 128 || utf8.RuneCountInString(in.Remark) > 255 {
		return ErrChannelConfig
	}
	for kind := range in.Keys {
		if !slices.Contains(channelKinds, kind) {
			return ErrChannelConfig
		}
	}
	keys := make(map[string]string)
	for _, kind := range channelKinds {
		key := in.Keys[kind]
		if key == "" && base == r.BaseURL {
			key = r.Keys[kind]
		}
		if key != "" {
			if !validChannelKey(key) ||
				base != r.BaseURL && slices.Contains(slices.Collect(maps.Values(r.Keys)), key) {
				return ErrChannelConfig
			}
			for _, used := range keys {
				if used == key {
					return ErrChannelConfig
				}
			}
			keys[kind] = key
		}
		if key != r.Keys[kind] {
			for alias, target := range in.ModelMapping {
				if slices.Contains(r.Catalogs[kind].Models, target) {
					delete(in.ModelMapping, alias)
				}
			}
			r.Catalogs[kind] = ChannelCatalog{HasKey: key != ""}
		}
	}
	if len(keys) == 0 {
		return ErrChannelConfig
	}
	in.BaseURL = base
	r.ChannelFields, r.Keys = in.ChannelFields, keys
	return nil
}

// validChannelModel 禁止把凭据回显、控制字符或超长模型名写入目录。
func validChannelModel(id string, keys map[string]string) bool {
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

// fetchModels 只向当前快照中的渠道发送本类密钥。额外类型信息不能扩大目录权限。
func (record channelRecord) fetchModels(ctx context.Context, category string) ([]string, error) {
	key := record.Keys[category]
	if !record.Enabled || !slices.Contains(channelKinds, category) || key == "" {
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
	cfg := modelclient.Config{ServiceID: ChannelServiceID, BaseURL: record.BaseURL, APIKey: key}
	err := modelclient.GetJSON(timeout, cfg, "/v1/models", &response)
	if err != nil || response.Success != nil && !*response.Success || len(response.Error) != 0 && string(response.Error) != "null" {
		return nil, ErrChannelCatalog
	}
	// 步骤1：分组目录可能不含类型。仅在缺少类型时补充查询，失败仍可按端点和名称分类。
	types := make(map[string]string)
	if category != modelclient.CategoryVideo && slices.ContainsFunc(response.Data, func(row catalogModel) bool { return row.Type == "" && len(row.Endpoints) == 0 }) {
		infoCtx, stop := context.WithTimeout(timeout, 3*time.Second)
		infos, _ := modelclient.ListModelsInfo(infoCtx, cfg)
		stop()
		for _, info := range infos {
			types[info.ID] = info.Type
		}
	}
	// 步骤2：只保留可由本类协议执行的型号，视频密钥严格按已确认的绑定过滤。
	var ids []string
	for _, row := range response.Data {
		id := strings.TrimSpace(row.ID)
		// 导演图片生成记录的模型名上限是 128 个字符。跳过无法保存的单项，避免其阻断其他型号。
		if !validChannelModel(id, record.Keys) || category == modelclient.CategoryImage && utf8.RuneCountInString(id) > 128 {
			continue
		}
		// /v1/models 可能列出整个分组，视频密钥只授权已确认的精确型号。
		if category == modelclient.CategoryVideo {
			if id == channelVideoModel {
				ids = append(ids, id)
			}
			continue
		}
		if id == channelVideoModel || strings.EqualFold(id, "happywan") {
			continue
		}
		if row.Type == "" && len(row.Endpoints) == 0 {
			row.Type = types[id]
		}
		kind, _ := modelclient.Categorize(id, &modelclient.ModelInfo{Type: row.Type}, row.Endpoints...)
		if kind == modelclient.CategoryText && len(row.Endpoints) != 0 &&
			!slices.Contains(row.Endpoints, "openai") && !slices.Contains(row.Endpoints, "/v1/chat/completions") {
			continue
		}
		if kind == category {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, ErrChannelCatalog
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

// validate 拒绝会泄露密钥的可读字段，以及缺失目标或覆盖真实模型名的别名。
func (r channelRecord) validate(in ChannelChange, oldKeys map[string]string) error {
	address, _ := url.PathUnescape(r.BaseURL)
	for _, keys := range []map[string]string{oldKeys, r.Keys} {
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
	}
	ids := make(map[string]bool)
	for _, catalog := range r.Catalogs {
		for _, id := range catalog.Models {
			if !validChannelModel(id, r.Keys) || ids[id] {
				return ErrChannelConfig
			}
			ids[id] = true
		}
	}
	for alias, target := range r.ModelMapping {
		if alias == channelVideoModel || !channelAlias.MatchString(alias) || !validChannelModel(alias, r.Keys) || !validChannelModel(alias, oldKeys) || !ids[target] || ids[alias] {
			return ErrChannelMapping
		}
	}
	return nil
}

// ChangeChannel 在事务外获取清单，事务内复核超管、版本和密钥，保证配置与审计同时生效。
func ChangeChannel(ctx context.Context, actor *User, action string, in ChannelChange) (ChannelView, error) {
	if actor == nil || actor.Role != common.RoleRootUser || !in.Confirm || !codePattern.MatchString(in.RequestID) ||
		strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 || common.CryptoSecret == "" ||
		(os.Getenv("CRYPTO_SECRET") == "" && os.Getenv("SESSION_SECRET") == "") {
		return ChannelView{}, ErrOperation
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
		models, err = source.fetchModels(ctx, in.Category)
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
			if source.BaseURL != before.BaseURL || source.Keys[in.Category] != before.Keys[in.Category] {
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
			next = channelRecord{ChannelView: ChannelView{Catalogs: make(map[string]ChannelCatalog)}}
			for _, kind := range channelKinds {
				next.Catalogs[kind] = ChannelCatalog{}
			}
		default:
			return ErrOperation
		}
		next.Revision = before.Revision + 1
		if err := next.validate(in, before.Keys); err != nil {
			return err
		}
		// 步骤3：密文、任务凭据和脱敏审计原子发布。
		if err := next.publish(tx); err != nil {
			return err
		}
		result = next.ChannelView
		return auditOperation(tx, actor, auditAction, channelOption, in.Reason, in.RequestID, before.ChannelView, result)
	})
	if err == nil {
		common.SysLog(fmt.Sprintf("channel action=%s actor=%d revision=%d enabled=%t synced=%d", auditAction, actor.Id, result.Revision, result.Enabled, len(models)))
	}
	return result, err
}

// publish 将已校验的新版本写入调用方事务。首次只能插入，不能覆盖其他实例或管理员刚写入的配置。
func (next *channelRecord) publish(tx *gorm.DB) error {
	// 仅在更换凭据时更新版本。目录同步或换其他类别的密钥不影响视频任务和素材。
	for _, kind := range channelKinds {
		catalog := next.Catalogs[kind]
		if !catalog.HasKey || catalog.CredentialVersion > 0 {
			continue
		}
		catalog.CredentialVersion = int(next.Revision)
		next.Catalogs[kind] = catalog
		if kind != modelclient.CategoryVideo {
			continue
		}
		cipher, err := encryptModelKey(next.Keys[kind])
		if err != nil {
			return err
		}
		credential := CreativeModelCredential{ServiceID: ChannelServiceID, Version: catalog.CredentialVersion,
			BaseURL: next.BaseURL, EncryptedKey: cipher, CreatedAt: time.Now().Unix()}
		if err := tx.Create(&credential).Error; err != nil {
			return err
		}
	}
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
	row := Option{Key: channelOption, Value: sealed}
	if next.Revision == 1 {
		return tx.Create(&row).Error
	}
	return tx.Model(&row).Update("value", sealed).Error
}

// SyncInitialChannel 首次启动时按环境中已配置的类别拉取清单。已有配置（包括清空和停用）永远由后台维护。
func SyncInitialChannel() {
	before, err := readChannel(DB)
	if err != nil {
		common.SysError("channel initialization skipped: configuration unavailable")
		return
	}
	if before.Revision != 0 || !before.Enabled {
		return
	}
	if common.CryptoSecret == "" || (os.Getenv("CRYPTO_SECRET") == "" && os.Getenv("SESSION_SECRET") == "") {
		common.SysError("channel initialization requires a persistent CRYPTO_SECRET or SESSION_SECRET")
		return
	}
	// 步骤1：在事务外按类别获取，失败的类别留空，可在后台单独重试。
	next := before
	next.Catalogs = maps.Clone(before.Catalogs)
	synced := 0
	for _, kind := range channelKinds {
		catalog := before.Catalogs[kind]
		if !catalog.HasKey {
			continue
		}
		models, err := before.fetchModels(context.Background(), kind)
		if err != nil {
			common.SysError("channel initialization failed category=" + kind)
			continue
		}
		catalog.Models, catalog.SyncedAt = models, time.Now().Unix()
		next.Catalogs[kind] = catalog
		synced++
	}
	if synced == 0 {
		return
	}
	// 步骤2：仅在数据库仍未配置时发布首版，避免启动同步覆盖并发的人工变更。
	next.Revision = 1
	if err := next.validate(ChannelChange{}, before.Keys); err != nil {
		common.SysError("channel initialization failed: invalid model catalog")
		return
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		current, err := readChannel(lockForUpdate(tx))
		if err != nil {
			return err
		}
		if current.Revision != 0 || current.BaseURL != before.BaseURL || !maps.Equal(current.Keys, before.Keys) {
			return ErrRevision
		}
		if err := next.publish(tx); err != nil {
			return err
		}
		return auditOperation(tx, &User{}, "channel.init", channelOption, "首次同步环境配置的渠道模型", "channel-init-v1", before.ChannelView, next.ChannelView)
	})
	if err == nil {
		common.SysLog(fmt.Sprintf("channel initialized revision=1 categories=%d", synced))
	} else if !errors.Is(err, ErrRevision) {
		common.SysError("channel initialization failed: unable to save configuration")
	}
}
