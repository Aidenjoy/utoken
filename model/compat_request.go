package model

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// CompatRequest 记录模型协议的幂等映射及可重放结果，不持有余额、API Key、原始提示词和请求文件。
type CompatRequest struct {
	PointAudit
	UserID                       int    `gorm:"index:idx_compat_request_record_user_id;not null"`
	TokenID                      int    `gorm:"not null"`
	RequestHash                  string `gorm:"size:64;uniqueIndex:uk_compat_request_record_request_hash;not null"`
	Digest                       string `gorm:"size:64;not null"`
	ServiceID, CredentialVersion int
	Spec                         string `gorm:"size:64"`
	Model                        string `gorm:"size:255"`
	Kind                         string `gorm:"size:16"`
	Path                         string `gorm:"size:240"`
	State                        string `gorm:"size:24;not null"`
	TaskID                       string `gorm:"size:180"`
	StatusCode                   int
	ContentType                  string `gorm:"size:96"`
	Result                       []byte `json:"-"`
	// 非空仅代表受管渠道的新积分任务。旧请求及原独立积分订单不参加二次计费。
	CanvasTerms  *ConfigJSON[canvasTerms] `gorm:"type:text" json:"-"`
	ChannelPaid  string                   `gorm:"-" json:"-"`
	MeterModel   string                   `gorm:"-" json:"-"`
	Async        bool                     `gorm:"-" json:"-"`
	PromptTokens int64                    `gorm:"-" json:"-"`
	MeterProject string                   `gorm:"-" json:"-"`
	Meter        *CanvasUsage             `gorm:"-" json:"-"`
}

func (CompatRequest) TableName() string { return "compat_request_record" }

var ErrCanvasConcurrency = errors.New("画布任务达到并发上限")

func (r CompatRequest) PublicID() string { return "yh_" + strconv.FormatInt(r.ID, 10) }

func (r CompatRequest) Config() (modelclient.Config, error) {
	cfg, err := ResolveCreativeModelSnapshot(r.UserID, r.ServiceID, r.CredentialVersion, r.Model)
	if err != nil || !modelclient.CompatEndpoint(cfg.BaseURL) {
		return modelclient.Config{}, ErrOperation
	}
	return cfg, nil
}

// CompatRequestHash 为新请求和历史重试沿用同一套账号、令牌与幂等键边界。
func CompatRequestHash(uid, token int, key string) string {
	return CompatDigest(strconv.Itoa(uid) + "/" + strconv.Itoa(token) + "/" + key)
}

// BeginCompatRequest 在同一事务登记请求并预扣受管渠道积分。重复提交只返回原任务。
func BeginCompatRequest(ctx context.Context, r CompatRequest) (CompatRequest, bool, error) {
	db := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard})
	r.PointAudit = pointAudit(strconv.Itoa(r.UserID))
	r.State = "running"
	err := db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Create(&r).Error; e != nil {
			return e
		}
		// 受管新任务缺少计量时回滚受理，避免新增入口漏传用量后免费派发。
		if r.ServiceID == ChannelServiceID && r.Meter == nil {
			common.SysError("受管模型缺少积分计量，拒绝派发 task=" + r.PublicID())
			return ErrCanvasPending
		}
		if r.Meter != nil {
			// 步骤1：只对新计费请求按用户串行准入。已登记的重试直接复用原任务，不再占名额。
			var owner User
			if e := lockForUpdate(tx).Select("id").First(&owner, r.UserID).Error; e != nil {
				return e
			}
			now := tx.NowFunc()
			member, _, e := canvasMembership(tx, r.UserID, now.Unix())
			if e != nil {
				return e
			}
			var active int64
			// 步骤2：当前行尚未冻结。超出原协议受理时限的 running 已是待核对态。
			e = tx.Model(&CompatRequest{}).Where("user_id=? AND deleted=0 AND canvas_terms IS NOT NULL", r.UserID).
				Where("state = ? OR (state = ? AND create_time >= ?)", "accepted", "running", now.Add(-modelclient.Timeout()-time.Minute)).
				Count(&active).Error
			if e != nil {
				return e
			}
			// 明确配置为零即禁止生成。限制型号时同时校验本地别名与真实上游，避免切换积分来源绕过权益。
			if !member.allowsModel(r.Model, r.MeterModel) {
				return ErrCanvasModelAccess
			}
			if active >= member.Concurrency {
				return ErrCanvasConcurrency
			}
			return r.freezeCanvasCharge(tx, *r.Meter)
		}
		return nil
	})
	if err != nil {
		var prior CompatRequest
		if e := db.Where("request_hash=? AND user_id=? AND token_id=?", r.RequestHash, r.UserID, r.TokenID).First(&prior).Error; e != nil {
			return prior, false, err
		}
		if prior.Digest != r.Digest {
			return prior, false, ErrPointConflict
		}
		return prior, false, nil
	}
	if r.CanvasTerms != nil {
		common.SysLog(fmt.Sprintf("画布积分预扣成功 task=%s kind=%s points=%d", r.PublicID(), r.Kind, r.CanvasTerms.Data.Estimate.Points))
	}
	return r, true, nil
}

