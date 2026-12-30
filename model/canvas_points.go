package model

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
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

// 永久有效只适用于通过发放审计的人工批次，不能据来源或期限单独认定归属。
const (
	manualBatchSource = "COALESCE(b.source, '') IN ('', 'manual')"
	canvasBatchValid  = "COALESCE(b.status,'') NOT IN ('expired','cleared') AND (b.expires_at > ? OR (b.expires_at = 0 AND " + manualBatchSource + "))"
)

// canvasFixedUnitPrice 固定每积分 0.05 元，每次返回独立的有理数，避免运算修改共享值。
func canvasFixedUnitPrice() *big.Rat { return big.NewRat(1, 20) }

func canvasDiscount(unit *big.Rat) *big.Rat {
	if unit == nil || unit.Sign() <= 0 {
		return new(big.Rat)
	}
	return new(big.Rat).Quo(unit, canvasFixedUnitPrice())
}

// lockCanvasPrice 折扣以批次实际保存的八位单价为准，历史批次已有的锁定值保持不变。
func (b *PointBatch) lockCanvasPrice(free string) error {
	unit, err := canvasUnitPrice(*b, free)
	if err != nil {
		return err
	}
	if b.UnitPrice == "" {
		b.UnitPrice = unit.FloatString(8)
		unit = canvasDecimalValue(b.UnitPrice)
	}
	if b.Discount == "" {
		b.Discount = canvasDiscount(unit).FloatString(8)
	}
	return nil
}

// CanvasBalance 按四类汇总可用积分，人工发放与通用账本共享原批次余量。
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

// canvasPointScope 统一核验别名 b 的批次来源，调用处按本人、后台分页或清算范围限定用户。
func canvasPointScope(tx *gorm.DB) *gorm.DB {
	// 步骤1：manual 也是通用入账的默认来源，须同时核对原发放凭证及同一用户的成功调账审计。
	requestID, object := "'point:' || gr.id", "'user/' || gr.user_id"
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		requestID, object = "CONCAT('point:', gr.id)", "CONCAT('user/', gr.user_id)"
	}
	grant := tx.Session(&gorm.Session{NewDB: true}).Table("point_record AS gr").Select("1").
		Joins("JOIN operation_audit_log AS oa ON oa.request_id=" + requestID + " AND oa.object=" + object).
		Where("gr.id=b.point_record_id AND gr.user_id=b.user_id AND gr.action='grant' AND gr.deleted=0").
		Where("oa.action='grant' AND oa.result='success' AND oa.deleted=0")
	// 步骤2：直接来源仍按原范围处理，人工批次仅在画布读取时归类，保留原账本扣退能力。
	return tx.Where("b.deleted=0").Where("(b.source IN ? OR ("+manualBatchSource+" AND EXISTS (?)))", canvasSources, grant)
}

// canvasPointSource 仅归一化已通过 canvasPointScope 校验的人工发放，数据库仍保留原来源。
func canvasPointSource(source string) string {
	if source == "" || source == "manual" {
		return "admin"
	}
	return source
}

// canvasPointOrigin 仅用于已核验的画布批次和历史日志。旧代购有真实付款，不能按操作人推断为测试额度。
func (b PointBatch) canvasPointOrigin() string {
	if b.PointSource != "" {
		return b.PointSource
	}
	switch b.Source {
	case "admin", "manual", "":
		return "test"
	case "register", "login", "free":
		return "gift"
	default:
		return "user"
	}
}

// availableCanvasBatches 让本人余额、报价、预扣及补扣共用同一批有效余量。
func availableCanvasBatches(tx *gorm.DB, uid int, now int64) ([]PointBatch, error) {
	var rows []PointBatch
	err := canvasPointScope(tx.Table("point_batch_info AS b")).
		Where("b.user_id=? AND b.remaining>0 AND "+canvasBatchValid, uid, now).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].Source = canvasPointSource(rows[i].Source)
	}
	return rows, nil
}

// validCanvasOrder 校验三类基础积分各出现一次，人工发放可选且不能重复。
func validCanvasOrder(order []string) bool {
	expected := len(canvasBaseOrder)
	if slices.Contains(order, "admin") {
		expected++
	}
	if len(order) != expected {
		return false
	}
	for _, category := range canvasBaseOrder {
		if !slices.Contains(order, category) {
			return false
		}
	}
	return true
}

// canvasOrder 保留已保存的四项偏好。旧三项偏好在有人工余额或扣款时默认最后使用人工积分。
func (a *PointAccount) canvasOrder(includeAdmin bool) []string {
	out := strings.Split(a.CanvasOrder, ",")
	if !validCanvasOrder(out) {
		out = slices.Clone(canvasBaseOrder)
	}
	if includeAdmin && !slices.Contains(out, "admin") {
		out = append(out, "admin")
	}
	return out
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

// canvasBatches 在账户锁内优先分配测试额度，两组内部各自沿用用户偏好和到期顺序。
func (a *PointAccount) canvasBatches(tx *gorm.DB, now int64) ([]PointBatch, error) {
	batches, err := availableCanvasBatches(lockForUpdate(tx), a.UserID, now)
	if err != nil {
		return nil, err
	}
	order := a.canvasOrder(true)
	slices.SortFunc(batches, func(x, y PointBatch) int {
		xTest, yTest := x.canvasPointOrigin() == "test", y.canvasPointOrigin() == "test"
		if xTest != yTest {
			if xTest {
				return -1
			}
			return 1
		}
		if d := cmp.Compare(slices.Index(order, x.canvasCategory()), slices.Index(order, y.canvasCategory())); d != 0 {
			return d
		}
		// 到期按秒排序，同一秒到期才按实际到账时间和雪花 ID 排序。
		if x.ExpiresAt != y.ExpiresAt {
			if x.ExpiresAt == 0 || y.ExpiresAt == 0 {
				return cmp.Compare(y.ExpiresAt, x.ExpiresAt)
			}
			return cmp.Compare(x.ExpiresAt, y.ExpiresAt)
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

// SetCanvasOrder 保存本人后续扣款顺序，兼容三项与四项排列，已预扣的流水不受影响。
func SetCanvasOrder(ctx context.Context, uid int, order []string) error {
	if !validCanvasOrder(order) {
		return ErrPointInput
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
	UnitPrice string `json:"unit_price,omitempty"`
	Amount    int64  `json:"amount"`
	ExpiresAt int64  `json:"expires_at"`
}

func (g canvasGift) grant(tx *gorm.DB, uid int, registration bool) error {
	if g.Amount == 0 || g.ExpiresAt <= tx.NowFunc().Unix() {
		return nil
	}
	cmd := PointCommand{Action: "grant", Canvas: true, UnitPrice: g.UnitPrice, Amount: g.Amount, ExpiresAt: g.ExpiresAt}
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
		pricing, err := canvasPricing(tx)
		if err != nil {
			return err
		}
		gift.UnitPrice = pricing.FreeUnitPrice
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
		current.PriceCents != batch.PriceCents || current.PricePoints != batch.PricePoints || current.PriceRatio != batch.PriceRatio || current.UnitPrice != batch.UnitPrice {
		return ErrPointConflict
	}
	// 步骤2：同单重试只认原凭证。未用完的批次各写一条独立清零记录。
	key := fmt.Sprintf("upgrade:%d:%d", orderID, batch.ID)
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
