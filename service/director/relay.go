package director

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/QuantumNous/new-api/service"
)

// directorCallConfig 保存本次创作的服务、实际模型和对应版本凭证，仅限服务端使用。
type directorCallConfig struct {
	VideoGenerationID int
	VideoSubmission   string
	UserID            int
	ServiceID         int
	CredentialVersion int
	BaseURL           string
	APIKey            string
	Model             string
}

func (cfg directorCallConfig) external() modelclient.Config {
	return modelclient.Config{
		ServiceID: cfg.ServiceID, CredentialVersion: cfg.CredentialVersion,
		BaseURL: cfg.BaseURL, APIKey: cfg.APIKey, Model: cfg.Model,
	}
}

// responseFailure 将受管渠道成功响应内的业务错误转为安全提示，未知原因和个人服务沿用原提示。
func (cfg directorCallConfig) responseFailure(raw *json.RawMessage, fallback string) error {
	if cfg.ServiceID == model.ChannelServiceID && raw != nil {
		detail := modelclient.DescribeChannelError(*raw, http.StatusOK)
		common.SysLog(fmt.Sprintf("云导演渠道业务失败 version=%d source_code=%s code=%s", cfg.CredentialVersion, detail.SourceCode, detail.Code))
		if detail.Code != "request_failed" {
			return errors.New(detail.Message)
		}
	}
	return errors.New(fallback)
}

func getDirectorTextConfig(userID int) (directorCallConfig, error) {
	return getDirectorConfig(userID, "text")
}

func getDirectorImageConfig(userID int) (directorCallConfig, error) {
	return getDirectorConfig(userID, "image")
}

// getDirectorConfig 由模型层按用户选择和能力解析唯一凭证，当前调用不跨渠道重试。
func getDirectorConfig(userID int, serviceType string) (directorCallConfig, error) {
	resolved, err := model.ResolveCreativeModel(userID, serviceType)
	if err != nil {
		return directorCallConfig{}, err
	}
	return directorCallConfig{
		UserID: userID, ServiceID: resolved.ServiceID, CredentialVersion: resolved.CredentialVersion,
		BaseURL: resolved.BaseURL, APIKey: resolved.APIKey, Model: resolved.Model,
	}, nil
}

// relayPost 校验视频素材归属和审核状态，受管视频在等待结束后复核本地任务，再按原幂等键提交。
func relayPost(cfg directorCallConfig, path string, body any, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), modelclient.Timeout())
	defer cancel()
	var resolvedBody json.RawMessage
	var err error
	if path == service.ChannelVideoPath || path == "/v1/video/generations" {
		// 步骤1。使用本次生成的模型和凭据解析素材，待审期间不发送视频请求。
		resolvedBody, err = service.ResolveCreativeVideoAssets(ctx, cfg.UserID, cfg.external(), body)
		if err != nil {
			// 预查或审批失败时尚未发送生成任务。受管渠道只允许本站审核提示写入可见的任务记录。
			if cfg.ServiceID == model.ChannelServiceID {
				if message := service.AssetReviewMessage(err); message != "" {
					return fmt.Errorf("%w（%s）", errVideoInput, message)
				}
				return errVideoInput
			}
			return fmt.Errorf("%w（%w）", errVideoInput, err)
		}
		// 步骤2。审核期间用户可能已取消任务，发出生成请求前再次核对。
		if cfg.ServiceID == model.ChannelServiceID {
			if err := cfg.checkVideoSubmission(ctx); err != nil {
				return err
			}
		}
	} else {
		resolvedBody, err = service.ResolveSourceAssetURLs(body, cfg.UserID)
		if err != nil {
			return err
		}
	}
	return modelclient.PostJSON(ctx, cfg.external(), path, resolvedBody, out, cfg.VideoSubmission)
}

func relayPostRaw(cfg directorCallConfig, path string, body any) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), modelclient.Timeout())
	defer cancel()
	resolvedBody, err := service.ResolveSourceAssetURLs(body, cfg.UserID)
	if err != nil {
		return nil, err
	}
	data, err := modelclient.PostBytes(ctx, cfg.external(), path, resolvedBody, cfg.VideoSubmission)
	if err != nil {
		return nil, fmt.Errorf("外部模型调用失败: %w", err)
	}
	return data, nil
}

func relayGet(cfg directorCallConfig, path string, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), modelclient.Timeout())
	defer cancel()
	if err := modelclient.GetJSON(ctx, cfg.external(), path, out); err != nil {
		return err
	}
	common.SysLog(fmt.Sprintf("外部模型任务查询完成: service=%d, version=%d, model=%s", cfg.ServiceID, cfg.CredentialVersion, cfg.Model))
	return nil
}

// validMediaURL 在下载或保存渠道媒体前校验地址，避免转存失败后把凭证或非 HTTP 链接回显给用户。
func (cfg directorCallConfig) validMediaURL(raw string) bool {
	if cfg.ServiceID != model.ChannelServiceID {
		return raw != ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && u.Scheme != "http" {
		return false
	}
	decoded, err := url.PathUnescape(raw)
	return err == nil && (cfg.APIKey == "" || !strings.Contains(decoded, cfg.APIKey))
}
