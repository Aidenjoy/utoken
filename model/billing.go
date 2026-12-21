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
var ErrCapacity = errors.New("已达到积分消费或并发上限")
var modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,119}$`)

// BillingReady 标识旧订单和画布历史是否已初始化，纯渠道部署没有对应的记录表。
func BillingReady() bool {
	return billingReady.Load()
}

// BillingPolicy 积分消费开关、范围和限额。默认仅允许原站调用。
type BillingPolicy struct {
	Canvas, Text, Audio, ASR                   bool
	Enabled, Image, Video, Director, Workbench bool

	Users                                        []int
	DailyPoints, UserPoints, MaxPoints, UserJobs int64
	BlockedModels                                []string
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
	Jobs, Rate                  int64
}

func (PlatformService) TableName() string { return "platform_service_snapshot" }

// ModelPrice 价格版本按服务、模型、能力和规格唯一匹配。
type ModelPrice struct {
	// WorkbenchModule 只由服务端填入独立库订单的 Terms 快照，不修改价格表和订单表。
	WorkbenchModule        string `gorm:"-" json:",omitempty"`
	CanvasMode             string `gorm:"size:24"`
	InputLimit, InputPrice int64
	PointAudit
	Code                                                           string `gorm:"size:60;uniqueIndex:uk_model_price_snapshot_code_revision"`
	Revision                                                       int64  `gorm:"uniqueIndex:uk_model_price_snapshot_code_revision"`
	Service, Model, Capability, Business, Mode, Spec, Unit, Status string `gorm:"size:128"`
	Price, Minimum, Maximum, Jobs, Effective                       int64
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

// Load 只读取有效的平台积分消费策略，不能误用其他范围的开关或限额。
func (c *BillingConfig) Load(db *gorm.DB) error {
	return db.Where("scope = ? AND deleted = 0", "platform").Take(c).Error
}

// InitBilling 缺失时创建关闭全部消费开关的初始策略，复核成功后才能恢复任务。
func InitBilling() error {
	billingReady.Store(false)
	if err := prepareTables(&BillingConfig{}, &PlatformService{}, &ModelPrice{}, &ConsumeOrder{}, &ConsumeLog{}, &ImageInput{}); err != nil {
		return err
	}
	if err := InitCanvas(); err != nil {
		return err
	}
	var current BillingConfig
	err := current.Load(DB)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		c := BillingConfig{PointAudit: pointAudit("system"), Scope: "platform", Revision: 1}
		if err := DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&c).Error; err != nil {
			return err
		}
		err = current.Load(DB)
	}
	if err != nil {
		return err
	}
	billingReady.Store(true)
	return nil
}

// billingTx 按配置、订单、账户顺序串行写入，网络请求不得进入回调。
func billingTx(ctx context.Context, fn func(*gorm.DB, *BillingConfig) error) error {
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
			if err := tx.Model(&BillingConfig{}).Where("scope = ? AND deleted = 0", "platform").UpdateColumn("revision", gorm.Expr("revision")).Error; err != nil {
				return err
			}
		}
		var c BillingConfig
		if err := c.Load(lockForUpdate(tx)); err != nil {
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
	if err != nil || e != nil || base != s.BaseURL || strings.Contains(u.Path, key) || !codePattern.MatchString(s.Account) || len(base) > 512 || strings.ContainsAny(base, "|,") || u.Scheme != "https" && u.Hostname() != "127.0.0.1" {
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
	if actor == nil || !in.Confirm || strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 || !codePattern.MatchString(in.RequestID) {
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
			if !validLimits(p.DailyPoints, p.UserPoints, p.MaxPoints, p.UserJobs) || p.Enabled && min(p.DailyPoints, p.UserPoints, p.MaxPoints, p.UserJobs) <= 0 {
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
			if !codePattern.MatchString(s.Code) || strings.ToLower(s.Code) != s.Code || s.Name == "" || len(s.Name) > 120 || len(s.Models.Data) == 0 || !slices.Contains([]string{"on", "off"}, s.Status) || !validLimits(s.Jobs, s.Rate) || s.Jobs < 1 {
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
				if len(in.Key) < 12 || strings.TrimSpace(in.Key) != in.Key || strings.ContainsAny(in.Key, "\r\n") {
					return ErrBilling
				}
				var err error
				s.Cipher, err = encryptModelKey(in.Key)
				if err != nil {
					return ErrBilling
				}
				s.Hint = "****" + in.Key[len(in.Key)-4:]
			} else if old.ID == 0 || old.BaseURL != s.BaseURL || old.Account != s.Account {
				return ErrBilling
			}
			// 复用旧凭证也必须检查新公开字段。禁止把平台密钥写进目录、提示或审计。
			if s.Status == "on" || in.Key != "" {
				cfg, err := s.PlatformConfig()
				if err != nil {
					return ErrBilling
				}
				for _, value := range []string{s.Code, s.Name, s.Account, s.BaseURL, in.Reason, in.RequestID} {
					if strings.Contains(value, cfg.APIKey) {
						return ErrBilling
					}
				}
				for _, name := range s.Models.Data {
					if strings.Contains(name, cfg.APIKey) {
						return ErrBilling
					}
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
			p.WorkbenchModule = ""
			p.PointAudit = audit
			if p.Business == "" {
				p.Business = "director"
			}
			if p.Business != "director" && p.Business != "canvas" && (p.Business != "workbench" || p.Capability != "image" || p.Maximum != 1) {
				return ErrBilling
			}
			p.Mode = "points"
			if !codePattern.MatchString(p.Code) || strings.ToLower(p.Code) != p.Code || !modelPattern.MatchString(p.Model) || !validLimits(p.Price, p.Minimum, p.Maximum, p.Jobs, p.Effective) || min(p.Price, p.Maximum, p.Jobs) < 1 || !slices.Contains([]string{"on", "off"}, p.Status) {
				return ErrBilling
			}
			if _, err := p.Calculate(p.Maximum); err != nil {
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

// Calculate 校验实际数量/秒数与精确规格。套餐按固定最大数量，积分单价始终使用整数。
func (p ModelPrice) Calculate(n int64) (int64, error) {
	if n < 1 || n > p.Maximum || p.Price < 1 || p.Minimum < 0 || !p.validCanvasPricing() {
		return 0, ErrBilling
	}
	switch p.Capability {
	case "text":
		if p.Business != "canvas" || p.Spec != "standard" || p.Maximum > 131072 {
			return 0, ErrBilling
		}
		if p.Unit == "token" {
			return p.tokenPoints(p.InputLimit, n)
		}
		if p.Unit != "call" {
			return 0, ErrBilling
		}
		n = 1
	case "audio", "asr":
		if p.Business != "canvas" || p.Maximum != 1 || p.Unit != "call" || p.Capability == "audio" && !voicePattern.MatchString(p.Spec) || p.Capability == "asr" && p.Spec != "wav" {
			return 0, ErrBilling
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
			return 0, ErrBilling
		}
	case "video":
		if p.Maximum > 15 || !slices.Contains([]string{"480p", "720p", "1080p"}, p.Spec) || p.Unit == "image" {
			return 0, ErrBilling
		}
	default:
		return 0, ErrBilling
	}
	units := n
	switch p.Unit {
	case "call":
		units = 1
	case "package":
		if n != p.Maximum {
			return 0, ErrBilling
		}
		units = 1
	case "second", "image":
	default:
		return 0, ErrBilling
	}
	const limit = 9007199254740991
	if p.Price > limit/units || p.Minimum > limit {
		return 0, ErrBilling
	}
	return max(p.Price*units, p.Minimum), nil
}
