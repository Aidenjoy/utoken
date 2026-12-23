package middleware

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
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

// Distribute 根据请求模型、分组和密钥权限选择渠道，写入转发上下文；校验失败时中止请求。
func Distribute() func(c *gin.Context) {
	return func(c *gin.Context) {
		var channel *model.Channel
		channelId, ok := common.GetContextKey(c, constant.ContextKeyTokenSpecificChannelId)
		if (strings.HasPrefix(c.Request.URL.Path, "/api/v3/contents/generations/tasks") || strings.HasPrefix(c.Request.URL.Path, "/api/v1/tasks/")) && c.Request.Method != http.MethodPost {
			// 查询、列表和删除都使用 tasks 表保存的原渠道，不能因视频 Key 当前
			// 改绑到其他渠道而误选渠道或阻断读取；删除处理器会自行加载原渠道。
			ok = false
		}
		modelRequest, shouldSelectChannel, err := getModelRequest(c)
		if err != nil {
			abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
			return
		}
		// 代理商授权模型白名单：与下面的令牌级模型限制同构，只是作用在用户维度。
		// 放在「令牌指定渠道」与「自动选渠道」两条路径之前，避免令牌绑定到某渠道后绕过白名单。
		if agentModelForbidden(c, modelRequest.Model) {
			return
		}
		if ok {
			id, err := strconv.Atoi(channelId.(string))
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidChannelId))
				return
			}
			channel, err = model.GetChannelById(id, true)
			if err != nil {
				abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidChannelId))
				return
			}
			if channel.Status != common.ChannelStatusEnabled {
				abortWithOpenAiMessage(c, http.StatusForbidden, i18n.T(c, i18n.MsgDistributorChannelDisabled))
				return
			}
		} else {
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
				matchName := ratio_setting.FormatMatchingModelName(modelRequest.Model) // match gpts & thinking-*
				if _, ok := tokenModelLimit[matchName]; !ok {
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
						usingGroup = playgroundRequest.Group
						common.SetContextKey(c, constant.ContextKeyUsingGroup, usingGroup)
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
				requiredResolution := ""
				if c.GetInt("relay_mode") == relayconstant.RelayModeVideoSubmit {
					requiredResolution = ExtractRequestedResolution(c)
				}

				autoRouteVideoKey := false
				if isVideoSubmitPath(c.Request.URL.Path) && c.Request.Method == http.MethodPost {
					// 步骤1：仅未绑定的通用 Key 可自动选路，视频专用 Key 仍须通过模型、档位和绑定校验。
					boundChannelId := 0
					if c.GetInt("token_id") > 0 {
						if validationErr := validateVideoTokenRequest(c, modelRequest.Model, requiredResolution); validationErr != nil {
							abortWithOpenAiMessage(c, http.StatusBadRequest, validationErr.Error())
							return
						}
						boundChannelId = c.GetInt("token_channel_id")
						autoRouteVideoKey = c.GetString("token_key_type") == "" && boundChannelId == 0
						if boundChannelId <= 0 && !autoRouteVideoKey {
							abortWithOpenAiMessage(c, http.StatusBadRequest, service.ErrTokenChannelBindingRequired.Error())
							return
						}
					}

					// 步骤2：已绑定的 Key 始终锁定原渠道，渠道不可用时不能自动改派。
					if boundChannelId > 0 {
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
						// 未绑定通用 Key 和体验页都先校验素材归属，引用的素材锁定本次请求及重试。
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
							// 素材已锁定渠道，不再经过自动选路的协议和分辨率过滤。
							if autoRouteVideoKey && c.Request.URL.Path == constant.WanVideoSubmitPath && !channel.SupportsWanVideoSubmit() {
								abortWithOpenAiMessage(c, http.StatusBadRequest, "引用素材所属渠道不支持万相官方视频接口")
								return
							}
							if autoRouteVideoKey && !model.ChannelSupportsResolution(lockedChannelId, modelRequest.Model, requiredResolution) {
								abortWithOpenAiMessage(c, http.StatusBadRequest, fmt.Sprintf("引用素材所属渠道不支持模型 %s 的 %s 分辨率", modelRequest.Model, requiredResolution))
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

				// 步骤3：未锁定素材的通用 Key 直接按分辨率、优先级和权重选路，避免亲和缓存跳过能力过滤。
				if channel == nil && !autoRouteVideoKey {
					if preferredChannelID, found := service.GetPreferredChannelByAffinity(c, modelRequest.Model, usingGroup); found {
						affinityUsable := false
						preferred, err := model.CacheGetChannel(preferredChannelID)
						if err == nil && preferred != nil && preferred.Status == common.ChannelStatusEnabled &&
							channelSupportsRequestPath(preferred, c.Request.URL.Path) {
							if usingGroup == "auto" {
								userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
								autoGroups := service.GetUserAutoGroup(userGroup)
								for _, g := range autoGroups {
									if model.IsChannelEnabledForGroupModel(g, modelRequest.Model, preferred.Id) {
										selectGroup = g
										common.SetContextKey(c, constant.ContextKeyAutoGroup, g)
										channel = preferred
										affinityUsable = true
										service.MarkChannelAffinityUsed(c, g, preferred.Id)
										break
									}
								}
							} else if model.IsChannelEnabledForGroupModel(usingGroup, modelRequest.Model, preferred.Id) {
								channel = preferred
								selectGroup = usingGroup
								affinityUsable = true
								service.MarkChannelAffinityUsed(c, usingGroup, preferred.Id)
							}
						}
						if !affinityUsable && !service.ShouldKeepChannelAffinityOnChannelDisabled() {
							service.ClearCurrentChannelAffinityCache(c)
						}
					}
				}

				if channel == nil {
					channel, selectGroup, err = service.CacheGetRandomSatisfiedChannel(&service.RetryParam{
						Ctx:                c,
						ModelName:          modelRequest.Model,
						TokenGroup:         usingGroup,
						RequestPath:        c.Request.URL.Path,
						RequiredResolution: requiredResolution,
						Retry:              common.GetPointer(0),
					})
					if err != nil {
						showGroup := usingGroup
						if usingGroup == "auto" {
							showGroup = fmt.Sprintf("auto(%s)", selectGroup)
						}
						message := i18n.T(c, i18n.MsgDistributorGetChannelFailed, map[string]any{"Group": showGroup, "Model": modelRequest.Model, "Error": err.Error()})
						// 如果错误，但是渠道不为空，说明是数据库一致性问题
						//if channel != nil {
						//	common.SysError(fmt.Sprintf("渠道不存在：%d", channel.Id))
						//	message = "数据库一致性已被破坏，请联系管理员"
						//}
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, message, types.ErrorCodeModelNotFound)
						return
					}
					if channel == nil {
						if requiredResolution != "" {
							abortWithOpenAiMessage(c, http.StatusServiceUnavailable, i18n.T(c, i18n.MsgDistributorNoChannelForResolution, map[string]any{"Group": usingGroup, "Model": modelRequest.Model, "Resolution": requiredResolution}), types.ErrorCodeModelNotFound)
							return
						}
						abortWithOpenAiMessage(c, http.StatusServiceUnavailable, i18n.T(c, i18n.MsgDistributorNoAvailableChannel, map[string]any{"Group": usingGroup, "Model": modelRequest.Model}), types.ErrorCodeModelNotFound)
						return
					}
					if autoRouteVideoKey {
						common.SysLog(fmt.Sprintf("[TokenChannel] auto-selected video channel %d (group=%s, model=%q, resolution=%q, user=%d, token=%d)",
							channel.Id, selectGroup, modelRequest.Model, requiredResolution, c.GetInt("id"), c.GetInt("token_id")))
					}
				}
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

		// 平台选路字段（group、channel_id）只用于网关自身选渠道：选路已全部完成，
		// 必须在这里从请求体里删掉，否则透传型适配器会把它们原样发给上游，
		// 既因多余参数被上游拒绝，也把平台内部分组与渠道信息泄露出去。
		if err := common.StripPlatformRoutingFieldsFromRequest(c); err != nil {
			abortWithOpenAiMessage(c, http.StatusBadRequest, i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
			return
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

// getModelFromRequest 从请求中读取模型信息
// 根据 Content-Type 自动处理：
// - application/json
// - application/x-www-form-urlencoded
// - multipart/form-data
func getModelFromRequest(c *gin.Context) (*ModelRequest, error) {
	if strings.HasPrefix(c.Request.Header.Get("Content-Type"), "application/json") {
		modelRequest, err := getModelFromJSONBody(c)
		if err != nil {
			return nil, errors.New(i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
		}
		return modelRequest, nil
	}

	var modelRequest ModelRequest
	err := common.UnmarshalBodyReusable(c, &modelRequest)
	if err != nil {
		return nil, errors.New(i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()}))
	}
	return &modelRequest, nil
}

func getModelFromJSONBody(c *gin.Context) (*ModelRequest, error) {
	storage, err := common.GetBodyStorage(c)
	if err != nil {
		return nil, err
	}
	requestBody, err := storage.Bytes()
	if err != nil {
		return nil, err
	}
	if !gjson.ValidBytes(requestBody) {
		return nil, errors.New("invalid JSON request body")
	}

	values := gjson.GetManyBytes(requestBody, "model", "group")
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

func getJSONStringValue(result gjson.Result, field string) (string, error) {
	if !result.Exists() || result.Type == gjson.Null {
		return "", nil
	}
	if result.Type != gjson.String {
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
	if strings.Contains(c.Request.URL.Path, "/mj/") {
		relayMode := relayconstant.Path2RelayModeMidjourney(c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeMidjourneyTaskFetch ||
			relayMode == relayconstant.RelayModeMidjourneyTaskFetchByCondition ||
			relayMode == relayconstant.RelayModeMidjourneyNotify ||
			relayMode == relayconstant.RelayModeMidjourneyTaskImageSeed {
			shouldSelectChannel = false
		} else {
			midjourneyRequest := dto.MidjourneyRequest{}
			err = common.UnmarshalBodyReusable(c, &midjourneyRequest)
			if err != nil {
				return nil, false, errors.New(i18n.T(c, i18n.MsgDistributorInvalidMidjourney, map[string]any{"Error": err.Error()}))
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
	} else if strings.Contains(c.Request.URL.Path, "/suno/") {
		relayMode := relayconstant.Path2RelaySuno(c.Request.Method, c.Request.URL.Path)
		if relayMode == relayconstant.RelayModeSunoFetch ||
			relayMode == relayconstant.RelayModeSunoFetchByID {
			shouldSelectChannel = false
		} else {
			modelName := service.CoverTaskActionToModelName(constant.TaskPlatformSuno, c.Param("action"))
			modelRequest.Model = modelName
		}
		c.Set("platform", string(constant.TaskPlatformSuno))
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
	} else if strings.HasPrefix(c.Request.URL.Path, constant.WanVideoSubmitPath) ||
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

	if strings.HasPrefix(c.Request.URL.Path, "/v1/responses/compact") && modelRequest.Model != "" {
		modelRequest.Model = ratio_setting.WithCompactModelSuffix(modelRequest.Model)
	}
	return &modelRequest, shouldSelectChannel, nil
}

// 修复 #4834: GET /v1/video/generations/:task_id && /v1/video/:task_id 此前不解析 model，
// 当 token 启用「可用模型限制」时，下游 modelLimitEnable 校验会因
// modelRequest.Model 为空而误报 "This token has no access to model"。
// 从已存储的任务记录中回填 OriginModelName 即可让校验走在正确的模型上。
func getTaskOriginModelName(c *gin.Context) string {
	taskId := c.Param("task_id")
	if taskId == "" {
		// jimeng adapter
		taskId = c.GetString("task_id")
	}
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
	if channel == nil {
		return types.NewError(errors.New("channel is nil"), types.ErrorCodeGetChannelFailed, types.ErrOptionWithSkipRetry())
	}
	common.SetContextKey(c, constant.ContextKeyChannelId, channel.Id)
	common.SetContextKey(c, constant.ContextKeyChannelName, channel.Name)
	common.SetContextKey(c, constant.ContextKeyChannelType, channel.Type)
	common.SetContextKey(c, constant.ContextKeyChannelCreateTime, channel.CreatedTime)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, channel.GetSetting())
	common.SetContextKey(c, constant.ContextKeyChannelOtherSetting, channel.GetOtherSettings())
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
