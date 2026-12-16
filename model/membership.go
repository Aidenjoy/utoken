package model

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"
)

// UserMembership 每次开通独立保存权益快照。已续期的下一段不能提前覆盖本期。
type UserMembership struct {
	PointAudit
	UserID         int                     `gorm:"index:idx_user_membership_info_user_id_ends_at"`
	PaymentOrderID int64                   `json:",string" gorm:"uniqueIndex:uk_user_membership_info_payment_order_id"`
	ProductID      int64                   `json:",string"`
	Level          string                  `gorm:"size:64"`
	Origin, Status string                  `gorm:"size:20"`
	Admin          bool                    `gorm:"column:is_admin"`
	Used           bool                    `gorm:"column:is_used"`
	Start          int64                   `gorm:"column:starts_at"`
	End            int64                   `gorm:"column:ends_at;index:idx_user_membership_info_user_id_ends_at"`
	NextGrant      int64                   `gorm:"index:idx_user_membership_info_next_grant"`
	Terms          ConfigJSON[ProductRule] `gorm:"type:text"`
}

func (UserMembership) TableName() string { return "user_membership_info" }

// MemberGrant 按应发时间去重，保存积分入账或失效的凭据。
type MemberGrant struct {
	PointAudit
	UserID            int   `gorm:"index:idx_membership_grant_record_user_id"`
	PaymentOrderID    int64 `json:",string"`
	UserMembershipID  int64 `json:",string" gorm:"uniqueIndex:uk_membership_grant_record_membership_id_due"`
	PointRecordID     int64 `json:",string"`
	Due               int64 `gorm:"uniqueIndex:uk_membership_grant_record_membership_id_due"`
	Amount, ExpiresAt int64
	Status            string `gorm:"size:20"`
}

func (MemberGrant) TableName() string { return "membership_grant_record" }

// InitMembership 不创建默认会员、默认权益或销售配置。
func InitMembership() error { return DB.AutoMigrate(&UserMembership{}, &MemberGrant{}) }

func validateMember(r ProductRule) bool {
	if strings.TrimSpace(r.Level) == "" || strings.TrimSpace(r.Level) != r.Level || len(r.Level) > 64 || len(r.Badge) > 128 {
		return false
	}
	if r.Rate < 1 || r.Rate > 10000 || r.Jobs < 1 || r.Jobs > 10000 {
		return false
	}
	if !slices.Contains([]string{"month", "quarter", "year", "days"}, r.Cycle) || r.Cycle == "days" && (r.Days < 1 || r.Days > 3650) {
		return false
	}
	if !slices.Contains([]string{"once", "monthly", "days"}, r.Grant) || r.Grant == "days" && (r.Interval < 1 || r.Interval > 3650) {
		return false
	}
	for _, model := range r.Models {
		if !modelPattern.MatchString(model) {
			return false
		}
	}
	for _, code := range r.Activities {
		if !codePattern.MatchString(code) {
			return false
		}
	}
	return true
}

// memberAt 按左闭右开区间读取，过期不依赖后台扫描。
func memberAt(tx *gorm.DB, uid int, at int64) (UserMembership, error) {
	var m UserMembership
	err := tx.Where("user_id=? AND status='active' AND starts_at<=? AND ends_at>?", uid, at, at).Limit(1).Find(&m).Error
	return m, err
}

// markUsed 调用方已锁定会员行。只在成功下单或获得活动进度时登记。
func (m UserMembership) markUsed(tx *gorm.DB) error {
	if m.ID == 0 || m.Used {
		return nil
	}
	return tx.Model(&m).Updates(map[string]any{"is_used": true, "update_by": "system"}).Error
}

// canBuyMember 不允许在已购有效期内切换等级或自动补差价。
func canBuyMember(tx *gorm.DB, uid int, r ProductRule) bool {
	var last UserMembership
	if err := tx.Where("user_id=? AND status='active'", uid).Order("ends_at DESC").Limit(1).Find(&last).Error; err != nil {
		return false
	}
	return last.End <= time.Now().Unix() || last.Level == r.Level
}

// memberMonth 保留原始账期日，短月落在月末，后续月份恢复原始日期。
func memberMonth(anchor time.Time, months int) time.Time {
	last := time.Date(anchor.Year(), anchor.Month()+time.Month(months)+1, 0, anchor.Hour(), anchor.Minute(), anchor.Second(), 0, billingZone)
	return last.AddDate(0, 0, min(anchor.Day(), last.Day())-last.Day())
}

