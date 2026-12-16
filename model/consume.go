package model

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ConsumeRequest 仅接受价格代码、数量、提示词和服务器返回的版本摘要。
type ConsumeRequest struct {
	InputHash                            string `json:",omitempty"`
	CanvasMode                           string `json:",omitempty"`
	Code, Prompt, RequestID, Quote, Mode string
	Business                             string   `json:",omitempty"`
	Images                               []string `json:",omitempty"`
	Size                                 string   `json:",omitempty"`
	Quantity                             int64
}

// ConsumeOrder 是积分轨持久化任务。价格与平台凭证行只追加，不依赖当前版本。
type ConsumeOrder struct {
	Business                  string `gorm:"size:24"`
	Free                      bool   `gorm:"column:is_free"`
	Promotion                 bool   `gorm:"column:is_promotion"`
	InputTokens, OutputTokens int64
	ReleaseID                 int64                   `json:",string"`
	Member                    ConfigJSON[MemberPrice] `gorm:"type:text"`
	PointAudit
	UserID                                         int    `gorm:"uniqueIndex:uk_consume_order_info_user_id_request_key"`
	RequestKey                                     string `gorm:"size:60;uniqueIndex:uk_consume_order_info_user_id_request_key" json:"-"`
	Digest                                         string `gorm:"size:64" json:"-"`
	Day                                            string `gorm:"size:10;index:idx_consume_order_info_day"`
	Status                                         string `gorm:"size:32;index:idx_consume_order_info_status"`
	Service, Model, Capability                     string `gorm:"size:128"`
	CredentialID                                   int64  `json:",string"`
	CredentialVersion                              int64
	Terms                                          ConfigJSON[ModelPrice] `gorm:"type:text"`
	Prompt                                         string                 `gorm:"type:text" json:"-"`
	Quantity, Points, Settled, Returned, Estimated int64
	Actual                                         *int64
	FreezeID                                       int64                `json:",string" gorm:"index:idx_consume_order_info_freeze_id"`
	RecordID                                       int64                `json:",string"`
	Upstream                                       string               `gorm:"size:180"`
	TaskRef                                        *string              `gorm:"size:64;uniqueIndex:uk_consume_order_info_task_ref" json:"-"`
	Results                                        ConfigJSON[[]string] `gorm:"type:text"`
	GenerationIDs                                  ConfigJSON[[]int]    `gorm:"type:text"`
	NextCheck, Deadline                            int64
	Issue                                          string `gorm:"size:120"`
}

func (ConsumeOrder) TableName() string { return "consume_order_info" }

// ConsumeLog 与订单状态同事务保存，发生时间及操作者来自通用审计字段。
type ConsumeLog struct {
	PointAudit
	ConsumeOrderID int64  `json:",string" gorm:"index:idx_consume_order_log_consume_order_id"`
	Status, Issue  string `gorm:"size:128"`
}

func (ConsumeLog) TableName() string { return "consume_order_log" }

// transition 订单在锁内按阶段推进，状态历史不可覆写。
func (o *ConsumeOrder) transition(tx *gorm.DB, status string) error {
	o.Status = status
	if err := tx.Save(o).Error; err != nil {
		return err
	}
	return tx.Create(&ConsumeLog{PointAudit: pointAudit(o.UpdateBy), ConsumeOrderID: o.ID, Status: status, Issue: o.Issue}).Error
}

// BillingOffer 对外报价隐藏成本和凭证。
type BillingOffer struct {
	CanvasMode                                                    string
	Revision, InputLimit, InputPrice                              int64
	Free, Promotion                                               bool
	Original                                                      int64
	Rate                                                          int
	MemberOnly                                                    bool
	Business, Code, Service, Model, Capability, Unit, Spec, Quote string
	Maximum, Price, Minimum, Points, Quantity                     int64
}

// canvasCapabilities 同时约束价目可见性和共享预算，未开放的画布价不能收紧存量业务限额。
func (p BillingPolicy) canvasCapabilities() []string {
	if !p.Canvas {
		return nil
	}
	var enabled []string
	if p.Image {
		enabled = append(enabled, "image")
	}
	if p.Video {
		enabled = append(enabled, "video")
	}
	if p.Text {
		enabled = append(enabled, "text")
	}
	if p.Audio {
		enabled = append(enabled, "audio")
	}
	if p.ASR {
		enabled = append(enabled, "asr")
	}
	return enabled
}

