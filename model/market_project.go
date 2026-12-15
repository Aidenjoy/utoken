package model

import (
	"context"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ChangeMarketProject 副本按用户和请求号幂等创建。改写只作用于自己的输入，不接受新拓扑或模型。
func ChangeMarketProject(ctx context.Context, uid int, action string, in MarketChange) (MarketWorkspace, error) {
	var out MarketWorkspace
	err := operationTx(ctx, func(tx *gorm.DB, _ *OperationConfig) error {
		if in.ID <= 0 || in.Revision <= 0 {
			return ErrOperation
		}
		who := strconv.Itoa(uid)
		var p marketProject
		switch action {
		case "copy":
			if _, err := marketAccess(tx, uid); err != nil || !in.Confirm || !codePattern.MatchString(in.RequestID) {
				return ErrOperation
			}
			var m marketTemplate
			if err := tx.First(&m, in.ID).Error; err != nil || !marketReadable(tx, uid, m) {
				return ErrOperation
			}
			if m.Revision != in.Revision {
				return ErrRevision
			}
			if err := tx.Where("user_id=? AND request_key=?", uid, in.RequestID).Limit(1).Find(&p).Error; err != nil {
				return err
			}
			if p.ID != 0 {
				if p.Deleted != 0 || p.MarketTemplateID != in.ID || p.RequestKey != in.RequestID || p.Version != m.Version {
					return ErrPointConflict
				}
				out = p.view()
				return nil
			}
			if _, err := marketEstimate(tx, uid, m.Spec.Data.Nodes); err != nil {
				return err
			}
			if m.MemberOnly && m.UserID != uid {
				member, err := memberAt(lockForUpdate(tx), uid, time.Now().Unix())
				if err != nil || member.ID == 0 {
					return ErrOperation
				}
				if err := member.markUsed(tx); err != nil {
					return err
				}
			}
			p = marketProject{PointAudit: pointAudit(who), UserID: uid, RequestKey: in.RequestID, MarketTemplateID: m.ID, Version: m.Version, Revision: 1, Spec: m.Spec}
			// 副本无需保留可能被撤回的社区素材地址。
			p.Spec.Data.CoverID = 0
			if err := tx.Create(&p).Error; err != nil {
				return err
			}
		case "update":
			projects, err := reusableProjects(tx, uid)
			if err != nil || lockForUpdate(projects).First(&p, in.ID).Error != nil {
				return ErrOperation
			}
			if p.Revision != in.Revision {
				return ErrRevision
			}
			if len(in.Nodes) != len(p.Spec.Data.Nodes) {
				return ErrOperation
			}
			for i, n := range in.Nodes {
				old := p.Spec.Data.Nodes[i]
				old.Prompt = n.Prompt
				old.Quantity = n.Quantity
				if old != n || !marketText(n.Prompt, 1500) || n.Capability == "asr" && n.Prompt != "" {
					return ErrOperation
				}
			}
			p.Spec.Data.Nodes = in.Nodes
			data, err := common.Marshal(p.Spec.Data)
			if err != nil || len(data) > 44000 {
				return ErrOperation
			}
			if _, err := marketEstimate(tx, uid, in.Nodes); err != nil {
				return err
			}
			p.Revision++
			p.UpdateBy = who
			if err := tx.Save(&p).Error; err != nil {
				return err
			}
		default:
			return ErrOperation
		}
		out = p.view()
		return nil
	})
	return out, err
}

// MarketInput 除正式报价和必要输入文件，不信任客户端重传的模型及节点定义。
type MarketInput struct {
	CanvasMedia
	Quote string
}

// MarketExecutionRequest 不含作者、工作流、价格和凭证。
type MarketExecutionRequest struct {
	ID        int64 `json:",string"`
	Revision  int64
	RequestID string
	Inputs    []MarketInput
}

// checkRun 在画布冻结事务中重检副本版本、发布状态及实时模型配置。
func (p marketProject) checkRun(tx *gorm.DB, uid int) error {
	projects, err := reusableProjects(tx, uid)
	if err != nil {
		return err
	}
	var current marketProject
	if err := lockForUpdate(projects).First(&current, p.ID).Error; err != nil || current.Revision != p.Revision || current.MarketTemplateID != p.MarketTemplateID || current.Version != p.Version {
		return ErrRevision
	}
	_, err = marketEstimate(tx, uid, p.Spec.Data.Nodes)
	return err
}

// RunMarketProject 用私有副本重建画布请求。报价与提交共用现有计费校验、事务及异步执行。
func RunMarketProject(ctx context.Context, uid int, in MarketExecutionRequest, submit bool) (CanvasQuote, error) {
	projects, err := reusableProjects(DB.WithContext(ctx), uid)
	var p marketProject
	if err != nil || in.ID <= 0 || in.Revision <= 0 || projects.Where("revision=?", in.Revision).First(&p, in.ID).Error != nil || len(in.Inputs) != len(p.Spec.Data.Nodes) {
		return CanvasQuote{}, ErrOperation
	}
	req := CanvasRequest{Mode: "points", RequestID: in.RequestID}
	for i, n := range p.Spec.Data.Nodes {
		input := in.Inputs[i]
		req.Nodes = append(req.Nodes, CanvasTask{Key: n.Key, After: n.After, Code: n.Code, Quantity: n.Quantity, CanvasMode: n.CanvasMode, Prompt: n.Prompt, UseParentText: n.UseParentText, CanvasMedia: input.CanvasMedia, Quote: input.Quote})
	}
	return reserveCanvas(ctx, uid, 0, req, submit, &p)
}
