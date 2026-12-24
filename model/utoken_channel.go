package model

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/pkg/modelclient"
	"golang.org/x/sync/singleflight"
)

// 沿用画布的统一服务号和协议。站点配置使用递增修订号，原站凭据使用独立的雪花 ID 作为版本。
const maxSiteChannelVersion = math.MaxInt32

var (
	ErrUtokenCredential = errors.New("原站通用 Key 不可用，请检查原站密钥后重新登录")
	utokenCatalogs      singleflight.Group
)

// IsUtokenChannel 仅用服务端解析或持久化的服务号和凭据版本区分两种计费来源。
func IsUtokenChannel(serviceID, version int) bool {
	return serviceID == ChannelServiceID && version > maxSiteChannelVersion
}

// RequirePersonalBilling 旧版独立积分入口只允许仍使用个人服务的账号新下单，不影响存量订单。
func RequirePersonalBilling(ctx context.Context, userID int) error {
	if err := RequirePersonalModels(ctx); err != nil {
		return err
	}
	upstream, err := UsesUtokenModels(ctx, userID)
	if err != nil {
		return err
	}
	if upstream {
		return ErrChannelOnly
	}
	return nil
}

// UsesUtokenModels 根据当前绑定确定网页账号的模型来源。绑定缺失的原站账号禁止回退到站点渠道。
func UsesUtokenModels(ctx context.Context, userID int) (bool, error) {
	var owner struct {
		Upstream    int64
		PasswordTag string
	}
	const prefix = "!utoken-"
	q := compatDB().WithContext(ctx).Model(&User{}).
		Select("COALESCE(b.utoken_user_id, 0) AS upstream, SUBSTR(users.password, 1, ?) AS password_tag", len(prefix)).
		Joins("LEFT JOIN utoken_bindings b ON b.local_user_id = users.id").
		Where("users.id = ?", userID).Take(&owner)
	if q.Error != nil {
		return false, ErrDatabase
	}
	if owner.Upstream == 0 && owner.PasswordTag == prefix {
		return false, ErrUtokenCredential
	}
	return owner.Upstream > 0, nil
}

// userModelChannel 为网页、导演和素材操作选择渠道。原站用户不依赖站点密钥、地址或运营目录。
func userModelChannel(ctx context.Context, userID int) (channelRecord, error) {
	upstream, err := UsesUtokenModels(ctx, userID)
	if err != nil {
		return channelRecord{}, err
	}
	if upstream {
		return utokenChannel(ctx, userID, 0)
	}
	channel, err := readChannel(DB.WithContext(ctx))
	if err != nil {
		return channelRecord{}, ErrChannelConfig
	}
	return channel, nil
}

// ReadUserChannel 只向网页设置提供当前账号的模型目录，不暴露凭据。
func ReadUserChannel(ctx context.Context, userID int) (ChannelView, error) {
	channel, err := userModelChannel(ctx, userID)
	return channel.ChannelView, err
}

// utokenChannel 只向原站请求本人可用的模型。桌面请求须同时匹配鉴权时的令牌编号。
func utokenChannel(ctx context.Context, userID, tokenID int) (channelRecord, error) {
	// 步骤1。先核对有效凭证及其签发地址，不接受客户端或后台传入的地址。
	cfg, row, err := utokenModelConfigOn(compatDB().WithContext(ctx), userID)
	if err != nil || tokenID != 0 && tokenID != cfg.CredentialVersion {
		return channelRecord{}, ErrUtokenCredential
	}
	var channel channelRecord
	channel.Name, channel.BaseURL, channel.Enabled = "云大师", cfg.BaseURL, true
	channel.setKey(cfg.APIKey)
	// 步骤2。仅合并同一凭证的并发目录请求。沿用站点的能力分类、视频型号和响应脱敏校验。
	result := utokenCatalogs.DoChan(strconv.FormatInt(row.ID, 10), func() (any, error) {
		return channel.fetchCatalogs(context.Background())
	})
	select {
	case <-ctx.Done():
		return channelRecord{}, ctx.Err()
	case res := <-result:
		if res.Err != nil {
			return channelRecord{}, ErrUtokenCredential
		}
		for kind, models := range res.Val.(map[string][]string) {
			channel.Catalogs[kind] = ChannelCatalog{Models: models, CredentialVersion: cfg.CredentialVersion}
		}
	}
	if row.ExpiresAt <= time.Now().Unix() {
		return channelRecord{}, ErrUtokenCredential
	}
	return channel, nil
}

// utokenTaskConfig 按已受理任务的原凭证编号核对归属。原站按账号查视频，换钥后仅使用同一绑定的当前 Key。
func utokenTaskConfig(userID, version int, name string) (modelclient.Config, error) {
	cfg, row, err := utokenModelConfigOn(compatDB(), userID)
	if err != nil {
		return modelclient.Config{}, ErrUtokenCredential
	}
	if int64(version) != row.ID {
		var old CompatCredential
		err := compatDB().Select("id", "token_id", "key_type", "service_code", "video_model", "is_video_4k").
			Where("id = ? AND user_id = ? AND utoken_user_id = ? AND kind = ? AND deleted = 0",
				version, userID, row.UtokenUserID, utokenHistoryKind).Take(&old).Error
		if err != nil || !old.isUniversalModelKey() {
			return modelclient.Config{}, ErrUtokenCredential
		}
	}
	cfg.Model = name
	return cfg, nil
}