// availablePrice 根据最新已生效版本与平台策略校验，停用后不得回退到旧版本。
func availablePrice(p BillingPolicy, uid int, price ModelPrice, s PlatformService) bool {
	business := price.Business == "director" && p.Director || price.Business == "workbench" && p.Workbench
	capability := price.Capability == "image" && p.Image || price.Capability == "video" && p.Video
	if price.Business == "canvas" {
		business = p.Canvas
		capability = slices.Contains(p.canvasCapabilities(), price.Capability)
	}
	return p.Enabled && business && capability &&
		(len(p.Users) == 0 || slices.Contains(p.Users, uid)) && !slices.Contains(p.BlockedModels, price.Model) && price.Status == "on" && s.Status == "on" && s.Code == price.Service && slices.Contains(s.Models.Data, price.Model)
}

// memberQuote 按同一份权益和价格快照生成目录价及正式报价，另返回未折扣的采购成本。
func (p ModelPrice) memberQuote(tx *gorm.DB, uid int, now time.Time, m UserMembership, service string, quantity int64) (BillingOffer, int64, error) {
	if p.MemberOnly && !slices.Contains(m.Terms.Data.Models, p.Model) {
		return BillingOffer{}, 0, ErrBilling
	}
	original, cost, err := p.Calculate(quantity)
	if err != nil {
		return BillingOffer{}, 0, err
	}
	promo := p.Promote && now.Unix() >= p.PromoStart && now.Unix() < p.PromoEnd
	p = p.priced(promo)
	amount := original
	if promo {
		amount, _, err = p.Calculate(quantity)
		if err != nil {
			return BillingOffer{}, 0, err
		}
	}
	rate := m.Terms.Data.Rate
	if m.ID != 0 {
		if !validateMember(m.Terms.Data) {
			return BillingOffer{}, 0, ErrBilling
		}
		if p.LevelDiscount && p.Level == m.Level {
			rate = p.LevelRate
		}
		amount = discounted(amount, rate)
		if p.Business == "canvas" {
			amount = max(amount, p.Minimum)
		}
	}
	free, err := p.trialAvailable(tx, uid, now)
	if err != nil {
		return BillingOffer{}, 0, err
	}
	if free {
		amount = 0
	}
	return BillingOffer{
		CanvasMode: p.CanvasMode, Revision: p.Revision, InputLimit: p.InputLimit, InputPrice: p.InputPrice, Free: free, Promotion: promo,
		Original: original, Rate: rate, MemberOnly: p.MemberOnly,
		Business: p.Business, Code: p.Code, Service: service, Model: p.Model,
		Capability: p.Capability, Spec: p.Spec, Unit: p.Unit, Price: p.Price,
		Minimum: p.Minimum, Maximum: p.Maximum, Points: amount, Quantity: quantity,
	}, cost, nil
}

// BillingOffers 仅列出当前账号实际可以申请报价的规格。
func BillingOffers(ctx context.Context, uid int) ([]BillingOffer, error) {
	db := DB.WithContext(ctx)
	var c BillingConfig
	out := []BillingOffer{}
	if err := db.First(&c).Error; err != nil {
		return nil, err
	}
	if !c.Policy.Data.Enabled {
		return out, nil
	}
	now := time.Now()
	member, err := memberAt(db, uid, now.Unix())
	if err != nil {
		return nil, err
	}
	var prices []ModelPrice
	var services []PlatformService
	if err := db.Order("revision DESC").Where("effective<=?", now.Unix()).Find(&prices).Error; err != nil {
		return nil, err
	}
	if err := db.Order("revision").Find(&services).Error; err != nil {
		return nil, err
	}
	byCode := map[string]PlatformService{}
	for _, s := range services {
		byCode[s.Code] = s
	}
	seen := map[string]bool{}
	for _, p := range prices {
		if seen[p.Code] {
			continue
		}
		seen[p.Code] = true
		s := byCode[p.Service]
		if !availablePrice(c.Policy.Data, uid, p, s) {
			continue
		}
		quantity := int64(1)
		if p.Unit == "package" {
			quantity = p.Maximum
		}
		if offer, _, err := p.memberQuote(db, uid, now, member, s.Name, quantity); err == nil {
			out = append(out, offer)
		}
	}
	return out, nil
}

