package model

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrPointInput    = errors.New("积分参数无效")
	ErrPointConflict = errors.New("请求键冲突或该扣减已退回")
	ErrPointBalance  = errors.New("积分不足或余额超限")
	pointKey         = regexp.MustCompile("^[a-z0-9_-]{1,64}$")
)

// testQuotaShortfall 携带持锁时所选赠礼的可扣数，供调账确认页提示余额变化。
type testQuotaShortfall struct {
	gift      string
	available int64
}

// Error 说明当前可扣上限，避免将其他赠礼或正式额度误认为可用余额。
func (e testQuotaShortfall) Error() string {
	return fmt.Sprintf("%s测试额度不足，当前可扣 %d 积分。不能扣减正式额度或其他赠礼的积分。", e.gift, e.available)
}

// Unwrap 保留原有余额不足的错误分类和 HTTP 业务失败响应。
func (e testQuotaShortfall) Unwrap() error { return ErrPointBalance }

// PointCommand 为受信调用方提供用户级幂等指令。读请求使用 balance 或 history。
type PointCommand struct {
	// 预览标记只供服务端试算事务关闭成功日志。
	preview bool
	// 只有经授权的调账或后台免支付订单可设置，不能由请求体直接指定。
	testQuota     bool
	UnitPrice     string
	Source        string
	Action        string
	RequestKey    string
	Amount        int64
	ExpiresAt     int64
	DebitRecordID int64
	Before        int64
	// 仅由受信画布业务设置，不能用客户端可填的请求键判断资产范围。
	Canvas                                   bool
	CanvasModels                             []string
	PricedBatches                            []PointBatch
	PriceCents, PricePoints                  int64
	PriceRatio                               string `json:"-"`
	Detail, TaskType, TaskID, Project, Model string
}

// PointEntry 是按操作汇总的流水，雪花 ID 按字符串输出以避免浏览器精度损失。
type PointEntry struct {
	Amount     int64     `json:"amount,string"`
	ID         int64     `json:"id,string"`
	Action     string    `json:"action"`
	Delta      int64     `json:"delta,string"`
	Balance    int64     `json:"balance,string"`
	ExpiresAt  int64     `json:"expires_at"`
	CreateTime time.Time `json:"create_time"`
}

// PointResult 返回当前余额及本次操作凭证或历史流水。
type PointResult struct {
	Frozen  int64        `json:"frozen,string"`
	Balance int64        `json:"balance,string"`
	Entry   *PointEntry  `json:"entry,omitempty"`
	History []PointEntry `json:"history,omitempty"`
}

// ApplyPoints 按本地用户串行结算。actorID 来自鉴权上下文，调用方负责管理权限校验。
func ApplyPoints(ctx context.Context, userID, actorID int, cmd PointCommand) (PointResult, error) {
	return ledgerOn(DB.WithContext(ctx)).Apply(userID, actorID, cmd)
}

// PointLedger 将积分操作绑定到调用者的工作单元。业务方不可自行更新账户或流水。
type PointLedger interface {
	Initialize(userID int, actor string) error
	Apply(userID, actorID int, cmd PointCommand) (PointResult, error)
}

// localLedger 仅持有本次请求的连接或事务，不缓存用户余额。
type localLedger struct{ db *gorm.DB }

// ledgerOn 保留外层事务，跨域履约失败时积分一起回滚。
func ledgerOn(db *gorm.DB) PointLedger { return localLedger{db} }

// Initialize 仅为已有本地身份创建账户，由调用点决定是否允许已存在。
func (l localLedger) Initialize(uid int, actor string) error {
	if uid <= 0 {
		return ErrPointInput
	}
	initial := PointAccount{PointAudit: pointAudit(actor), UserID: uid}
	return l.db.Create(&initial).Error
}

