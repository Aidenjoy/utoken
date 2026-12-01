package controller

import (
	"errors"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// 渠道下线/删除前的绑定密钥影响评估与批量改派。
// B 端 Key 硬锁渠道（不静默降级），渠道一旦禁用，绑定其上的 Key 会全部报错，
// 因此下线前必须先暴露影响面，并允许管理员把 Key 批量改派到替代渠道。

const boundTokensChannelIdsLimit = 100

// parseBoundTokensChannelIds 解析逗号分隔的渠道 ID 列表，去重并限制数量。
func parseBoundTokensChannelIds(raw string) ([]int, error) {
	if raw == "" {
		return nil, errors.New("ids 不能为空")
	}
	seen := make(map[int]bool)
	ids := make([]int, 0)
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || id <= 0 {
			return nil, errors.New("渠道 ID 格式错误")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) > boundTokensChannelIdsLimit {
		return nil, errors.New("渠道数量超过上限")
	}
	return ids, nil
}

// GetChannelBoundTokens 返回绑定在指定渠道上的密钥清单（影响评估），
// 并附带可作为改派目标的启用渠道候选（不含即将下线的源渠道）。
func GetChannelBoundTokens(c *gin.Context) {
	ids, err := parseBoundTokensChannelIds(c.Query("ids"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	tokens, err := model.GetTokensByChannelIds(ids)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	userIds := make([]int, 0, len(tokens))
	seenUser := make(map[int]bool, len(tokens))
	for _, token := range tokens {
		if !seenUser[token.UserId] {
			seenUser[token.UserId] = true
			userIds = append(userIds, token.UserId)
		}
	}
	names := map[int]string{}
	if fetched, err := model.GetUserNamesByIds(userIds); err != nil {
		common.SysLog("failed to load bound token owner names: " + err.Error())
	} else {
		names = fetched
	}
	items := make([]gin.H, 0, len(tokens))
	for _, token := range tokens {
		items = append(items, gin.H{
			"id":          token.Id,
			"name":        token.Name,
			"user_id":     token.UserId,
			"username":    names[token.UserId],
			"key":         token.GetMaskedKey(),
			"key_type":    token.KeyType,
			"video_model": token.VideoModel,
			"video_4k":    token.Video4K,
			"channel_id":  token.ChannelId,
		})
	}

	// 改派候选：启用且可被 Key 绑定的渠道，排除本次下线的源渠道。
	sourceSet := make(map[int]bool, len(ids))
	for _, id := range ids {
		sourceSet[id] = true
	}
	candidates := make([]gin.H, 0)
	if channels, err := model.GetEnabledChannels(); err != nil {
		common.SysLog("failed to load rebind candidate channels: " + err.Error())
	} else {
		for _, channel := range channels {
			if sourceSet[channel.Id] || !service.VideoKeyBindableChannel(channel) {
				continue
			}
			candidates = append(candidates, gin.H{
				"id":   channel.Id,
				"name": channel.Name,
			})
		}
	}
	common.ApiSuccess(c, gin.H{
		"total":      len(items),
		"tokens":     items,
		"candidates": candidates,
	})
}

// RebindChannelTokens 把绑定在源渠道上的密钥批量改派到目标渠道。
// 逐个复用手动改派的兼容性校验（模型/4K/分组/素材协议），不兼容的密钥
// 保持原绑定并逐条返回原因，由管理员单独处理。
func RebindChannelTokens(c *gin.Context) {
	req := struct {
		ChannelIds      []int `json:"channel_ids"`
		TargetChannelId int   `json:"target_channel_id"`
	}{}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.ChannelIds) == 0 || req.TargetChannelId <= 0 {
		common.ApiError(c, errors.New("参数错误"))
		return
	}
	if len(req.ChannelIds) > boundTokensChannelIdsLimit {
		common.ApiError(c, errors.New("渠道数量超过上限"))
		return
	}
	for _, id := range req.ChannelIds {
		if id <= 0 {
			common.ApiError(c, errors.New("渠道 ID 格式错误"))
			return
		}
		if id == req.TargetChannelId {
			common.ApiError(c, errors.New("目标渠道不能是即将下线的渠道"))
			return
		}
	}
	tokens, err := model.GetTokensByChannelIds(req.ChannelIds)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	rebound := 0
	failures := make([]gin.H, 0)
	for _, token := range tokens {
		if verr := service.ValidateVideoTokenChannel(token, req.TargetChannelId); verr != nil {
			failures = append(failures, gin.H{
				"id":     token.Id,
				"name":   token.Name,
				"reason": verr.Error(),
			})
			continue
		}
		if uerr := token.UpdateChannelBinding(req.TargetChannelId); uerr != nil {
			failures = append(failures, gin.H{
				"id":     token.Id,
				"name":   token.Name,
				"reason": uerr.Error(),
			})
			continue
		}
		rebound++
	}
	recordManageAudit(c, "channel.tokens_rebind", map[string]interface{}{
		"channel_ids":       req.ChannelIds,
		"target_channel_id": req.TargetChannelId,
		"total":             len(tokens),
		"rebound":           rebound,
		"failed":            len(failures),
	})
	common.ApiSuccess(c, gin.H{
		"total":   len(tokens),
		"rebound": rebound,
		"failed":  failures,
	})
}
