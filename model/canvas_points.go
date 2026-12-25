package model

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	// 画布直接发放的来源与运营调账分开校验，避免影响原账本的人工扣减和退回。
	canvasSources   = []string{"register", "login", "member", "recharge"}
	canvasTaskTypes = []string{"image", "video", "text", "audio", "batch"}
	canvasBaseOrder = []string{"free", "member", "recharge"}
)

const manualBatchSource = "COALESCE(b.source, '') IN ('', 'manual')"

// CanvasBalance 按四类可消费批次汇总可用余量，人工发放不重复计入免费领取。
type CanvasBalance struct {
	Total    int64 `json:"total,string"`
	Free     int64 `json:"free,string"`
	Member   int64 `json:"member,string"`
	Recharge int64 `json:"recharge,string"`
	Admin    int64 `json:"admin,string"`
}

// legacyPointBatches 统一旧钱包展示、报价和冻结的可用范围，保留无来源的历史批次。
func legacyPointBatches(tx *gorm.DB, uid int) *gorm.DB {
	return tx.Model(&PointBatch{}).Where("user_id = ? AND deleted = 0 AND remaining > 0", uid).
		Where("(expires_at = 0 OR expires_at > ?) AND (source IS NULL OR source NOT IN ?)", tx.NowFunc().Unix(), canvasSources)
}

// canvasPointScope 按批次别名 b 统一面板、消费和明细范围。早期无来源的批次也必须有同一用户的发放凭证。
func canvasPointScope(tx *gorm.DB, uid int) *gorm.DB {
	// manual 也是通用账本的默认来源，只有后台调账会在同一事务写入对应的成功审计。
	requestID := "'point:' || b.point_record_id"
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		requestID = "CONCAT('point:', b.point_record_id)"
	}
	grant := tx.Session(&gorm.Session{NewDB: true}).Model(&OperationAudit{}).Select("1").
		Where("request_id = "+requestID).
		Where("object = ? AND action = ? AND result = ? AND deleted = 0", fmt.Sprint("user/", uid), "grant", "success")
	return tx.Where("b.user_id = ? AND b.deleted = 0", uid).
		Where("(b.source IN ? OR ("+manualBatchSource+" AND EXISTS (?)))", canvasSources, grant)
}

// canvasPointSource 仅归一化已经过 canvasPointScope 核验的来源，保留数据库中的原始批次。
func canvasPointSource(source string) string {
	if source == "" || source == "manual" {
		return "admin"
	}
	return source
}

// availableCanvasBatches 按统一时点读取有效余额，只有核实过的人工发放允许永久有效。
func availableCanvasBatches(tx *gorm.DB, uid int, now int64) ([]PointBatch, error) {
	var batches []PointBatch
	err := canvasPointScope(tx.Table("point_batch_info AS b"), uid).
		Where("b.remaining > 0 AND (b.expires_at > ? OR (b.expires_at = 0 AND "+manualBatchSource+"))", now).
		Find(&batches).Error
	if err != nil {
		return nil, err
	}
	for i := range batches {
		batches[i].Source = canvasPointSource(batches[i].Source)
	}
	return batches, nil
}

// canvasOrder 保留已保存的顺序。三项旧偏好在使用人工积分时自动将其放在最后。
func (a *PointAccount) canvasOrder(includeAdmin bool) []string {
	order := slices.Clone(canvasBaseOrder)
	if a.CanvasOrder != "" {
		order = strings.Split(a.CanvasOrder, ",")
	}
	if includeAdmin && !slices.Contains(order, "admin") {
		order = append(order, "admin")
	}
	return order
}

// canvasCategory 将已核验的批次映射到消费顺序中的四类积分。
func (b PointBatch) canvasCategory() string {
	switch b.Source {
	case "register", "login":
		return "free"
	case "member", "recharge", "admin":
		return b.Source
	}
	return ""
}

// canvasModelBatches 对新读取的有序批次按发放快照筛选。名单只约束对应会员批次，不授予模型调用权限。
func canvasModelBatches(batches []PointBatch, model string) []PointBatch {
	return slices.DeleteFunc(batches, func(b PointBatch) bool {
		return b.Source == "member" && b.CanvasModels != nil && len(b.CanvasModels.Data) > 0 &&
			!slices.Contains(b.CanvasModels.Data, model)
	})
}

