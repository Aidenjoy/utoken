package model

import (
	"errors"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
)

const (
	CouponStatusActive  = "active"
	CouponStatusExpired = "expired"
	CouponStatusUsedUp  = "used_up"
	CouponStatusRevoked = "revoked"
)

// ErrCouponNotApplicable 表示没有可用券（无券、模型不匹配或整笔余额不足），
// 调用方应无感回退到订阅/钱包，而不是向用户报错。
var ErrCouponNotApplicable = errors.New("no applicable coupon")

// Coupon 是管理员发放的代金券：固定面额、带有效期、可限定适用模型，
// 只能抵扣 API 消耗，独立于钱包 quota 与订阅点数。
type Coupon struct {
	Id          int    `json:"id"`
	UserId      int    `json:"user_id" gorm:"index:idx_coupon_user_status,priority:1"`
	AmountTotal int64  `json:"amount_total" gorm:"type:bigint;not null;default:0"`
	AmountUsed  int64  `json:"amount_used" gorm:"type:bigint;not null;default:0"`
	Models      string `json:"models" gorm:"type:text"` // JSON 数组，空串=全部模型
	Status      string `json:"status" gorm:"type:varchar(32);index:idx_coupon_user_status,priority:2"`
	ExpiresAt   int64  `json:"expires_at" gorm:"bigint;index"`
	Remark      string `json:"remark" gorm:"type:varchar(255);default:''"`
	CreatedBy   int    `json:"created_by"`
	RevokedAt   int64  `json:"revoked_at" gorm:"bigint;default:0"`
	CreatedAt   int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt   int64  `json:"updated_at" gorm:"bigint"`
	// 以下三项是所属用户的展示信息，管理端列表返回时回填，不落库。
	// 用户已不存在时保持空串，前端回落为「用户 ID」。
	Username    string `json:"username" gorm:"-"`
	DisplayName string `json:"display_name" gorm:"-"`
	UserRemark  string `json:"user_remark" gorm:"-"`
}

func (c *Coupon) BeforeCreate(tx *gorm.DB) error {
	now := common.GetTimestamp()
	c.CreatedAt = now
	c.UpdatedAt = now
	return nil
}

func (c *Coupon) BeforeUpdate(tx *gorm.DB) error {
	c.UpdatedAt = common.GetTimestamp()
	return nil
}

// CouponPreConsumeRecord 以 request_id 唯一键做预扣幂等，同时是券的抵扣明细账本。
// 永不清理：长周期异步任务的退款依赖它保持幂等。
type CouponPreConsumeRecord struct {
	Id          int    `json:"id"`
	RequestId   string `json:"request_id" gorm:"type:varchar(64);uniqueIndex"`
	UserId      int    `json:"user_id" gorm:"index"`
	CouponId    int    `json:"coupon_id" gorm:"index"`
	PreConsumed int64  `json:"pre_consumed" gorm:"type:bigint;not null;default:0"`
	PostDelta   int64  `json:"post_delta" gorm:"type:bigint;not null;default:0"`
	Status      string `json:"status" gorm:"type:varchar(32);index"` // consumed/refunded
	CreatedAt   int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt   int64  `json:"updated_at" gorm:"bigint"`
}

func (r *CouponPreConsumeRecord) BeforeCreate(tx *gorm.DB) error {
	now := common.GetTimestamp()
	r.CreatedAt = now
	r.UpdatedAt = now
	return nil
}

func (r *CouponPreConsumeRecord) BeforeUpdate(tx *gorm.DB) error {
	r.UpdatedAt = common.GetTimestamp()
	return nil
}

type CouponPreConsumeResult struct {
	CouponId        int
	PreConsumed     int64
	AmountTotal     int64
	AmountUsedAfter int64
}

func couponMatchesModel(coupon *Coupon, modelName string) bool {
	if strings.TrimSpace(coupon.Models) == "" {
		return true
	}
	var models []string
	if err := common.UnmarshalJsonStr(coupon.Models, &models); err != nil {
		common.SysError(fmt.Sprintf("coupon %d models field corrupted: %v", coupon.Id, err))
		return false
	}
	for _, m := range models {
		if m == modelName {
			return true
		}
	}
	return false
}

