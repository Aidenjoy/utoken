package model

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/pkg/modelclient"
)

// PendingCanvasVideos 仅取长时间没有回查、已持久化上游任务号和计费快照的视频。
func PendingCanvasVideos(ctx context.Context) ([]CompatRequest, error) {
	var rows []CompatRequest
	err := DB.WithContext(ctx).Omit("result").Where("state IN ? AND kind=? AND service_id=? AND deleted=0", []string{"accepted", "review"}, "video", ChannelServiceID).
		Where("canvas_terms IS NOT NULL AND task_id <> '' AND update_time < ?", time.Now().Add(-time.Minute)).
		Where("state <> ? OR update_time < ?", "review", time.Now().Add(-15*time.Minute)).
		Order("update_time,id").Limit(8).Find(&rows).Error
	return rows, err
}

// ClaimCanvasPoll 合并后台多实例回查。前台每隔半分钟延后后台补偿，不阻塞原协议的主动查询。
func (r CompatRequest) ClaimCanvasPoll(ctx context.Context, interval time.Duration) (bool, error) {
	if r.CanvasTerms == nil || (r.State != "accepted" && r.State != "review") || r.Kind != "video" || r.TaskID == "" || r.ServiceID != ChannelServiceID || time.Since(r.UpdateTime) < interval {
		return false, nil
	}
	now := time.Now()
	q := DB.WithContext(ctx).Model(&CompatRequest{}).Where("id=? AND user_id=? AND state=? AND task_id=? AND deleted=0", r.ID, r.UserID, r.State, r.TaskID).
		Where("update_time < ?", now.Add(-interval)).UpdateColumn("update_time", now)
	return q.RowsAffected == 1, q.Error
}

// CanvasVideoConfig 后台无用户会话，重新核对当前令牌、绑定、授权目录、凭据版本和冻结分录。
func (r CompatRequest) CanvasVideoConfig(ctx context.Context) (modelclient.Config, error) {
	var empty modelclient.Config
	if r.CanvasTerms == nil || r.Kind != "video" || (r.State != "accepted" && r.State != "review") || r.ServiceID != ChannelServiceID ||
		!slices.Contains([]string{"480p", "720p", "1080p"}, r.Spec) || r.Spec != r.CanvasTerms.Data.Estimate.Spec || r.Model != r.CanvasTerms.Data.Estimate.Model {
		return empty, ErrOperation
	}
	// 步骤1：沿用认证的实时用户及令牌过滤。撤销、换发、限制来源 IP 或已收窄能力均不后台访问。
	var credential CompatCredential
	q := activeCompatCredentials("api", true).WithContext(ctx).Select("compat_credential_record.id, compat_credential_record.utoken_user_id, token_id, kind, service_code, model_limits, video_model, key_type, is_video_4k, is_allow_points").
		Where("compat_credential_record.user_id=? AND token_id=? AND allow_ips=?", r.UserID, r.TokenID, "").
		Where("compat_credential_record.create_time<=?", r.CreateTime).Limit(1).Find(&credential)
	if q.Error != nil {
		return empty, q.Error
	}
	authorized, _ := credential.CanvasAccess()
	switch credential.Kind {
	case desktopAPIKind:
		// 原站绑定账号曾使用本站通用 Key 冻结积分。仅按受理时的原授权复核，不恢复在线调用权限。
		if credential.UtokenUserID > 0 {
			authorized = credential.AllowPoints && credential.isUniversalModelKey()
		}
	case desktopHistoryKind:
		authorized = credential.AllowPoints && credential.historicalTaskKind() == "video"
	case "api":
		authorized = authorized && (credential.KeyType == "" || credential.KeyType == "video")
	}
	if q.RowsAffected != 1 || !authorized || credential.VideoModel != "" && credential.VideoModel != r.Model {
		return empty, ErrCanvasForbidden
	}
	if credential.ModelLimits != "" && !slices.ContainsFunc(strings.Split(credential.ModelLimits, ","), func(name string) bool { return strings.TrimSpace(name) == r.Model }) {
		return empty, ErrCanvasForbidden
	}
	// 步骤2：只查询仍未结算的原冻结。复核目录后按提交版本校验原地址，允许同地址换钥。
	terms := r.CanvasTerms.Data
	var count int64
	err := DB.WithContext(ctx).Model(&PointRecord{}).Where("user_id=? AND deleted=0", r.UserID).
		Where("id=? AND task_id=? AND action=? AND amount=?", terms.FreezeRecordID, r.PublicID(), "freeze", terms.Estimate.Points).
		Where("NOT EXISTS (SELECT 1 FROM point_record done WHERE done.debit_record_id=?)", terms.FreezeRecordID).Count(&count).Error
	if err != nil {
		return empty, err
	}
	if count != 1 {
		return empty, ErrOperation
	}
	channel, err := readChannel(DB.WithContext(ctx))
	if err != nil {
		return empty, err
	}
	target := channel.target(r.Kind, r.Model)
	if target == "" {
		return empty, ErrChannelModel
	}
	return channel.videoTaskConfig(DB.WithContext(ctx), r.CredentialVersion, target)
}
