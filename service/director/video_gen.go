package director

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/QuantumNous/new-api/service"
)

// VideoGenRequest 复用渠道视频字段，导演项目额外解析提示词里的本人素材引用。
type VideoGenRequest service.ChannelVideoRequest

// VideoGenerationService 根据提交时的服务快照选择视频协议，负责提交、轮询和取消。
type VideoGenerationService struct{}

// 云大师任务号用于查询和取消的单个路径段，长度不能超过已存任务号列。
var channelTaskID = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.:-]{0,190}$`)
var errVideoInput = errors.New("视频参数或引用素材无效")
var errVideoSubmissionStopped = errors.New("视频任务已不处于待提交状态")
var errVideoSubmissionCheck = errors.New("无法确认视频任务状态，未提交")

// SubmitVideoTask 按服务版本选择协议并仅提交一次。排队期间渠道发生换钥时拒绝过期的新提交。
func (s *VideoGenerationService) SubmitVideoTask(cfg directorCallConfig, req VideoGenRequest) (string, error) {
	if err := req.attachPromptAssets(cfg.UserID); err != nil {
		return "", fmt.Errorf("%w（%w）", errVideoInput, err)
	}

	// 步骤1：渠道只接受服务端映射后的实际型号。旧服务继续使用原来的统一视频协议。
	path := "/v1/video/generations"
	var body map[string]any
	if cfg.ServiceID == model.ChannelServiceID {
		current, err := model.CreativeModelServiceConfig(cfg.UserID, cfg.ServiceID)
		if err != nil || current.CredentialVersion != cfg.CredentialVersion || current.BaseURL != cfg.BaseURL {
			return "", fmt.Errorf("%w（渠道配置已变更，请重新提交）", errVideoInput)
		}
		cfg.APIKey = current.APIKey
		path = service.ChannelVideoPath
		req.Model = cfg.Model
		watermark := false
		req.Watermark = &watermark
		body, err = service.ChannelVideoRequest(req).Payload()
		if err != nil {
			return "", errVideoInput
		}
	} else {
		body = req.legacyPayload(cfg.Model)
	}

	// 步骤2：不以 HTTP 成功代替受理确认，缺少有效任务号时禁止自动重提。
	var result struct {
		ID    string           `json:"id"`
		Error *json.RawMessage `json:"error"`
	}
	if err := relayPost(cfg, path, body, &result); err != nil {
		return "", err
	}
	if result.ID == "" || cfg.ServiceID == model.ChannelServiceID && !channelTaskID.MatchString(result.ID) {
		if cfg.ServiceID == model.ChannelServiceID && result.Error != nil {
			detail := modelclient.DescribeChannelError(*result.Error, http.StatusOK)
			common.SysLog(fmt.Sprintf("视频受理未确认 gen=%d source_code=%s code=%s", cfg.VideoGenerationID, detail.SourceCode, detail.Code))
			return "", errors.New(detail.Reason)
		}
		return "", errors.New("接口未返回有效任务ID")
	}
	return result.ID, nil
}

// legacyPayload 按旧服务的帧模式生成 images 和 metadata，保留旧部署的字段语义。
func (req VideoGenRequest) legacyPayload(defaultModel string) map[string]any {
	modelName := req.Model
	if modelName == "" {
		modelName = defaultModel
	}
	// 按帧输入推导生成模式，与上游 role 分配规则对应：
	// first_last_frame→images[0]=首帧其余尾帧 / first_frame→全部首帧 / reference→全部参考图
	mode := "text_to_video"
	images := make([]string, 0, 2+len(req.ReferenceImages))
	switch {
	case req.LastFrameURL != "":
		mode = "first_last_frame"
		images = append(images, req.FirstFrameURL, req.LastFrameURL)
	case len(req.ReferenceImages) > 0 || len(req.ReferenceVideos) > 0 || len(req.ReferenceAudio) > 0:
		mode = "reference"
		if req.FirstFrameURL != "" {
			images = append(images, req.FirstFrameURL)
		}
		images = append(images, req.ReferenceImages...)
	case req.FirstFrameURL != "":
		mode = "first_frame"
		images = append(images, req.FirstFrameURL)
	}
	metadata := map[string]any{
		"mode":           mode,
		"generate_audio": req.GenerateAudio == nil || *req.GenerateAudio,
		"n":              1,
		// 火山 Ark 默认给视频盖水印，显式关闭（metadata 透传至上游 watermark 字段）
		"watermark": false,
	}
	if req.Resolution != "" {
		metadata["resolution"] = req.Resolution
	}
	if req.AspectRatio != "" {
		metadata["ratio"] = req.AspectRatio
	}
	if req.Duration > 0 {
		metadata["duration"] = req.Duration
	}
	if len(req.ReferenceVideos) > 0 {
		metadata["video_urls"] = req.ReferenceVideos
	}
	if len(req.ReferenceAudio) > 0 {
		metadata["audio_urls"] = req.ReferenceAudio
	}
	body := map[string]any{
		"model":    modelName,
		"prompt":   req.Prompt,
		"metadata": metadata,
	}
	if len(images) > 0 {
		body["images"] = images
	}
	return body
}

var videoPromptAssetURI = regexp.MustCompile(`asset://[a-zA-Z0-9_-]+`)