// Apply 在当前工作单元内执行积分指令，错误回滚到保存点。
func (l localLedger) Apply(userID, actorID int, cmd PointCommand) (PointResult, error) {
	db := l.db
	var result PointResult
	if !pointsReady {
		return result, errors.New("points unavailable")
	}
	read := cmd.Action == "balance" || cmd.Action == "history"
	if userID <= 0 || actorID <= 0 || cmd.Before < 0 || (!read && !pointKey.MatchString(cmd.RequestKey)) {
		return result, ErrPointInput
	}
	if cmd.PriceRatio != "" && cmd.Action != "grant" {
		return result, ErrPointInput
	}
	if cmd.Action == "grant" {
		if cmd.Canvas != slices.Contains(canvasSources, cmd.Source) || cmd.Canvas && cmd.ExpiresAt <= 0 {
			return result, ErrPointInput
		}
		if len(cmd.CanvasModels) != 0 && cmd.Source != "member" {
			return result, ErrPointInput
		}
		if cmd.PriceRatio != "" {
			price := PointBatch{Source: cmd.Source, PriceRatio: cmd.PriceRatio, PriceCents: cmd.PriceCents, PricePoints: cmd.PricePoints}
			if _, err := canvasUnitPrice(price, ""); err != nil {
				return result, ErrPointInput
			}
		} else if cmd.Source == "member" || cmd.Source == "recharge" {
			if cmd.PriceCents <= 0 || cmd.PricePoints < cmd.Amount {
				return result, ErrPointInput
			}
		}
	}
	if cmd.testQuota && cmd.Action != "grant" {
		if !cmd.Canvas || cmd.Action != "debit" || cmd.TaskType != "adjustment" || (cmd.Source != "register" && cmd.Source != "login") {
			return result, ErrPointInput
		}
	} else if cmd.Action == "debit" || cmd.Action == "freeze" {
		if cmd.Canvas != (cmd.TaskType != "") || cmd.Canvas && (!slices.Contains(canvasTaskTypes, cmd.TaskType) || cmd.TaskID == "" || cmd.Model == "") {
			return result, ErrPointInput
		}
	}
	switch cmd.Action {
	case "grant", "debit", "freeze":
		if cmd.Amount <= 0 || cmd.DebitRecordID != 0 || cmd.ExpiresAt < 0 || (cmd.Action != "grant" && cmd.ExpiresAt != 0) {
			return result, ErrPointInput
		}
	case "refund", "release", "settle":
		if cmd.DebitRecordID <= 0 || cmd.ExpiresAt != 0 || (cmd.Action == "settle" && cmd.Amount <= 0) || (cmd.Action != "settle" && cmd.Amount != 0) {
			return result, ErrPointInput
		}
	case "balance", "history":
	default:
		return result, ErrPointInput
	}
	actor := strconv.Itoa(actorID)

	var user User
	if err := db.Select("id").First(&user, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return result, ErrPointInput
		}
		return result, err
	}
	replayed := false
	err := db.Transaction(func(tx *gorm.DB) error {
		// 步骤1：首次访问建账。SQLite 首条语句即写入，避免读事务升级时丢失并发更新。
		// 只有已确认存在的用户允许复用账户，随后按用户键锁定并复核。
		if err := ledgerOn(tx.Clauses(clause.OnConflict{DoNothing: true})).Initialize(userID, actor); err != nil {
			return err
		}
		var account PointAccount
		if err := lockForUpdate(tx).Where("user_id = ?", userID).First(&account).Error; err != nil {
			return err
		}
		// 步骤2：持锁后确定时点，先清理到期批次，所有读写共用该规则。
		now := tx.NowFunc().Unix()
		var expired []PointBatch
		if err := lockForUpdate(tx).Where("user_id = ? AND deleted = 0 AND remaining > 0 AND expires_at > 0 AND expires_at <= ?", userID, now).Order("id").Find(&expired).Error; err != nil {
			return err
		}
		for _, b := range expired {
			rec := PointRecord{PointAudit: pointAudit("system"), UserID: userID, RequestKey: fmt.Sprintf("expire:%d", b.ID), Action: "expire", Delta: -b.Remaining, ExpiresAt: b.ExpiresAt}
			if err := account.post(tx, &rec, []PointFlow{{PointBatchID: b.ID, Delta: rec.Delta}}); err != nil {
				return err
			}
		}
		result.Balance, result.Frozen = account.Balance, account.Frozen
		if read {
			if cmd.Action == "balance" {

				return nil
			}
			q := tx.Model(&PointRecord{}).Where("user_id = ?", userID)
			if cmd.Before > 0 {
				q = q.Where("id < ?", cmd.Before)
			}
			return q.Order("id DESC").Limit(50).Find(&result.History).Error
		}
		// 步骤3：同键同参返回原始凭证；即使原发放已过期也不能重复发放。
		var rec PointRecord
		lookup := lockForUpdate(tx).Where("user_id = ? AND request_key = ?", userID, cmd.RequestKey).Limit(1).Find(&rec)
		if lookup.Error != nil {
			return lookup.Error
		}
		replayed = lookup.RowsAffected != 0
		if !replayed {
			rec = PointRecord{PointAudit: pointAudit(actor), UserID: userID, RequestKey: cmd.RequestKey, Action: cmd.Action, Amount: cmd.Amount, ExpiresAt: cmd.ExpiresAt,
				Detail: cmd.Detail, TaskType: cmd.TaskType, TaskID: cmd.TaskID, Project: cmd.Project, Model: cmd.Model}
			// 明细筛选使用 UTC，SQLite 日期按文本比较，写入必须使用相同偏移。
			if cmd.Canvas {
				rec.CreateTime = tx.NowFunc().UTC()
			}
			flows, err := account.allocate(tx, &rec, cmd, now)
			if err != nil {
				return err
			}
			if err := account.post(tx, &rec, flows); err != nil {
				return err
			}
		} else if rec.Action != cmd.Action || rec.Amount != cmd.Amount || rec.ExpiresAt != cmd.ExpiresAt || (cmd.DebitRecordID != 0 && (rec.DebitRecordID == nil || *rec.DebitRecordID != cmd.DebitRecordID)) {
			return ErrPointConflict
		}
		if replayed && cmd.DebitRecordID == 0 && (rec.TaskType != cmd.TaskType || rec.TaskID != cmd.TaskID || rec.Project != cmd.Project || rec.Model != cmd.Model || rec.Detail != cmd.Detail) {
			return ErrPointConflict
		}
		if replayed && cmd.DebitRecordID != 0 && cmd.Canvas != (rec.TaskType != "") {
			return ErrPointConflict
		}
		if replayed && cmd.Action == "grant" {
			var b PointBatch
			if err := lockForUpdate(tx).Where("user_id=? AND deleted=0 AND point_record_id=?", userID, rec.ID).First(&b).Error; err != nil {
				return err
			}
			if cmd.Source == "manual" {
				cmd.Source = ""
			}
			if b.Source == "manual" {
				b.Source = ""
			}
			var models []string
			if b.CanvasModels != nil {
				models = b.CanvasModels.Data
			}
			if cmd.Canvas && (b.canvasPointOrigin() == "test") != cmd.testQuota ||
				b.Source != cmd.Source || b.PriceCents != cmd.PriceCents || b.PricePoints != cmd.PricePoints ||
				b.PriceRatio != cmd.PriceRatio || !slices.Equal(models, cmd.CanvasModels) {
				return ErrPointConflict
			}
		}
		result.Entry = &PointEntry{ID: rec.ID, Amount: rec.Amount, Action: rec.Action, Delta: rec.Delta, Balance: rec.Balance, ExpiresAt: rec.ExpiresAt, CreateTime: rec.CreateTime}
		result.Balance, result.Frozen = account.Balance, account.Frozen
		return nil
	})
	if err != nil {
		return PointResult{}, err
	}
	if !read && !cmd.preview {
		common.SysLog(fmt.Sprintf("points %s user=%d actor=%d record=%d delta=%d replayed=%t", cmd.Action, userID, actorID, result.Entry.ID, result.Entry.Delta, replayed))
	}
	return result, nil
}

