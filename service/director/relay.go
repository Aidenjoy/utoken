package director

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
)

// ===== 云导演：网关回环调用 =====
// 所有 AI 调用不直连任何第三方，而是带着用户专属内部令牌
// 回环请求网关自身的 /v1/* 端点：限额、计费、日志与真实请求完全一致，
// 费用计到调用者本人账户。

// relayBaseURL 回环地址：默认本机网关监听地址，可用 DIRECTOR_RELAY_BASE 覆盖
func relayBaseURL() string {
	if common.CreativeRuntime {
		return "http://creative.internal"
	}
	if base := strings.TrimSpace(os.Getenv("DIRECTOR_RELAY_BASE")); base != "" {
		return strings.TrimRight(base, "/")
	}
	port := os.Getenv("PORT")
	if port == "" && common.Port != nil {
		port = strconv.Itoa(*common.Port)
	}
	if port == "" {
		port = "3000"
	}
	return "http://127.0.0.1:" + port
}

// directorCallConfig 一次回环调用所需的鉴权与模型配置
type directorCallConfig struct {
	VideoSubmission string // Private relay generation reference for reconciliation.
	UserID          int    // Verified owner for local task snapshots.
	APIKey          string // 用户内部令牌（Bearer）
	Model           string // 用户模型设定中对应服务的模型名
}

// getDirectorTextConfig 文本服务回环配置（未设置文本模型时报错引导）
func getDirectorTextConfig(userID int) (directorCallConfig, error) {
	return getDirectorConfig(userID, "text")
}

// getDirectorImageConfig 图片生成服务回环配置
func getDirectorImageConfig(userID int) (directorCallConfig, error) {
	return getDirectorConfig(userID, "image")
}

// getDirectorVideoConfig 视频生成服务回环配置
func getDirectorConfig(userID int, serviceType string) (directorCallConfig, error) {
	settings, err := model.GetDirectorModelSettings(userID)
	if err != nil {
		return directorCallConfig{}, err
	}
	var modelName string
	switch serviceType {
	case "image":
		modelName = strings.TrimSpace(settings.ImageModel)
	case "video":
		modelName = strings.TrimSpace(settings.VideoModel)
	case "audio":
		modelName = strings.TrimSpace(settings.AudioModel)
	default:
		modelName = strings.TrimSpace(settings.TextModel)
	}
	if modelName == "" {
		return directorCallConfig{}, fmt.Errorf("还未设置云导演%s，请先在「模型设定」中选择模型", model.DirectorServiceLabel(serviceType))
	}
	key, err := model.GetDirectorTokenKey(userID, serviceType)
	if err != nil {
		return directorCallConfig{}, err
	}
	return directorCallConfig{UserID: userID, APIKey: key, Model: modelName}, nil
}

// directorLLMTimeout 云导演经网关回环调用大模型（/v1/...）的 HTTP 超时。
// 大模型响应本就慢，批量任务在并发信号量上排队时单次可达数分钟，默认放宽到 10 分钟，
// 可用环境变量 DIRECTOR_LLM_TIMEOUT（单位：秒）覆盖。
// 注意：该值需 ≤ 部署侧反向代理的 proxy_read_timeout，否则代理会先于后端返回 504。
var directorLLMTimeout = time.Duration(common.GetEnvOrDefault("DIRECTOR_LLM_TIMEOUT", 600)) * time.Second

var directorHTTPClient = &http.Client{Timeout: directorLLMTimeout}

// relayPost 以用户令牌向回环地址发起 POST JSON 请求（路径形如 /v1/chat/completions）
func relayPost(cfg directorCallConfig, path string, body any, out any) error {
	respBody, err := relayPostRaw(cfg, path, body)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err = common.Unmarshal(respBody, out); err != nil {
		return fmt.Errorf("解析响应失败: %w", err)
	}
	return nil
}

// relayPostRaw 同 relayPost，但返回原始响应字节（音频合成等二进制产物端点使用）
func relayPostRaw(cfg directorCallConfig, path string, body any) ([]byte, error) {
	payload, err := common.Marshal(body)
	if err != nil {
		return nil, err
	}
	url := relayBaseURL() + path
	common.SysLog(fmt.Sprintf("云导演请求: url=%s, model=%s, bytes=%d", url, cfg.Model, len(payload)))
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(string(payload)))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	if common.CreativeRuntime && cfg.VideoSubmission != "" {
		req.Header.Set(service.CreativeVideoSubmissionHeader, cfg.VideoSubmission)
	}
	resp, err := directorHTTPClient.Do(req)
	if err != nil {
		common.SysError(fmt.Sprintf("云导演请求失败: url=%s, err=%v", url, err))
		return nil, fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		common.SysError(fmt.Sprintf("云导演响应异常: url=%s, status=%d, body=%s", url, resp.StatusCode, truncate(string(respBody), 600)))
		return nil, fmt.Errorf("接口返回 %d: %s", resp.StatusCode, truncate(string(respBody), 300))
	}
	return respBody, nil
}

// relayGet 以用户令牌向回环地址发起 GET 请求并解析 JSON
func relayGet(cfg directorCallConfig, url string, out any) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	resp, err := directorHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("查询接口返回 %d: %s", resp.StatusCode, truncate(string(respBody), 200))
	}
	return common.Unmarshal(respBody, out)
}

// UsePrivateRelay connects director requests exclusively to the process's private Unix socket.
func UsePrivateRelay(socket string) {
	d := net.Dialer{}
	directorHTTPClient = &http.Client{Timeout: directorLLMTimeout, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return d.DialContext(ctx, "unix", socket) },
	}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