// attachPromptAssets 按用户归属把提示词内的素材编号转为引用，出站前再核验渠道和审核状态。
func (r *VideoGenRequest) attachPromptAssets(userID int) error {
	labels := make(map[string]string)
	var assetErr error
	r.Prompt = videoPromptAssetURI.ReplaceAllStringFunc(r.Prompt, func(uri string) string {
		if assetErr != nil {
			return uri
		}
		if label, exists := labels[uri]; exists {
			return label
		}
		ref := strings.TrimPrefix(uri, "asset://")
		var kind string
		if legacy, ok := strings.CutPrefix(ref, "yun-"); ok {
			id, err := strconv.ParseInt(legacy, 10, 64)
			if err == nil {
				if source, err := model.GetSourceAssetById(id); err == nil && source.UserID == userID {
					kind = source.AssetType
				}
			}
		} else if source, err := model.GetSourceAssetByRefId(ref); err == nil && source.UserID == userID {
			kind = source.AssetType
		} else if copies, err := model.GetUserAssetsByAssetIDs(userID, []string{ref}); err == nil && len(copies) != 0 {
			kind = copies[0].AssetType
		}
		var references *[]string
		var label string
		offset := 0
		switch kind {
		case model.AssetTypeImage:
			if r.LastFrameURL != "" {
				assetErr = errors.New("首尾帧模式不能同时使用参考图片")
				return uri
			}
			references, label = &r.ReferenceImages, "参考图"
			if r.FirstFrameURL != "" {
				offset = 1
			}
		case model.AssetTypeVideo:
			references, label = &r.ReferenceVideos, "参考视频"
		case model.AssetTypeAudio:
			references, label = &r.ReferenceAudio, "参考音频"
		default:
			assetErr = errors.New("素材不存在或不可用")
			return uri
		}
		index := slices.Index(*references, uri)
		if index < 0 {
			if len(*references) >= 9 {
				assetErr = errors.New("同类参考素材最多 9 个")
				return uri
			}
			index = len(*references)
			// 同一批次的多个生成任务共用原引用切片，追加时不能写入其他任务的底层数组。
			*references = append(slices.Clip(*references), uri)
		}
		label += strconv.Itoa(index + 1 + offset)
		labels[uri] = label
		return label
	})
	return assetErr
}

