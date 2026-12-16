package model

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var billingReady atomic.Bool
var ErrBilling = errors.New("消费方式未开放或请求规格无效")
var ErrQuote = errors.New("报价已变更，请重新确认")
var ErrCapacity = errors.New("已达到成本预算、消费或并发上限")
var modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,119}$`)

// BillingPolicy 同一时区与币种的消费总限额，零值不开放积分。
type BillingPolicy struct {
	// 新阈值默认关闭，WarnOnly 不降低原有硬限制。
	MonthlyCost, DirectorCost, WorkbenchCost, CanvasCost, NonMemberPoints int64
	CallsPerMinute, FailurePercent                                        int64
	WarnOnly                                                              bool
	Canvas, Text, Audio, ASR                                              bool
	Enabled, Legacy, Image, Video, Director, Workbench                    bool
	Default                                                               string
	Users                                                                 []int
	DailyCost, DailyPoints, UserPoints, MaxPoints, UserJobs               int64
	BlockedModels, BlockedLegacy                                          []string
}

// BillingConfig 独立于活动预算的跨实例写锁。
type BillingConfig struct {
	PointAudit
	Scope    string `gorm:"size:20;uniqueIndex:uk_model_billing_config_scope"`
	Revision int64
	Policy   ConfigJSON[BillingPolicy] `gorm:"type:text"`
}

func (BillingConfig) TableName() string { return "model_billing_config" }

// PlatformService 每次变更新增不可变版本，服务代码跨版本保持不变。
type PlatformService struct {
	PointAudit
	Code                        string               `gorm:"size:60;uniqueIndex:uk_platform_service_snapshot_code_revision"`
	Revision                    int64                `gorm:"uniqueIndex:uk_platform_service_snapshot_code_revision"`
	Name, Account, Hint, Status string               `gorm:"size:128"`
	BaseURL                     string               `gorm:"size:512"`
	Cipher                      string               `gorm:"type:text" json:"-"`
	Models                      ConfigJSON[[]string] `gorm:"type:text"`
	DailyCost, Jobs, Rate       int64
}

func (PlatformService) TableName() string { return "platform_service_snapshot" }

// ModelPrice 价格版本按服务、模型、能力和规格唯一匹配，成本按人民币分。
type ModelPrice struct {
	CanvasMode                                        string `gorm:"size:24"`
	InputLimit, InputPrice, InputCost                 int64
	LimitCharge                                       bool `gorm:"column:is_limit_charge"`
	LimitDaily                                        bool `gorm:"column:is_limit_daily"`
	AllowFree                                         bool `gorm:"column:is_allow_free"`
	Promote                                           bool `gorm:"column:is_promote"`
	LevelDiscount                                     bool `gorm:"column:is_level_discount"`
	RestrictSources                                   bool `gorm:"column:is_restrict_sources"`
	MaxCharge, UserDaily, FreeDaily                   int64
	PromoStart, PromoEnd, PromoPrice, PromoInputPrice int64
	Level                                             string `gorm:"size:64"`
	LevelRate                                         int
	Sources                                           ConfigJSON[[]string] `gorm:"type:text"`
	MemberOnly                                        bool                 `gorm:"column:is_member_only"`
	PointAudit
	Code                                                                     string `gorm:"size:60;uniqueIndex:uk_model_price_snapshot_code_revision"`
	Revision                                                                 int64  `gorm:"uniqueIndex:uk_model_price_snapshot_code_revision"`
	Service, Model, Capability, Business, Mode, Spec, Unit, Currency, Status string `gorm:"size:128"`
	Price, Minimum, Maximum, Cost, DailyCost, Jobs, Effective                int64
}

func (ModelPrice) TableName() string { return "model_price_snapshot" }

// BillingChange 请求号、原因和乐观版本用于配置审计。
type BillingChange struct {
	RequestID, Reason, Key string
	Confirm                bool
	Revision               int64
	Policy                 BillingPolicy
	Service                PlatformService
	Price                  ModelPrice
}

// InitBilling 只初始化本地计费表，默认原有模式，禁止自动开启积分。
func InitBilling() error {
	billingReady.Store(false)
	if err := DB.AutoMigrate(&BillingConfig{}, &PlatformService{}, &ModelPrice{}, &ConsumeOrder{}, &ConsumeLog{}, &ImageInput{}, &UserMembership{}); err != nil {
		return err
	}
	if err := InitCanvas(); err != nil {
		return err
	}
	c := BillingConfig{PointAudit: pointAudit("system"), Scope: "platform", Revision: 1}
	c.Policy.Data = BillingPolicy{Legacy: true, Default: "legacy"}
	err := DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&c).Error
	if err == nil {
		billingReady.Store(true)
	}
	return err
}

// billingTx 按配置、订单、账户顺序串行写入，网络请求不得进入回调。
func billingTx(ctx context.Context, fn func(*gorm.DB, *BillingConfig) error) error {
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			if err := tx.Model(&BillingConfig{}).Where("scope=?", "platform").UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
				return err
			}
		}
		var c BillingConfig
		if err := lockForUpdate(tx).Where("scope=?", "platform").First(&c).Error; err != nil {
			return err
		}
		return fn(tx, &c)
	})
}

// PlatformConfig 运维核验独立计费主体后，在部署环境绑定主体、精确地址和凭证指纹。
// 不允许把已有密钥带到另一个地址，保留旧绑定供历史任务使用。
func (s PlatformService) PlatformConfig() (modelclient.Config, error) {
	var empty modelclient.Config
	key, err := decryptModelKey(s.Cipher)
	if err != nil || key == "" || common.CryptoSecret == "" {
		return empty, ErrBilling
	}
	base, err := modelclient.NormalizeBaseURL(s.BaseURL)
	u, e := url.Parse(base)
	if err != nil || e != nil || base != s.BaseURL || !codePattern.MatchString(s.Account) || len(base) > 512 || strings.ContainsAny(base, "|,") || u.Scheme != "https" && u.Hostname() != "127.0.0.1" {
		return empty, ErrBilling
	}
	pin := fmt.Sprintf("%s|%s|%x", s.Account, base, sha256.Sum256([]byte(key)))
	if !slices.Contains(strings.Split(os.Getenv("YH_PLATFORM_BINDINGS"), ","), pin) {
		return empty, ErrBilling
	}
	return modelclient.Config{BaseURL: base, APIKey: key}, nil
}

// SaveBilling 仅允许超管配置服务和平台策略，价格发布需管理员。
func SaveBilling(ctx context.Context, actor *User, kind string, in BillingChange) error {
	if !in.Confirm || strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 || !codePattern.MatchString(in.RequestID) {
		return ErrOperation
	}
	return billingTx(ctx, func(tx *gorm.DB, c *BillingConfig) error {
		role := 100
		if kind == "price" {
			role = 10
		}
		if err := operationActor(tx, actor, role); err != nil {
			return err
		}
		audit := pointAudit(strconv.Itoa(actor.Id))
		var before, after any
		object := "billing/" + kind
		switch kind {
		case "policy":
			p := in.Policy
			if c.Revision != in.Revision {
				return ErrRevision
			}
			if !validLimits(p.DailyCost, p.DailyPoints, p.UserPoints, p.MaxPoints, p.UserJobs, p.MonthlyCost, p.DirectorCost, p.WorkbenchCost, p.CanvasCost, p.NonMemberPoints, p.CallsPerMinute, p.FailurePercent) || p.FailurePercent > 100 || p.Enabled && min(p.DailyCost, p.DailyPoints, p.UserPoints, p.MaxPoints, p.UserJobs) <= 0 || !slices.Contains([]string{"legacy", "points"}, p.Default) {
				return ErrBilling
			}
			for _, id := range p.Users {
				if id < 1 {
					return ErrBilling
				}
			}
			before = c.Policy.Data
			c.Policy.Data = p
			c.Revision++
			c.UpdateBy = audit.CreateBy
			if err := tx.Save(c).Error; err != nil {
				return err
			}
			after = p
		case "service":
			s := in.Service
			if !codePattern.MatchString(s.Code) || strings.ToLower(s.Code) != s.Code || s.Name == "" || len(s.Name) > 120 || len(s.Models.Data) == 0 || !slices.Contains([]string{"on", "off"}, s.Status) || !validLimits(s.DailyCost, s.Jobs, s.Rate) || min(s.DailyCost, s.Jobs) < 1 {
				return ErrBilling
			}
			for _, name := range s.Models.Data {
				if !modelPattern.MatchString(name) {
					return ErrBilling
				}
			}
			var old PlatformService
			if err := tx.Where("code=?", s.Code).Order("revision DESC").Limit(1).Find(&old).Error; err != nil {
				return err
			}
			if old.Revision != in.Revision {
				return ErrRevision
			}
			s.PointAudit = audit
			s.Revision = old.Revision + 1
			s.Cipher = old.Cipher
			s.Hint = old.Hint
			if in.Key != "" {
				public, err := common.Marshal(s)
				if err != nil || len(in.Key) < 12 || strings.TrimSpace(in.Key) != in.Key || strings.Contains(in.RequestID, in.Key) || strings.Contains(in.Reason, in.Key) || strings.Contains(string(public), in.Key) {
					return ErrBilling
				}
				s.Cipher, err = encryptModelKey(in.Key)
				if err != nil {
					return ErrBilling
				}
				s.Hint = "****" + in.Key[len(in.Key)-4:]
			} else if old.ID == 0 || old.BaseURL != s.BaseURL || old.Account != s.Account {
				return ErrBilling
			}
			if s.Status == "on" || in.Key != "" {
				if _, err := s.PlatformConfig(); err != nil {
					return err
				}
			}
			if err := tx.Create(&s).Error; err != nil {
				return err
			}
			object += "/" + s.Code
			before = old
			after = s
		case "price":
			p := in.Price
			p.PointAudit = audit
			if p.Business == "" {
				p.Business = "director"
			}
			if p.Business != "director" && p.Business != "canvas" && (p.Business != "workbench" || p.Capability != "image" || p.Maximum != 1) {
				return ErrBilling
			}
			p.Mode = "points"
			p.Currency = "CNY"
			if !codePattern.MatchString(p.Code) || strings.ToLower(p.Code) != p.Code || !modelPattern.MatchString(p.Model) || !validLimits(p.Price, p.Minimum, p.Maximum, p.Cost, p.DailyCost, p.Jobs, p.Effective) || min(p.Price, p.Maximum, p.Cost, p.DailyCost, p.Jobs) < 1 || !slices.Contains([]string{"on", "off"}, p.Status) {
				return ErrBilling
			}
			if _, _, err := p.Calculate(p.Maximum); err != nil {
				return err
			}
			var svc PlatformService
			if err := tx.Where("code=?", p.Service).Order("revision DESC").First(&svc).Error; err != nil || svc.Code != p.Service || !slices.Contains(svc.Models.Data, p.Model) {
				return ErrBilling
			}
			var old ModelPrice
			if err := tx.Where("code=?", p.Code).Order("revision DESC").Limit(1).Find(&old).Error; err != nil {
				return err
			}
			if old.Revision != in.Revision {
				return ErrRevision
			}
			if old.ID != 0 && (p.Business != old.Business || p.Model != old.Model || p.Spec != old.Spec || p.Service != old.Service || p.Capability != old.Capability || p.CanvasMode != old.CanvasMode) {
				return ErrBilling
			}
			var count int64
			if err := tx.Model(&ModelPrice{}).Where("service=? AND model=? AND capability=? AND spec=? AND business=? AND COALESCE(canvas_mode, '')=? AND code<>?", p.Service, p.Model, p.Capability, p.Spec, p.Business, p.CanvasMode, p.Code).Count(&count).Error; err != nil || count > 0 {
				return ErrBilling
			}
			p.Revision = old.Revision + 1
			if p.Effective == 0 {
				p.Effective = time.Now().Unix()
			}
			if err := tx.Create(&p).Error; err != nil {
				return err
			}
			before = old
			after = p
			object += "/" + p.Code
		default:
			return ErrOperation
		}
		return auditOperation(tx, actor, "billing_"+kind, object, in.Reason, in.RequestID, before, after)
	})
}

// Calculate 校验实际数量/秒数与精确规格。套餐按固定最大数量，采购预算按张或秒。
func (p ModelPrice) Calculate(n int64) (int64, int64, error) {
	if n < 1 || n > p.Maximum || p.Price < 1 || p.Cost < 1 || p.Minimum < 0 || !p.validCanvasPricing() {
		return 0, 0, ErrBilling
	}
	switch p.Capability {
	case "text":
		if p.Business != "canvas" || p.Spec != "standard" || p.Maximum > 131072 {
			return 0, 0, ErrBilling
		}
		if p.Unit == "token" {
			return p.tokenCost(p.InputLimit, n)
		}
		if p.Unit != "call" {
			return 0, 0, ErrBilling
		}
		n = 1
	case "audio", "asr":
		if p.Business != "canvas" || p.Maximum != 1 || p.Unit != "call" || p.Capability == "audio" && !voicePattern.MatchString(p.Spec) || p.Capability == "asr" && p.Spec != "wav" {
			return 0, 0, ErrBilling
		}
	case "image":
		validSpec := slices.Contains([]string{"1024x1024", "1024x1536", "1536x1024"}, p.Spec)
		if p.Business == "workbench" || p.Business == "canvas" {
			width, height, ok := strings.Cut(p.Spec, "x")
			w, e := strconv.Atoi(width)
			h, f := strconv.Atoi(height)
			validSpec = ok && e == nil && f == nil && w >= 512 && h >= 512 && w <= 4096 && h <= 4096 && w%8 == 0 && h%8 == 0 && fmt.Sprintf("%dx%d", w, h) == p.Spec
		}
		if p.Maximum > 4 || !validSpec || p.Unit == "second" {
			return 0, 0, ErrBilling
		}
	case "video":
		if p.Maximum > 15 || !slices.Contains([]string{"480p", "720p", "1080p"}, p.Spec) || p.Unit == "image" {
			return 0, 0, ErrBilling
		}
	default:
		return 0, 0, ErrBilling
	}
	units := n
	switch p.Unit {
	case "call":
		units = 1
	case "package":
		if n != p.Maximum {
			return 0, 0, ErrBilling
		}
		units = 1
	case "second", "image":
	default:
		return 0, 0, ErrBilling
	}
	const limit = 9007199254740991
	if p.Price > limit/units || p.Cost > limit/n || p.Minimum > limit {
		return 0, 0, ErrBilling
	}
	return max(p.Price*units, p.Minimum), p.Cost * n, nil
}

// AllowLegacy 只拦截新的原站付费请求，不干预登录、目录或历史任务查询。
func AllowLegacy(business, name string) error {
	if !billingReady.Load() {
		return nil
	}
	var c BillingConfig
	if err := DB.Where("scope=?", "platform").First(&c).Error; err != nil {
		return ErrBilling
	}
	p := c.Policy.Data
	if !p.Legacy || slices.Contains(p.BlockedLegacy, business) || slices.Contains(p.BlockedLegacy, name) {
		return ErrBilling
	}
	return nil
}
