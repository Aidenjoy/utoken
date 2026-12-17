package middleware

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	taskdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/MoeForge/moego/ojson"
	"github.com/gin-gonic/gin"
)

type ModelRequest struct {
	Model string `json:"model"`
	Group string `json:"group,omitempty"`
}

// agentModelForbidden 执行代理商授权模型白名单：归属于代理商的用户只能调用
// 该代理商授权清单内的模型。返回 true 表示请求已被拒绝（响应已写入），
// 调用方应立即 return。
//
// 抽成独立函数而不是内联在 Distribute 里，是因为这段判定有四种分支
// （无归属放行 / 授权命中放行 / 未授权拒绝 / 快照缺失 fail-open），
// 而 Distribute 本体要跑通需要渠道、令牌、分组等一整套夹具，无法单独验证它。
//
// modelName 为空时放行：mj/suno 的任务查询类请求 shouldSelectChannel=false，
// 模型名未必在请求体里，此时按空名拒绝会误伤这些查询接口。
func agentModelForbidden(c *gin.Context, modelName string) bool {
	if modelName == "" {
		return false
	}
	agentId := common.GetContextKeyInt(c, constant.ContextKeyUserAgentId)
	if agentId <= 0 {
		return false
	}
	allowed := model.ResolveAllowedModels(agentId, common.GetContextKeyString(c, constant.ContextKeyUserAllowedModels))
	if len(allowed) == 0 {
		// 代理行缺失或配置损坏：fail-open 放行。白名单查不到就拒绝会让
		// 一处配置异常放大成该代理商全部成员断服，代价远高于放行。
		// 正常流程走不到这里：DeleteAgent 会主动把成员 agent_id 解绑。
		common.SysError(fmt.Sprintf("agent %d has no resolvable model allowlist, fail-open for user %d", agentId, c.GetInt("id")))
		return false
	}
	if allowed.Allows(modelName) {
		return false
	}
	abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorUserModelForbidden, map[string]any{"Model": modelName}), types.ErrorCodeModelNotFound)
	return true
}