// QueryVideoTask 按原协议查询。受管渠道每次重新校验版本、地址和当前密钥，临时不可用时等待下一轮。
func (s *VideoGenerationService) QueryVideoTask(cfg directorCallConfig, taskID string) (string, string, error) {
	channel := cfg.ServiceID == model.ChannelServiceID
	if strings.TrimSpace(taskID) == "" || strings.Contains(taskID, "/") || channel && !channelTaskID.MatchString(taskID) {
		return "failed", "", errors.New("外部任务 ID 无效")
	}
	path := "/v1/video/generations"
	if channel {
		var err error
		cfg, err = resumeVideoConfig(cfg.UserID, cfg.ServiceID, cfg.CredentialVersion, cfg.Model)
		if err != nil {
			return "processing", "", err
		}
		path = service.ChannelVideoPath
	}
	// 兼容通用任务、OpenAI video 与方舟官方协议三种查询响应，以实际返回为准。
	var result struct {
		ID       string            `json:"id"`
		Status   string            `json:"status"` // OpenAI：completed；方舟：succeeded
		Metadata map[string]string `json:"metadata"`
		Content  struct {
			VideoURL string `json:"video_url"`
		} `json:"content"`
		Error *json.RawMessage `json:"error"`
		Data  *struct {
			Status     string `json:"status"` // 通用格式：SUCCESS/FAILURE 等大写枚举
			FailReason string `json:"fail_reason"`
			ResultURL  string `json:"result_url"`
		} `json:"data"`
	}
	if err := relayGet(cfg, path+"/"+url.PathEscape(taskID), &result); err != nil {
		return "processing", "", err
	}
	if channel {
		if result.ID != taskID {
			return "processing", "", errors.New("渠道视频任务编号不匹配")
		}
		switch result.Status {
		case "succeeded":
			if !cfg.validMediaURL(result.Content.VideoURL) {
				return "failed", "", errors.New("渠道未返回有效视频地址")
			}
			return "success", result.Content.VideoURL, nil
		case "failed":
			return "failed", "", cfg.responseFailure(result.Error, "渠道视频生成失败")
		case "cancelled", "canceled":
			return "failed", "", errors.New("渠道视频任务已取消")
		case "expired":
			return "failed", "", errors.New("渠道视频任务已过期")
		default:
			return "processing", "", nil
		}
	}
	// 后台任务格式优先
	if result.Data != nil && result.Data.Status != "" {
		switch {
		case strings.EqualFold(result.Data.Status, "SUCCESS"):
			if result.Data.ResultURL == "" {
				return "failed", "", errors.New("任务成功但未返回视频地址")
			}
			return "success", result.Data.ResultURL, nil
		case strings.EqualFold(result.Data.Status, "FAILURE"), strings.EqualFold(result.Data.Status, "FAILED"):
			msg := result.Data.FailReason
			if msg == "" {
				msg = "任务失败"
			}
			return "failed", "", errors.New(msg)
		default:
			return "processing", "", nil
		}
	}
	// OpenAI video 与方舟官方协议兜底
	switch result.Status {
	case "completed", "succeeded":
		videoURL := result.Metadata["url"]
		if result.Status == "succeeded" {
			videoURL = result.Content.VideoURL
		}
		if videoURL == "" {
			return "failed", "", errors.New("任务成功但未返回视频地址")
		}
		return "success", videoURL, nil
	case "failed":
		msg := "任务失败"
		if result.Error != nil {
			var legacy struct {
				Message string `json:"message"`
			}
			if err := common.Unmarshal(*result.Error, &legacy); err != nil {
				return "processing", "", err
			}
			msg = legacy.Message
		}
		return "failed", "", errors.New(msg)
	default:
		return "processing", "", nil
	}
}

// CancelVideoTask 使用按原任务版本解析的渠道当前密钥或个人服务凭据请求取消，失败时仅停止本地轮询。
func (s *VideoGenerationService) CancelVideoTask(cfg directorCallConfig, taskID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), modelclient.Timeout())
	defer cancel()
	if cfg.ServiceID != model.ChannelServiceID {
		return modelclient.CancelVideo(ctx, cfg.external(), taskID)
	}
	if !channelTaskID.MatchString(taskID) {
		return errors.New("外部任务 ID 无效")
	}
	resp, err := modelclient.Do(ctx, cfg.external(), http.MethodDelete, service.ChannelVideoPath+"/"+url.PathEscape(taskID), nil, "", "")
	if err != nil {
		return err
	}
	return resp.Body.Close()
}

