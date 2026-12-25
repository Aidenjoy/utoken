package model

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// canvasMemberChangeLog 保存每次资格变化的只读前后快照。时间以实际业务时刻为准，补偿时不覆盖历史。
type canvasMemberChangeLog struct {
	PointAudit
	UserID         int    `gorm:"not null;index:idx_canvas_member_change_log_user_id_event_time"`
	EventTime      int64  `gorm:"not null;index:idx_canvas_member_change_log_user_id_event_time;uniqueIndex:uk_canvas_member_change_log_order_event_time"`
	CanvasOrderID  int64  `gorm:"not null;uniqueIndex:uk_canvas_member_change_log_order_event_time"`
	Event          string `gorm:"size:16;not null;uniqueIndex:uk_canvas_member_change_log_order_event_time"`
	Actor          string `gorm:"size:64;not null"`
	BeforeSnapshot string `gorm:"type:text;not null"`
	AfterSnapshot  string `gorm:"type:text;not null"`
	PaidCents      *int64
	UnusedAmount   *string `gorm:"size:64"`
}

// TableName 区分会员资格变更与支付状态流转。
func (canvasMemberChangeLog) TableName() string { return "canvas_member_change_log" }

// backfillCanvasShopNames 只从原始报价补齐旧订单筛选列，不读取当前商品、修改历史报价或编造旧变更记录。
func backfillCanvasShopNames() error {
	var cursor int64
	for {
		var orders []canvasOrder
		if err := DB.Select("id", "quote_snapshot").Where("id>? AND (cycle IS NULL OR cycle='')", cursor).Order("id").Limit(200).Find(&orders).Error; err != nil {
			return err
		}
		for _, o := range orders {
			cursor = o.ID
			var quote CanvasPurchaseQuote
			if common.UnmarshalJsonStr(o.QuoteSnapshot, &quote) != nil || quote.Offer.Cycle == "" {
				continue
			}
			if err := DB.Model(&canvasOrder{}).Where("id=? AND (cycle IS NULL OR cycle='')", o.ID).UpdateColumns(map[string]any{"product_name": quote.Offer.Name, "cycle": quote.Offer.Cycle}).Error; err != nil {
				return err
			}
		}
		if len(orders) < 200 {
			return nil
		}
	}
}

// contractID 续费与解约定位首次签约订单，兼容先前升档快照中的关联。
func (o canvasOrder) contractID() int64 {
	if o.ContractOrderID > 0 {
		return o.ContractOrderID
	}
	if o.UpgradeSettlement != nil && o.UpgradeSettlement.Data.RenewalOrderID > 0 {
		return o.UpgradeSettlement.Data.RenewalOrderID
	}
	return o.ID
}

// recordMembershipChange 在订单事务内追加两份权益快照。不把失败支付或拦截的降档写成会员变更。
func (o canvasOrder) recordMembershipChange(tx *gorm.DB, event string, before CanvasMembership, at int64) error {
	after, err := o.membershipSnapshot(tx, at)
	if err != nil {
		return err
	}
	previous, err := common.Marshal(before)
	if err != nil {
		return err
	}
	current, err := common.Marshal(after)
	if err != nil {
		return err
	}
	log := canvasMemberChangeLog{UserID: o.UserID, Event: event, EventTime: at, CanvasOrderID: o.ID, Actor: o.ActorName, BeforeSnapshot: string(previous), AfterSnapshot: string(current)}
	actor := o.CreateBy
	switch event {
	case "open", "upgrade", "renew":
		v, err := o.view()
		if err != nil {
			return err
		}
		log.PaidCents = &v.Quote.PayableCents
		if event == "upgrade" && o.UpgradeSettlement.Data.Detail.BonusPoints == 0 {
			log.UnusedAmount = &o.UpgradeSettlement.Data.ClearedAmount
		}
	case "period", "expire":
		actor, log.Actor = "system", "system"
	case "cancel":
		actor, log.Actor = strconv.Itoa(o.UserID), ""
	default:
		return ErrPointInput
	}
	if log.Actor == "" {
		uid, err := strconv.Atoi(actor)
		if err != nil {
			return err
		}
		var u User
		if err := tx.Select("username").First(&u, uid).Error; err != nil {
			return err
		}
		log.Actor = u.Username
	}
	log.PointAudit = pointAudit(actor)
	return tx.Create(&log).Error
}
