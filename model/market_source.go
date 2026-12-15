package model

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// MarketSource 只供作者选择已结算结果，不加载订单提示词、输入文件或结果正文。
type MarketSource struct {
	Source   string
	SourceID int64 `json:",string"`
	Nodes    []MarketNode
}

// marketSource 从用户本人的已完成项目重建白名单拓扑，原节点名也可能带有秘密，统一重命名。
func marketSource(tx *gorm.DB, uid int, source string, id int64) (MarketSource, error) {
	out := MarketSource{Source: source, SourceID: id}
	if id <= 0 {
		return out, ErrOperation
	}
	type dependency struct {
		ConsumeOrderID, ParentOrderID int64
		Inherited                     bool
	}
	var deps []dependency
	switch source {
	case "canvas":
		var run CanvasRun
		// 已复制模板产生的运行不能直接包装成新模板申领奖励。
		if tx.Where("user_id=? AND deleted=0 AND NOT EXISTS (SELECT 1 FROM market_execution_record e WHERE e.canvas_run_id=canvas_run_record.id)", uid).First(&run, id).Error != nil || run.Count < 1 || run.Count > 12 {
			return out, ErrOperation
		}
		if err := tx.Model(&CanvasNode{}).Select("consume_order_id,parent_order_id,(prompt_prefix IS NOT NULL) AS inherited").Where("user_id=? AND canvas_run_id=? AND deleted=0", uid, id).Order("node_position").Find(&deps).Error; err != nil || len(deps) != run.Count {
			return out, ErrOperation
		}
	case "workbench", "director":
		deps = []dependency{{ConsumeOrderID: id}}
	default:
		return out, ErrOperation
	}
	// 步骤1、逐个校验实际完成状态。禁止引用经过人工核账或无可信产物的订单。
	keys := make(map[int64]string)
	for i, d := range deps {
		if d.ConsumeOrderID <= 0 || keys[d.ConsumeOrderID] != "" {
			return out, ErrOperation
		}
		var o ConsumeOrder
		err := tx.Select("id", "terms", "model", "quantity", "capability").Where("user_id=? AND business=? AND deleted=0 AND status='settled' AND issue NOT LIKE ? AND results NOT IN ?", uid, source, "reconciled%", []string{"", "null", "[]"}).First(&o, d.ConsumeOrderID).Error
		if err != nil || o.Terms.Data.Business != source || o.Model != o.Terms.Data.Model || o.Capability != o.Terms.Data.Capability {
			return out, ErrOperation
		}
		p := o.Terms.Data
		// 步骤2、单项导演与工作台订单仅匹配相同模型、能力和规格的当前画布价格。绝不沿用原调用凭证。
		if source != "canvas" {
			if !slices.Contains([]string{"image", "video"}, o.Capability) {
				return out, ErrOperation
			}
			var equivalent ModelPrice
			active := tx.Model(&ModelPrice{}).Select("MAX(revision)").Where("code=mp.code AND effective<=?", time.Now().Unix())
			if err := tx.Table("model_price_snapshot AS mp").Where("business=? AND model=? AND capability=? AND spec=? AND canvas_mode=? AND status=? AND revision=(?)", "canvas", o.Model, o.Capability, p.Spec, "", "on", active).Order("code").Limit(1).Find(&equivalent).Error; err != nil || equivalent.ID == 0 {
				return out, ErrBilling
			}
			p = equivalent
		}
		after := keys[d.ParentOrderID]
		if d.ParentOrderID != 0 && after == "" || !codePattern.MatchString(p.Code) || !communityText(p.Code, 60) || !communityText(o.Model, 128) || !marketText(p.Spec, 128) || !p.validCanvasPricing() {
			return out, ErrOperation
		}
		key := "n" + strconv.Itoa(i+1)
		keys[o.ID] = key
		out.Nodes = append(out.Nodes, MarketNode{Key: key, After: after, Code: p.Code, Model: o.Model, Capability: o.Capability, Spec: p.Spec, CanvasMode: p.CanvasMode, Unit: p.Unit, Quantity: o.Quantity, UseParentText: d.Inherited})
	}
	return out, nil
}

// validMarketCover 只允许本人已经通过人工审核且仍可见的作品，零表示不显示示例。
func validMarketCover(tx *gorm.DB, uid int, id int64) bool {
	if id == 0 {
		return true
	}
	w, err := communityWork(tx, uid, id)
	return err == nil && w.UserID == uid && w.Reviewed
}