// CancelGeneration 取消一个未完成的视频任务，并明确区分上游取消与本地取消。
// 上游取消成功时两者一致；上游不支持、凭证已吊销或没有外部任务 ID 时只做本地取消，
// 返回的 note 说明外部任务可能仍在执行。
func (s *VideoGenerationService) CancelGeneration(userID, genID int) (upstreamCancelled bool, note string, err error) {
	gen, err := model.GetDirectorVideoGenerationByID(genID)
	if err != nil || gen.UserID != userID {
		return false, "", errors.New("任务不存在")
	}
	if gen.Status != model.DirectorGenStatusPending && gen.Status != model.DirectorGenStatusProcessing {
		return false, "", errors.New("任务已结束，无需取消")
	}

	switch {
	case gen.TaskID == "":
		note = "该任务没有外部任务 ID，外部受理状态未知，仅停止本地轮询；请到模型服务侧核实是否仍会产生任务"
	case gen.SubmissionStatus == model.SubmissionUnknown:
		note = "该任务的外部受理状态未知，仅停止本地轮询；请到模型服务侧核实"
	default:
		cfg, cfgErr := resumeVideoConfig(gen.UserID, gen.ModelServiceID, gen.CredentialVersion, gen.Model)
		switch {
		case cfgErr != nil:
			note = "无法取得该任务的模型服务凭证，仅停止本地轮询；外部任务可能仍在执行"
		default:
			if cancelErr := s.CancelVideoTask(cfg, gen.TaskID); cancelErr != nil {
				common.SysLog(fmt.Sprintf("云导演视频上游取消失败，仅本地取消: genId=%d, error=%T", genID, cancelErr))
				note = "模型服务未接受取消请求，仅停止本地轮询；外部任务可能仍在执行"
			} else {
				upstreamCancelled = true
			}
		}
	}

	now := time.Now().Unix()
	result := model.DB.Model(&model.DirectorVideoGeneration{}).
		Where("id = ? AND user_id = ? AND status IN ?", genID, userID, []string{model.DirectorGenStatusPending, model.DirectorGenStatusProcessing}).
		Updates(map[string]any{
			"status":       model.DirectorGenStatusCancelled,
			"error_msg":    note,
			"completed_at": now,
			"updated_at":   now,
		})
	if result.Error != nil {
		return false, "", result.Error
	}
	if result.RowsAffected == 0 {
		return false, "", errors.New("任务状态已变化，请刷新后重试")
	}
	common.SysLog(fmt.Sprintf("云导演视频任务已取消: genId=%d, upstreamCancelled=%t, note=%s", genID, upstreamCancelled, note))
	return upstreamCancelled, note, nil
}

// ResumeDirectorPolling 恢复中断的视频任务轮询（进程重启后由启动流程调用）：
// 轮询 goroutine 存于内存，重启即丢失，任务会永久停留在 processing。
// 个人服务恢复原凭据，受管渠道只恢复任务标识，在实际轮询时读取统一密钥。
func (s *VideoGenerationService) ResumeDirectorPolling() {
	tasks, err := model.ListPendingDirectorVideoGenerations()
	if err != nil || len(tasks) == 0 {
		return
	}
	common.SysLog(fmt.Sprintf("云导演发现中断的视频任务，尝试恢复轮询: count=%d", len(tasks)))
	for _, t := range tasks {
		if t.StoryboardID == nil || t.UserID <= 0 {
			continue
		}
		if t.TaskID == "" {
			// 提交中断且没有外部任务 ID：外部可能已受理，禁止盲目重提
			markVideoSubmissionUnresolved(t.ID, "视频提交在服务重启时中断，外部受理状态未知，请核查后重新提交")
			continue
		}
		cfg := directorCallConfig{UserID: t.UserID, ServiceID: t.ModelServiceID, CredentialVersion: t.CredentialVersion, Model: t.Model}
		if t.ModelServiceID != model.ChannelServiceID {
			cfg, err = resumeVideoConfig(t.UserID, t.ModelServiceID, t.CredentialVersion, t.Model)
			if err != nil {
				markVideoGenFailed(t.ID, err)
				continue
			}
		}
		common.SysLog(fmt.Sprintf("云导演恢复视频任务轮询: genId=%d", t.ID))
		projectID := 0
		if t.ProjectID != nil {
			projectID = *t.ProjectID
		}
		go s.pollVideoTask(t.ID, cfg, t.TaskID, *t.StoryboardID, t.UserID, projectID)
	}
}