func Distribute() func(c *gin.Context) {
	return func(c *gin.Context) {
		var channel *model.Channel
		defer func() {
			if c.Writer.Status() >= 400 {
				service.RecordRequestPolicyTermination(c, types.NewErrorWithStatusCode(errors.New("request rejected"), types.ErrorCodeInvalidRequest, c.Writer.Status(), types.ErrOptionWithSkipRetry()))
			}
		}()
		requestPath := common.NormalizeRelayPath(c.Request.URL.Path)
		constraints := service.GetChannelConstraints(c)
		constraints.AddFilter(taskdto.ChannelFilter{
			Kind:        taskdto.FilterRequestPath,
			RequestPath: requestPath,
		})
		service.AppendTaskPluginIdentityFilter(c, c.GetString("expected_task_plugin_key"))
		// 分辨率是选路的能力维度之一，在首次选路前解析（见下方提取处注释），
		// 供 SelectChannelForRequest 的 RetryParam 携带。
		requiredResolution := ""
		modelRequest, shouldSelectChannel, err := getModelRequest(c)
		if err != nil {
			abortWithOpenAiMessage(c, invalidRequestStatus(err), i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
			return
		}
		// 代理商授权模型白名单：与下面的令牌级模型限制同构，只是作用在用户维度。
		// 放在「令牌指定渠道」与「自动选渠道」两条路径之前，避免令牌绑定到某渠道后绕过白名单。
		if agentModelForbidden(c, modelRequest.Model) {
			return
		}
		_, pinned, _ := constraints.ResolvedPin()
		if (strings.HasPrefix(c.Request.URL.Path, "/api/v3/contents/generations/tasks") || strings.HasPrefix(c.Request.URL.Path, "/api/v1/tasks/")) && c.Request.Method != http.MethodPost {
			// 查询、列表和删除都使用 tasks 表保存的原渠道，不能因视频 Key 当前
			// 改绑到其他渠道而误选渠道或阻断读取；删除处理器会自行加载原渠道。
			// 这类请求 shouldSelectChannel=false，忽略令牌渠道 pin 即跳过整个选路块。
			pinned = false
		}
		if !pinned {
			// Select a channel for the user
			// check token model mapping
			modelLimitEnable := common.GetContextKeyBool(c, constant.ContextKeyTokenModelLimitEnabled)
			// 集合查询可以不指定模型，由公开 API 层逐任务应用同一套 Key 权限；
			// 空模型不能在进入列表处理器之前被误拒绝。
			if modelLimitEnable && (modelRequest.Model != "" || shouldSelectChannel) {
				s, ok := common.GetContextKey(c, constant.ContextKeyTokenModelLimit)
				if !ok {
					// token model limit is empty, all models are not allowed
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenNoModelAccess))
					return
				}
				var tokenModelLimit map[string]bool
				tokenModelLimit, ok = s.(map[string]bool)
				if !ok {
					tokenModelLimit = map[string]bool{}
				}
				if !TokenModelLimitAllows(tokenModelLimit, modelRequest.Model) {
					abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorTokenModelForbidden, map[string]any{"Model": modelRequest.Model}))
					return
				}
			}

			if shouldSelectChannel {
				if modelRequest.Model == "" {
					abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorModelNameRequired))
					return
				}
				var selectGroup string
				usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
				// playground 渠道选择器：仅超级管理员可显式指定渠道（0=自动走优先级），
				// 对话/视频/图片三条生成路径生效；普通用户忽略该字段，沿用自动选路。
				playgroundChannelId := 0
				// playground 的生成类接口把 group 放在 body 里：对话、视频、图片
				if strings.HasPrefix(c.Request.URL.Path, "/pg/chat/completions") ||
					strings.HasPrefix(c.Request.URL.Path, "/pg/video/generations") ||
					strings.HasPrefix(c.Request.URL.Path, "/pg/images/generations") {
					playgroundRequest := &dto.PlayGroundRequest{}
					err = common.UnmarshalBodyReusable(c, playgroundRequest)
					if err != nil {
						abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidPlayground, map[string]any{"Error": err.Error()}))
						return
					}
					if playgroundRequest.Group != "" {
						if !service.GroupInUserUsableGroups(usingGroup, playgroundRequest.Group) && playgroundRequest.Group != usingGroup {
							abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorGroupAccessDenied))
							return
						}
						common.SetContextKey(c, constant.ContextKeyUsingGroup, playgroundRequest.Group)
					}
					if c.GetInt("role") >= common.RoleRootUser {
						playgroundChannelId = playgroundRequest.ChannelId
					}
				} else if strings.HasPrefix(c.Request.URL.Path, "/pg/files/upload") {
					// File upload uses multipart/form-data, read group from query parameter
					if group := c.Query("group"); group != "" {
						if !service.GroupInUserUsableGroups(usingGroup, group) && group != usingGroup {
							abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorGroupAccessDenied))
							return
						}
						usingGroup = group
						common.SetContextKey(c, constant.ContextKeyUsingGroup, usingGroup)
					}
				}
				// 分辨率是选路的能力维度之一（渠道 × 模型 × 分辨率），必须在首次选路
				// 之前解析出来：控制器只在重试时才会重新选路，首次尝试直接复用这里
				// 选定的渠道，漏传就等于分辨率过滤在主链路上完全不生效。
				if c.GetInt("relay_mode") == relayconstant.RelayModeVideoSubmit {
					requiredResolution = ExtractRequestedResolution(c)
				}

				// asset:// 素材引用：素材 ID 只在注册它的渠道上游有效，
				// 命中时强制锁定到素材所属渠道，跳过亲和性与随机选择。
				// 智能素材（yun- 引用）在此处解析、同步并改写为真实上游 ID。
				if isVideoSubmitPath(c.Request.URL.Path) && c.Request.Method == http.MethodPost {
					if c.GetInt("token_id") > 0 {
						// B端视频 Key 使用创建时保存的渠道快照，并严格校验模型和 4K 档位。
						if validationErr := validateVideoTokenRequest(c, modelRequest.Model, requiredResolution); validationErr != nil {
							abortWithOpenAiMessage(c, http.StatusBadRequest, validationErr.Error())
							return
						}
						boundChannelId := c.GetInt("token_channel_id")
						if boundChannelId <= 0 {
							abortWithOpenAiMessage(c, http.StatusBadRequest, service.ErrTokenChannelBindingRequired.Error())
							return
						}
						boundChannel, boundGroup, lockErr := selectAssetLockedChannel(c, boundChannelId, modelRequest.Model, usingGroup)
						if lockErr != nil {
							abortWithOpenAiMessage(c, http.StatusBadRequest, lockErr.Error())
							return
						}
						// 锁定渠道不支持本次分辨率时明确报错让 B 端换 Key，不静默降级到别的渠道。
						if requiredResolution != "" && !model.ChannelSupportsResolution(boundChannelId, modelRequest.Model, requiredResolution) {
							abortWithOpenAiMessage(c, http.StatusBadRequest, fmt.Sprintf("密钥绑定的渠道 %d 不支持模型 %s 的 %s 分辨率，请改用支持该分辨率的密钥", boundChannelId, modelRequest.Model, requiredResolution))
							return
						}
						channel, selectGroup = boundChannel, boundGroup
						common.SysLog(fmt.Sprintf("[TokenChannel] request bound to channel %d (group=%s, model=%s, user=%d, token=%d)",
							channel.Id, selectGroup, modelRequest.Model, c.GetInt("id"), c.GetInt("token_id")))
					} else {
						// C端 playground（会话，无 Key）：沿用素材锁定 / 智能素材路由；
						// 无素材锁定时尊重用户显式指定的渠道（渠道选择器）。
						lockedChannelId, lockErr := ResolveAssetLockedChannelId(c, c.GetInt("id"), modelRequest.Model, usingGroup, requiredResolution, playgroundChannelId)
						if lockErr != nil {
							abortWithOpenAiMessage(c, http.StatusBadRequest, lockErr.Error())
							return
						}
						if lockedChannelId > 0 {
							channel, selectGroup, lockErr = selectAssetLockedChannel(c, lockedChannelId, modelRequest.Model, usingGroup)
							if lockErr != nil {
								abortWithOpenAiMessage(c, http.StatusBadRequest, lockErr.Error())
								return
							}
							common.SetContextKey(c, constant.ContextKeyRequestPinnedChannelId, channel.Id)
							common.SysLog(fmt.Sprintf("[Asset] request locked to channel %d (group=%s, model=%s, user=%d)",
								channel.Id, selectGroup, modelRequest.Model, c.GetInt("id")))
						} else if playgroundChannelId > 0 {
							channel, selectGroup, lockErr = selectAssetLockedChannel(c, playgroundChannelId, modelRequest.Model, usingGroup)
							if lockErr != nil {
								abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorUserChannelUnavailable, map[string]any{
									"Channel": playgroundChannelId, "Model": modelRequest.Model,
								}))
								return
							}
							// 指定渠道不支持本次分辨率时明确报错，不静默降级到别的渠道。
							if requiredResolution != "" && !model.ChannelSupportsResolution(playgroundChannelId, modelRequest.Model, requiredResolution) {
								abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorUserChannelResolution, map[string]any{
									"Channel": playgroundChannelId, "Model": modelRequest.Model, "Resolution": requiredResolution,
								}))
								return
							}
							common.SetContextKey(c, constant.ContextKeyRequestPinnedChannelId, channel.Id)
							common.SysLog(fmt.Sprintf("[Playground] request pinned to channel %d (group=%s, model=%s, user=%d)",
								channel.Id, selectGroup, modelRequest.Model, c.GetInt("id")))
						}
					}
				}

				// 对话/图片路径的超管渠道锁定（视频路径在上面的素材锁分支里已处理）：
				// 指定渠道不可用时明确报错，不静默降级到别的渠道。
				if channel == nil && playgroundChannelId > 0 {
					var lockErr error
					channel, selectGroup, lockErr = selectAssetLockedChannel(c, playgroundChannelId, modelRequest.Model, usingGroup)
					if lockErr != nil {
						abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorUserChannelUnavailable, map[string]any{
							"Channel": playgroundChannelId, "Model": modelRequest.Model,
						}))
						return
					}
					common.SetContextKey(c, constant.ContextKeyRequestPinnedChannelId, channel.Id)
					common.SysLog(fmt.Sprintf("[Playground] request pinned to channel %d (group=%s, model=%s, user=%d)",
						channel.Id, selectGroup, modelRequest.Model, c.GetInt("id")))
				}
			}
		}
		if pinned || shouldSelectChannel {
			usingGroup := common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
			var selectErr *service.ChannelSelectError
			// 素材锁 / 视频 Key 绑定 / playground 指定渠道已锁定 channel 时，
			// 端点预选不得覆盖；亲和性与随机选路统一走 SelectChannelForRequest。
			if channel == nil {
				if value, exists := c.Get(contextKeyTaskPluginEndpointSelection); exists && !pinned {
					if selected, ok := value.(taskPluginEndpointSelection); ok && selected.Model == modelRequest.Model && selected.Channel != nil && selected.Channel.Status == common.ChannelStatusEnabled {
						if matches, _ := model.ChannelSatisfiesFilters(selected.Channel, modelRequest.Model, constraints.Filters); matches {
							channel = selected.Channel
						}
					}
				}
			}
			if channel == nil {
				channel, _, selectErr = service.SelectChannelForRequest(c, modelRequest.Model, &service.RetryParam{
					Ctx:                c,
					ModelName:          modelRequest.Model,
					TokenGroup:         usingGroup,
					RequestPath:        requestPath,
					RequiredResolution: requiredResolution,
					Retry:              common.GetPointer(0),
				})
			}
			if selectErr != nil {
				if selectErr.FilterKind == taskdto.FilterTaskPluginIdentity {
					logTaskPluginChannelDecision(c, selectErr.Channel, modelRequest.Model, "channel_rejected", "identity_mismatch")
				}
				message := selectErr.Message
				if selectErr.NoAvailableChannel {
					if requiredResolution != "" {
						// 指定分辨率时无可用渠道，给出分辨率专属提示而不是泛化的无渠道文案。
						message = i18n.T(c, i18n.MsgDistributorNoChannelForResolution, map[string]any{"Group": usingGroup, "Model": modelRequest.Model, "Resolution": requiredResolution})
					} else {
						message = noAvailableChannelMessage(c, usingGroup, modelRequest.Model, selectErr.MessageID)
					}
				} else if selectErr.MessageID != "" {
					message = i18n.T(c, selectErr.MessageID, selectErr.Params)
				}
				abortWithOpenAiMessage(c, selectErr.StatusCode, message, selectErr.Code)
				return
			}
		}
		common.SetContextKey(c, constant.ContextKeyRequestStartTime, time.Now())

		// 素材前置检查：视频任务引用 asset:// 时，确认素材在目标渠道已就绪
		// （已同步且审核通过）。未就绪则提前拒绝，避免用户等到上游报错，
		// 也避免已提交的任务因素材不可用而失败扣费。
		if channel != nil && isVideoSubmitPath(c.Request.URL.Path) && c.Request.Method == http.MethodPost {
			if preflightErr := preflightAssetRefsForChannel(c, channel.Id); preflightErr != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, preflightErr.Error())
				return
			}
		}

		SetupContextForSelectedChannel(c, channel, modelRequest.Model)
		c.Next()
		if channel != nil && c.Writer != nil && c.Writer.Status() < http.StatusBadRequest {
			service.RecordChannelAffinity(c, channel.Id)
		}
	}
}

