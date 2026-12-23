package service

import (
	"errors"
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// PreviewVideoChannel 仅预查渠道，不轮换上游密钥、不记录亲和性、不提交任务。
// 匿名请求限定默认分组，携带 Key 时只使用鉴权上下文中的分组和绑定信息。
func PreviewVideoChannel(c *gin.Context, modelName, resolution string) (*model.Channel, error) {
	const path = "/api/v3/contents/generations/tasks"
	group := model.DefaultUserGroup
	boundID := 0
	if c.GetInt("token_id") > 0 {
		boundID = c.GetInt("token_channel_id")
		group = common.GetContextKeyString(c, constant.ContextKeyUsingGroup)
	}
	if boundID == 0 && common.MemoryCacheEnabled {
		channel, _, err := CacheGetRandomSatisfiedChannel(&RetryParam{
			Ctx:                c,
			TokenGroup:         group,
			ModelName:          modelName,
			RequestPath:        path,
			RequiredResolution: resolution,
		})
		return channel, err
	}

	groups := []string{group}
	if group == "auto" {
		groups = GetUserAutoGroup(common.GetContextKeyString(c, constant.ContextKeyUserGroup))
	}
	for _, candidateGroup := range groups {
		tier, err := model.VideoPreviewChannels(candidateGroup, modelName, resolution, path, boundID)
		if err != nil {
			return nil, err
		}
		if len(tier) == 0 {
			continue
		}
		if len(tier) == 1 {
			return tier[0], nil
		}

		// 非缓存模式沿用 GetChannel 的权重保底和熔断重抽规则，仅在本次预查中取样。
		total := 0
		for _, channel := range tier {
			weight := channel.GetWeight()
			if weight < 0 || weight > math.MaxInt-total-10 {
				return nil, errors.New("invalid video channel weight")
			}
			total += weight + 10
		}
		const maxPicks = 3
		for attempt := 1; attempt <= maxPicks; attempt++ {
			draw := common.GetRandomInt(total)
			picked := tier[len(tier)-1]
			for _, channel := range tier {
				draw -= channel.GetWeight() + 10
				if draw <= 0 {
					picked = channel
					break
				}
			}
			if attempt == maxPicks || !IsChannelCircuitOpen(picked.Id) {
				return picked, nil
			}
		}
	}
	return nil, nil
}
