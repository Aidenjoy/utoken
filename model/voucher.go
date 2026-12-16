package model

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

// GrowthCommand 管理员确认与用户操作共用请求号，身份从会话取得。
type GrowthCommand struct {
	ID                              int64 `json:",string"`
	Revision                        int64
	Count                           int
	RequestID, Reason, Prefix, Code string
	Confirm                         bool
}

// Voucher 活动为批次。只存高熵兑换码摘要和尾号。
type Voucher struct {
	PointAudit
	ActivityID   int64  `json:",string" gorm:"index:idx_voucher_info_activity_id"`
	Digest       string `json:"-" gorm:"size:64;uniqueIndex:uk_voucher_info_digest"`
	Hint, Status string `gorm:"size:32"`
	Used         int64
}

func (Voucher) TableName() string { return "voucher_info" }

// Redemption 保存成功兑换的不可变资格凭证。
type Redemption struct {
	PointAudit
	UserID               int    `gorm:"uniqueIndex:uk_redemption_record_user_id_request_key;uniqueIndex:uk_redemption_record_user_id_voucher_id"`
	RequestKey           string `gorm:"size:60;uniqueIndex:uk_redemption_record_user_id_request_key" json:"-"`
	ActivityID, RewardID int64  `json:",string"`
	VoucherID            int64  `json:",string" gorm:"uniqueIndex:uk_redemption_record_user_id_voucher_id"`
	Amount, Revision     int64
	Hint                 string `gorm:"size:32"`
}

func (Redemption) TableName() string { return "redemption_record" }

// ManageVouchers 单次生成仅向当前管理员返回一次明文。审计只写数量和状态。
func ManageVouchers(ctx context.Context, actor *User, action string, in GrowthCommand) ([]string, error) {
	codes := []string{}
	if !in.Confirm || strings.TrimSpace(in.Reason) == "" || len(in.Reason) > 500 || !codePattern.MatchString(in.RequestID) || in.ID < 1 {
		return nil, ErrOperation
	}
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		if err := operationActor(tx, actor, 10); err != nil {
			return err
		}
		who := strconv.Itoa(actor.Id)
		if action == "issue" {
			var a Activity
			if in.Count < 1 || in.Count > 1000 || len(in.Prefix) > 12 || in.Prefix != "" && (!codePattern.MatchString(in.Prefix) || in.Prefix[0] == '-') || tx.First(&a, in.ID).Error != nil || a.Revision != in.Revision || a.Rule.Data.Kind != "voucher" || a.Status != "published" {
				return ErrOperation
			}
			rows := make([]Voucher, 0, in.Count)
			for i := 0; i < in.Count; i++ {
				var nonce [16]byte
				if _, err := rand.Read(nonce[:]); err != nil {
					return err
				}
				code := in.Prefix + hex.EncodeToString(nonce[:])
				codes = append(codes, code)
				rows = append(rows, Voucher{PointAudit: pointAudit(who), ActivityID: a.ID, Digest: fmt.Sprintf("%x", sha256.Sum256([]byte(code))), Hint: code[len(code)-6:], Status: "enabled"})
			}
			if err := tx.CreateInBatches(rows, 50).Error; err != nil {
				return err
			}
			return auditOperation(tx, actor, "issue", fmt.Sprint("batch/", a.ID), in.Reason, in.RequestID, nil, in.Count)
		}
		var v Voucher
		if tx.First(&v, in.ID).Error != nil {
			return ErrOperation
		}
		next := map[string]string{"block": "disabled", "allow": "enabled"}[action]
		if next == "" || next == v.Status {
			return ErrOperation
		}
		if err := tx.Model(&Voucher{}).Where("id=?", v.ID).Updates(map[string]any{"status": next, "update_by": who}).Error; err != nil {
			return err
		}
		return auditOperation(tx, actor, action, fmt.Sprint("voucher/", v.ID), in.Reason, in.RequestID, v.Status, next)
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

// Redeem 在同一个运营事务校验人数和次数、预算、领取凭证与账本。预检只读，提交重检版本。
func Redeem(ctx context.Context, uid int, in GrowthCommand, preview bool) (Redemption, error) {
	var result Redemption
	if len(in.Code) < 32 || len(in.Code) > 44 || !codePattern.MatchString(in.RequestID) {
		return result, ErrOperation
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(in.Code)))
	err := operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		var v Voucher
		if err := tx.Where("digest=?", digest).First(&v).Error; err != nil {
			return ErrOperation
		}
		if err := tx.Where("user_id=? AND request_key=?", uid, in.RequestID).Limit(1).Find(&result).Error; err != nil {
			return err
		}
		if result.ID != 0 {
			if result.VoucherID != v.ID {
				return ErrPointConflict
			}
			return nil
		}
		// 同一用户对同一码只能成功核销一次。换请求号也不能重复消费多次码。
		var redeemed int64
		if err := tx.Model(&Redemption{}).Where("user_id=? AND voucher_id=?", uid, v.ID).Count(&redeemed).Error; err != nil {
			return err
		}
		if redeemed > 0 {
			return ErrPointConflict
		}
		var a Activity
		if v.Status != "enabled" || tx.First(&a, v.ActivityID).Error != nil || a.Rule.Data.Kind != "voucher" || v.Used >= a.Rule.Data.CodeUses || !eligibleGrowth(tx, c, a, uid) {
			return ErrOperation
		}
		if !preview && in.Revision != a.Revision {
			return ErrRevision
		}
		result = Redemption{PointAudit: pointAudit(strconv.Itoa(uid)), UserID: uid, ActivityID: a.ID, VoucherID: v.ID, Hint: v.Hint, RequestKey: in.RequestID, Amount: a.Rule.Data.Amount}
		if preview {
			r := a.Rule.Data
			loc, _ := time.LoadLocation(r.Zone)
			global, _ := time.LoadLocation(c.Settings.Data.Zone)
			now := time.Now()
			day, week, month, _ := dayPeriod(now.In(loc), r.Period)
			why, err := rewardLimit(tx, c.Settings.Data, r, r, &rewardTotals{}, Reward{UserID: uid, ActivityID: a.ID, Amount: r.Amount, Day: day, Week: week, Month: month, GlobalDay: now.In(global).Format("2006-01-02")})
			if err != nil || why != "" || r.Expiry == "date" && r.ExpireAt <= now.Unix() {
				return ErrOperation
			}
			result.Revision = a.Revision
			return nil
		}
		result.Revision = a.Revision
		w, err := growthReward(tx, c, a, a.Rule.Data, a.Revision, uid, fmt.Sprint("redeem_", result.ID), true)
		if err != nil {
			return err
		}
		result.RewardID = w.ID
		if err := tx.Create(&result).Error; err != nil {
			return err
		}
		return tx.Model(&v).Update("used", v.Used+1).Error
	})
	return result, err
}
