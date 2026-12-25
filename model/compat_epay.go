package model

import (
	"context"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const epayOption = "CreativePointsEpayV1"

// EpaySettings 是超管视图和审计快照。密钥不进入返回值或审计。
type EpaySettings struct {
	Revision                                  int64
	Enabled, Compliance, HasKey               bool
	Address, PublicURL, CallbackURL, Merchant string
	Methods                                   []string
	Prices                                    map[int64]int64
}

type EpayChange struct {
	EpaySettings
	Key, RequestID, Reason string
	Confirm                bool
}

type epayRecord struct {
	EpaySettings
	Key string
}

// ReadEpay 只有从未保存过的站点可使用环境变量。读取或解密失败时禁止切回另一套商户。
func ReadEpay(ctx context.Context) (EpaySettings, string, error) {
	if DB == nil {
		return EpaySettings{}, "", ErrOperation
	}
	return readEpay(DB.WithContext(ctx))
}

func readEpay(tx *gorm.DB) (EpaySettings, string, error) {
	var row Option
	if err := tx.Where(&Option{Key: epayOption}).Limit(1).Find(&row).Error; err != nil {
		return EpaySettings{}, "", err
	}
	if row.Key == "" {
		cfg := EpaySettings{
			Enabled: os.Getenv("POINTS_EPAY_ENABLED") == "true", Compliance: os.Getenv("POINTS_EPAY_COMPLIANCE") == "v1",
			Merchant: os.Getenv("POINTS_EPAY_PID"), Address: strings.TrimRight(os.Getenv("POINTS_EPAY_ADDRESS"), "/"),
			PublicURL: strings.TrimRight(os.Getenv("POINTS_EPAY_PUBLIC_URL"), "/"),
		}
		key := os.Getenv("POINTS_EPAY_KEY")
		cfg.HasKey = key != ""
		if methods := os.Getenv("POINTS_EPAY_METHODS"); methods != "" {
			cfg.Methods = strings.Split(methods, ",")
			for i := range cfg.Methods {
				cfg.Methods[i] = strings.TrimSpace(cfg.Methods[i])
			}
		}
		if common.UnmarshalJsonStr(os.Getenv("POINTS_EPAY_PRICES"), &cfg.Prices) != nil {
			cfg.Prices = nil
		}
		return cfg, key, nil
	}
	plain, err := decryptModelKey(row.Value)
	var saved epayRecord
	if err != nil || common.UnmarshalJsonStr(plain, &saved) != nil || saved.Revision < 1 {
		return EpaySettings{}, "", ErrOperation
	}
	return saved.EpaySettings, saved.Key, nil
}

var (
	epayPartner = regexp.MustCompile("^[a-zA-Z0-9_-]{1,32}$")
	epayMethod  = regexp.MustCompile("^[a-z0-9_]{1,32}$")
)

func ValidEpayMethod(s string) bool { return epayMethod.MatchString(s) }

// CanNotify 保留原验签门槛，商品下架不影响已发起订单的回调。
func (s EpaySettings) CanNotify(key string) bool {
	return s.Enabled && s.Compliance && epayPartner.MatchString(s.Merchant) && len(key) >= 16 && strings.TrimSpace(key) == key
}

// Valid 同时用于保存和发起支付，关闭时允许填写不完整的配置。
func (s EpaySettings) Valid(key string) bool {
	if s.Enabled && (!s.CanNotify(key) || s.Address == "" || s.PublicURL == "" || len(s.Methods) == 0 || len(s.Prices) == 0) {
		return false
	}
	if s.Merchant != "" && !epayPartner.MatchString(s.Merchant) || key != "" && (len(key) < 16 || strings.TrimSpace(key) != key) {
		return false
	}
	for _, raw := range []string{s.Address, s.PublicURL, s.CallbackURL} {
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(raw, "?#&\\ ") ||
			strings.EqualFold(strings.TrimRight(u.Hostname(), "."), "token.uyaogui.com") {
			return false
		}
	}
	for i, method := range s.Methods {
		if !ValidEpayMethod(method) || slices.Contains(s.Methods[:i], method) {
			return false
		}
	}
	const maxSafeInteger = 1<<53 - 1
	for amount, fen := range s.Prices {
		if amount < 1 || amount > maxSafeInteger || fen < 1 || fen > maxSafeInteger {
			return false
		}
	}
	return true
}

// SaveEpay 用现有站点配置表保存加密快照。事务中复核操作者、修订号并追加审计。
func SaveEpay(ctx context.Context, actor *User, in EpayChange) (EpaySettings, error) {
	if actor == nil || !in.Confirm || !validOperationRequest(in.RequestID, in.Reason) {
		return EpaySettings{}, ErrOperation
	}
	// 未配置固定密钥时进程会随机生成临时密钥，重启后无法验签。
	if common.CryptoSecret == "" || (os.Getenv("CRYPTO_SECRET") == "" && os.Getenv("SESSION_SECRET") == "") {
		return EpaySettings{}, ErrOperation
	}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := operationActor(tx, actor, common.RoleRootUser); err != nil {
			return err
		}
		before, key, err := readEpay(lockForUpdate(tx))
		if err != nil {
			return err
		}
		if before.Revision != in.Revision {
			return ErrRevision
		}
		if in.Key == "" {
			if before.HasKey && (in.Merchant != before.Merchant || in.Address != before.Address) {
				return ErrOperation
			}
			in.Key = key
		}
		in.HasKey = in.Key != ""
		if in.HasKey && (strings.Contains(in.Reason, in.Key) || strings.Contains(in.RequestID, in.Key)) {
			return ErrOperation
		}
		in.Revision++
		if !in.Valid(in.Key) {
			return ErrOperation
		}
		// 缺少入账条件时不能从控制台开放收款。
		if in.Enabled && (!pointsReady || !tx.Migrator().HasTable(&CompatWalletOrder{}) || !tx.Migrator().HasTable(&CompatWalletReceipt{})) {
			return ErrOperation
		}
		plain, err := common.Marshal(epayRecord{in.EpaySettings, in.Key})
		if err != nil {
			return err
		}
		sealed, err := encryptModelKey(string(plain))
		if err != nil {
			return err
		}
		row := Option{Key: epayOption, Value: sealed}
		if before.Revision == 0 {
			err = tx.Create(&row).Error
		} else {
			err = tx.Model(&row).Update("value", sealed).Error
		}
		if err != nil {
			return err
		}
		// 已有密钥被替换时 HasKey 不变，单独标记，不记录密钥内容。
		after := struct {
			EpaySettings
			KeyReplaced bool `json:",omitempty"`
		}{in.EpaySettings, before.HasKey && in.Key != key}
		return auditOperation(tx, actor, "epay", epayOption, in.Reason, in.RequestID, before, after)
	})
	return in.EpaySettings, err
}