// activateMember 在商业化事务内串行化开通、续期及首笔积分。
func activateMember(tx *gorm.DB, o PaymentOrder, admin bool) error {
	r := o.Terms.Data
	if o.PaidAt <= 0 || o.ID <= 0 || o.UserID <= 0 || r.Kind != "member" || r.Validate() != nil {
		return ErrShop
	}
	var existing UserMembership
	if err := tx.Where("payment_order_id=?", o.ID).Limit(1).Find(&existing).Error; err != nil {
		return err
	}
	if existing.ID != 0 {
		if existing.UserID != o.UserID || existing.Status != "active" || existing.Admin != admin {
			return ErrShop
		}
		return nil
	}
	var last UserMembership
	if err := tx.Where("user_id=? AND status='active'", o.UserID).Order("ends_at DESC").Limit(1).Find(&last).Error; err != nil {
		return err
	}
	m := UserMembership{PointAudit: pointAudit(o.CreateBy), UserID: o.UserID, PaymentOrderID: o.ID, ProductID: o.ProductID, Level: r.Level, Start: o.PaidAt, Status: "active", Origin: "activation", Admin: admin, Terms: o.Terms}
	if last.End > o.PaidAt {
		if last.Level != r.Level {
			return ErrReview
		}
		m.Start = last.End
		m.Origin = "renewal"
	} else if last.ID != 0 {
		m.Origin = "return"
	}
	start := time.Unix(m.Start, 0).In(billingZone)
	if r.Cycle == "days" {
		m.End = start.AddDate(0, 0, r.Days).Unix()
	} else {
		m.End = memberMonth(start, map[string]int{"month": 1, "quarter": 3, "year": 12}[r.Cycle]).Unix()
	}
	// 付款后长期未履约且整个会员期已经结束，不能把零可用权益当作交付成功。
	now := time.Now().Unix()
	if m.End <= now {
		return ErrReview
	}
	if r.Points > 0 {
		m.NextGrant = m.Start
	}
	if err := tx.Create(&m).Error; err != nil {
		return err
	}
	return m.issueGrant(tx, now)
}

// issueGrant 补发沿用应发日的有效期，不因系统停机延长积分寿命。
func (m *UserMembership) issueGrant(tx *gorm.DB, now int64) error {
	if m.Status != "active" || m.NextGrant <= 0 || m.NextGrant > now {
		return nil
	}
	r := m.Terms.Data
	due := time.Unix(m.NextGrant, 0).In(billingZone)
	g := MemberGrant{PointAudit: pointAudit("system"), UserID: m.UserID, PaymentOrderID: m.PaymentOrderID, UserMembershipID: m.ID, Amount: r.Points, Due: m.NextGrant, Status: "expired"}
	if r.PointDays > 0 {
		g.ExpiresAt = due.AddDate(0, 0, r.PointDays).Unix()
	}
	if m.End > now && (g.ExpiresAt == 0 || g.ExpiresAt > now) {
		result, err := ledgerOn(tx).Apply(m.UserID, m.UserID, PointCommand{Action: "grant", RequestKey: fmt.Sprintf("shop_member_%d_%d", m.ID, g.Due), Amount: g.Amount, ExpiresAt: g.ExpiresAt, Source: "member", OrderID: m.PaymentOrderID, Scope: r.Scope})
		if err != nil {
			return err
		}
		g.PointRecordID = result.Entry.ID
		g.Status = "granted"
	}
	if err := tx.Create(&g).Error; err != nil {
		return err
	}
	m.NextGrant = 0
	switch r.Grant {
	case "monthly":
		start := time.Unix(m.Start, 0).In(billingZone)
		months := (due.Year()-start.Year())*12 + int(due.Month()-start.Month()) + 1
		m.NextGrant = memberMonth(start, months).Unix()
	case "days":
		m.NextGrant = due.AddDate(0, 0, r.Interval).Unix()
	}
	if m.NextGrant >= m.End || now >= m.End {
		m.NextGrant = 0
	}
	return tx.Model(m).Updates(map[string]any{"next_grant": m.NextGrant, "update_by": "system"}).Error
}

// RunMembership 每轮每份有效权益补一笔，单用户故障独立回滚。锁内重读避免进程间重复发放。
func RunMembership(ctx context.Context) error {
	var ids []int64
	if err := DB.WithContext(ctx).Model(&UserMembership{}).Where("status='active' AND next_grant>0 AND next_grant<=?", time.Now().Unix()).Order("next_grant,id").Limit(50).Pluck("id", &ids).Error; err != nil {
		return err
	}
	var failures error
	for _, id := range ids {
		err := commerceTx(ctx, func(tx *gorm.DB, _ *CommerceConfig) error {
			var m UserMembership
			if err := lockForUpdate(tx).First(&m, id).Error; err != nil {
				return err
			}
			return m.issueGrant(tx, time.Now().Unix())
		})
		if err != nil {
			failures = errors.Join(failures, fmt.Errorf("membership %d: %w", id, err))
		}
	}
	return failures
}

// revokeMember 拒绝自动追溯已用权益或改写依赖本期的续期。调用方在同事务撤销订单积分。
func revokeMember(tx *gorm.DB, orderID int64, admin bool) error {
	var m UserMembership
	if err := lockForUpdate(tx).Where("payment_order_id=?", orderID).First(&m).Error; err != nil {
		return err
	}
	if m.Admin != admin || m.Status != "active" || m.Used || m.End <= time.Now().Unix() {
		return ErrReview
	}
	var n int64
	if err := tx.Model(&UserMembership{}).Where("user_id=? AND status='active' AND starts_at=? AND origin='renewal'", m.UserID, m.End).Count(&n).Error; err != nil {
		return err
	}
	if n != 0 {
		return ErrReview
	}
	before := m
	m.Status = "revoked"
	m.NextGrant = 0
	m.UpdateBy = "system"
	if err := tx.Save(&m).Error; err != nil {
		return err
	}
	return auditOperation(tx, &User{}, "membership_revoke", fmt.Sprint("membership/", m.ID), "revoke payment order "+fmt.Sprint(orderID), fmt.Sprint("member:revoke:", orderID), before, m)
}

// MemberPrice 随订单固定会员权益与原价，最终扣费读取订单 Points。
type MemberPrice struct {
	UserMembershipID int64 `json:",string"`
	Level            string
	Rate, Jobs       int
	Original         int64
}