var marketUnsafeText = regexp.MustCompile("(?i)([\\\\/]|token[ =:]|cookie[ =:]|password[ =:]|authorization[ =:]|https?:|[a-z0-9_-]{36,}|\x60)")

// marketText 在社区纯文本限制之外拒绝路径、凭证样式与脚本围栏。
func marketText(s string, max int) bool {
	return communityText(s, max) && !marketUnsafeText.MatchString(s)
}

// sanitizeMarketSpec 用户可调整公开文案和默认参数，不可篡改原工作流的节点或依赖。
func sanitizeMarketSpec(tx *gorm.DB, uid int, s MarketSpec, source MarketSource) (MarketSpec, error) {
	s.Title = strings.TrimSpace(s.Title)
	if s.Title == "" || !marketText(s.Title, 120) || !marketText(s.Description, 1200) || !validMarketCover(tx, uid, s.CoverID) || !slices.Contains([]string{"workflow", "image", "video", "commerce", "tryon", "hero", "design"}, s.Category) {
		return s, ErrOperation
	}
	if len(s.Nodes) != len(source.Nodes) || len(s.Nodes) == 0 || len(s.Nodes) > 12 {
		return s, ErrOperation
	}
	visual := s.Category == "workflow"
	for i, n := range s.Nodes {
		trusted := source.Nodes[i]
		trusted.Hint = n.Hint
		trusted.Prompt = n.Prompt
		trusted.Quantity = n.Quantity
		if n != trusted || !marketText(n.Prompt, 1500) || !marketText(n.Hint, 300) || n.Capability == "asr" && n.Prompt != "" {
			return s, ErrOperation
		}
		if n.Capability == "image" && s.Category != "video" || n.Capability == "video" && s.Category == "video" {
			visual = true
		}
	}
	data, err := common.Marshal(s)
	if err != nil || len(data) > 44000 || !visual {
		return s, ErrOperation
	}
	if _, err := marketEstimate(tx, uid, s.Nodes); err != nil {
		return s, err
	}
	return s, nil
}

// marketEstimate 以当前用户、模型价目和会员权益计算参考值，正式报价仍由画布事务按整个工作流重新校验。
func marketEstimate(tx *gorm.DB, uid int, nodes []MarketNode) (int64, error) {
	var cfg BillingConfig
	if len(nodes) < 1 || len(nodes) > 12 || tx.First(&cfg).Error != nil {
		return 0, ErrBilling
	}
	now := time.Now()
	member, err := memberAt(tx, uid, now.Unix())
	if err != nil {
		return 0, err
	}
	var total int64
	seen := map[string]string{}
	trials := map[string]int64{}
	for i, n := range nodes {
		if n.Key != fmt.Sprintf("n%d", i+1) || n.After != "" && seen[n.After] == "" || n.UseParentText && (!slices.Contains([]string{"text", "asr"}, seen[n.After]) || n.Capability == "asr") {
			return 0, ErrOperation
		}
		seen[n.Key] = n.Capability
		var p ModelPrice
		var service PlatformService
		if tx.Where("code=? AND effective<=?", n.Code, now.Unix()).Order("revision DESC").First(&p).Error != nil || p.Business != "canvas" || p.Code != n.Code || p.Model != n.Model || p.Capability != n.Capability || p.CanvasMode != n.CanvasMode || p.Unit != n.Unit || p.Spec != n.Spec {
			return 0, ErrBilling
		}
		if tx.Where("code=?", p.Service).Order("revision DESC").First(&service).Error != nil || !availablePrice(cfg.Policy.Data, uid, p, service) {
			return 0, ErrBilling
		}
		// 详情试算不创建订单，同一模型的后续节点需扣除本组已用免费名额。
		if p.AllowFree {
			p.FreeDaily = max(0, p.FreeDaily-trials[p.Model])
			p.AllowFree = p.FreeDaily > 0
		}
		offer, _, err := p.memberQuote(tx, uid, now, member, service.Name, n.Quantity)
		if err != nil || offer.Points < 0 || offer.Points > 9007199254740991-total {
			return 0, ErrBilling
		}
		if offer.Free {
			trials[p.Model]++
		}
		total += offer.Points
	}
	return total, nil
}
