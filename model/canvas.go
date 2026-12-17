package model

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// CanvasRun 以本地用户与客户端请求号作为整次工作流的幂等范围。
type CanvasRun struct {
	PointAudit
	UserID     int    `gorm:"uniqueIndex:uk_canvas_run_record_user_id_request_key"`
	RequestKey string `gorm:"size:60;uniqueIndex:uk_canvas_run_record_user_id_request_key"`
	Digest     string `gorm:"size:64" json:"-"`
	Count      int    `gorm:"column:node_count"`
}

func (CanvasRun) TableName() string { return "canvas_run_record" }

// CanvasNode 只存拓扑与素材，订单和账本仍是状态、冻结与实扣的唯一来源。
type CanvasNode struct {
	PointAudit
	CanvasRunID    int64   `gorm:"uniqueIndex:uk_canvas_node_record_canvas_run_id_node_key"`
	NodeKey        string  `gorm:"size:60;uniqueIndex:uk_canvas_node_record_canvas_run_id_node_key"`
	UserID         int     `gorm:"index:idx_canvas_node_record_user_id"`
	ConsumeOrderID int64   `gorm:"uniqueIndex:uk_canvas_node_record_consume_order_id"`
	ParentOrderID  int64   `gorm:"index:idx_canvas_node_record_parent_order_id"`
	PromptPrefix   *string `gorm:"type:text" json:"-"`
	Position       int     `gorm:"column:node_position"`
	Payload, Audio []byte  `json:"-"`
}

func (CanvasNode) TableName() string { return "canvas_node_record" }

// InitCanvas 运行库只检查画布任务表，禁止自动建表和回填。
func InitCanvas() error { return preparePointTables(&CanvasRun{}, &CanvasNode{}) }

type CanvasMedia struct{ Image, Mask, Audio string }

type CanvasTask struct {
	UseParentText bool
	CanvasMedia
	Key, After, Code, CanvasMode, Prompt, Quote string
	Quantity                                    int64
}

type CanvasRequest struct {
	RequestID, Mode string
	Nodes           []CanvasTask
}

type CanvasQuote struct {
	ID     int64 `json:",string"`
	Offers []BillingOffer
	Total  int64
}

// validateMedia 只允许本地二进制素材，不接收任意资源 URL、插件参数和供应商凭证。
func (n CanvasTask) validateMedia() error {
	if n.Audio != "" {
		raw, ok := strings.CutPrefix(n.Audio, "data:audio/wav;base64,")
		if !ok || len(raw) > 11<<20 || n.Prompt != "" {
			return ErrBilling
		}
		b, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(b) < 44 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
			return ErrBilling
		}
	}
	masked := n.CanvasMode == "edit" || n.CanvasMode == "expand"
	if (n.Image != "") != (n.CanvasMode != "") || (n.Mask != "") != masked || masked && !strings.HasPrefix(n.Mask, "data:image/png;base64,") {
		return ErrBilling
	}
	refs := []string{}
	for _, raw := range []string{n.Image, n.Mask} {
		if raw == "" {
			continue
		}
		if !strings.HasPrefix(raw, "data:image/") {
			return ErrBilling
		}
		refs = append(refs, raw)
	}
	return (ConsumeRequest{Business: "workbench", Quantity: 1, Images: refs}).validateImages()
}

// ReserveCanvas 在同一配置锁下逐单冻结。试算也实际占位以检查整组累计额度，最后回滚。
func ReserveCanvas(ctx context.Context, uid int, in CanvasRequest, submit bool) (CanvasQuote, error) {
	return reserveCanvas(ctx, uid, in, submit, nil, "")
}

// ReserveProtocolCanvas 在画布原事务内绑定用户、令牌和请求号，避免个人模式与积分模式并发受理同一请求。
func ReserveProtocolCanvas(ctx context.Context, in CanvasRequest, r *CompatRequest, spec string, submit bool) (CanvasQuote, error) {
	if r == nil || len(in.Nodes) != 1 || r.TokenID <= 0 || len(r.RequestHash) != 64 {
		return CanvasQuote{}, ErrOperation
	}
	return reserveCanvas(ctx, r.UserID, in, submit, r, spec)
}