// channelSupportsRequestPath reports whether a channel can serve the request path.
// Only Advanced Custom (type 58) channels are path-checked; all other channel types
// always pass. A type-58 channel is usable only when one of its routes matches.
// 素材锁定（selectAssetLockedChannel）复用它做与选路一致的路径可用性判定。
func channelSupportsRequestPath(channel *model.Channel, requestPath string) bool {
	if channel == nil {
		return false
	}
	if channel.Type != constant.ChannelTypeAdvancedCustom {
		return true
	}
	config := channel.GetOtherSettings().AdvancedCustom
	return config != nil && config.SupportsPath(requestPath)
}

// noAvailableChannelMessage logs candidate plugin keys under the request ID.
// A 503 also tells the caller when a task plugin claims the model.
func noAvailableChannelMessage(c *gin.Context, group, modelName, messageID string) string {
	value, exists := c.Get(jsplugin.ContextKeyPinnedPlugin)
	pinned, ok := value.(jsplugin.PinnedPlugin)
	if exists && ok && pinned.Plugin != nil {
		keys := []string{pinned.Plugin.Meta.Key}
		if _, candidates := pinnedCandidatePlugins(c); len(candidates) > 0 {
			keys = nil
			for _, candidate := range candidates {
				if candidate != nil {
					keys = append(keys, candidate.Meta.Key)
				}
			}
		}
		logger.LogWarn(c, common.LogText("task_plugin subsystem=distribution event=no_available_channel group=%q model=%q plugins=%q reason=no_eligible_channel", group, modelName, strings.Join(keys, ",")))
		if messageID == i18n.MsgDistributorNoAvailableChannel {
			messageID = i18n.MsgDistributorNoAvailableChannelTaskPlugin
		}
	}
	return i18n.T(c, messageID, map[string]any{"Group": group, "Model": modelName})
}