// couponStatusAfterAmountChange 收敛券状态：用尽置 used_up；used_up 退款后
// 若仍在有效期则回置 active。expired/revoked 永不复活（钱作废但账要平）。
func couponStatusAfterAmountChange(coupon *Coupon, now int64) {
	switch coupon.Status {
	case CouponStatusActive:
		if coupon.AmountUsed >= coupon.AmountTotal {
			coupon.Status = CouponStatusUsedUp
		}
	case CouponStatusUsedUp:
		if coupon.AmountUsed < coupon.AmountTotal && coupon.ExpiresAt > now {
			coupon.Status = CouponStatusActive
		}
	}
}

// PreConsumeCoupon 为一次请求预扣券额度。候选券按到期时间早的优先，
// 整笔判定：单张券剩余余额 >= amount 才用，不做拆分抵扣。
func PreConsumeCoupon(requestId string, userId int, modelName string, amount int64) (*CouponPreConsumeResult, error) {
	if userId <= 0 {
		return nil, errors.New("invalid userId")
	}
	if strings.TrimSpace(requestId) == "" {
		return nil, errors.New("requestId is empty")
	}
	if amount <= 0 {
		return nil, errors.New("amount must be > 0")
	}
	now := GetDBTimestamp()

	result := &CouponPreConsumeResult{}
	err := DB.Transaction(func(tx *gorm.DB) error {
		var existing CouponPreConsumeRecord
		query := tx.Where("request_id = ?", requestId).Limit(1).Find(&existing)
		if query.Error != nil {
			return query.Error
		}
		if query.RowsAffected > 0 {
			if existing.Status == "refunded" {
				return errors.New("coupon pre-consume already refunded")
			}
			var coupon Coupon
			if err := tx.Where("id = ?", existing.CouponId).First(&coupon).Error; err != nil {
				return err
			}
			result.CouponId = coupon.Id
			result.PreConsumed = existing.PreConsumed
			result.AmountTotal = coupon.AmountTotal
			result.AmountUsedAfter = coupon.AmountUsed
			return nil
		}

		var coupons []Coupon
		if err := lockForUpdate(tx).
			Where("user_id = ? AND status = ? AND expires_at > ?", userId, CouponStatusActive, now).
			Order("expires_at asc, id asc").
			Find(&coupons).Error; err != nil {
			return err
		}
		for _, candidate := range coupons {
			coupon := candidate
			if !couponMatchesModel(&coupon, modelName) {
				continue
			}
			if coupon.AmountTotal-coupon.AmountUsed < amount {
				continue
			}
			record := &CouponPreConsumeRecord{
				RequestId:   requestId,
				UserId:      userId,
				CouponId:    coupon.Id,
				PreConsumed: amount,
				Status:      "consumed",
			}
			if err := tx.Create(record).Error; err != nil {
				var dup CouponPreConsumeRecord
				if err2 := tx.Where("request_id = ?", requestId).First(&dup).Error; err2 == nil {
					if dup.Status == "refunded" {
						return errors.New("coupon pre-consume already refunded")
					}
					result.CouponId = dup.CouponId
					result.PreConsumed = dup.PreConsumed
					result.AmountTotal = coupon.AmountTotal
					result.AmountUsedAfter = coupon.AmountUsed
					return nil
				}
				return err
			}
			coupon.AmountUsed += amount
			couponStatusAfterAmountChange(&coupon, now)
			if err := tx.Save(&coupon).Error; err != nil {
				return err
			}
			result.CouponId = coupon.Id
			result.PreConsumed = amount
			result.AmountTotal = coupon.AmountTotal
			result.AmountUsedAfter = coupon.AmountUsed
			return nil
		}
		return ErrCouponNotApplicable
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// SettleCouponDelta 按结算差额调整券已用额度（正补扣、负退还）。
// 负向钳到 0、正向钳到面额并返回饱和标记供审计，结算绝不回绕也不失败丢账。
// requestId 非空时同事务累计回写 record.PostDelta。
func SettleCouponDelta(couponId int, requestId string, delta int64) (*common.QuotaClamp, error) {
	if couponId <= 0 {
		return nil, errors.New("invalid couponId")
	}
	if delta == 0 {
		return nil, nil
	}
	now := GetDBTimestamp()
	var clamp *common.QuotaClamp
	err := DB.Transaction(func(tx *gorm.DB) error {
		var coupon Coupon
		if err := lockForUpdate(tx).Where("id = ?", couponId).First(&coupon).Error; err != nil {
			return err
		}
		newUsed := coupon.AmountUsed + delta
		if newUsed < 0 {
			common.SysError(fmt.Sprintf("coupon %d settle underflow: used=%d delta=%d, clamped to 0", coupon.Id, coupon.AmountUsed, delta))
			clamp = &common.QuotaClamp{Op: "CouponSettle", Kind: common.QuotaClampUnderflow, Original: float64(newUsed), Clamped: 0}
			newUsed = 0
		}
		if newUsed > coupon.AmountTotal {
			common.SysError(fmt.Sprintf("coupon %d settle overflow: used=%d exceeds total=%d, clamped", coupon.Id, newUsed, coupon.AmountTotal))
			clamp = &common.QuotaClamp{Op: "CouponSettle", Kind: common.QuotaClampOverflow, Original: float64(newUsed), Clamped: int(coupon.AmountTotal)}
			newUsed = coupon.AmountTotal
		}
		applied := newUsed - coupon.AmountUsed
		coupon.AmountUsed = newUsed
		couponStatusAfterAmountChange(&coupon, now)
		if err := tx.Save(&coupon).Error; err != nil {
			return err
		}
		if strings.TrimSpace(requestId) != "" && applied != 0 {
			if err := tx.Model(&CouponPreConsumeRecord{}).
				Where("request_id = ?", requestId).
				Update("post_delta", gorm.Expr("post_delta + ?", applied)).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return clamp, nil
}

// ReserveCouponDelta 是请求中的追加预扣，严格上界校验：
// 只有活跃券且剩余余额足够才允许，超限直接失败（预扣不变量，绝不回绕）。
func ReserveCouponDelta(couponId int, delta int64) error {
	if couponId <= 0 {
		return errors.New("invalid couponId")
	}
	if delta <= 0 {
		return errors.New("reserve delta must be > 0")
	}
	now := GetDBTimestamp()
	return DB.Transaction(func(tx *gorm.DB) error {
		var coupon Coupon
		if err := lockForUpdate(tx).Where("id = ?", couponId).First(&coupon).Error; err != nil {
			return err
		}
		if coupon.Status != CouponStatusActive || coupon.ExpiresAt <= now {
			return errors.New("coupon is not active")
		}
		if coupon.AmountTotal-coupon.AmountUsed < delta {
			return fmt.Errorf("coupon quota insufficient, need=%d", delta)
		}
		coupon.AmountUsed += delta
		couponStatusAfterAmountChange(&coupon, now)
		return tx.Save(&coupon).Error
	})
}

// RefundCouponPreConsume 按 requestId 幂等退还预扣（含已结算差额），可安全重试。
// 退款在单事务内完成，券状态同步收敛；过期/作废券退款只平账不复活。
func RefundCouponPreConsume(requestId string) error {
	if strings.TrimSpace(requestId) == "" {
		return errors.New("requestId is empty")
	}
	now := GetDBTimestamp()
	return DB.Transaction(func(tx *gorm.DB) error {
		var record CouponPreConsumeRecord
		if err := lockForUpdate(tx).
			Where("request_id = ?", requestId).First(&record).Error; err != nil {
			return err
		}
		if record.Status == "refunded" {
			return nil
		}
		held := record.PreConsumed + record.PostDelta
		if held > 0 {
			var coupon Coupon
			if err := lockForUpdate(tx).Where("id = ?", record.CouponId).First(&coupon).Error; err != nil {
				return err
			}
			coupon.AmountUsed -= held
			if coupon.AmountUsed < 0 {
				coupon.AmountUsed = 0
			}
			couponStatusAfterAmountChange(&coupon, now)
			if err := tx.Save(&coupon).Error; err != nil {
				return err
			}
		}
		record.Status = "refunded"
		return tx.Save(&record).Error
	})
}

// ExpireDueCoupons 批量作废到期券。条件 UPDATE 天然多实例幂等。
func ExpireDueCoupons(limit int) (int, error) {
	if limit <= 0 {
		limit = 300
	}
	now := GetDBTimestamp()
	var ids []int
	if err := DB.Model(&Coupon{}).
		Where("status = ? AND expires_at > 0 AND expires_at <= ?", CouponStatusActive, now).
		Order("expires_at asc, id asc").
		Limit(limit).
		Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	res := DB.Model(&Coupon{}).
		Where("id IN ? AND status = ? AND expires_at <= ?", ids, CouponStatusActive, now).
		Updates(map[string]interface{}{
			"status":     CouponStatusExpired,
			"updated_at": common.GetTimestamp(),
		})
	return int(res.RowsAffected), res.Error
}

func CreateCoupon(coupon *Coupon) error {
	if coupon.UserId <= 0 {
		return errors.New("invalid userId")
	}
	if coupon.AmountTotal <= 0 {
		return errors.New("coupon amount must be > 0")
	}
	if coupon.ExpiresAt <= GetDBTimestamp() {
		return errors.New("coupon expires_at must be in the future")
	}
	coupon.AmountUsed = 0
	coupon.Status = CouponStatusActive
	coupon.RevokedAt = 0
	return DB.Create(coupon).Error
}

// RevokeCoupon 手动作废，仅活跃券可作废。
func RevokeCoupon(id int) error {
	if id <= 0 {
		return errors.New("invalid coupon id")
	}
	res := DB.Model(&Coupon{}).
		Where("id = ? AND status = ?", id, CouponStatusActive).
		Updates(map[string]interface{}{
			"status":     CouponStatusRevoked,
			"revoked_at": common.GetTimestamp(),
			"updated_at": common.GetTimestamp(),
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("coupon is not active")
	}
	return nil
}

func GetCouponById(id int) (*Coupon, error) {
	if id <= 0 {
		return nil, errors.New("invalid coupon id")
	}
	var coupon Coupon
	if err := DB.Where("id = ?", id).First(&coupon).Error; err != nil {
		return nil, err
	}
	return &coupon, nil
}

func ListCoupons(userId int, status string, pageInfo *common.PageInfo) error {
	query := DB.Model(&Coupon{})
	if userId > 0 {
		query = query.Where("user_id = ?", userId)
	}
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return err
	}
	var coupons []Coupon
	if err := query.Order("id desc").
		Offset(pageInfo.GetStartIdx()).Limit(pageInfo.PageSize).
		Find(&coupons).Error; err != nil {
		return err
	}
	if err := attachCouponUsers(coupons); err != nil {
		return err
	}
	pageInfo.Total = int(total)
	pageInfo.Items = coupons
	return nil
}

// attachCouponUsers 为管理端列表批量回填所属用户的用户名、昵称与备注，
// 一次查询完成映射；用户已不存在时对应券保持空串。
func attachCouponUsers(coupons []Coupon) error {
	userIds := make([]int, 0, len(coupons))
	seen := make(map[int]bool, len(coupons))
	for _, coupon := range coupons {
		if coupon.UserId <= 0 || seen[coupon.UserId] {
			continue
		}
		seen[coupon.UserId] = true
		userIds = append(userIds, coupon.UserId)
	}
	if len(userIds) == 0 {
		return nil
	}
	var users []User
	if err := DB.Select("id, username, display_name, remark").
		Where("id IN ?", userIds).Find(&users).Error; err != nil {
		return err
	}
	byId := make(map[int]*User, len(users))
	for i := range users {
		byId[users[i].Id] = &users[i]
	}
	for i := range coupons {
		user := byId[coupons[i].UserId]
		if user == nil {
			continue
		}
		coupons[i].Username = user.Username
		coupons[i].DisplayName = user.DisplayName
		coupons[i].UserRemark = user.Remark
	}
	return nil
}

func ListCouponRecords(couponId int, pageInfo *common.PageInfo) error {
	query := DB.Model(&CouponPreConsumeRecord{}).Where("coupon_id = ?", couponId)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return err
	}
	var records []CouponPreConsumeRecord
	if err := query.Order("id desc").
		Offset(pageInfo.GetStartIdx()).Limit(pageInfo.PageSize).
		Find(&records).Error; err != nil {
		return err
	}
	pageInfo.Total = int(total)
	pageInfo.Items = records
	return nil
}

// GetUserCoupons 返回用户全部券（钱包页展示，前端按状态分区）。
func GetUserCoupons(userId int) ([]Coupon, error) {
	if userId <= 0 {
		return nil, errors.New("invalid userId")
	}
	var coupons []Coupon
	err := DB.Where("user_id = ?", userId).
		Order("expires_at asc, id asc").
		Find(&coupons).Error
	return coupons, err
}