// allocate 对发放批次锁价，按指令分配扣款或原路退回，调账不足时返回该赠礼实际可扣数。
func (a *PointAccount) allocate(tx *gorm.DB, r *PointRecord, cmd PointCommand, now int64) ([]PointFlow, error) {
	var flows []PointFlow
	switch r.Action {
	case "grant":
		if r.ExpiresAt != 0 && r.ExpiresAt <= now {
			return nil, ErrPointInput
		}
		if cmd.Source == "" {
			cmd.Source = "manual"
		}
		batch := PointBatch{Source: cmd.Source, PointAudit: pointAudit(r.CreateBy), UserID: a.UserID, PointRecordID: r.ID, ExpiresAt: r.ExpiresAt,
			PriceCents: cmd.PriceCents, PricePoints: cmd.PricePoints, PriceRatio: cmd.PriceRatio}
		if cmd.Canvas {
			batch.PointSource = batch.canvasPointOrigin()
			if cmd.testQuota {
				batch.PointSource = "test"
			}
			free := cmd.UnitPrice
			if free == "" && batch.canvasCategory() == "free" {
				pricing, err := canvasPricing(tx)
				if err != nil {
					return nil, err
				}
				free = pricing.FreeUnitPrice
			}
			if err := batch.lockCanvasPrice(free); err != nil {
				return nil, err
			}
		}
		if len(cmd.CanvasModels) != 0 {
			batch.CanvasModels = &ConfigJSON[[]string]{Data: cmd.CanvasModels}
		}
		if err := tx.Create(&batch).Error; err != nil {
			return nil, err
		}
		r.Delta = r.Amount
		flows = append(flows, PointFlow{PointBatchID: batch.ID, Delta: r.Amount})
	case "debit", "freeze":
		// 调账即使超过账户总额也要先核对所选赠礼，才能报告实际可扣数。
		if !cmd.testQuota && r.Amount > a.Balance {
			return nil, ErrPointBalance
		}
		var batches []PointBatch
		var err error
		if cmd.testQuota {
			// 只锁所选来源的有效测试赠礼。不足时整笔回滚，禁止向自动赠礼或其他类别补扣。
			err = lockForUpdate(tx).Where("user_id=? AND source=? AND point_source=? AND remaining>0 AND expires_at>? AND deleted=0",
				a.UserID, cmd.Source, "test", now).Order("expires_at,create_time,id").Find(&batches).Error
		} else if cmd.Canvas {
			batches, err = a.canvasBatches(tx, now)
			batches = canvasModelBatches(batches, cmd.Model)
		} else {
			err = legacyPointBatches(lockForUpdate(tx), a.UserID).Order("CASE WHEN expires_at = 0 THEN 1 ELSE 0 END, expires_at, id").Find(&batches).Error
		}
		if err != nil {
			return nil, err
		}
		if cmd.Canvas && cmd.PricedBatches != nil {
			// 冻结前复核批次与锁定价格，避免跨过到期时点后套用旧价。
			for i, priced := range cmd.PricedBatches {
				if i >= len(batches) || batches[i].ID != priced.ID || batches[i].Remaining != priced.Remaining ||
					batches[i].PriceCents != priced.PriceCents || batches[i].PricePoints != priced.PricePoints ||
					batches[i].PriceRatio != priced.PriceRatio || batches[i].Source != priced.Source ||
					batches[i].UnitPrice != priced.UnitPrice || batches[i].Discount != priced.Discount {
					return nil, ErrPointConflict
				}
			}
			batches = batches[:len(cmd.PricedBatches)]
		}
		left := r.Amount
		for _, b := range batches {
			used := min(left, b.Remaining)
			flows = append(flows, PointFlow{PointBatchID: b.ID, Delta: -used})
			left -= used
			if left == 0 {
				break
			}
		}
		if cmd.testQuota && left != 0 {
			available := r.Amount - left
			common.SysLog(fmt.Sprintf("test quota debit declined user=%d actor=%s source=%s requested=%d available=%d", a.UserID, r.CreateBy, cmd.Source, r.Amount, available))
			return nil, testQuotaShortfall{gift: cmd.Detail, available: available}
		}
		if left != 0 || r.Amount > a.Balance {
			return nil, ErrPointBalance
		}
		r.Delta = -r.Amount
		if r.Action == "freeze" {
			if a.Frozen > math.MaxInt64-r.Amount {
				return nil, ErrPointBalance
			}
			a.Frozen += r.Amount
		}
	case "refund", "release", "settle":
		debitID := cmd.DebitRecordID
		var debit PointRecord
		source := "debit"
		if r.Action != "refund" {
			source = "freeze"
		}
		if err := tx.Where("id = ? AND user_id = ? AND action = ?", debitID, a.UserID, source).First(&debit).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrPointInput
			}
			return nil, err
		}
		// 人工调账和旧消费订单均不能冲正画布的冻结或扣减。
		if cmd.Canvas != (debit.TaskType != "") {
			return nil, ErrPointInput
		}
		if cmd.Canvas && r.Action == "refund" {
			// 升档后旧批不能恢复。跨批扣减拒绝整笔冲正，已过原截止时刻仍按过期退回留痕。
			var upgraded PointRecord
			q := canvasUpgradeRecords(tx, a.UserID).
				Joins("JOIN point_flow AS d ON d.point_batch_id = f.point_batch_id").
				Where("d.point_record_id = ? AND r.expires_at > ?", debitID, now).Limit(1).Find(&upgraded)
			if q.Error != nil {
				return nil, q.Error
			}
			if q.RowsAffected != 0 {
				return nil, ErrPointConflict
			}
		}
		r.TaskID, r.TaskType, r.Model, r.Project, r.Detail = debit.TaskID, debit.TaskType, debit.Model, debit.Project, debit.Detail
		var count int64
		if err := tx.Model(&PointRecord{}).Where("debit_record_id = ?", debitID).Count(&count).Error; err != nil {
			return nil, err
		}
		if count != 0 {
			return nil, ErrPointConflict
		}
		r.DebitRecordID = &debitID
		// 结算和解冻共用原冻结流水的唯一约束。结算差额随同一条凭证原路退回。
		if source == "freeze" {
			if debit.Amount <= 0 || debit.Amount > a.Frozen || cmd.Amount > debit.Amount {
				return nil, ErrPointInput
			}
			a.Frozen -= debit.Amount
			if cmd.Amount == debit.Amount {
				return nil, nil
			}
		}
		// Token 按冻结时的原始顺序保留实扣部分，剩余部分逐批退还且不复活过期积分。
		var held []struct{ PointBatchID, Delta, ExpiresAt int64 }
		if err := tx.Model(&PointFlow{}).
			Select("point_flow.point_batch_id, point_flow.delta, b.expires_at").
			Joins("JOIN point_batch_info b ON b.id = point_flow.point_batch_id").
			Where("point_flow.point_record_id = ? AND b.user_id = ? AND b.deleted = 0", debitID, a.UserID).Order("point_flow.id").Scan(&held).Error; err != nil {
			return nil, err
		}
		left, retain := debit.Amount, cmd.Amount
		for _, f := range held {
			if f.Delta >= 0 || f.Delta < -left {
				return nil, ErrDatabase
			}
			left += f.Delta
			used := min(retain, -f.Delta)
			retain -= used
			delta := -f.Delta - used
			if delta <= 0 {
				continue
			}
			if f.ExpiresAt == 0 || f.ExpiresAt > now {
				flows = append(flows, PointFlow{PointBatchID: f.PointBatchID, Delta: delta})
				r.Delta += delta
			} else if cmd.Canvas {
				flows = append(flows, PointFlow{PointBatchID: f.PointBatchID, ExpiredReturn: delta})
			}
		}
		if left != 0 {
			return nil, ErrDatabase
		}
	}
	return flows, nil
}

