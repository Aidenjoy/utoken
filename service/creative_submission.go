package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
)

const creativeSubmissionJournal = "creative:video-submissions:v1"

// CreativeVideoSubmissionHeader connects a private relay request to the generation and batch item.
const CreativeVideoSubmissionHeader = "X-Creative-Video-Submission"

// creativeSubmission is a durable reconciliation entry. It contains no credentials or prompt data.
type creativeSubmission struct {
	Reference      string `json:"reference"`
	RequestID      string `json:"request_id"`
	UserID         int    `json:"user_id"`
	TokenID        int    `json:"token_id"`
	ChannelID      int    `json:"channel_id"`
	Platform       string `json:"platform"`
	Model          string `json:"model"`
	Funding        string `json:"funding"`
	SubscriptionID int    `json:"subscription_id,omitempty"`
	CouponID       int    `json:"coupon_id,omitempty"`
	OrgID          int    `json:"org_id,omitempty"`
	PreConsumed    int    `json:"pre_consumed"`
	FinalQuota     int    `json:"final_quota,omitempty"`
	UpstreamID     string `json:"upstream_id,omitempty"`
	Status         string `json:"status"`
	UpdatedAt      int64  `json:"updated_at"`
}

// RecordCreativeVideoSubmission journals the dispatch boundary before sending or settling the request.
func RecordCreativeVideoSubmission(c *gin.Context, info *relaycommon.RelayInfo, platform, status, upstreamID string, quota int) error {
	entry := creativeSubmission{
		Reference: c.GetHeader(CreativeVideoSubmissionHeader), RequestID: info.RequestId,
		UserID: info.UserId, TokenID: info.TokenId, ChannelID: info.ChannelId, Platform: platform, Model: info.UpstreamModelName,
		Funding: info.BillingSource, SubscriptionID: info.SubscriptionId, CouponID: info.CouponId, OrgID: info.OrgId,
		PreConsumed: info.FinalPreConsumedQuota, FinalQuota: quota, UpstreamID: upstreamID, Status: status, UpdatedAt: time.Now().Unix(),
	}
	data, err := common.Marshal(entry)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return common.RDB.HSet(ctx, creativeSubmissionJournal, info.PublicTaskID, data).Err()
}

// AckCreativeVideoSubmission removes a reconciled submission only after its generation checkpoint is persisted.
func AckCreativeVideoSubmission(taskID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	value, err := common.RDB.HGet(ctx, creativeSubmissionJournal, taskID).Result()
	if err == nil {
		var entry creativeSubmission
		if common.UnmarshalJsonStr(value, &entry) == nil && entry.Status == "persisted" {
			err = common.RDB.HDel(ctx, creativeSubmissionJournal, taskID).Err()
		}
	}
	if err != nil {
		common.SysError(fmt.Sprintf("creative video journal acknowledgement failed task=%s: %v", taskID, err))
	}
}

// RecoverCreativeVideoSubmissions flags interrupted submissions for reconciliation. It never sends an upstream request.
func RecoverCreativeVideoSubmissions() {
	iter := common.RDB.HScan(context.Background(), creativeSubmissionJournal, 0, "", 64).Iterator()
	for iter.Next(context.Background()) {
		taskID := iter.Val()
		if !iter.Next(context.Background()) {
			break
		}
		var entry creativeSubmission
		if err := common.UnmarshalJsonStr(iter.Val(), &entry); err != nil {
			common.SysError(fmt.Sprintf("creative video reconciliation journal unreadable task=%s", taskID))
			continue
		}
		common.SysError(fmt.Sprintf("creative video reconciliation required task=%s status=%s ref=%s channel=%d request=%s",
			taskID, entry.Status, entry.Reference, entry.ChannelID, entry.RequestID))
		ref := strings.Split(entry.Reference, ":")
		if len(ref) != 3 {
			continue
		}
		id, err := strconv.Atoi(ref[1])
		if err != nil || id <= 0 {
			continue
		}
		var table any
		switch ref[0] {
		case "canvas":
			table = &model.CanvasGeneration{}
		case "director":
			table = &model.DirectorVideoGeneration{}
		default:
			continue
		}
		// An already-linked result keeps the normal polling path. Only a missing initial
		// checkpoint is marked failed here; the journal also carries later batch items.
		err = model.DB.Model(table).Where("id = ? AND user_id = ? AND status = ? AND task_id = ''",
			id, entry.UserID, model.DirectorGenStatusProcessing).
			Updates(map[string]any{"status": model.DirectorGenStatusFailed, "error_msg": "视频提交状态待人工核对，任务编号 " + taskID}).Error
		if err != nil {
			common.SysError(fmt.Sprintf("creative video reconciliation status write failed task=%s: %v", taskID, err))
		}
	}
	if err := iter.Err(); err != nil {
		common.SysError("creative video reconciliation scan failed: " + err.Error())
	}
}