func channelMatchesExpectedTaskPlugin(c *gin.Context, channel *model.Channel, expected string) bool {
	if channel == nil {
		return false
	}
	if c != nil {
		if _, matched := pinnedEndpointCandidateForChannel(c, channel, expected); matched {
			return true
		}
	}
	if expected == "" {
		return channel.Type != constant.ChannelTypeTaskPlugin
	}
	if channel.Type == constant.ChannelTypeTaskPlugin || channel.Type == constant.ChannelTypeNewAPI {
		return channel.GetSetting().BindsTaskPlugin(expected)
	}

	if c == nil {
		return false
	}
	value, exists := c.Get(jsplugin.ContextKeyPinnedPlugin)
	pinned, ok := value.(jsplugin.PinnedPlugin)
	if !exists || !ok || pinned.Generation == nil || pinned.Plugin == nil || pinned.Plugin.Meta.Key != expected {
		return false
	}
	return slices.Contains(pinned.Plugin.Meta.ChannelTypes, channel.Type)
}

// pinnedCandidatePlugins returns the plugins a pinned shared host endpoint, or
// a native route several plugins declare, may execute, in ascending key order.
func pinnedCandidatePlugins(c *gin.Context) (*jsplugin.RoutingGeneration, []*jsplugin.LoadedPlugin) {
	if value, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint); exists {
		pinned, ok := value.(jsplugin.PinnedEndpoint)
		if !ok || pinned.Generation == nil || pinned.Plugin == nil {
			return nil, nil
		}
		if len(pinned.Candidates) == 0 {
			return pinned.Generation, []*jsplugin.LoadedPlugin{pinned.Plugin}
		}
		plugins := make([]*jsplugin.LoadedPlugin, 0, len(pinned.Candidates))
		for _, candidate := range pinned.Candidates {
			plugins = append(plugins, candidate.Plugin)
		}
		return pinned.Generation, plugins
	}
	if value, exists := c.Get(jsplugin.ContextKeyPinnedRoute); exists {
		pinned, ok := value.(jsplugin.PinnedRoute)
		if !ok || pinned.Generation == nil || len(pinned.Candidates) < 2 {
			return nil, nil
		}
		plugins := make([]*jsplugin.LoadedPlugin, 0, len(pinned.Candidates))
		for _, candidate := range pinned.Candidates {
			plugins = append(plugins, candidate.Plugin)
		}
		return pinned.Generation, plugins
	}
	return nil, nil
}

// pinnedEndpointCandidateForChannel returns the index, among
// pinnedCandidatePlugins, of the candidate that executes on channel.
func pinnedEndpointCandidateForChannel(c *gin.Context, channel *model.Channel, expected string) (int, bool) {
	if c == nil || channel == nil || expected == "" {
		return -1, false
	}
	generation, candidates := pinnedCandidatePlugins(c)
	if generation == nil {
		return -1, false
	}
	expectedOwned := false
	selected := -1
	setting := channel.GetSetting()
	for index, candidate := range candidates {
		if candidate == nil {
			continue
		}
		if candidate.Meta.Key == expected {
			expectedOwned = true
		}
		// A New API channel may bind several candidates, and a built-in
		// channel type may be declared by several. The first candidate in
		// generation order that the channel serves executes, so the billing
		// provider depends only on the channel and the request, never on
		// which channels an earlier retry attempt happened to try.
		if selected >= 0 {
			continue
		}
		if channel.Type == constant.ChannelTypeTaskPlugin || channel.Type == constant.ChannelTypeNewAPI {
			if setting.BindsTaskPlugin(candidate.Meta.Key) {
				selected = index
			}
			continue
		}
		if slices.Contains(candidate.Meta.ChannelTypes, channel.Type) {
			selected = index
		}
	}
	return selected, expectedOwned && selected >= 0
}

// getModelFromRequest 从请求中读取模型信息
// 根据 Content-Type 自动处理：
// - application/json
// - application/x-www-form-urlencoded
// - multipart/form-data
func getModelFromRequest(c *gin.Context) (*ModelRequest, error) {
	if cached, exists := c.Get(contextKeyTaskPluginEndpointModel); exists {
		if modelRequest, ok := cached.(ModelRequest); ok {
			cachedRequest := modelRequest
			return &cachedRequest, nil
		}
	}
	if strings.HasPrefix(c.Request.Header.Get("Content-Type"), "application/json") {
		return getModelFromJSONBody(c)
	}

	var modelRequest ModelRequest
	err := common.UnmarshalBodyReusable(c, &modelRequest)
	if err != nil {
		return nil, err
	}
	return &modelRequest, nil
}