// resumeVideoConfig 按任务落库的服务与版本恢复调用上下文，渠道换钥后仍须匹配提交时的完整地址。
func resumeVideoConfig(userID, serviceID, version int, modelName string) (directorCallConfig, error) {
	resolved, err := model.ResolveCreativeModelSnapshot(userID, serviceID, version, modelName)
	if err != nil {
		return directorCallConfig{}, err
	}
	return directorCallConfig{
		UserID: userID, ServiceID: resolved.ServiceID, CredentialVersion: resolved.CredentialVersion,
		BaseURL: resolved.BaseURL, APIKey: resolved.APIKey, Model: resolved.Model,
	}, nil
}

// ============ 生成入口 ============

// MaxStoryboardVideos 与视频工厂一次可选择的最大生成数一致，限制排队任务数量。
const MaxStoryboardVideos = 8

// SubmitStoryboardVideo 提交分镜图生视频任务（后台轮询回写）。
// customPrompt/aspectRatio/resolution/duration 非空时覆盖默认值；count>1 时提交多个任务。
// frameMode：first_last 首尾帧（默认，尾帧取下一镜头图片）/ reference 参考生成（当前镜头图与 @ 引用均作参考图，兼容旧值 first）；
// 末镜头或下一镜头无图时首尾帧自动降级为仅首帧锚定
func (s *VideoGenerationService) SubmitStoryboardVideo(userID, storyboardID int, customPrompt, aspectRatio, resolution string, duration, count int, frameMode string) (int, error) {
	// 步骤1：确认分镜归属和渠道能力，规格不符时不更新提示词或新建异步任务。
	if count < 0 || count > MaxStoryboardVideos {
		return 0, errors.New("视频生成数量超出范围")
	}
	storyboard, err := model.GetDirectorStoryboardByID(storyboardID)
	if err != nil || storyboard.UserID != userID {
		return 0, errors.New("分镜不存在")
	}
	if storyboard.FirstFrameImage == "" {
		return 0, errors.New("该分镜还没有首帧图，请先生成镜头图片")
	}
	cfg, err := getDirectorConfig(userID, "video")
	if err != nil {
		return 0, err
	}
	if cfg.ServiceID == model.ChannelServiceID {
		// 排队和轮询协程只保留受理时的版本和地址，避免长期持有已撤销的密钥。
		cfg.APIKey = ""
		// 批量生成未指定时长时优先取有效镜头时长，旧镜头缺少有效值时沿用渠道默认值。
		if duration == 0 && storyboard.Duration >= 4 && storyboard.Duration <= 15 {
			duration = storyboard.Duration
		}
		spec := service.ChannelVideoRequest{Duration: duration, Resolution: strings.ToLower(strings.TrimSpace(resolution))}
		if err := spec.NormalizeSpec(); err != nil {
			return 0, errors.New("当前渠道仅支持 4–15 秒视频，分辨率可选 480p、720p 或 1080p")
		}
		duration, resolution = spec.Duration, spec.Resolution
	} else if duration <= 0 {
		duration = storyboard.Duration
	}

	// 步骤2：按帧模式准备镜头图片和本人引用，保留可追溯的分镜参数。
	prompt := strings.TrimSpace(customPrompt)
	if prompt == "" {
		prompt = storyboard.VideoPrompt
	} else {
		// 保存用户最后一次编辑的 prompt（原始 token 文本），重新打开弹窗时回显
		storyboard.Update(map[string]any{"video_prompt": prompt})
	}
	if strings.TrimSpace(prompt) == "" {
		return 0, errors.New("该分镜缺少视频运动提示词")
	}
	if count <= 0 {
		count = 1
	}
	// 镜头图引用：存储已全面 TOS 化，图片地址可直接被外部模型服务访问
	frameURL := storyboard.FirstFrameImage
	if strings.HasPrefix(frameURL, localUploadURLPrefix) {
		frameURL, err = toDataURL(frameURL, userID)
		if err != nil {
			return 0, err
		}
	}
	// 帧模式：first_last 首尾帧（默认）/ reference 参考生成（兼容旧值 first）
	useReference := frameMode == "reference" || frameMode == "first"
	// 首尾帧模式：尾帧取同分集内列表序（镜号+ID）下一个已有镜头图片的分镜记录；
	// 同一镜号可有多张镜头图，逐张衔接才能保证视频拼接连贯；末镜头或后续未出图则降级为仅首帧锚定
	lastFrameURL := ""
	lastFrameStored := ""
	if !useReference {
		var next model.DirectorStoryboard
		if model.DB.Where("user_id=?", userID).Where("episode_id = ? AND first_frame_image != '' AND (storyboard_number > ? OR (storyboard_number = ? AND id > ?))",
			storyboard.EpisodeID, storyboard.StoryboardNumber, storyboard.StoryboardNumber, storyboard.ID).
			Order("storyboard_number ASC, id ASC").First(&next).Error == nil {
			lastFrameURL = next.FirstFrameImage
			lastFrameStored = next.FirstFrameImage
			if strings.HasPrefix(lastFrameURL, localUploadURLPrefix) {
				lastFrameURL, err = toDataURL(lastFrameURL, userID)
				if err != nil {
					return 0, err
				}
			}
		}
		// 云大师的首帧和首尾帧模式始终跟随首帧比例，包括表单携带旧画幅的情况。
		if cfg.ServiceID == model.ChannelServiceID || aspectRatio == "" {
			aspectRatio = "adaptive"
		}
	}
	// @ 引用展开：提示词中的 @[kind:x] 标识替换为「参考图N/参考视频N」并收集资产地址。
	// 真正走首尾帧时剔除图片引用：不允许 last_frame 与 reference_image 混用（参考视频不受限）
	var refImages, refVideos []string
	prompt, refImages, refVideos = expandMentionsEx(prompt, lastFrameURL == "", userID)
	// 参考生成模式：当前镜头图作为第一张参考图，不锁定首帧；
	// 镜头图占据参考图1位置，@ 引用的序号需整体后移一位，与模型看到的图片顺序对齐
	reqFirstURL := frameURL
	if useReference {
		prompt = shiftRefIndex(prompt, 1)
		refImages = append([]string{frameURL}, refImages...)
		reqFirstURL = ""
	}
	if aspectRatio == "" {
		aspectRatio = "9:16"
	}

	episode, err := model.GetDirectorEpisodeByID(storyboard.EpisodeID)
	if err != nil || episode.UserID != userID {
		return 0, errors.New("分集不存在")
	}
	projectID := episode.ProjectID
	refImagesJSON := ""
	if len(refImages) > 0 {
		if b, mErr := common.Marshal(refImages); mErr == nil {
			refImagesJSON = string(b)
		}
	}

	// 步骤3：每个任务保存受理时的服务和凭证版本，重启后按原协议查询。
	var lastGenID int
	for i := 0; i < count; i++ {
		gen := &model.DirectorVideoGeneration{
			UserID:             userID,
			StoryboardID:       &storyboardID,
			ProjectID:          &projectID,
			Prompt:             prompt,
			Model:              cfg.Model,
			ReferenceMode:      "first_frame",
			FirstFrameURL:      storyboard.FirstFrameImage,
			LastFrameURL:       lastFrameStored,
			ReferenceImageURLs: refImagesJSON,
			Duration:           duration,
			AspectRatio:        aspectRatio,
			Resolution:         resolution,
			Status:             model.DirectorGenStatusProcessing,
			ModelServiceID:     cfg.ServiceID,
			CredentialVersion:  cfg.CredentialVersion,
			SubmissionStatus:   model.SubmissionDispatching,
		}
		if lastFrameStored != "" {
			gen.ReferenceMode = "first_last_frame"
		} else if useReference {
			gen.ReferenceMode = "reference"
		}
		if err = gen.Insert(); err != nil {
			return lastGenID, err
		}
		lastGenID = gen.ID
		// 并发队列：批量提交时最多同时跑 videoConcurrentLimit 个任务，其余排队等槽位再发送
		go func(genID int) {
			acquireVideoSlot()
			defer releaseVideoSlot()
			submitCfg := cfg
			submitCfg.VideoGenerationID = genID
			submitCfg.VideoSubmission = fmt.Sprintf("director:%d:0", genID)
			// 步骤4。排队期间任务可能已取消，送审素材前先核对任务状态。
			if err := submitCfg.checkVideoSubmission(context.Background()); err != nil {
				markVideoSubmissionFailed(genID, err)
				return
			}
			taskID, subErr := s.SubmitVideoTask(submitCfg, VideoGenRequest{
				Prompt:          prompt,
				FirstFrameURL:   reqFirstURL,
				LastFrameURL:    lastFrameURL,
				ReferenceImages: refImages,
				ReferenceVideos: refVideos,
				Duration:        duration,
				AspectRatio:     aspectRatio,
				Resolution:      resolution,
			})
			if subErr != nil {
				markVideoSubmissionFailed(genID, subErr)
				return
			}
			checkpoint := model.DB.Model(&model.DirectorVideoGeneration{}).Where("id = ? AND status = ?", genID, model.DirectorGenStatusProcessing).
				Updates(map[string]any{"task_id": taskID, "submission_status": model.SubmissionAccepted, "updated_at": time.Now().Unix()})
			if checkpoint.Error != nil || checkpoint.RowsAffected != 1 {
				common.SysError(fmt.Sprintf("director task checkpoint gen=%d error=%T", genID, checkpoint.Error))
				return
			}
			s.pollVideoTask(genID, cfg, taskID, storyboardID, userID, projectID)
		}(gen.ID)
	}
	return lastGenID, nil
}

