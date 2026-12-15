package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
)

// StartBilling 仅恢复持久任务，新任务已冻结才可领取。限制单实例网络并发。
func StartBilling() {
	if err := model.InitBilling(); err != nil {
		common.SysError("billing migration failed: " + err.Error())
		return
	}
	go func() {
		slots := make(chan struct{}, 8)
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if len(slots) == cap(slots) {
				continue
			}
			var n int64
			if err := model.DB.Model(&model.ConsumeOrder{}).Where("status IN ? AND next_check<=?", []string{"queued", "submitting", "accepted", "generating", "unknown"}, time.Now().Unix()).Limit(1).Count(&n).Error; err != nil || n == 0 {
				continue
			}
			job, err := model.ClaimConsumption(context.Background())
			if err != nil {
				common.SysError("billing claim failed")
				continue
			}
			if job.Status != "submitting" && job.Status != "generating" {
				continue
			}
			slots <- struct{}{}
			go func() {
				defer func() { <-slots }()
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
				defer cancel()
				if err := RunConsumption(ctx, job); err != nil {
					common.SysError(fmt.Sprintf("billing result pending order=%d", job.ID))
				}
			}()
		}
	}()
}

var platformTask = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,180}$`)

// RunConsumption 只使用订单的服务快照，网络错误不会泄露响应体或切换到用户密钥。
func RunConsumption(ctx context.Context, o model.ConsumeOrder) error {
	var s model.PlatformService
	if err := model.DB.WithContext(ctx).First(&s, o.CredentialID).Error; err != nil {
		return err
	}
	cfg, err := s.PlatformConfig()
	if err != nil || s.Code != o.Service || s.Revision != o.CredentialVersion {
		return model.ErrBilling
	}
	cfg.Model = o.Model
	// 步骤1：只允许服务端构造的受限定价参数。上游未知响应统一转入核账。
	canvas := o.Terms.Data.Business == "canvas"
	input, output := int64(-1), int64(-1)
	state, task := "unknown", ""
	var urls []string
	if o.Status == "generating" {
		state = "waiting"
		if !platformTask.MatchString(o.Upstream) {
			return model.ErrOperation
		}
		var out struct {
			ID      string
			Status  string
			Content struct {
				URL string `json:"video_url"`
			}
		}
		err = modelclient.GetJSON(ctx, cfg, "/v1/video/generations/"+o.Upstream, &out)
		// 部分供应商省略任务号。若明确返回其他任务，结果不能用于本单的结算或退款。
		if err == nil && (out.ID == "" || out.ID == o.Upstream) {
			switch strings.ToLower(out.Status) {
			case "success", "succeeded", "completed":
				urls = []string{out.Content.URL}
				state = "success"
			case "failed", "failure", "cancelled", "canceled":
				state = "failure"
			}
		}
	} else if o.Status == "submitting" {
		key := fmt.Sprint("yh-", o.ID)
		var media model.CanvasMedia
		if canvas {
			var node model.CanvasNode
			if err := model.DB.WithContext(ctx).Select("payload").Where("consume_order_id=? AND user_id=?", o.ID, o.UserID).First(&node).Error; err != nil {
				return err
			}
			if err := common.Unmarshal(node.Payload, &media); err != nil {
				return err
			}
		}
		if canvas && (o.Capability == "text" || o.Capability == "audio" || o.Capability == "asr") {
			var result string
			result, input, output, err = canvasContent(ctx, cfg, o, media, key)
			if err == nil && result != "" {
				urls = []string{result}
				state = "success"
			}
		} else if o.Capability == "image" {
			body := struct {
				Images []string `json:"image,omitempty"`
				Model  string   `json:"model"`
				Prompt string   `json:"prompt"`
				Count  int64    `json:"n"`
				Size   string   `json:"size"`
				Format string   `json:"response_format"`
			}{nil, o.Model, o.Prompt, o.Quantity, o.Terms.Data.Spec, "url"}
			if o.Terms.Data.Business == "workbench" {
				var input model.ImageInput
				if err := model.DB.WithContext(ctx).Where("consume_order_id=?", o.ID).First(&input).Error; err != nil {
					return err
				}
				if err := common.Unmarshal(input.Payload, &body.Images); err != nil {
					return err
				}
			}
			var out struct{ Data []struct{ URL string } }
			if canvas && media.Image != "" {
				err = canvasUpload(ctx, cfg, o, media, key, &out)
			} else {
				err = modelclient.PostJSON(ctx, cfg, "/v1/images/generations", body, &out, key)
			}
			if err == nil && int64(len(out.Data)) == o.Quantity {
				for _, item := range out.Data {
					urls = append(urls, item.URL)
				}
				state = "success"
			}
		} else {
			type metadata struct {
				Mode       string `json:"mode"`
				Duration   int64  `json:"duration"`
				Resolution string `json:"resolution"`
				Count      int    `json:"n"`
			}
			body := struct {
				Model    string   `json:"model"`
				Prompt   string   `json:"prompt"`
				Metadata metadata `json:"metadata"`
				Images   []string `json:"images,omitempty"`
			}{o.Model, o.Prompt, metadata{"text", o.Quantity, o.Terms.Data.Spec, 1}, nil}
			if canvas {
				body.Metadata.Mode = "text_to_video"
				if media.Image != "" {
					body.Metadata.Mode = "first_frame"
					body.Images = []string{media.Image}
				}
			}
			var out struct{ ID string }
			err = modelclient.PostJSON(ctx, cfg, "/v1/video/generations", body, &out, key)
			if err == nil && platformTask.MatchString(out.ID) && !strings.Contains(out.ID, cfg.APIKey) {
				state = "accepted"
				task = out.ID
			}
		}
		var upstream *modelclient.UpstreamError
		if errors.As(err, &upstream) {
			switch upstream.StatusCode {
			case 400, 401, 403, 422:
				state = "failure"
			}
		}
	} else {
		return model.ErrOperation
	}
	// 步骤2：只确认完整、非重复的媒体链接。部分成功、异常响应或 504 均不退款。
	seen := map[string]bool{}
	for _, raw := range urls {
		if canvas && o.Capability != "image" && o.Capability != "video" {
			break
		}
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || u.Hostname() == "" || u.Scheme != "https" || len(raw) > 512 {
			state = "unknown"
			break
		}
		// 片段不会发往媒体服务器。同一链接仅改变片段或主机大小写不能视为另一张作品。
		resource := strings.TrimSuffix(strings.ToLower(u.Host), ":443") + u.RequestURI()
		query, queryErr := url.QueryUnescape(u.RawQuery)
		if seen[resource] || queryErr != nil || strings.Contains(raw, cfg.APIKey) || strings.Contains(u.Path, cfg.APIKey) || strings.Contains(u.Fragment, cfg.APIKey) || strings.Contains(query, cfg.APIKey) {
			state = "unknown"
			break
		}
		seen[resource] = true
	}
	// 步骤3：上游超时后仍需独立上下文持久化未知状态。
	save, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if canvas {
		return model.RecordCanvasConsumption(save, o, state, task, urls, input, output)
	}
	return model.RecordConsumption(save, o, state, task, urls)
}