func getModelFromJSONBody(c *gin.Context) (*ModelRequest, error) {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	var keys jsonModelKeyCounter
	if storage.IsDisk() {
		reader, err := storage.NewReader()
		if err != nil {
			return nil, err
		}
		defer reader.Close()
		valid, err := ojson.ValidReader(io.TeeReader(reader, &keys))
		if err != nil {
			return nil, err
		}
		if !valid {
			return nil, errors.New("invalid JSON request body")
		}
	} else {
		requestBody, err := storage.Bytes()
		if err != nil {
			return nil, err
		}
		if !ojson.ValidBytes(requestBody) {
			return nil, errors.New("invalid JSON request body")
		}
		_, _ = keys.Write(requestBody)
	}
	if keys.count > 1 {
		return nil, errors.New("model must be provided once")
	}
	values, err := common.ReadBodyJSONFields(storage, "model", "group")
	if err != nil {
		return nil, err
	}
	model, err := getJSONStringValue(values[0], "model")
	if err != nil {
		return nil, err
	}
	group, err := getJSONStringValue(values[1], "group")
	if err != nil {
		return nil, err
	}

	if _, seekErr := storage.Seek(0, io.SeekStart); seekErr != nil {
		return nil, seekErr
	}
	c.Request.Body = io.NopCloser(storage)

	return &ModelRequest{
		Model: model,
		Group: group,
	}, nil
}

// jsonModelKeyCounter counts top-level model keys while JSON validation reads
// the body. An escaped spelling of "model" occupies at most 32 bytes with quotes.
type jsonModelKeyCounter struct {
	depth        int
	rootObject   bool
	inString     bool
	escaped      bool
	expectingKey bool
	isKey        bool
	key          [32]byte
	keyLen       int
	count        int
}

func (c *jsonModelKeyCounter) Write(data []byte) (int, error) {
	for _, current := range data {
		if c.inString {
			if c.isKey {
				if c.keyLen < len(c.key) {
					c.key[c.keyLen] = current
				}
				c.keyLen++
			}
			if c.escaped {
				c.escaped = false
				continue
			}
			if current == '\\' {
				c.escaped = true
				continue
			}
			if current != '"' {
				continue
			}
			c.inString = false
			if c.isKey {
				var key string
				if c.keyLen <= len(c.key) && common.Unmarshal(c.key[:c.keyLen], &key) == nil && key == "model" {
					c.count++
				}
				c.expectingKey = false
				c.isKey = false
			}
			continue
		}
		switch current {
		case '"':
			c.inString = true
			c.isKey = c.rootObject && c.depth == 1 && c.expectingKey
			if c.isKey {
				c.key[0], c.keyLen = '"', 1
			}
		case '{':
			c.depth++
			if c.depth == 1 {
				c.rootObject, c.expectingKey = true, true
			}
		case '[':
			c.depth++
		case '}', ']':
			c.depth--
		case ',':
			if c.depth == 1 {
				c.expectingKey = true
			}
		}
	}
	return len(data), nil
}

func getJSONStringValue(result ojson.Result, field string) (string, error) {
	if !result.Exists() || result.Type == ojson.Null {
		return "", nil
	}
	if result.Type != ojson.String {
		return "", fmt.Errorf("field %s must be a string", field)
	}
	return result.String(), nil
}

// ExtractRequestedResolution 从任务提交体中解析用户要求的分辨率，作为选路的
// (渠道 × 模型 × 分辨率) 能力矩阵输入。覆盖官方协议顶层 resolution、万相官方
// parameters.resolution 与统一视频协议 metadata.resolution 三种来源；都缺失
// （走上游默认档）或非 JSON 请求体时返回空串，表示不按分辨率过滤。
func ExtractRequestedResolution(c *gin.Context) string {
	bodyStorage, err := common.GetBodyStorage(c)
	if err != nil {
		return ""
	}
	var probe struct {
		Resolution string         `json:"resolution"`
		Metadata   map[string]any `json:"metadata"`
		Parameters *struct {
			Resolution string `json:"resolution"`
		} `json:"parameters"`
	}
	decodeErr := common.DecodeJson(bodyStorage, &probe)
	// 读后复位，保证下游直接读 c.Request.Body 时仍拿到完整请求体
	if _, seekErr := bodyStorage.Seek(0, io.SeekStart); seekErr == nil {
		c.Request.Body = io.NopCloser(bodyStorage)
	}
	if decodeErr != nil {
		return ""
	}
	res := strings.TrimSpace(probe.Resolution)
	if res == "" && probe.Parameters != nil {
		res = strings.TrimSpace(probe.Parameters.Resolution)
	}
	if res == "" {
		if metaRes, ok := probe.Metadata["resolution"].(string); ok {
			res = strings.TrimSpace(metaRes)
		}
	}
	return strings.ToLower(res)
}