// ReserveConsumption 报价与下单共用，只在提交时冻结，不接受客户端传入金额。
func ReserveConsumption(ctx context.Context, uid int, in ConsumeRequest, submit bool) (BillingOffer, ConsumeOrder, error) {
	if in.Business == "canvas" || in.InputHash != "" || in.CanvasMode != "" {
		return BillingOffer{}, ConsumeOrder{}, ErrBilling
	}
	if err := in.validateImages(); err != nil {
		return BillingOffer{}, ConsumeOrder{}, err
	}
	var offer BillingOffer
	var o ConsumeOrder
	err := billingTx(ctx, func(tx *gorm.DB, c *BillingConfig) error {
		var err error
		offer, o, err = reserveConsumptionOn(tx, c, uid, in, submit)
		return err
	})
	return offer, o, err
}

// reserveCanvasOn 仅供工作流事务调用。预览逐节点真实占位，调用方在末尾整体回滚，
// 避免同一工作流重复使用余额、免费次数或并发名额。
func reserveCanvasOn(tx *gorm.DB, c *BillingConfig, uid int, in ConsumeRequest, submit bool) (BillingOffer, ConsumeOrder, error) {
	if in.Business != "canvas" || len(in.Images) != 0 || len(in.InputHash) != 64 {
		return BillingOffer{}, ConsumeOrder{}, ErrBilling
	}
	if _, err := hex.DecodeString(in.InputHash); err != nil {
		return BillingOffer{}, ConsumeOrder{}, ErrBilling
	}
	return reserveConsumptionOn(tx, c, uid, in, submit)
}

