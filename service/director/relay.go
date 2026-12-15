package director

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/QuantumNous/new-api/service"
)

// directorCallConfig is a user-owned external model service snapshot.
type directorCallConfig struct {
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

func getDirectorTextConfig(userID int) (directorCallConfig, error) {
	return getDirectorConfig(userID, "text")
}

func getDirectorImageConfig(userID int) (directorCallConfig, error) {
	return getDirectorConfig(userID, "image")
}

func getDirectorConfig(userID int, serviceType string) (directorCallConfig, error) {
	resolved, err := model.ResolveCreativeModel(userID, serviceType)
	if err != nil {
		return directorCallConfig{}, err
	}
	if err := model.AllowLegacy("director", resolved.Model); err != nil {
		return directorCallConfig{}, err
	}
	return directorCallConfig{
		UserID: userID, ServiceID: resolved.ServiceID, CredentialVersion: resolved.CredentialVersion,
		BaseURL: resolved.BaseURL, APIKey: resolved.APIKey, Model: resolved.Model,
	}, nil
}

func relayPost(cfg directorCallConfig, path string, body any, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), modelclient.Timeout())
	defer cancel()
	var resolvedBody json.RawMessage
	var err error
	if path == "/v1/video/generations" {
		resolvedBody, err = service.ResolveCreativeVideoAssets(ctx, cfg.UserID, cfg.external(), body)
	} else {
		resolvedBody, err = service.ResolveSourceAssetURLs(body, cfg.UserID)
	}
	if err != nil {
		return err
	}
	if err := modelclient.PostJSON(ctx, cfg.external(), path, resolvedBody, out, cfg.VideoSubmission); err != nil {
		return err
	}
	return nil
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
