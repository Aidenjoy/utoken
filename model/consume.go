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
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
)

// ConsumeRequest 仅接受价格代码、数量、提示词和服务器返回的版本摘要。
type ConsumeRequest struct {
	WorkbenchModule                      string `json:",omitempty"`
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
	InputTokens, OutputTokens int64
	PointAudit
	UserID                              int    `gorm:"uniqueIndex:uk_consume_order_info_user_id_request_key"`
	RequestKey                          string `gorm:"size:60;uniqueIndex:uk_consume_order_info_user_id_request_key" json:"-"`
	Digest                              string `gorm:"size:64" json:"-"`
	Day                                 string `gorm:"size:10;index:idx_consume_order_info_day"`
	Status                              string `gorm:"size:32;index:idx_consume_order_info_status_next_check,priority:1"`
	Service, Model, Capability          string `gorm:"size:128"`
	CredentialID                        int64  `json:",string"`
	CredentialVersion                   int64
	Terms                               ConfigJSON[ModelPrice] `gorm:"type:text"`
	Prompt                              string                 `gorm:"type:text" json:"-"`
	Quantity, Points, Settled, Returned int64
	FreezeID                            int64                `json:",string" gorm:"index:idx_consume_order_info_freeze_id"`
	RecordID                            int64                `json:",string"`
	Upstream                            string               `gorm:"size:180"`
	TaskRef                             *string              `gorm:"size:64;uniqueIndex:uk_consume_order_info_task_ref" json:"-"`
	Results                             ConfigJSON[[]string] `gorm:"type:text"`
	GenerationIDs                       ConfigJSON[[]int]    `gorm:"type:text"`
	NextCheck                           int64                `gorm:"index:idx_consume_order_info_status_next_check,priority:2"`
	Deadline                            int64
	Issue                               string `gorm:"size:120"`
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

// BillingOffer 对外报价隐藏内部凭证。
type BillingOffer struct {
	compatEndpoint                                                bool
	CanvasMode                                                    string
	Revision, InputLimit, InputPrice                              int64
	Business, Code, Service, Model, Capability, Unit, Spec, Quote string
	Maximum, Price, Minimum, Points, Quantity                     int64
}

// canvasCapabilities 同时约束价目可见性和共享限额，未开放的画布价不能收紧存量业务限额。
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

// quote 按生效价格快照核算积分，目录和正式报价共享相同校验。
func (p ModelPrice) quote(service string, quantity int64) (BillingOffer, error) {
	amount, err := p.Calculate(quantity)
	if err != nil {
		return BillingOffer{}, err
	}
	return BillingOffer{
		CanvasMode: p.CanvasMode, Revision: p.Revision, InputLimit: p.InputLimit, InputPrice: p.InputPrice,
		Business: p.Business, Code: p.Code, Service: service, Model: p.Model,
		Capability: p.Capability, Spec: p.Spec, Unit: p.Unit, Price: p.Price,
		Minimum: p.Minimum, Maximum: p.Maximum, Points: amount, Quantity: quantity,
	}, nil
}

// BillingOffers 仅列出当前账号实际可以申请报价的规格。
func BillingOffers(ctx context.Context, uid int) ([]BillingOffer, error) {
	out := []BillingOffer{}
	// 迁移未完成时不能查询可能不存在的表，原站创作入口仍然可用。
	if !billingReady.Load() {
		return out, nil
	}
	db := DB.WithContext(ctx)
	var c BillingConfig
	if err := c.Load(db); err != nil {
		return nil, err
	}
	if !c.Policy.Data.Enabled || len(c.Policy.Data.Users) != 0 && !slices.Contains(c.Policy.Data.Users, uid) {
		return out, nil
	}
	now := time.Now()
	var prices []ModelPrice
	var services []PlatformService
	// 先按编码选中最高生效版本，再判断启停；停用不能回退到旧价格或凭证。
	latest := db.Model(&ModelPrice{}).Select("code, MAX(revision) AS revision").Where("effective<=?", now.Unix()).Group("code")
	if err := db.Table("model_price_snapshot AS p").Select("p.*").
		Joins("JOIN (?) AS v ON v.code=p.code AND v.revision=p.revision", latest).
		Where("p.status=?", "on").Order("p.code").Find(&prices).Error; err != nil {
		return nil, err
	}
	current := db.Model(&PlatformService{}).Select("code, MAX(revision) AS revision").Group("code")
	if err := db.Table("platform_service_snapshot AS s").Select("s.*").
		Joins("JOIN (?) AS v ON v.code=s.code AND v.revision=s.revision", current).
		Where("s.status=?", "on").Find(&services).Error; err != nil {
		return nil, err
	}
	byCode := map[string]PlatformService{}
	for _, s := range services {
		if _, err := s.PlatformConfig(); err == nil {
			byCode[s.Code] = s
		}
	}
	for _, p := range prices {
		s := byCode[p.Service]
		if !availablePrice(c.Policy.Data, uid, p, s) {
			continue
		}
		quantity := int64(1)
		if p.Unit == "package" {
			quantity = p.Maximum
		}
		if offer, err := p.quote(s.Name, quantity); err == nil {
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
// 避免同一工作流重复使用余额或并发名额。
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
		if in.Business != "workbench" || in.Size != price.Spec || in.WorkbenchModule != "" && !WorkbenchModule(in.WorkbenchModule) {
			return offer, o, ErrBilling
		}
	} else if in.Business != "" && in.Business != "director" {
		return offer, o, ErrBilling
	}
	if _, err := svc.PlatformConfig(); err != nil {
		return offer, o, ErrBilling
	}
	offer, err = price.quote(svc.Name, in.Quantity)
	if err != nil {
		return offer, o, err
	}
	offer.compatEndpoint = modelclient.CompatEndpoint(svc.BaseURL)
	amount := offer.Points
	policy := c.Policy.Data
	// 步骤2：报价固定身份、参数、凭证和配置版本。提交前在同一锁内重新核价。
	mac := hmac.New(sha256.New, []byte(common.CryptoSecret))
	fmt.Fprintf(mac, "yh-points|%d|%d|%d|%d|%d|%s|%s", uid, c.Revision, svc.ID, price.ID, in.Quantity, in.RequestID, in.Prompt)
	if in.Business == "workbench" {
		if in.WorkbenchModule != "" {
			fmt.Fprintf(mac, "|workbench:%s", in.WorkbenchModule)
		}
		refs, _ := common.Marshal(in.Images)
		fmt.Fprintf(mac, "|%x", sha256.Sum256(refs))
	}
	if canvas {
		fmt.Fprintf(mac, "|canvas|%s|%d", in.InputHash, amount)
	}
	offer.Quote = fmt.Sprintf("%x", mac.Sum(nil))
	if submit && !hmac.Equal([]byte(offer.Quote), []byte(in.Quote)) {
		return offer, o, ErrQuote
	}
	o = ConsumeOrder{Business: price.Business, UserID: uid, RequestKey: in.RequestID, Digest: digest, Service: svc.Code, Model: price.Model, Capability: price.Capability, CredentialID: svc.ID, CredentialVersion: svc.Revision, Prompt: in.Prompt, Quantity: in.Quantity, Points: amount, Day: now.In(billingZone).Format("2006-01-02"), Deadline: now.Add(30 * time.Minute).Unix()}
	o.Terms.Data = price
	// 专用工作台命令仅在独立库启用，随原订单 JSON 传给异步工作器，不新增订单列。
	if !SharedCreativeDB() && price.Business == "workbench" {
		o.Terms.Data.WorkbenchModule = in.WorkbenchModule
	}
	if err := o.checkLimits(tx, policy, svc); err != nil {
		return offer, o, err
	}
	if !submit && !canvas {
		if _, err := ledgerOn(tx).Apply(uid, uid, PointCommand{Action: "balance"}); err != nil {
			return offer, o, err
		}
		// 旧报价与实际冻结只可使用旧来源，画布礼赠和购买余额不能掩盖不足。
		var available int64
		if err := legacyPointBatches(tx, uid).Select("COALESCE(SUM(remaining),0)").Scan(&available).Error; err != nil {
			return offer, o, err
		}
		if available < amount {
			return offer, o, ErrPointBalance
		}
		return offer, o, nil
	}
	// 步骤3：原子保存订单、批次冻结、额度占用与待提交意图。
	o.PointAudit = pointAudit(strconv.Itoa(uid))
	o.Status = "pending"
	if err := tx.Create(&o).Error; err != nil {
		return offer, o, err
	}
	if err := tx.Create(&ConsumeLog{PointAudit: pointAudit(o.UpdateBy), ConsumeOrderID: o.ID, Status: o.Status}).Error; err != nil {
		return offer, o, err
	}
	cmd := PointCommand{Action: "freeze", Amount: amount, RequestKey: fmt.Sprint("bill_hold_", o.ID), preview: !submit}
	result, err := ledgerOn(tx).Apply(uid, uid, cmd)
	if err != nil {
		return offer, o, err
	}
	o.FreezeID = result.Entry.ID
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

// checkLimits 持有配置锁检查当天积分及并发数，跨日的未终结任务仍占用并发。
func (o ConsumeOrder) checkLimits(tx *gorm.DB, p BillingPolicy, svc PlatformService) error {
	if o.Points > p.MaxPoints {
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
	// 同模型所有已开放规格共享最低并发上限。
	var jobs int64
	active := tx.Model(&ModelPrice{}).Select("MAX(revision)").Where("code=mp.code AND effective<=?", time.Now().Unix())
	if err := tx.Table("model_price_snapshot AS mp").Select("COALESCE(MIN(jobs),0)").Where("model=? AND status=? AND revision=(?)", o.Model, "on", active).Where("mp.business<>? OR mp.capability IN ?", "canvas", p.canvasCapabilities()).Scan(&jobs).Error; err != nil {
		return err
	}
	if jobs < 1 {
		return ErrCapacity
	}
	const open = "status NOT IN ('settled','refunded')"
	const points = "CASE WHEN status='settled' THEN settled WHEN status='refunded' THEN 0 ELSE points END"
	var usage struct{ Daily, Personal, Running, Service, Model int64 }
	err := tx.Model(&ConsumeOrder{}).Where("day=? OR "+open, o.Day).
		Select("COALESCE(SUM(CASE WHEN day=? THEN "+points+" ELSE 0 END),0) AS daily,"+
			"COALESCE(SUM(CASE WHEN day=? AND user_id=? THEN "+points+" ELSE 0 END),0) AS personal,"+
			"COUNT(CASE WHEN "+open+" AND user_id=? THEN 1 END) AS running,"+
			"COUNT(CASE WHEN "+open+" AND service=? THEN 1 END) AS service,"+
			"COUNT(CASE WHEN "+open+" AND model=? THEN 1 END) AS model",
			o.Day, o.Day, o.UserID, o.UserID, svc.Code, o.Model).Scan(&usage).Error
	if err != nil {
		return err
	}
	if o.Points > p.DailyPoints-usage.Daily || o.Points > p.UserPoints-usage.Personal ||
		usage.Running >= p.UserJobs || usage.Service >= svc.Jobs || usage.Model >= jobs {
		return ErrCapacity
	}
	return nil
}

// finish 同一订单只允许在持锁状态下执行一次，由可信结果或审核决定结算方向。
func (o *ConsumeOrder) finish(tx *gorm.DB, success bool) error {
	if o.Status == "settled" || o.Status == "refunded" || o.FreezeID <= 0 || o.RecordID != 0 {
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
		}
		if err := o.transition(tx, "succeeded"); err != nil {
			return err
		}
		cmd = PointCommand{Action: "settle", RequestKey: fmt.Sprint("bill_settle_", o.ID), Amount: amount, DebitRecordID: o.FreezeID}
		state = "settled"
	} else {
		if err := o.transition(tx, "failed"); err != nil {
			return err
		}
		if err := o.transition(tx, "refunding"); err != nil {
			return err
		}
	}
	res, err := ledgerOn(tx).Apply(o.UserID, o.UserID, cmd)
	if err != nil {
		return err
	}
	o.RecordID = res.Entry.ID
	o.Returned = res.Entry.Delta
	if success {
		o.Settled = cmd.Amount
		if !SharedCreativeDB() {
			if err := o.registerOrderMedia(tx); err != nil {
				return err
			}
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
