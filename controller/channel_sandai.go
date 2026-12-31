package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay/channel/task/sandai"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

// 固定官方地址、模型与单密钥，保证提交、客户端查询、后台轮询使用相同的凭据。
func prepareSandAIChannel(ch, original *model.Channel) error {
	base, ok := sandai.SandAIArkBaseURL(ch.GetBaseURL())
	if !ok {
		return errors.New("Sand AI 渠道仅支持官方方舟兼容地址")
	}
	ch.BaseURL = &base
	ch.Key = strings.TrimSpace(ch.Key)
	if ch.ChannelInfo.IsMultiKey || strings.ContainsAny(ch.Key, "\r\n,") {
		return errors.New("Sand AI 每个渠道只支持一个 API 密钥")
	}
	if ch.Key == "" {
		if original == nil || strings.TrimSpace(original.Key) == "" {
			return errors.New("Sand AI 渠道密钥不能为空")
		}
		if original.Type != constant.ChannelTypeSandAI {
			oldBase := original.GetBaseURL()
			if _, official := sandai.SandAIArkBaseURL(oldBase); !official || strings.TrimSpace(oldBase) == "" || original.Type != constant.ChannelTypeArkNative {
				return errors.New("切换供应商时请重新填写 Sand AI 密钥")
			}
		}
	}
	if ch.GetOtherSettings().AssetUploadProtocol != "" {
		return errors.New("Sand AI 渠道不使用其他供应商的素材库，请禁用素材上传协议")
	}
	if ch.Models != "" && strings.TrimSpace(ch.Models) != constant.Magi25Model {
		return errors.New("Sand AI 渠道仅支持 magi-2-5")
	}
	ch.Models = constant.Magi25Model
	ch.TestModel = common.GetPointer(constant.Magi25Model)
	if raw := ch.GetModelMapping(); raw != "" {
		var mapping map[string]string
		if err := common.UnmarshalJsonStr(raw, &mapping); err != nil {
			return errors.New("Sand AI 模型映射格式错误")
		}
		if target := mapping[constant.Magi25Model]; target != "" && target != constant.Magi25Model {
			return errors.New("Sand AI 的上游模型应为 magi-2-5，请检查模型映射")
		}
	}
	if ch.GetSetting().ModelRouteConfigs[constant.Magi25Model].Supports4K {
		return errors.New("MAGI-2.5 仅支持 1080p，请关闭 4K")
	}
	return nil
}

// Sand AI 的只读余额接口能验证密钥，不代表账户已开通视频生成权限。
func testSandAIChannel(c *gin.Context, channel *model.Channel, testModel string) testResult {
	fail := func(err error, code types.ErrorCode) testResult {
		return testResult{context: c, localErr: err, newAPIError: types.NewError(err, code)}
	}
	if apiErr := middleware.SetupContextForSelectedChannel(c, channel, constant.Magi25Model); apiErr != nil {
		return testResult{context: c, localErr: apiErr, newAPIError: apiErr}
	}
	if _, ok := sandai.SandAIArkBaseURL(channel.GetBaseURL()); !ok {
		return fail(errors.New("Sand AI 渠道地址无效"), types.ErrorCodeBadResponse)
	}
	if testModel != constant.Magi25Model || channel.Models != constant.Magi25Model {
		return fail(errors.New("Sand AI 渠道仅支持 magi-2-5"), types.ErrorCodeModelNotFound)
	}
	if _, ok := billing_setting.GetHappyWanTierPrice(constant.Magi25Model, "1080p"); !ok ||
		billing_setting.GetBillingMode(constant.Magi25Model) != billing_setting.BillingModeHappyWan {
		return fail(errors.New("请为 magi-2-5 保存 HappyWan 1080p 定价，输出单价须大于 0"), types.ErrorCodeModelPriceError)
	}
	key := strings.TrimSpace(common.GetContextKeyString(c, constant.ContextKeyChannelKey))
	if key == "" {
		return fail(errors.New("Sand AI 渠道密钥为空"), types.ErrorCodeChannelNoAvailableKey)
	}
	client, err := service.NewProxyHttpClient(channel.GetSetting().Proxy)
	if err != nil {
		return fail(errors.New("Sand AI 渠道代理配置无效"), types.ErrorCodeBadResponse)
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.sandai.cn/v1/balance", nil)
	if err != nil {
		return fail(err, types.ErrorCodeBadResponse)
	}
	req.Header = GetAuthHeader(key)
	probe := *client
	probe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := probe.Do(req)
	if err != nil {
		return fail(errors.New("无法连接 Sand AI，请检查网络或代理"), types.ErrorCodeBadResponse)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("Sand AI 余额接口返回 HTTP %d，请检查密钥、权限或请求频率", resp.StatusCode), types.ErrorCodeBadResponse)
	}
	var balance struct {
		Available string `json:"availableBalance"`
	}
	if common.DecodeJson(io.LimitReader(resp.Body, 64<<10), &balance) != nil || balance.Available == "" {
		return fail(errors.New("Sand AI 余额接口响应格式异常"), types.ErrorCodeBadResponse)
	}
	return testResult{context: c}
}