// canvasBatches 在账户锁内按偏好排序，永久批次排在同类限时批次之后。
func (a *PointAccount) canvasBatches(tx *gorm.DB, now int64) ([]PointBatch, error) {
	batches, err := availableCanvasBatches(lockForUpdate(tx), a.UserID, now)
	if err != nil {
		return nil, err
	}
	order := a.canvasOrder(true)
	slices.SortFunc(batches, func(x, y PointBatch) int {
		if d := cmp.Compare(slices.Index(order, x.canvasCategory()), slices.Index(order, y.canvasCategory())); d != 0 {
			return d
		}
		if x.Source != y.Source {
			if x.Source == "login" {
				return -1
			}
			if y.Source == "login" {
				return 1
			}
		}
		if x.ExpiresAt != y.ExpiresAt && (x.ExpiresAt == 0 || y.ExpiresAt == 0) {
			return cmp.Compare(y.ExpiresAt, x.ExpiresAt)
		}
		// 人工调账可以指定到分钟，其余批次保留原有的同日到账顺序。
		if x.Source == "admin" && x.ExpiresAt != y.ExpiresAt {
			return cmp.Compare(x.ExpiresAt, y.ExpiresAt)
		}
		if d := cmp.Compare((x.ExpiresAt+8*3600)/86400, (y.ExpiresAt+8*3600)/86400); d != 0 {
			return d
		}
		if d := x.CreateTime.Compare(y.CreateTime); d != 0 {
			return d
		}
		return cmp.Compare(x.ID, y.ID)
	})
	return batches, nil
}

// CanvasBatches 为试算按同一时点补发、筛选批次，不为未持有积分的用户建账。
func CanvasBatches(tx *gorm.DB, uid int) ([]PointBatch, error) {
	return canvasPricingBatches(tx, uid, false)
}

// canvasPricingBatches 先按订单补发，再取账户和批次。冻结方须在受理事务中调用。
func canvasPricingBatches(tx *gorm.DB, uid int, forFreeze bool) ([]PointBatch, error) {
	now := tx.NowFunc().Unix()
	if err := recoverUserCanvasPeriods(tx, uid, now); err != nil {
		return nil, err
	}
	if forFreeze {
		// 与账本保持先建账再锁行的顺序。MySQL 先锁唯一索引记录再建账会与并发建账发生锁升级死锁。
		if _, err := ledgerOn(tx).Apply(uid, uid, PointCommand{Action: "balance"}); err != nil {
			return nil, err
		}
	}
	var account PointAccount
	if err := lockForUpdate(tx).Where("user_id=?", uid).First(&account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return []PointBatch{}, nil
		}
		return nil, err
	}
	return account.canvasBatches(tx, now)
}

// CanvasBalanceFor 补齐已到期次并清算过期批次后，返回本人可用积分与消费顺序。
func CanvasBalanceFor(ctx context.Context, uid int) (CanvasBalance, []string, error) {
	var b CanvasBalance
	db := DB.WithContext(ctx)
	if err := recoverUserCanvasPeriods(db, uid, db.NowFunc().Unix()); err != nil {
		return b, nil, err
	}
	if _, err := ApplyPoints(ctx, uid, uid, PointCommand{Action: "balance"}); err != nil {
		return b, nil, err
	}
	var account PointAccount
	if err := db.Where("user_id=?", uid).First(&account).Error; err != nil {
		return b, nil, err
	}
	if account.CanvasGifts != nil {
		if err := retryCanvasGifts(db, uid); err != nil {
			return b, nil, err
		}
	}
	batches, err := availableCanvasBatches(db.Select("source", "remaining"), uid, db.NowFunc().Unix())
	if err != nil {
		return b, nil, err
	}
	for _, batch := range batches {
		if batch.Remaining > math.MaxInt64-b.Total {
			return CanvasBalance{}, nil, ErrDatabase
		}
		switch batch.canvasCategory() {
		case "free":
			b.Free += batch.Remaining
		case "member":
			b.Member += batch.Remaining
		case "recharge":
			b.Recharge += batch.Remaining
		case "admin":
			b.Admin += batch.Remaining
		default:
			return CanvasBalance{}, nil, ErrDatabase
		}
		b.Total += batch.Remaining
	}
	return b, account.canvasOrder(b.Admin > 0), nil
}

// SetCanvasOrder 保存本人后续扣款顺序，兼容旧客户端提交的三项排列，已冻结的流水不受影响。
func SetCanvasOrder(ctx context.Context, uid int, order []string) error {
	expected := len(canvasBaseOrder)
	if slices.Contains(order, "admin") {
		expected++
	}
	if len(order) != expected {
		return ErrPointInput
	}
	for _, category := range canvasBaseOrder {
		if !slices.Contains(order, category) {
			return ErrPointInput
		}
	}
	if _, err := ApplyPoints(ctx, uid, uid, PointCommand{Action: "balance"}); err != nil {
		return err
	}
	return DB.WithContext(ctx).Model(&PointAccount{}).Where("user_id=?", uid).Updates(PointAccount{
		PointAudit: PointAudit{UpdateBy: strconv.Itoa(uid)}, CanvasOrder: strings.Join(order, ","),
	}).Error
}