func getModelRequest(c *gin.Context) (*ModelRequest, bool, error) {
	var modelRequest ModelRequest
	shouldSelectChannel := true
	var err error
	if modelName := c.GetString("resolved_task_model"); modelName != "" {
		modelRequest.Model = modelName
	} else if strings.Contains(c.Request.URL.Path, "/mj/") {
		relayMode := relayconstant.Path2RelayModeMidjourney(c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeMidjourneyTaskFetch ||
			relayMode == relayconstant.RelayModeMidjourneyTaskFetchByCondition ||
			relayMode == relayconstant.RelayModeMidjourneyNotify ||
			relayMode == relayconstant.RelayModeMidjourneyTaskImageSeed {
			shouldSelectChannel = false
		} else {
			midjourneyRequest := taskdto.MidjourneyRequest{}
			err = common.UnmarshalBodyReusable(c, &midjourneyRequest)
			if err != nil {
				return nil, false, err
			}
			midjourneyModel, mjErr, success := service.GetMjRequestModel(relayMode, &midjourneyRequest)
			if mjErr != nil {
				return nil, false, fmt.Errorf("%s", mjErr.Description)
			}
			if midjourneyModel == "" {
				if !success {
					return nil, false, fmt.Errorf("%s", i18n.T(c, i18n.MsgDistributorInvalidParseModel))
				} else {
					// task fetch, task fetch by condition, notify
					shouldSelectChannel = false
				}
			}
			modelRequest.Model = midjourneyModel
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos/") && strings.HasSuffix(c.Request.URL.Path, "/remix") {
		relayMode := relayconstant.RelayModeVideoSubmit
		c.Set("relay_mode", relayMode)
		shouldSelectChannel = false
	} else if strings.Contains(c.Request.URL.Path, "/v1/videos") {
		//curl https://api.openai.com/v1/videos \
		//  -H "Authorization: Bearer $OPENAI_API_KEY" \
		//  -F "model=sora-2" \
		//  -F "prompt=A calico cat playing a piano on stage"
		//	-F input_reference="@image.jpg"
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			relayMode = relayconstant.RelayModeVideoSubmit
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			if req != nil {
				modelRequest.Model = req.Model
			}
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		c.Set("relay_mode", relayMode)
	} else if strings.HasPrefix(c.Request.URL.Path, "/api/v3/contents/generations/tasks") {
		// 火山方舟官方协议透传路径：创建从请求体提取模型；列表从 filter.model
		// 提取可选过滤；单任务查询和 DELETE 从当前用户任务回填模型，均不重新选路。
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			modelRequest.Model = req.Model
			relayMode = relayconstant.RelayModeVideoSubmit
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			if c.Param("task_id") == "" {
				modelRequest.Model = strings.TrimSpace(c.Query("filter.model"))
			} else {
				modelRequest.Model = getTaskOriginModelName(c)
			}
		} else if c.Request.Method == http.MethodDelete {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		c.Set("relay_mode", relayMode)
	} else if strings.HasPrefix(c.Request.URL.Path, "/api/v1/services/aigc/video-generation/video-synthesis") ||
		strings.HasPrefix(c.Request.URL.Path, "/api/v1/tasks/") {
		// 阿里 DashScope 万相官方协议透传路径：提交从请求体提取模型；
		// 单任务查询从当前用户任务回填模型，不重新选路。
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			modelRequest.Model = req.Model
			relayMode = relayconstant.RelayModeVideoSubmit
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		c.Set("relay_mode", relayMode)
	} else if strings.Contains(c.Request.URL.Path, "/v1/video/generations") ||
		strings.Contains(c.Request.URL.Path, "/pg/video/generations") {
		relayMode := relayconstant.RelayModeUnknown
		if c.Request.Method == http.MethodPost {
			req, err := getModelFromRequest(c)
			if err != nil {
				return nil, false, err
			}
			modelRequest.Model = req.Model
			relayMode = relayconstant.RelayModeVideoSubmit
		} else if c.Request.Method == http.MethodGet {
			relayMode = relayconstant.RelayModeVideoFetchByID
			shouldSelectChannel = false
			modelRequest.Model = getTaskOriginModelName(c)
		}
		if _, ok := c.Get("relay_mode"); !ok {
			c.Set("relay_mode", relayMode)
		}
	} else if strings.HasPrefix(c.Request.URL.Path, "/pg/files/upload") {
		// File upload uses multipart/form-data, read model from query parameter
		modelRequest.Model = c.Query("model")
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1beta/models/") || strings.HasPrefix(c.Request.URL.Path, "/v1/models/") {
		// Gemini API 路径处理: /v1beta/models/gemini-2.0-flash:generateContent
		relayMode := relayconstant.RelayModeGemini
		modelName := extractModelNameFromGeminiPath(c.Request.URL.Path)
		if modelName != "" {
			modelRequest.Model = modelName
		}
		c.Set("relay_mode", relayMode)
	} else if !strings.HasPrefix(c.Request.URL.Path, "/v1/audio/transcriptions") && !strings.Contains(c.Request.Header.Get("Content-Type"), "multipart/form-data") {
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest.Model = req.Model
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/realtime") {
		//wss://api.openai.com/v1/realtime?model=gpt-4o-realtime-preview-2024-10-01
		modelRequest.Model = c.Query("model")
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/moderations") {
		if modelRequest.Model == "" {
			modelRequest.Model = "text-moderation-stable"
		}
	}
	if strings.HasSuffix(c.Request.URL.Path, "embeddings") {
		if modelRequest.Model == "" {
			modelRequest.Model = c.Param("model")
		}
	}
	// The routing name is also the billing name, so a model named in the body
	// must not replace it: DeepSeek ignores that field.
	if strings.HasPrefix(c.Request.URL.Path, "/v1/tools/search") {
		modelRequest.Model = constant.DeepSeekSearchModel
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1/tools/fetch") {
		modelRequest.Model = constant.DeepSeekFetchModel
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/images/generations") {
		modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "dall-e")
	} else if strings.HasPrefix(c.Request.URL.Path, "/v1/images/edits") {
		//modelRequest.Model = common.GetStringIfEmpty(c.PostForm("model"), "gpt-image-1")
		contentType := c.ContentType()
		if slices.Contains([]string{gin.MIMEPOSTForm, gin.MIMEMultipartPOSTForm}, contentType) {
			req, err := getModelFromRequest(c)
			if err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
		}
	}
	if strings.HasPrefix(c.Request.URL.Path, "/v1/audio") {
		relayMode := relayconstant.RelayModeAudioSpeech
		if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/speech") {

			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "tts-1")
		} else if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/translations") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranslation
		} else if strings.HasPrefix(c.Request.URL.Path, "/v1/audio/transcriptions") {
			// 先尝试从请求读取
			if req, err := getModelFromRequest(c); err == nil && req.Model != "" {
				modelRequest.Model = req.Model
			}
			modelRequest.Model = common.GetStringIfEmpty(modelRequest.Model, "whisper-1")
			relayMode = relayconstant.RelayModeAudioTranscription
		}
		c.Set("relay_mode", relayMode)
	}
	// playground 对话与图片生成：模型名和分组都从 body 读取
	if strings.HasPrefix(c.Request.URL.Path, "/pg/chat/completions") ||
		strings.HasPrefix(c.Request.URL.Path, "/pg/images/generations") {
		req, err := getModelFromRequest(c)
		if err != nil {
			return nil, false, err
		}
		modelRequest.Model = req.Model
		modelRequest.Group = req.Group
		common.SetContextKey(c, constant.ContextKeyTokenGroup, modelRequest.Group)
	}

	return &modelRequest, shouldSelectChannel, nil
}