func reserveCanvas(ctx context.Context, uid int, in CanvasRequest, submit bool, protocol *CompatRequest, spec string) (CanvasQuote, error) {
	var out CanvasQuote
	if uid < 1 || in.Mode != "points" || !codePattern.MatchString(in.RequestID) || len(in.Nodes) < 1 || len(in.Nodes) > 12 {
		return out, ErrOperation
	}
	in.Nodes = append([]CanvasTask(nil), in.Nodes...)
	seen := map[string]bool{}
	exact := map[string]bool{}
	signatures := make([]string, len(in.Nodes))
	for i, n := range in.Nodes {
		if !codePattern.MatchString(n.Key) || seen[strings.ToLower(n.Key)] || n.After != "" && !exact[n.After] || submit && len(n.Quote) != 64 || !submit && n.Quote != "" {
			return out, ErrOperation
		}
		if err := n.validateMedia(); err != nil {
			return out, err
		}
		seen[strings.ToLower(n.Key)] = true
		exact[n.Key] = true
		signatures[i] = n.Quote
		in.Nodes[i].Quote = ""
	}
	raw, err := common.Marshal(in)
	if err != nil {
		return out, err
	}
	hash := fmt.Sprintf("%x", sha256.Sum256(raw))
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(hash+strings.Join(signatures, ""))))
	preview := errors.New("rollback canvas preview")
	err = billingTx(ctx, func(tx *gorm.DB, c *BillingConfig) error {
		var run CanvasRun
		if err := tx.Where("user_id=? AND request_key=?", uid, in.RequestID).Limit(1).Find(&run).Error; err != nil {
			return err
		}
		if run.ID != 0 {
			if !submit || run.Digest != digest || run.RequestKey != in.RequestID {
				return ErrPointConflict
			}
			if protocol != nil {
				var prior CompatRequest
				if err := tx.Where("request_hash=? AND user_id=? AND token_id=?", protocol.RequestHash, uid, protocol.TokenID).First(&prior).Error; err != nil || prior.State != "points" || prior.Digest != protocol.Digest {
					return ErrPointConflict
				}
				*protocol = prior
			}
			out.ID = run.ID
			return nil
		}
		actor := strconv.Itoa(uid)
		run = CanvasRun{PointAudit: pointAudit(actor), UserID: uid, Count: len(in.Nodes), Digest: digest, RequestKey: in.RequestID}
		if submit {
			if err := tx.Create(&run).Error; err != nil {
				return err
			}
			out.ID = run.ID
		}
		orders := map[string]int64{}
		canProvideText := map[string]bool{}
		for i, n := range in.Nodes {
			nodeHash := sha256.Sum256([]byte(in.RequestID + "|" + n.Key))
			key := fmt.Sprintf("cv_%x", nodeHash[:28])
			req := ConsumeRequest{RequestID: key, Code: n.Code, Mode: "points", Business: "canvas", CanvasMode: n.CanvasMode, InputHash: hash, Prompt: n.Prompt, Quantity: n.Quantity, Quote: signatures[i]}
			offer, o, err := reserveCanvasOn(tx, c, uid, req, submit)
			if err != nil {
				return err
			}
			if protocol != nil {
				if offer.Model != protocol.Model || offer.Capability != protocol.Kind || spec != "" && offer.Spec != spec || !offer.compatEndpoint {
					return ErrBilling
				}
				if submit {
					protocol.PointAudit = pointAudit(actor)
					protocol.State = "points"
					if err := tx.Create(protocol).Error; err != nil {
						return ErrPointConflict
					}
				}
			}
			if (offer.Capability == "asr") != (n.Audio != "") || offer.Points < 0 || offer.Points > 9007199254740991-out.Total {
				return ErrBilling
			}
			if n.UseParentText && (!canProvideText[n.After] || offer.Capability == "asr") {
				return ErrOperation
			}
			canProvideText[n.Key] = offer.Capability == "text" || offer.Capability == "asr"
			out.Total += offer.Points
			out.Offers = append(out.Offers, offer)
			if !submit {
				continue
			}
			payload, err := common.Marshal(n.CanvasMedia)
			if err != nil {
				return err
			}
			node := CanvasNode{PointAudit: pointAudit(actor), CanvasRunID: run.ID, UserID: uid, ConsumeOrderID: o.ID, NodeKey: n.Key, Position: i, Payload: payload}
			if n.After != "" {
				node.ParentOrderID = orders[n.After]
				if n.UseParentText {
					node.PromptPrefix = &n.Prompt
				}
				if node.ParentOrderID == 0 {
					return ErrOperation
				}
				// 依赖未完成前只允许排队超时释放，不可提交到上游。
				if err := tx.Model(&o).Update("next_check", o.Deadline).Error; err != nil {
					return err
				}
			}
			if err := tx.Create(&node).Error; err != nil {
				return err
			}
			orders[n.Key] = o.ID
		}
		if !submit {
			return preview
		}

		return nil
	})
	if err == preview {
		err = nil
	}
	return out, err
}

