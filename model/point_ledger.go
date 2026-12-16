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

// PointCommand 为受信调用方提供用户级幂等指令。读请求使用 balance 或 history。
type PointCommand struct {
	// 限制来源、预览和部分解冻只允许服务端计费事务设置。
	sources          []string
	partial, preview bool
	Source, Scope    string
	OrderID          int64
	Action           string
	RequestKey       string
	Amount           int64
	ExpiresAt        int64
	DebitRecordID    int64
	Before           int64
}

// PointEntry 是按操作汇总的流水，雪花 ID 按字符串输出以避免浏览器精度损失。
type PointEntry struct {
	ID         int64     `json:"id,string"`
	Action     string    `json:"action"`
	Delta      int64     `json:"delta,string"`
	Balance    int64     `json:"balance,string"`
	ExpiresAt  int64     `json:"expires_at"`
	CreateTime time.Time `json:"create_time"`
}

// PointResult 返回当前余额及本次操作凭证或历史流水。
type PointResult struct {
	Balance int64        `json:"balance,string"`
	Entry   *PointEntry  `json:"entry,omitempty"`
	History []PointEntry `json:"history,omitempty"`
}

// validPointScope 历史空值等同通用。新限制只认平台已支持的消耗能力。
func validPointScope(scope string) bool {
	return scope == "" || scope == "all" || scope == "image" || scope == "video" || scope == "text" || scope == "audio" || scope == "asr"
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

// Initialize 用于注册事务。新身份若碰到遗留账户或主键冲突，必须回滚注册。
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
	if !validPointScope(cmd.Scope) || userID <= 0 || actorID <= 0 || cmd.Before < 0 || (!read && !pointKey.MatchString(cmd.RequestKey)) {
		return result, ErrPointInput
	}
	switch cmd.Action {
	case "grant", "debit", "freeze", "settle":
		if cmd.Amount <= 0 || cmd.DebitRecordID != 0 || cmd.ExpiresAt < 0 || (cmd.Action == "debit" && cmd.ExpiresAt != 0) {
			return result, ErrPointInput
		}
	case "refund", "release":
		if cmd.DebitRecordID <= 0 || cmd.ExpiresAt != 0 || cmd.Amount != 0 && (!cmd.partial || cmd.Action != "release" || cmd.Amount < 0) {
			return result, ErrPointInput
		}
	case "refund_hold":
		if cmd.OrderID <= 0 || cmd.Amount < 0 || cmd.DebitRecordID != 0 || cmd.ExpiresAt != 0 {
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
		now := time.Now().Unix()
		var expired []PointBatch
		if err := lockForUpdate(tx).Where("user_id = ? AND remaining > 0 AND expires_at > 0 AND expires_at <= ?", userID, now).Order("id").Find(&expired).Error; err != nil {
			return err
		}
		for _, b := range expired {
			rec := PointRecord{PointAudit: pointAudit("system"), UserID: userID, RequestKey: fmt.Sprintf("expire:%d", b.ID), Action: "expire", Delta: -b.Remaining, ExpiresAt: b.ExpiresAt}
			if err := account.post(tx, &rec, []PointFlow{{PointBatchID: b.ID, Delta: rec.Delta}}); err != nil {
				return err
			}
		}
		result.Balance = account.Balance
		if read {
			if cmd.Action == "balance" {
				if cmd.Scope != "" {
					var batches []PointBatch
					if err := lockForUpdate(tx).Where("user_id=? AND remaining>0 AND (scope IS NULL OR scope IN ?)", userID, []string{"", "all", cmd.Scope}).Find(&batches).Error; err != nil {
						return err
					}
					result.Balance = 0
					for _, b := range batches {
						if cmd.canUse(b) {
							result.Balance += b.Remaining
						}
					}
				}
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
			rec = PointRecord{PointAudit: pointAudit(actor), UserID: userID, RequestKey: cmd.RequestKey, Action: cmd.Action, Amount: cmd.Amount, ExpiresAt: cmd.ExpiresAt}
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
		if replayed && cmd.Action == "grant" {
			var b PointBatch
			if err := lockForUpdate(tx).Where("user_id=? AND point_record_id=?", userID, rec.ID).First(&b).Error; err != nil {
				return err
			}
			if b.Source == "manual" {
				b.Source = ""
			}
			if b.Scope == "all" {
				b.Scope = ""
			}
			if cmd.Scope == "all" {
				cmd.Scope = ""
			}
			if b.Source != cmd.Source || b.Scope != cmd.Scope || b.OrderID != cmd.OrderID {
				return ErrPointConflict
			}
		}
		result.Entry = &PointEntry{ID: rec.ID, Action: rec.Action, Delta: rec.Delta, Balance: rec.Balance, ExpiresAt: rec.ExpiresAt, CreateTime: rec.CreateTime}
		result.Balance = account.Balance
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

// canUse 空来源仅代表历史批次，不能在限制来源时默认当作已充值积分。
func (cmd PointCommand) canUse(batch PointBatch) bool {
	if len(cmd.sources) == 0 {
		return true
	}
	source := batch.Source
	if source == "" {
		source = "legacy"
	}
	return slices.Contains(cmd.sources, source)
}

// allocate 根据原始发放、临期优先扣减或原路退回生成批次分配；退回不延长有效期。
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
		batch := PointBatch{Source: cmd.Source, Scope: cmd.Scope, OrderID: cmd.OrderID, PointAudit: pointAudit(r.CreateBy), UserID: a.UserID, PointRecordID: r.ID, ExpiresAt: r.ExpiresAt}
		if err := tx.Create(&batch).Error; err != nil {
			return nil, err
		}
		r.Delta = r.Amount
		flows = append(flows, PointFlow{PointBatchID: batch.ID, Delta: r.Amount})
	case "refund_hold":
		// 仅整笔原路冻结。若批次已用于模型预扣、消费或过期，不从其他资产补足。
		var batches []PointBatch
		if err := lockForUpdate(tx).Where("user_id=? AND payment_order_id=?", a.UserID, cmd.OrderID).Order("id").Find(&batches).Error; err != nil {
			return nil, err
		}
		left := cmd.Amount
		for _, b := range batches {
			var grant PointRecord
			if err := tx.Where("id=? AND action=? AND user_id=?", b.PointRecordID, "grant", a.UserID).First(&grant).Error; err != nil {
				return nil, err
			}
			if grant.Amount != b.Remaining || b.Remaining > left || b.ExpiresAt != 0 && b.ExpiresAt <= now {
				return nil, ErrReview
			}
			left -= b.Remaining
			flows = append(flows, PointFlow{PointBatchID: b.ID, Delta: -b.Remaining})
		}
		if left != 0 {
			return nil, ErrReview
		}
		r.Delta = -cmd.Amount
	case "settle":
		// 可用余额在冻结时已扣除，结算仅登记确认数量。
		return nil, nil
	case "debit", "freeze":
		if r.Amount > a.Balance {
			return nil, ErrPointBalance
		}
		var batches []PointBatch
		if err := lockForUpdate(tx).Where("user_id = ? AND remaining > 0", a.UserID).Where("scope IS NULL OR scope IN ?", []string{"", "all", cmd.Scope}).Order("CASE WHEN source = 'purchase' THEN 1 ELSE 0 END, CASE WHEN expires_at = 0 THEN 1 ELSE 0 END, expires_at, id").Find(&batches).Error; err != nil {
			return nil, err
		}
		left := r.Amount
		for _, b := range batches {
			if !cmd.canUse(b) {
				continue
			}
			used := min(left, b.Remaining)
			flows = append(flows, PointFlow{PointBatchID: b.ID, Delta: -used})
			left -= used
			if left == 0 {
				break
			}
		}
		if left != 0 {
			return nil, ErrPointBalance
		}
		r.Delta = -r.Amount
	case "refund", "release":
		debitID := cmd.DebitRecordID
		var debit PointRecord
		source := "debit"
		if r.Action == "release" {
			source = "freeze"
		}
		if err := tx.Where("id = ? AND user_id = ? AND action = ?", debitID, a.UserID, source).First(&debit).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, ErrPointInput
			}
			return nil, err
		}
		var count int64
		if err := tx.Model(&PointRecord{}).Where("debit_record_id = ?", debitID).Count(&count).Error; err != nil {
			return nil, err
		}
		if count != 0 {
			return nil, ErrPointConflict
		}
		r.DebitRecordID = &debitID
		// Token 按冻结时的原始顺序保留实扣部分，剩余部分逐批退还且不复活过期积分。
		var held []struct{ PointBatchID, Delta, ExpiresAt int64 }
		if err := tx.Model(&PointFlow{}).
			Select("point_flow.point_batch_id, point_flow.delta, b.expires_at").
			Joins("JOIN point_batch_info b ON b.id = point_flow.point_batch_id").
			Where("point_flow.point_record_id = ? AND b.user_id = ?", debitID, a.UserID).Order("point_flow.id").Scan(&held).Error; err != nil {
			return nil, err
		}
		left, retain := debit.Amount, int64(0)
		if cmd.partial {
			if cmd.Amount <= 0 || cmd.Amount >= left {
				return nil, ErrPointInput
			}
			retain = left - cmd.Amount
		}
		for _, f := range held {
			if f.Delta >= 0 || f.Delta < -left {
				return nil, ErrDatabase
			}
			left += f.Delta
			used := min(retain, -f.Delta)
			retain -= used
			if delta := -f.Delta - used; delta > 0 && (f.ExpiresAt == 0 || f.ExpiresAt > now) {
				flows = append(flows, PointFlow{PointBatchID: f.PointBatchID, Delta: delta})
				r.Delta += delta
			}
		}
		if left != 0 {
			return nil, ErrDatabase
		}
	}
	return flows, nil
}

// post 在同一事务落账，账户、批次、操作记录和流水任一写入失败均回滚。
func (a *PointAccount) post(tx *gorm.DB, r *PointRecord, flows []PointFlow) error {
	if r.Delta < -a.Balance || r.Delta > math.MaxInt64-a.Balance {
		return ErrPointBalance
	}
	a.Balance += r.Delta
	r.Balance = a.Balance
	if err := tx.Create(r).Error; err != nil {
		return err
	}
	for i := range flows {
		f := &flows[i]
		f.PointAudit = pointAudit(r.CreateBy)
		f.PointRecordID = r.ID
		q := tx.Model(&PointBatch{}).Where("id = ? AND user_id = ? AND remaining >= ?", f.PointBatchID, a.UserID, -f.Delta).
			Updates(map[string]any{"remaining": gorm.Expr("remaining + ?", f.Delta), "update_by": r.CreateBy})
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
	return tx.Model(a).Updates(map[string]any{"balance": a.Balance, "update_by": r.CreateBy}).Error
}