// post 在同一事务更新账户、批次及分类余额快照，操作记录和流水任一写入失败均回滚。
func (a *PointAccount) post(tx *gorm.DB, r *PointRecord, flows []PointFlow) error {
	if r.Delta < -a.Balance || r.Delta > math.MaxInt64-a.Balance {
		return ErrPointBalance
	}
	a.Balance += r.Delta
	if a.Frozen < 0 || a.Frozen > math.MaxInt64-a.Balance {
		return ErrPointBalance
	}
	r.Balance = a.Balance
	if err := tx.Create(r).Error; err != nil {
		return err
	}
	for i := range flows {
		f := &flows[i]
		f.PointAudit = pointAudit(r.CreateBy)
		f.PointRecordID = r.ID
		// 过期退回和零余额升档只保留分录，避免无变化更新被 MySQL 判为未命中。
		var b PointBatch
		if err := lockForUpdate(tx).Where("id=? AND user_id=? AND deleted=0", f.PointBatchID, a.UserID).First(&b).Error; err != nil {
			return err
		}
		if f.Delta < -b.Remaining || f.Delta > math.MaxInt64-b.Remaining {
			return ErrPointBalance
		}
		remaining := b.Remaining + f.Delta
		f.BatchBalance = &remaining
		var category *gorm.DB
		if slices.Contains(canvasSources, b.Source) {
			sources := []string{b.Source}
			if b.canvasCategory() == "free" {
				sources = []string{"register", "login"}
			}
			category = tx.Model(&PointBatch{}).Where("user_id=? AND source IN ? AND deleted=0", a.UserID, sources)
		} else if (b.Source == "manual" || b.Source == "") && b.UnitPrice != "" && CanvasMembershipReady() {
			// 新发放的审计在本事务稍后写入。只加已核验的存量和本次变化，不能合并其他通用入账。
			category = canvasPointScope(tx.Table("point_batch_info AS b")).Where("b.user_id=? AND "+manualBatchSource, a.UserID)
		}
		if category != nil {
			var total int64
			if err := category.Select("COALESCE(SUM(remaining),0)").Scan(&total).Error; err != nil {
				return err
			}
			total += f.Delta
			f.CategoryBalance = &total
		}
		if f.Delta == 0 {
			continue
		}
		status := "available"
		if remaining == 0 {
			status = "used"
			if r.Action == "expire" {
				status = "expired"
			} else if r.Action == "upgrade" {
				status = "cleared"
			}
		}
		q := tx.Model(&PointBatch{}).Where("id = ? AND user_id = ? AND deleted = 0 AND remaining >= ?", f.PointBatchID, a.UserID, -f.Delta).
			Updates(map[string]any{"status": status, "remaining": gorm.Expr("remaining + ?", f.Delta), "update_by": r.CreateBy})
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return ErrDatabase
		}
	}
	if len(flows) > 0 {
		if err := tx.CreateInBatches(&flows, 100).Error; err != nil {
			return err
		}
	}
	return tx.Model(a).Updates(map[string]any{"balance": a.Balance, "frozen": a.Frozen, "update_by": r.CreateBy}).Error
}