// GrantCanvasLoginGift 仅由网页登录保存会话后调用。积分故障不能影响身份或会话。
func GrantCanvasLoginGift(uid int) {
	if !CanvasMembershipReady() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := grantCanvasGift(DB.WithContext(ctx), uid, false, DB.NowFunc()); err != nil {
		common.SysError(fmt.Sprintf("canvas login gift failed user=%d error=%T", uid, err))
	}
}

// canvasGifts 只记录账本写入失败的真实事件。注册礼最多一笔，前一天登录礼到次日已失效。
type canvasGifts struct {
	Register canvasGift `json:"register"`
	Login    canvasGift `json:"login"`
}

type canvasGift struct {
	Amount    int64 `json:"amount"`
	ExpiresAt int64 `json:"expires_at"`
}

func (g canvasGift) grant(tx *gorm.DB, uid int, registration bool) error {
	if g.Amount == 0 || g.ExpiresAt <= tx.NowFunc().Unix() {
		return nil
	}
	cmd := PointCommand{Action: "grant", Canvas: true, Amount: g.Amount, ExpiresAt: g.ExpiresAt}
	if registration {
		cmd.RequestKey, cmd.Source, cmd.Detail = "canvas_register", "register", "注册礼"
	} else {
		day := time.Unix(g.ExpiresAt-1, 0).In(billingZone)
		cmd.RequestKey, cmd.Source, cmd.Detail = "canvas_login_"+day.Format("20060102"), "login", "每日登录"
	}
	_, err := ledgerOn(tx).Apply(uid, uid, cmd)
	return err
}

// retryCanvasGifts 打开面板时按原价、原期限恢复。账户锁阻止并发重放覆盖新一天的失败记录。
func retryCanvasGifts(db *gorm.DB, uid int) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := ledgerOn(tx.Clauses(clause.OnConflict{DoNothing: true})).Initialize(uid, strconv.Itoa(uid)); err != nil {
			return err
		}
		var account PointAccount
		if err := lockForUpdate(tx).Where("user_id=?", uid).First(&account).Error; err != nil || account.CanvasGifts == nil {
			return err
		}
		if err := account.CanvasGifts.Data.Register.grant(tx, uid, true); err != nil {
			return err
		}
		if err := account.CanvasGifts.Data.Login.grant(tx, uid, false); err != nil {
			return err
		}
		return tx.Model(&account).Update("canvas_gifts", nil).Error
	})
}

// grantCanvasGift 以业务日首登或注册作为唯一事实。即使当天首次登录时开关关闭，也不在之后补发。
func grantCanvasGift(db *gorm.DB, uid int, registration bool, at time.Time) error {
	at = at.In(billingZone)
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, billingZone)
	return db.Transaction(func(tx *gorm.DB) error {
		// 步骤1：与发放、消费共用账户锁，SQLite 从写操作开始，避免并发首登升级读锁。
		if err := ledgerOn(tx.Clauses(clause.OnConflict{DoNothing: true})).Initialize(uid, strconv.Itoa(uid)); err != nil {
			return err
		}
		var account PointAccount
		if err := lockForUpdate(tx).Where("user_id=?", uid).First(&account).Error; err != nil {
			return err
		}
		if !registration && account.CanvasLoginDay >= day.Unix() {
			return nil
		}
		cfg, err := ReadCanvasBenefits(tx)
		if err != nil {
			return err
		}
		// 步骤2：登记首登日和发放同事务，注册事件不依赖 LastLoginAt。
		var gift canvasGift
		if registration {
			if !cfg.RegisterEnabled || account.CanvasGifts != nil && account.CanvasGifts.Data.Register.Amount > 0 {
				return nil
			}
			gift = canvasGift{Amount: cfg.RegisterPoints, ExpiresAt: at.AddDate(0, 0, cfg.RegisterDays).Unix()}
		} else {
			if err := tx.Model(&account).Updates(PointAccount{PointAudit: PointAudit{UpdateBy: strconv.Itoa(uid)}, CanvasLoginDay: day.Unix()}).Error; err != nil {
				return err
			}
			if !cfg.LoginEnabled {
				return nil
			}
			gift = canvasGift{Amount: cfg.LoginPoints, ExpiresAt: day.AddDate(0, 0, 1).Unix()}
		}
		// 步骤3：账本已回滚到保存点，保留本次资格。配置变更不得改变未到账金额和原截止时刻。
		if err := gift.grant(tx, uid, registration); err != nil {
			if errors.Is(err, ErrPointConflict) {
				return err
			}
			common.SysError(fmt.Sprintf("canvas gift pending user=%d registration=%t error=%T", uid, registration, err))
			if account.CanvasGifts == nil {
				account.CanvasGifts = &ConfigJSON[canvasGifts]{}
			}
			if registration {
				account.CanvasGifts.Data.Register = gift
			} else {
				account.CanvasGifts.Data.Login = gift
			}
			return tx.Model(&account).Update("canvas_gifts", account.CanvasGifts).Error
		}
		return nil
	})
}