// finishCanvasNode 和父订单终态原子推进，失败只撤销尚未派发的后代，兄弟节点独立结算。
func finishCanvasNode(tx *gorm.DB, id int64, success bool) error {
	if err := tx.Model(&CanvasNode{}).Where("consume_order_id=?", id).Updates(map[string]any{"payload": nil, "update_by": "system"}).Error; err != nil {
		return err
	}
	var children []CanvasNode
	if err := tx.Select("consume_order_id", "prompt_prefix").Where("parent_order_id=?", id).Find(&children).Error; err != nil || len(children) == 0 {
		return err
	}
	var parent ConsumeOrder
	if success {
		if err := tx.Select("results", "capability", "user_id").First(&parent, id).Error; err != nil {
			return err
		}
		success = len(parent.Results.Data) > 0
	}
	ids := make([]int64, 0, len(children))
	prefixes := make(map[int64]*string)
	for _, node := range children {
		ids = append(ids, node.ConsumeOrderID)
		prefixes[node.ConsumeOrderID] = node.PromptPrefix
	}
	var jobs []ConsumeOrder
	if err := tx.Where("id IN ? AND status=?", ids, "queued").Find(&jobs).Error; err != nil {
		return err
	}
	now := time.Now().Unix()
	for i := range jobs {
		child := &jobs[i]
		ready := success && now < child.Deadline && child.UserID == parent.UserID
		updates := map[string]any{"next_check": now, "update_by": "system"}
		// 仅按用户明确选择，把同一次运行的已结算文本拼到后续提示词。超限在派发前释放。
		if prefix := prefixes[child.ID]; ready && prefix != nil {
			prompt := *prefix + "\n" + parent.Results.Data[0]
			ready = (parent.Capability == "text" || parent.Capability == "asr") && len(prompt) <= 30000
			updates["prompt"] = prompt
		}
		if ready {
			if err := tx.Model(child).Updates(updates).Error; err != nil {
				return err
			}
			continue
		}
		child.UpdateBy = "system"
		child.Issue = "dependency unavailable before dispatch"
		if err := child.finish(tx, false); err != nil {
			return err
		}
	}
	return nil
}

// persistCanvasAudio 仅在消费事务中保存受保护的音频，订单正文不嵌入二进制。
func persistCanvasAudio(tx *gorm.DB, o ConsumeOrder, outputs []string) ([]string, error) {
	if len(outputs) != 1 {
		return nil, ErrOperation
	}
	b, err := base64.StdEncoding.DecodeString(outputs[0])
	if err != nil || len(b) == 0 || len(b) > 8<<20 {
		return nil, ErrOperation
	}
	r := tx.Model(&CanvasNode{}).Where("consume_order_id=? AND user_id=?", o.ID, o.UserID).Update("audio", b)
	if r.Error != nil || r.RowsAffected != 1 {
		return nil, ErrOperation
	}
	return []string{fmt.Sprintf("/api/canvas/audio/%d", o.ID)}, nil
}