// reserveConsumptionOn 持有计费配置锁时按统一规则核价、复核限额并建立任务。
func reserveConsumptionOn(tx *gorm.DB, c *BillingConfig, uid int, in ConsumeRequest, submit bool) (BillingOffer, ConsumeOrder, error) {
	var offer BillingOffer
	var o ConsumeOrder
	canvas := in.Business == "canvas"
	if !billingReady.Load() || in.Mode != "" && in.Mode != "points" || uid <= 0 || !codePattern.MatchString(in.Code) || len(in.Prompt) > 30000 || !canvas && (in.Business != "workbench" && len(in.Prompt) > 4000 || strings.TrimSpace(in.Prompt) == "") || !codePattern.MatchString(in.RequestID) {
		return offer, o, ErrBilling
	}
	raw, err := common.Marshal(in)
	if err != nil {
		return offer, o, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	// 步骤1：同键必须同参。即使停用或变价，也允许找回原订单。
	if submit {
		if err := tx.Where("user_id=? AND request_key=?", uid, in.RequestID).Limit(1).Find(&o).Error; err != nil {
			return offer, o, err
		}
		if o.ID > 0 {
			if o.Digest != digest {
				return offer, o, ErrPointConflict
			}
			return offer, o, nil
		}
	}
	now := time.Now()
	var price ModelPrice
	var svc PlatformService
	if err := tx.Where("code=? AND effective<=?", in.Code, now.Unix()).Order("revision DESC").First(&price).Error; err != nil || price.Code != in.Code {
		return offer, o, ErrBilling
	}
	if err := tx.Where("code=?", price.Service).Order("revision DESC").First(&svc).Error; err != nil || !availablePrice(c.Policy.Data, uid, price, svc) {
		return offer, o, ErrBilling
	}
	if canvas || price.Business == "canvas" {
		if !canvas || price.Business != "canvas" || price.CanvasMode != in.CanvasMode || in.Size != "" && in.Size != price.Spec || price.Capability != "asr" && strings.TrimSpace(in.Prompt) == "" {
			return offer, o, ErrBilling
		}
	} else if price.Business == "workbench" {
		if in.Business != "workbench" || in.Size != price.Spec {
			return offer, o, ErrBilling
		}
	} else if in.Business != "" && in.Business != "director" {
		return offer, o, ErrBilling
	}
	if _, err := svc.PlatformConfig(); err != nil {
		return offer, o, ErrBilling
	}
	// 权益与订单共用同一事务，撤销不能越过已接受的会员价订单。
	m, err := memberAt(lockForUpdate(tx), uid, now.Unix())
	if err != nil {
		return offer, o, err
	}
	var cost int64
	offer, cost, err = price.memberQuote(tx, uid, now, m, svc.Name, in.Quantity)
	if err != nil {
		return offer, o, err
	}
	amount := offer.Points
	policy := c.Policy.Data
	if m.ID != 0 {
		policy.UserJobs = int64(m.Terms.Data.Jobs)
	}
	// 步骤2：报价固定身份、参数、凭证和配置版本。提交前在同一锁内重新核价。
	mac := hmac.New(sha256.New, []byte(common.CryptoSecret))
	if m.ID != 0 {
		fmt.Fprintf(mac, "membership|%d|%d|", m.ID, amount)
	}
	fmt.Fprintf(mac, "yh-points|%d|%d|%d|%d|%d|%s|%s", uid, c.Revision, svc.ID, price.ID, in.Quantity, in.RequestID, in.Prompt)
	if in.Business == "workbench" {
		refs, _ := common.Marshal(in.Images)
		fmt.Fprintf(mac, "|%x", sha256.Sum256(refs))
	}
	if canvas {
		fmt.Fprintf(mac, "|canvas|%s|%t|%t|%d", in.InputHash, offer.Free, offer.Promotion, amount)
	}
	offer.Quote = fmt.Sprintf("%x", mac.Sum(nil))
	if submit && !hmac.Equal([]byte(offer.Quote), []byte(in.Quote)) {
		return offer, o, ErrQuote
	}
	o = ConsumeOrder{Business: price.Business, Free: offer.Free, Promotion: offer.Promotion, UserID: uid, RequestKey: in.RequestID, Digest: digest, Service: svc.Code, Model: price.Model, Capability: price.Capability, CredentialID: svc.ID, CredentialVersion: svc.Revision, Prompt: in.Prompt, Quantity: in.Quantity, Points: amount, Estimated: cost, Day: now.In(billingZone).Format("2006-01-02"), Deadline: now.Add(30 * time.Minute).Unix()}
	o.Terms.Data = price
	o.Member.Data = MemberPrice{UserMembershipID: m.ID, Level: m.Level, Rate: offer.Rate, Jobs: m.Terms.Data.Jobs, Original: offer.Original}
	if err := o.checkLimits(tx, policy, svc); err != nil {
		return offer, o, err
	}
	if !submit && !canvas {
		result, err := ledgerOn(tx).Apply(uid, uid, PointCommand{Action: "balance", Scope: price.Capability})
		if err != nil {
			return offer, o, err
		}
		if result.Balance < amount {
			return offer, o, ErrPointBalance
		}
		return offer, o, nil
	}
	// 步骤3：原子保存订单、批次冻结、预算占用与待提交意图。
	o.PointAudit = pointAudit(strconv.Itoa(uid))
	o.Status = "pending"
	if err := tx.Create(&o).Error; err != nil {
		return offer, o, err
	}
	if err := o.transition(tx, "pending"); err != nil {
		return offer, o, err
	}
	if !o.Free {
		cmd := PointCommand{Action: "freeze", Scope: price.Capability, Amount: amount, RequestKey: fmt.Sprint("bill_hold_", o.ID), preview: !submit}
		if price.RestrictSources {
			cmd.sources = price.Sources.Data
		}
		result, err := ledgerOn(tx).Apply(uid, uid, cmd)
		if err != nil {
			return offer, o, err
		}
		o.FreezeID = result.Entry.ID
	}
	if err := m.markUsed(tx); err != nil {
		return offer, o, err
	}
	if in.Business == "workbench" {
		// 套图只允许复用本人同服务已结算的工作台结果，禁止任意外部 URL。
		if n := len(in.Images); n > 0 && strings.HasPrefix(in.Images[n-1], "order://") {
			id, e := strconv.ParseInt(strings.TrimPrefix(in.Images[n-1], "order://"), 10, 64)
			var anchor ConsumeOrder
			if e != nil || id <= 0 || tx.Where("user_id=? AND status=? AND service=?", uid, "settled", svc.Code).First(&anchor, id).Error != nil || anchor.Terms.Data.Business != "workbench" || len(anchor.Results.Data) != 1 {
				return offer, o, ErrBilling
			}
			in.Images = append(slices.Clone(in.Images[:n-1]), anchor.Results.Data[0])
		}
		raw, err := common.Marshal(in.Images)
		if err != nil {
			return offer, o, err
		}
		if err = tx.Create(&ImageInput{PointAudit: pointAudit("system"), ConsumeOrderID: o.ID, Payload: raw}).Error; err != nil {
			return offer, o, err
		}
	}
	if err := o.transition(tx, "frozen"); err != nil {
		return offer, o, err
	}
	// 新订单与轮询任务按应处理时间排队，避免持续入队挤压已受理任务。
	o.NextCheck = now.Unix()
	err = o.transition(tx, "queued")
	return offer, o, err
}

var billingZone = time.FixedZone("CST", 8*3600)

// checkLimits 订单本身是预算预留凭证。历史未终结任务跨日继续占用并发。
func (o ConsumeOrder) checkLimits(tx *gorm.DB, p BillingPolicy, svc PlatformService) error {
	terms := o.Terms.Data
	if terms.LimitCharge && o.Points > terms.MaxCharge {
		return ErrCapacity
	}
	if svc.Rate > 0 {
		var count int64
		if err := tx.Model(&ConsumeOrder{}).Where("service=? AND create_time>=?", svc.Code, time.Now().Add(-time.Minute).UTC()).Count(&count).Error; err != nil {
			return err
		}
		if count >= svc.Rate {
			return ErrCapacity
		}
	}
	// 同模型不同规格共用最严格的已开启预算，切换规格不能绕过较低的限制。
	var caps struct{ Budget, Jobs int64 }
	active := tx.Model(&ModelPrice{}).Select("MAX(revision)").Where("code=mp.code AND effective<=?", time.Now().Unix())
	if err := tx.Table("model_price_snapshot AS mp").Select("MIN(daily_cost) AS budget,MIN(jobs) AS jobs").Where("model=? AND status=? AND revision=(?)", o.Model, "on", active).Where("mp.business<>? OR mp.capability IN ?", "canvas", p.canvasCapabilities()).Scan(&caps).Error; err != nil {
		return err
	}
	if caps.Budget <= 0 || caps.Jobs <= 0 {
		return ErrCapacity
	}
	type usage struct{ Cost, Points, Jobs int64 }
	type quotaScope struct {
		filter             string
		args               []any
		cost, points, jobs int64
	}
	scopes := []quotaScope{
		{"", nil, p.DailyCost, p.DailyPoints, 0},
		{"user_id=?", []any{o.UserID}, 0, p.UserPoints, p.UserJobs},
		{"service=?", []any{o.Service}, svc.DailyCost, 0, svc.Jobs},
		{"model=?", []any{o.Model}, caps.Budget, 0, caps.Jobs},
	}
	if !p.WarnOnly {
		if cap := p.businessCap(o.Business); cap > 0 {
			scopes = append(scopes, quotaScope{"business=?", []any{o.Business}, cap, 0, 0})
		}
		if p.NonMemberPoints > 0 && o.Member.Data.UserMembershipID == 0 {
			scopes = append(scopes, quotaScope{"user_id=?", []any{o.UserID}, 0, p.NonMemberPoints, 0})
		}
		if p.MonthlyCost > 0 {
			var used int64
			if err := tx.Model(&ConsumeOrder{}).Where("day>=? AND day<=?", o.Day[:7]+"-01", o.Day).Select("COALESCE(SUM(" + reservedCost + "),0)").Scan(&used).Error; err != nil {
				return err
			}
			if o.Estimated > p.MonthlyCost-used {
				return ErrCapacity
			}
		}
	}
	if terms.LimitDaily {
		scopes = append(scopes, quotaScope{"model=? AND user_id=?", []any{o.Model, o.UserID}, 0, terms.UserDaily, 0})
	}
	for _, scope := range scopes {
		var u usage
		q := tx.Model(&ConsumeOrder{}).Where("day=? OR status NOT IN ('settled','refunded')", o.Day)
		if scope.filter != "" {
			q = q.Where(scope.filter, scope.args...)
		}
		if err := q.Select("COALESCE(SUM(CASE WHEN day=? THEN "+reservedCost+" ELSE 0 END),0) AS cost,COALESCE(SUM(CASE WHEN day=? THEN "+reservedPoints+" ELSE 0 END),0) AS points,COUNT(CASE WHEN status NOT IN ('settled','refunded') THEN 1 END) AS jobs", o.Day, o.Day).Scan(&u).Error; err != nil {
			return err
		}
		if o.Points > p.MaxPoints || scope.cost > 0 && o.Estimated > scope.cost-u.Cost || scope.points > 0 && o.Points > scope.points-u.Points || scope.jobs > 0 && u.Jobs >= scope.jobs {
			return ErrCapacity
		}
	}
	return nil
}

// finish 同一订单只允许在持锁状态下执行一次，由可信结果或审核决定结算方向。
func (o *ConsumeOrder) finish(tx *gorm.DB, success bool) error {
	if o.Status == "settled" || o.Status == "refunded" {
		return ErrPointConflict
	}
	if o.Terms.Data.Business == "workbench" {
		if err := tx.Model(&ImageInput{}).Where("consume_order_id=?", o.ID).Update("payload", nil).Error; err != nil {
			return err
		}
	}
	cmd := PointCommand{Action: "release", RequestKey: fmt.Sprint("bill_return_", o.ID), DebitRecordID: o.FreezeID}
	state := "refunded"
	if success {
		amount := o.Points
		if o.Terms.Data.Unit == "token" {
			var err error
			amount, err = o.tokenSettlement()
			if err != nil {
				return err
			}
			if amount < o.Points {
				cmd.partial = true
				cmd.Amount = o.Points - amount
				release, err := ledgerOn(tx).Apply(o.UserID, o.UserID, cmd)
				if err != nil {
					return err
				}
				o.ReleaseID = release.Entry.ID
				o.Returned = release.Entry.Delta
			}
		}
		if err := o.transition(tx, "succeeded"); err != nil {
			return err
		}
		cmd = PointCommand{Action: "settle", RequestKey: fmt.Sprint("bill_settle_", o.ID), Amount: amount}
		state = "settled"
	} else {
		if err := o.transition(tx, "failed"); err != nil {
			return err
		}
		if err := o.transition(tx, "refunding"); err != nil {
			return err
		}
	}
	if !o.Free || o.Points != 0 || o.FreezeID != 0 {
		res, err := ledgerOn(tx).Apply(o.UserID, o.UserID, cmd)
		if err != nil {
			return err
		}
		o.RecordID = res.Entry.ID
		if success {
			o.Settled = cmd.Amount
		} else {
			o.Returned = res.Entry.Delta
		}
	}
	if !success && o.Terms.Data.Business == "canvas" {
		o.Results.Data = nil
	}
	if err := o.transition(tx, state); err != nil {
		return err
	}
	if o.Terms.Data.Business == "canvas" {
		return finishCanvasNode(tx, o.ID, success)
	}
	return nil
}

// 已退积分不等于零采购成本。已核账使用确认值，其余未退款订单保留预估。
const reservedCost = "CASE WHEN actual IS NOT NULL THEN actual WHEN status='refunded' THEN 0 ELSE estimated END"
const reservedPoints = "CASE WHEN status='settled' THEN settled WHEN status='refunded' THEN 0 ELSE points END"

func (p BillingPolicy) businessCap(business string) int64 {
	switch business {
	case "director":
		return p.DirectorCost
	case "canvas":
		return p.CanvasCost
	case "workbench":
		return p.WorkbenchCost
	}
	return 0
}
