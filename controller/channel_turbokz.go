package controller

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/task/turbokz"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// prepareTurboKZChannel 保证视频提交、后台轮询和素材副本使用同一令牌。编辑时留空沿用原密钥。
func prepareTurboKZChannel(channel *model.Channel) error {
	channel.Key = strings.TrimSpace(channel.Key)
	if channel.ChannelInfo.IsMultiKey || strings.ContainsAny(channel.Key, "\r\n,") {
		return fmt.Errorf("Turbo API 每个渠道只支持一个令牌，请将多个令牌分开创建渠道")
	}
	if channel.Id == 0 && channel.Key == "" {
		return fmt.Errorf("Turbo API 渠道密钥不能为空")
	}
	if protocol := channel.GetOtherSettings().AssetUploadProtocol; protocol != "" && protocol != dto.AssetUploadProtocolTurboKZ {
		return fmt.Errorf("Turbo API 渠道仅支持专用 REST 素材库，请检查素材上传协议")
	}
	return nil
}

// fetchTurboKZModels 查询当前令牌可见的 Seedance -kz 模型。模型目录与视频任务使用不同的版本路径。
func fetchTurboKZModels(ctx context.Context, channel *model.Channel, key string) ([]string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, fmt.Errorf("Turbo API 渠道密钥不能为空")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, turbokz.BaseURL(channel.GetBaseURL())+"/v1/models", nil)
	if err != nil {
		return nil, fmt.Errorf("Turbo API 地址无效")
	}
	// 视频适配器直接使用渠道密钥，测试也必须验证同一个 Bearer 令牌。
	req.Header = GetAuthHeader(key)
	client, err := service.NewProxyHttpClient(channel.GetSetting().Proxy)
	if err != nil {
		return nil, fmt.Errorf("Turbo API 代理配置无效")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Turbo API 模型列表请求失败，请检查渠道地址及网络连接")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Turbo API 模型列表请求失败 (HTTP %d)", resp.StatusCode)
	}

	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := common.DecodeJson(io.LimitReader(resp.Body, 4<<20), &result); err != nil || result.Data == nil {
		return nil, fmt.Errorf("Turbo API 模型列表格式异常，请检查 API 地址")
	}
	var ids []string
	for _, item := range result.Data {
		id := strings.TrimSpace(item.ID)
		if strings.HasPrefix(id, "dreamina-seedance-") && strings.HasSuffix(id, "-kz") {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("当前令牌没有可用的 Seedance -kz 模型")
	}
	return normalizeModelNames(ids), nil
}

// testTurboKZChannel 沿用任务提交的密钥选择和链式模型映射，仅验证模型列表权限。
func testTurboKZChannel(c *gin.Context, channel *model.Channel, testModel string) testResult {
	if apiErr := middleware.SetupContextForSelectedChannel(c, channel, testModel); apiErr != nil {
		return testResult{context: c, localErr: apiErr, newAPIError: apiErr}
	}
	info := &relaycommon.RelayInfo{
		OriginModelName: testModel,
		ChannelMeta:     &relaycommon.ChannelMeta{UpstreamModelName: testModel},
	}
	if err := helper.ModelMappedHelper(c, info, nil); err != nil {
		return testResult{context: c, localErr: err, newAPIError: types.NewError(err, types.ErrorCodeChannelModelMappedError)}
	}
	key := common.GetContextKeyString(c, constant.ContextKeyChannelKey)
	models, err := fetchTurboKZModels(c.Request.Context(), channel, key)
	code := types.ErrorCodeBadResponse
	if err == nil && !slices.Contains(models, info.UpstreamModelName) {
		code = types.ErrorCodeModelNotFound
		err = fmt.Errorf("Turbo API 模型列表中没有 %s，请核对模型映射和令牌权限", info.UpstreamModelName)
	}
	if err != nil {
		common.SysError(fmt.Sprintf("[TurboKZ] channel=%d model=%s test failed: %v", channel.Id, info.UpstreamModelName, err))
		return testResult{context: c, localErr: err, newAPIError: types.NewError(err, code)}
	}
	return testResult{context: c}
}
