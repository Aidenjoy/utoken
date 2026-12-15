package model

import (
	"context"
	"time"
)

type CanvasCatalog struct {
	UserID  int
	Offers  []BillingOffer
	Balance int64 `json:",string"`
	Frozen  int64 `json:",string"`
	Level   string
	EndsAt  int64
}

// ReadCanvasCatalog 只返回本地用户权益和可选规格，禁止下发采购信息。
func ReadCanvasCatalog(ctx context.Context, uid int) (CanvasCatalog, error) {
	out := CanvasCatalog{UserID: uid, Offers: []BillingOffer{}}
	wallet, err := UserWallet(ctx, uid)
	if err != nil {
		return out, err
	}
	out.Balance, out.Frozen = wallet.Balance, wallet.Frozen
	m, err := memberAt(DB.WithContext(ctx), uid, time.Now().Unix())
	if err != nil {
		return out, err
	}
	out.Level, out.EndsAt = m.Level, m.End
	offers, err := BillingOffers(ctx, uid)
	for _, offer := range offers {
		if offer.Business == "canvas" {
			out.Offers = append(out.Offers, offer)
		}
	}
	return out, err
}

type CanvasNodeView struct {
	UseParentText                                                          bool
	ID                                                                     int64 `json:",string"`
	Key, After, Code, Model, Spec, Prompt, Capability, CanvasMode, Status  string
	Quantity, Points, Frozen, Settled, Returned, InputTokens, OutputTokens int64
	Results                                                                []string
}

type CanvasRunView struct {
	ID                               int64 `json:",string"`
	RequestID                        string
	CreatedAt                        time.Time
	Nodes                            []CanvasNodeView
	Total, Frozen, Settled, Returned int64
}

// CanvasHistory 按本人运行号查找，批量装载节点和订单，不加载素材和语音正文。
func CanvasHistory(ctx context.Context, uid int, id, before int64, request string) ([]CanvasRunView, error) {
	db := DB.WithContext(ctx)
	q := db.Where("user_id=? AND deleted=0", uid)
	if id != 0 {
		q = q.Where("id=?", id)
	}
	if before != 0 {
		q = q.Where("id<?", before)
	}
	if request != "" {
		q = q.Where("request_key=?", request)
	}
	var runs []CanvasRun
	views := []CanvasRunView{}
	if err := q.Order("id DESC").Limit(10).Find(&runs).Error; err != nil {
		return nil, err
	}
	if len(runs) == 0 {
		if id != 0 || request != "" {
			return nil, ErrOperation
		}
		return views, nil
	}
	index := map[int64]int{}
	var ids []int64
	for i, r := range runs {
		ids = append(ids, r.ID)
		index[r.ID] = i
		views = append(views, CanvasRunView{ID: r.ID, RequestID: r.RequestKey, CreatedAt: r.CreateTime})
	}
	var nodes []CanvasNode
	if err := db.Omit("Payload", "Audio").Where("canvas_run_id IN ? AND user_id=? AND deleted=0", ids, uid).Order("node_position").Find(&nodes).Error; err != nil {
		return nil, err
	}
	keys := map[int64]string{}
	var orders []int64
	for _, n := range nodes {
		orders = append(orders, n.ConsumeOrderID)
		keys[n.ConsumeOrderID] = n.NodeKey
	}
	var items []ConsumeOrder
	if err := db.Where("id IN ? AND user_id=? AND deleted=0", orders, uid).Find(&items).Error; err != nil {
		return nil, err
	}
	byID := map[int64]ConsumeOrder{}
	for _, o := range items {
		byID[o.ID] = o
	}
	for _, n := range nodes {
		o := byID[n.ConsumeOrderID]
		p := o.Terms.Data
		if o.ID == 0 || p.Business != "canvas" {
			return nil, ErrOperation
		}
		v := CanvasNodeView{ID: o.ID, Key: n.NodeKey, After: keys[n.ParentOrderID], Code: p.Code, Model: o.Model, Spec: p.Spec, Capability: o.Capability, CanvasMode: p.CanvasMode, Prompt: o.Prompt, Quantity: o.Quantity, Status: o.Status, Points: o.Points, Settled: o.Settled, Returned: o.Returned, InputTokens: o.InputTokens, OutputTokens: o.OutputTokens}
		if n.PromptPrefix != nil {
			v.UseParentText = true
			v.Prompt = *n.PromptPrefix
		}
		if o.Status == "settled" {
			v.Results = o.Results.Data
		} else if o.Status != "refunded" {
			v.Frozen = o.Points
		}
		r := &views[index[n.CanvasRunID]]
		r.Total += v.Points
		r.Frozen += v.Frozen
		r.Settled += v.Settled
		r.Returned += v.Returned
		r.Nodes = append(r.Nodes, v)
	}
	return views, nil
}

// CanvasAudio 只交付本人已完成结算的语音。
func CanvasAudio(ctx context.Context, uid int, id int64) ([]byte, error) {
	var node CanvasNode
	db := DB.WithContext(ctx)
	paid := db.Model(&ConsumeOrder{}).Select("id").Where("id=? AND user_id=? AND status=? AND capability=?", id, uid, "settled", "audio")
	if err := db.Select("audio").Where("user_id=? AND consume_order_id IN (?) AND deleted=0", uid, paid).First(&node).Error; err != nil || len(node.Audio) == 0 {
		return nil, ErrOperation
	}
	return node.Audio, nil
}

// CancelCanvas 只允许撤销本人的画布节点，具体派发状态由订单事务重新判断。
func CancelCanvas(ctx context.Context, uid int, d OrderDecision) error {
	var node CanvasNode
	if d.ID <= 0 || DB.WithContext(ctx).Select("id").Where("consume_order_id=? AND user_id=?", d.ID, uid).First(&node).Error != nil {
		return ErrOperation
	}
	return DecideOrder(ctx, &User{Id: uid}, "cancel", d)
}