// Finish 同步保存受理结果和明确的扣退凭证。accepted 等待视频终态，unknown 留待核对。
func (r *CompatRequest) Finish(state string, status int, contentType, taskID string, body []byte, actual ...*CanvasUsage) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&CompatRequest{}).
			Where("id=? AND user_id=? AND state=?", r.ID, r.UserID, "running").
			Updates(map[string]any{"state": state, "status_code": status, "content_type": contentType, "task_id": taskID, "result": body})
		if result.Error != nil || result.RowsAffected != 1 {
			return errors.New("任务状态保存失败")
		}
		if state == "success" || state == "streamed" || state == "failed" {
			return r.finishCanvasCharge(tx, state != "failed", actual...)
		}
		return nil
	})
	// 结算事务必须完全回滚后才能标记待核对，绝不提交半笔扣费。请求不再占并发或重新派发。
	if r.CanvasTerms != nil && (state == "success" || state == "streamed") &&
		(errors.Is(err, ErrCanvasPending) || errors.Is(err, ErrPointConflict) || errors.Is(err, ErrCanvasPrice) || errors.Is(err, ErrPointInput)) {
		common.SysError("画布任务计量待核对 " + r.PublicID())
		return r.Finish("review", 503, "", "", nil)
	}
	if err != nil {
		return err
	}
	r.State, r.StatusCode, r.ContentType, r.TaskID, r.Result = state, status, contentType, taskID, body
	return nil
}

func ReadCompatRequest(ctx context.Context, uid, tokenID int, id int64) (CompatRequest, error) {
	var row CompatRequest
	q := DB.WithContext(ctx).Where("id=? AND user_id=? AND deleted=0", id, uid)
	if tokenID != 0 {
		q = q.Where("token_id=?", tokenID)
	}
	res := q.Limit(1).Find(&row)
	if res.Error != nil || res.RowsAffected != 1 || uid <= 0 {
		return row, ErrOperation
	}
	return row, nil
}

func LookupCompatRequest(ctx context.Context, uid, tokenID int, hash string) (CompatRequest, bool, error) {
	var r CompatRequest
	q := DB.WithContext(ctx).Where("request_hash=? AND user_id=? AND token_id=?", hash, uid, tokenID).Limit(1).Find(&r)
	return r, q.RowsAffected == 1, q.Error
}