// canvasBatchFrozen 仅检查指定用户、批次中尚无释放或结算凭证的冻结分录。
func canvasBatchFrozen(tx *gorm.DB, uid int, batchID int64) (bool, error) {
	if uid <= 0 || batchID <= 0 {
		return false, ErrPointInput
	}
	// 分离主、子查询的 GORM 条件。MySQL 下两者都需读到持锁后的最新结果。
	done := lockForUpdate(tx.Session(&gorm.Session{NewDB: true})).Model(&PointRecord{}).Select("1").
		Where("debit_record_id = r.id AND user_id = ? AND action IN ? AND deleted = 0", uid, []string{"release", "settle"})
	var flow PointFlow
	result := lockForUpdate(tx).Table("point_flow AS f").Select("f.id").
		Joins("JOIN point_record AS r ON r.id = f.point_record_id").
		Where("f.point_batch_id = ? AND f.delta < 0 AND f.deleted = 0 AND r.user_id = ? AND r.action = ? AND r.deleted = 0", batchID, uid, "freeze").
		Where("NOT EXISTS (?)", done).Limit(1).Find(&flow)
	return result.RowsAffected != 0, result.Error
}

// canvasUpgradeRecords 按原批次关联升档凭证，供清零重试和旧扣减退款共用。
func canvasUpgradeRecords(tx *gorm.DB, uid int) *gorm.DB {
	return lockForUpdate(tx).Table("point_record AS r").Select("r.*").
		Joins("JOIN point_flow AS f ON f.point_record_id = r.id").
		Where("r.user_id = ? AND r.action = ? AND r.deleted = 0 AND f.deleted = 0", uid, "upgrade")
}

// clearUpgradeBatch 在调用方持有账户锁的履约事务内，按订单清零本期会员批次，后续发放失败时一并回滚。
func (l localLedger) clearUpgradeBatch(uid int, batch PointBatch, orderID int64) error {
	if uid <= 0 || orderID <= 0 || batch.ID <= 0 || batch.UserID != uid || batch.Source != "member" || batch.Remaining < 0 || batch.Deleted != 0 {
		return ErrPointInput
	}
	// 步骤1：按账本锁序重新核对原批身份、期限和计价快照，避免按旧报价清除已变化的权益。
	tx := l.db
	var account PointAccount
	if err := lockForUpdate(tx).Where("user_id = ? AND deleted = 0", uid).First(&account).Error; err != nil {
		return err
	}
	var current PointBatch
	if err := lockForUpdate(tx).Where("id = ? AND user_id = ? AND deleted = 0", batch.ID, uid).First(&current).Error; err != nil {
		return err
	}
	if current.Source != batch.Source || current.PointRecordID != batch.PointRecordID || current.ExpiresAt != batch.ExpiresAt ||
		current.PriceCents != batch.PriceCents || current.PricePoints != batch.PricePoints || current.PriceRatio != batch.PriceRatio {
		return ErrPointConflict
	}
	// 步骤2：同单重试只认原凭证。即使积分已用完，也要阻止再次转换或迟到的退款恢复旧批。
	key := fmt.Sprintf("upgrade:%d", orderID)
	var prior PointRecord
	lookup := canvasUpgradeRecords(tx, uid).Where("f.point_batch_id = ?", batch.ID).Limit(1).Find(&prior)
	if lookup.Error != nil {
		return lookup.Error
	}
	if lookup.RowsAffected != 0 {
		if prior.RequestKey == key && prior.Amount == batch.Remaining && current.Remaining == 0 {
			return nil
		}
		return ErrPointConflict
	}
	if current.Remaining != batch.Remaining {
		return ErrPointConflict
	}
	frozen, err := canvasBatchFrozen(tx, uid, batch.ID)
	if err != nil {
		return err
	}
	now := tx.NowFunc().UTC()
	if frozen || current.ExpiresAt <= now.Unix() {
		return ErrPointConflict
	}
	// 步骤3：转换单列记账，不纳入消费或过期明细，不改写原批的已消费单价。
	rec := PointRecord{PointAudit: pointAudit("system"), UserID: uid, RequestKey: key, Action: "upgrade",
		Amount: current.Remaining, Delta: -current.Remaining, ExpiresAt: current.ExpiresAt, Detail: "会员升档转出"}
	rec.CreateTime = now
	return account.post(tx, &rec, []PointFlow{{PointBatchID: batch.ID, Delta: rec.Delta}})
}