// pollVideoTask 后台轮询视频任务直至完成或超时
func (s *VideoGenerationService) pollVideoTask(genID int, cfg directorCallConfig, taskID string, storyboardID, userID, projectID int) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	timeout := time.After(15 * time.Minute)

	for {
		select {
		case <-timeout:
			markVideoGenFailed(genID, errors.New("任务超时（15分钟）"))
			return
		case <-ticker.C:
			// 已取消或由其他实例完成的任务不再查询外部服务。
			var active model.DirectorVideoGeneration
			q := model.DB.Select("id").Where("id=? AND user_id=? AND task_id=? AND status IN ?", genID, userID, taskID, []string{model.DirectorGenStatusProcessing, model.DirectorGenStatusPending}).Limit(1).Find(&active)
			if q.Error != nil {
				continue
			}
			if active.ID == 0 {
				return
			}
			// 明确失败是终态。网络错误由 QueryVideoTask 标为 processing，保留查询直至超时。
			status, videoURL, err := s.QueryVideoTask(cfg, taskID)
			switch status {
			case "success":
				finalURL, storeErr := storeRemoteFileToTOS(videoURL, fmt.Sprintf("video_%d.mp4", time.Now().UnixNano()), userID, projectID)
				if storeErr != nil {
					common.SysLog(fmt.Sprintf("云导演视频转存失败，使用原始链接: genId=%d, err=%T", genID, storeErr))
					finalURL = videoURL
				}
				if saveErr := model.CompleteDirectorVideo(genID, userID, storyboardID, projectID, taskID, finalURL); saveErr != nil {
					common.SysError(fmt.Sprintf("director video persistence failed gen=%d error=%T", genID, saveErr))
					markVideoGenFailed(genID, errors.New("视频已生成但保存失败，请先核对上游任务"))
				}
				return
			case "failed":
				markVideoGenFailed(genID, err)
				return
			}
		}
	}
}

