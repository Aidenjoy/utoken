package model

import (
	"context"
	"errors"
	"strconv"
	"time"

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
}

func (CompatRequest) TableName() string { return "compat_request_record" }

func (r CompatRequest) PublicID() string { return "yh_" + strconv.FormatInt(r.ID, 10) }

func (r CompatRequest) Config() (modelclient.Config, error) {
	cfg, err := ResolveCreativeModelSnapshot(r.UserID, r.ServiceID, r.CredentialVersion, r.Model)
	if err != nil || !modelclient.CompatEndpoint(cfg.BaseURL) {
		return modelclient.Config{}, ErrOperation
	}
	return cfg, nil
}

// 先写入唯一受理记录再发起一次外部调用。重复提交只能获取原来的处理状态。
func BeginCompatRequest(ctx context.Context, r CompatRequest) (CompatRequest, bool, error) {
	db := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard})
	r.PointAudit = pointAudit(strconv.Itoa(r.UserID))
	r.State = "running"
	if err := db.Create(&r).Error; err != nil {
		var prior CompatRequest
		if e := db.Where("request_hash=? AND user_id=? AND token_id=?", r.RequestHash, r.UserID, r.TokenID).First(&prior).Error; e != nil {
			return prior, false, err
		}
		if prior.Digest != r.Digest {
			return prior, false, ErrPointConflict
		}
		return prior, false, nil
	}
	return r, true, nil
}

func (r *CompatRequest) Finish(state string, status int, contentType, taskID string, body []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Model(&CompatRequest{}).
		Where("id=? AND user_id=? AND state=?", r.ID, r.UserID, "running").
		Updates(map[string]any{"state": state, "status_code": status, "content_type": contentType, "task_id": taskID, "result": body})
	if result.Error != nil || result.RowsAffected != 1 {
		return errors.New("任务状态保存失败")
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

// CompleteVideo 并行查询时以最先保存的明确终态为准，不能回退成排队中。
func (r CompatRequest) CompleteVideo(ctx context.Context, body []byte) ([]byte, error) {
	res := DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Model(&CompatRequest{}).
		Where("id=? AND user_id=? AND state=? AND task_id=?", r.ID, r.UserID, "accepted", r.TaskID).
		Updates(map[string]any{"state": "terminal", "result": body, "status_code": 200})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 1 {
		return body, nil
	}
	prior, err := ReadCompatRequest(ctx, r.UserID, r.TokenID, r.ID)
	if err != nil || prior.State != "terminal" {
		return nil, ErrOperation
	}
	return prior.Result, nil
}