// CompleteVideo 并行查询只接受最先保存的终态，与锁价结算同事务，禁止重复退回。
func (r CompatRequest) CompleteVideo(ctx context.Context, body []byte, actual ...*CanvasUsage) ([]byte, error) {
	eligible := []string{"accepted"}
	changes := map[string]any{"state": "terminal", "result": body, "status_code": 200}
	var reviewErr error
	success := false
	if r.CanvasTerms != nil {
		// 仅接受受管渠道已校验并改写为本地任务号的终态。
		var out struct{ ID, Status string }
		if common.Unmarshal(body, &out) != nil || out.ID != r.PublicID() {
			return nil, ErrOperation
		}
		switch out.Status {
		case "succeeded", "completed":
			success = true
			if len(r.CanvasTerms.Data.Prices) > 0 {
				eligible = append(eligible, "review")
				if len(actual) != 1 || actual[0] == nil {
					reviewErr = ErrCanvasPending
				} else if _, e := r.CanvasTerms.Data.actualCharge(*actual[0]); e != nil {
					reviewErr = ErrPointConflict
				}
				if reviewErr != nil {
					changes = map[string]any{"state": "review", "result": nil, "status_code": 503}
				}
			} else if r.CanvasTerms.Data.Price.Unit == "million_tokens" {
				// 生成已结束，缺可信用量时保留冻结、不占并发。只接受同一任务补齐成功计量，拒绝乱序失败退款。
				eligible = append(eligible, "review")
				upper := r.CanvasTerms.Data.Estimate.Usage
				if len(actual) != 1 || actual[0] == nil {
					reviewErr = ErrCanvasPending
				} else if u := *actual[0]; u.Input != 0 || u.Output != 0 || u.CacheRead != 0 || u.CacheWrite != 0 ||
					u.VideoWithInput < 0 || u.VideoWithoutInput < 0 || u == (CanvasUsage{}) ||
					u.VideoWithInput > upper.VideoWithInput || u.VideoWithoutInput > upper.VideoWithoutInput {
					reviewErr = ErrPointConflict
				}
				if reviewErr != nil {
					changes = map[string]any{"state": "review", "result": nil, "status_code": 503}
				}
			}
		case "failed", "canceled", "cancelled", "expired":
		default:
			return nil, ErrOperation
		}
	}
	won := false
	err := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&CompatRequest{}).
			Where("id=? AND user_id=? AND state IN ? AND task_id=?", r.ID, r.UserID, eligible, r.TaskID).
			Updates(changes)
		won = res.RowsAffected == 1
		if res.Error != nil || !won || r.CanvasTerms == nil || reviewErr != nil {
			return res.Error
		}
		return r.finishCanvasCharge(tx, success, actual...)
	})
	if err != nil {
		return nil, err
	}
	if won && reviewErr != nil {
		return nil, reviewErr
	}
	if won {
		return body, nil
	}
	prior, err := ReadCompatRequest(ctx, r.UserID, r.TokenID, r.ID)
	if err == nil && prior.State == "review" {
		if reviewErr != nil {
			return nil, reviewErr
		}
		return nil, ErrCanvasPending
	}
	if err != nil || prior.State != "terminal" {
		return nil, ErrOperation
	}
	return prior.Result, nil
}

// ResolveLegacyCanvasResponse 按本人令牌和旧画布请求摘要查重，返回可复用的任务或新一轮受理用的请求哈希。
func ResolveLegacyCanvasResponse(ctx context.Context, uid, tokenID int, digest string) (CompatRequest, string, error) {
	// 步骤1：只查同一受管入口的最近一轮。受理未知或计量待核对时，不因超时再次派发。
	var last CompatRequest
	db := compatDB().WithContext(ctx)
	result := db.Where("user_id=? AND token_id=? AND service_id=? AND path=? AND digest=? AND deleted=0",
		uid, tokenID, ChannelServiceID, "/v1/responses", digest).
		Order("create_time DESC, id DESC").Limit(1).Find(&last)
	if result.Error != nil {
		return CompatRequest{}, "", result.Error
	}
	if result.RowsAffected != 0 && last.State != "failed" {
		// 无客户端键时无法区分重试和主动重新生成。成功后短时防重，已明确失败的任务允许立即重提。
		finished := last.State == "success" || last.State == "streamed"
		if !finished || db.NowFunc().Before(last.UpdateTime.Add(30*time.Second)) {
			return last, last.RequestHash, nil
		}
	}
	// 步骤2：同一轮并发提交从相同的上一笔编号派生键，依靠受理事务的唯一约束只预扣一次。
	// NUL 不能出现在 HTTP 请求头中，避免与客户端显式键冲突。
	key := "\x00legacy-responses/" + digest + "/" + strconv.FormatInt(last.ID, 10)
	return CompatRequest{}, CompatRequestHash(uid, tokenID, key), nil
}