func markVideoGenFailed(genID int, err error) {
	msg := "生成失败"
	if err != nil {
		msg = friendlyAIError(err.Error())
	}
	common.SysError(fmt.Sprintf("云导演视频生成失败: genId=%d, error=%T", genID, err))
	now := time.Now().Unix()
	model.DB.Model(&model.DirectorVideoGeneration{}).Where("id = ? AND status IN ?", genID, []string{model.DirectorGenStatusPending, model.DirectorGenStatusProcessing}).Updates(map[string]any{
		"status":       model.DirectorGenStatusFailed,
		"error_msg":    msg,
		"completed_at": now,
		"updated_at":   now,
	})
}

// markVideoSubmissionFailed 保留已取消或已受理的状态，区分本地校验失败、外部明确拒绝与受理状态未知。
// 明确拒绝（HTTP 错误响应）不会产生外部任务，直接失败；
// 网络中断/超时等未知状态保留 unknown 记录并提示核查，禁止自动重提。
func markVideoSubmissionFailed(genID int, err error) {
	if errors.Is(err, errVideoSubmissionStopped) {
		return
	}
	var upstream *modelclient.UpstreamError
	if errors.Is(err, errVideoInput) || errors.Is(err, errVideoSubmissionCheck) || errors.As(err, &upstream) {
		markVideoGenFailed(genID, err)
		return
	}
	markVideoSubmissionUnresolved(genID, "视频提交状态未确认，外部服务可能已受理，请核查后重新提交："+friendlyAIError(err.Error()))
}