// TokenModelLimitAllows reports whether a token model-limit map authorizes
// model. Exact name, wildcard-normalized name, and routing-normalized name
// (modifiers and legacy aliases stripped) are all accepted. The Responses
// WebSocket relay shares this rule so both transports admit the same names.
func TokenModelLimitAllows(limit map[string]bool, model string) bool {
	if limit[model] {
		return true
	}
	if formatted := ratio_setting.FormatMatchingModelName(model); limit[formatted] {
		return true
	}
	return limit[ratio_setting.RoutingMatchModelName(model)]
}

// 修复 #4834: GET /v1/video/generations/:task_id && /v1/video/:task_id 此前不解析 model，
// 当 token 启用「可用模型限制」时，下游 modelLimitEnable 校验会因
// modelRequest.Model 为空而误报 "This token has no access to model"。
// 从已存储的任务记录中回填 OriginModelName 即可让校验走在正确的模型上。
func getTaskOriginModelName(c *gin.Context) string {
	taskId := c.Param("task_id")
	if taskId == "" {
		return ""
	}

	userId := c.GetInt("id")
	if task, exist, err := model.GetByTaskId(userId, taskId); err == nil && exist && task != nil {
		return task.Properties.OriginModelName
	}
	return ""
}

func SetupContextForSelectedChannel(c *gin.Context, channel *model.Channel, modelName string) *types.NewAPIError {
	c.Set("original_model", modelName) // for retry
	expectedPlugin := c.GetString("expected_task_plugin_key")
	if channel == nil {
		logTaskPluginChannelDecision(c, nil, modelName, "channel_rejected", "nil_channel")
		return types.NewError(errors.New("channel is nil"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	if expectedPlugin != "" && !channelMatchesExpectedTaskPlugin(c, channel, expectedPlugin) {
		logTaskPluginChannelDecision(c, channel, modelName, "channel_rejected", "identity_mismatch")
		return types.NewError(
			errors.New("selected channel does not match the pinned task plugin"),
			types.ErrorCodeGetChannelFailed,
			types.ErrOptionWithSkipRetry(),
		)
	}
	if index, matched := pinnedEndpointCandidateForChannel(c, channel, expectedPlugin); matched {
		previousPlugin := ""
		var selected *jsplugin.LoadedPlugin
		var generation *jsplugin.RoutingGeneration
		if value, exists := c.Get(jsplugin.ContextKeyPinnedEndpoint); exists {
			if pinned, ok := value.(jsplugin.PinnedEndpoint); ok && index < len(pinned.Candidates) && pinned.Candidates[index].Plugin != pinned.Plugin {
				candidate := pinned.Candidates[index]
				previousPlugin, selected, generation = pinned.Plugin.Meta.Key, candidate.Plugin, pinned.Generation
				pinned.Plugin = candidate.Plugin
				pinned.Protocol = candidate.Protocol
				pinned.Operation = candidate.Operation
				c.Set(jsplugin.ContextKeyPinnedEndpoint, pinned)
			}
		} else if value, exists := c.Get(jsplugin.ContextKeyPinnedRoute); exists {
			if pinned, ok := value.(jsplugin.PinnedRoute); ok && pinned.Plugin != nil && pinned.Candidates[index].Plugin != pinned.Plugin {
				candidate := pinned.Candidates[index]
				previousPlugin, selected, generation = pinned.Plugin.Meta.Key, candidate.Plugin, pinned.Generation
				pinned.Plugin = candidate.Plugin
				pinned.Route = candidate.Route
				c.Set(jsplugin.ContextKeyPinnedRoute, pinned)
			}
		}
		if selected != nil {
			c.Set(jsplugin.ContextKeyPinnedPlugin, jsplugin.PinnedPlugin{Generation: generation, Plugin: selected})
			c.Set("expected_task_plugin_key", selected.Meta.Key)
			c.Set("task_plugin_key", selected.Meta.Key)
			c.Set("platform", selected.Meta.Key)
			logger.LogDebug(
				c,
				"task_plugin subsystem=endpoint event=provider_selected generation=%d previous_plugin=%q plugin=%q model=%q channel_id=%d channel_type=%d",
				generation.Number,
				previousPlugin,
				selected.Meta.Key,
				modelName,
				channel.Id,
				channel.Type,
			)
		}
	}
	common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
	common.SetContextKey(c, constant.ContextKeyChannelName, channel.Name)
	common.SetContextKey(c, constant.ContextKeyChannelType, channel.Type)
	common.SetContextKey(c, constant.ContextKeyChannelCreateTime, channel.CreatedTime)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, channel.GetSetting())
	otherSettings := channel.GetOtherSettings()
	// An ordinary request on a task plugin channel runs on the relay routes of
	// its plugin, pinned for the request like a task relay pins its plugin.
	var providerPlugin any
	if channel.Type == constant.ChannelTypeTaskPlugin && c.GetString("expected_task_plugin_key") == "" {
		generation := jsplugin.DefaultRegistry.Generation()
		if plugin, ok := generation.Get(channel.GetSetting().TaskPluginKey); ok && plugin.Meta.HasProviderPart() {
			providerPlugin = jsplugin.PinnedPlugin{Generation: generation, Plugin: plugin}
			otherSettings.AdvancedCustom = plugin.Meta.ChannelRelayConfig(plugin.ChannelConfigFor(otherSettings.PluginConfig), otherSettings.PluginRoutes)
		}
	}
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, otherSettings)
	common.SetContextKey(c, constant.ContextKeyProviderPlugin, providerPlugin)
	switch channel.Type {
	case constant.ChannelTypeTaskPlugin:
		c.Set("task_plugin_key", channel.GetSetting().TaskPluginKey)
	case constant.ChannelTypeNewAPI:
		// The bound plugin verified above executes; ordinary requests through
		// the same gateway channel carry no pinned plugin.
		if executing := c.GetString("expected_task_plugin_key"); executing != "" {
			c.Set("task_plugin_key", executing)
		}
	}
	logTaskPluginChannelDecision(c, channel, modelName, "channel_selected", "")
	paramOverride := channel.GetParamOverride()
	headerOverride := channel.GetHeaderOverride()
	if mergedParam, applied := service.ApplyChannelAffinityOverrideTemplate(c, paramOverride); applied {
		paramOverride = mergedParam
	}
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, paramOverride)
	common.SetContextKey(c, constant.ContextKeyChannelHeaderOverride, headerOverride)
	if nil != channel.OpenAIOrganization && *channel.OpenAIOrganization != "" {
		common.SetContextKey(c, constant.ContextKeyChannelOrganization, *channel.OpenAIOrganization)
	}
	common.SetContextKey(c, constant.ContextKeyChannelAutoBan, channel.GetAutoBan())
	common.SetContextKey(c, constant.ContextKeyChannelModelMapping, channel.GetModelMapping())
	common.SetContextKey(c, constant.ContextKeyChannelStatusCodeMapping, channel.GetStatusCodeMapping())

	key, index, newAPIError := channel.GetNextEnabledKey()
	if newAPIError != nil {
		return newAPIError
	}
	if channel.ChannelInfo.IsMultiKey {
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, true)
		common.SetContextKey(c, constant.ContextKeyChannelMultiKeyIndex, index)
	} else {
		// 必须设置为 false，否则在重试到单个 key 的时候会导致日志显示错误
		common.SetContextKey(c, constant.ContextKeyChannelIsMultiKey, false)
	}
	// c.Request.Header.Set("Authorization", fmt.Sprintf("Bearer %s", key))
	common.SetContextKey(c, constant.ContextKeyChannelKey, key)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, channel.GetBaseURL())

	common.SetContextKey(c, constant.ContextKeySystemPromptOverride, false)

	// TODO: api_version统一
	switch channel.Type {
	case constant.ChannelTypeAzure:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeVertexAi:
		c.Set("region", channel.Other)
	case constant.ChannelTypeXunfei:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeGemini:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeAli:
		c.Set("plugin", channel.Other)
	case constant.ChannelCloudflare:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeMokaAI:
		c.Set("api_version", channel.Other)
	case constant.ChannelTypeCoze:
		c.Set("bot_id", channel.Other)
	}
	return nil
}

// extractModelNameFromGeminiPath 从 Gemini API URL 路径中提取模型名
// 输入格式: /v1beta/models/gemini-2.0-flash:generateContent
// 输出: gemini-2.0-flash
func extractModelNameFromGeminiPath(path string) string {
	// 查找 "/models/" 的位置
	modelsPrefix := "/models/"
	modelsIndex := strings.Index(path, modelsPrefix)
	if modelsIndex == -1 {
		return ""
	}

	// 从 "/models/" 之后开始提取
	startIndex := modelsIndex + len(modelsPrefix)
	if startIndex >= len(path) {
		return ""
	}

	// 查找 ":" 的位置，模型名在 ":" 之前
	colonIndex := strings.Index(path[startIndex:], ":")
	if colonIndex == -1 {
		// 如果没有找到 ":"，返回从 "/models/" 到路径结尾的部分
		return path[startIndex:]
	}

	// 返回模型名部分
	return path[startIndex : startIndex+colonIndex]
}