func markVideoSubmissionUnresolved(genID int, message string) {
	common.SysError(fmt.Sprintf("云导演视频提交待核查: genId=%d", genID))
	now := time.Now().Unix()
	model.DB.Model(&model.DirectorVideoGeneration{}).Where("id = ? AND status IN ?", genID, []string{model.DirectorGenStatusPending, model.DirectorGenStatusProcessing}).Updates(map[string]any{
		"status":            model.DirectorGenStatusFailed,
		"submission_status": model.SubmissionUnknown,
		"error_msg":         message,
		"completed_at":      now,
		"updated_at":        now,
	})
}

// friendlyAIError 兼容个人服务的常见错误码。受管渠道在此之前已对上游错误脱敏。
func friendlyAIError(msg string) string {
	switch {
	case strings.Contains(msg, "PrivacyInformation") || strings.Contains(msg, "real person"):
		return "输入图片未通过平台隐私审核（疑似包含真人面孔），请重新生成/调整相关镜头图片后重试"
	case strings.Contains(msg, "cannot be mixed"):
		return "首尾帧模式不能同时使用 @ 图片引用（平台限制），请切换「参考生成」模式或移除 @ 引用"
	case strings.Contains(msg, "SensitiveContent"):
		return "输入内容未通过平台内容审核，请调整提示词或图片后重试"
	}
	return msg
}

// checkVideoSubmission 按本地任务号和用户复核派发资格，区分状态已变化和查询失败，均禁止继续提交。
func (cfg directorCallConfig) checkVideoSubmission(ctx context.Context) error {
	var pending model.DirectorVideoGeneration
	probe := model.DB.WithContext(ctx).Select("id").
		Where("id=? AND user_id=? AND status=? AND submission_status=?", cfg.VideoGenerationID, cfg.UserID, model.DirectorGenStatusProcessing, model.SubmissionDispatching).
		Limit(1).Find(&pending)
	if probe.Error != nil {
		common.SysError(fmt.Sprintf("云导演视频提交状态查询失败: genId=%d, error=%T", cfg.VideoGenerationID, probe.Error))
		return errVideoSubmissionCheck
	}
	if pending.ID == 0 {
		return errVideoSubmissionStopped
	}
	return nil
}
