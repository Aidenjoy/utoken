/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
package openai

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 上游对 gpt-6 世代（如中转站的 gpt-6-luna）会返回
// "Unsupported parameter: 'temperature' is not supported with this model."，
// 转换层必须提前归零采样参数并把 max_tokens 迁到 max_completion_tokens。
func TestConvertOpenAIRequestStripsSamplingParamsForGPT6Generation(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{
		Model:       "gpt-6-luna",
		Temperature: common.GetPointer[float64](0.7),
		TopP:        common.GetPointer[float64](0.9),
		LogProbs:    common.GetPointer(true),
		MaxTokens:   common.GetPointer[uint](128),
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			UpstreamModelName: "gpt-6-luna",
		},
	}

	converted, err := (&Adaptor{}).ConvertOpenAIRequest(nil, info, request)

	require.NoError(t, err)
	convertedRequest, ok := converted.(*dto.GeneralOpenAIRequest)
	require.True(t, ok)
	assert.Nil(t, convertedRequest.Temperature, "gpt-6 generation rejects temperature")
	assert.Nil(t, convertedRequest.TopP, "gpt-6 generation rejects top_p")
	assert.Nil(t, convertedRequest.LogProbs, "gpt-6 generation rejects logprobs")
	assert.Nil(t, convertedRequest.MaxTokens, "max_tokens must move to max_completion_tokens")
	require.NotNil(t, convertedRequest.MaxCompletionTokens)
	assert.Equal(t, uint(128), *convertedRequest.MaxCompletionTokens)
}

// 经典 chat 模型（gpt-4o 等）仍支持采样参数，不得被新世代的适配误伤。
func TestConvertOpenAIRequestKeepsSamplingParamsForLegacyChatModels(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{
		Model:       "gpt-4o",
		Temperature: common.GetPointer[float64](0.7),
		MaxTokens:   common.GetPointer[uint](128),
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			UpstreamModelName: "gpt-4o",
		},
	}

	converted, err := (&Adaptor{}).ConvertOpenAIRequest(nil, info, request)

	require.NoError(t, err)
	convertedRequest, ok := converted.(*dto.GeneralOpenAIRequest)
	require.True(t, ok)
	require.NotNil(t, convertedRequest.Temperature)
	assert.Equal(t, 0.7, *convertedRequest.Temperature)
	require.NotNil(t, convertedRequest.MaxTokens)
	assert.Equal(t, uint(128), *convertedRequest.MaxTokens)
	assert.Nil(t, convertedRequest.MaxCompletionTokens)
}

// OpenAI 兼容渠道转售 Kimi 推理模型（如百度/电信网关上的 kimi-k3.1-pro）时，
// 上游同样拒绝非固定采样参数（"`temperature` only 1 is allowed for this model"），
// 转换层必须归一化；客户端未传的字段保持省略，非 Kimi 模型不受影响。
func TestConvertOpenAIRequestNormalizesKimiFixedSamplingParams(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{
		Model:            "kimi-k3.1-pro",
		Temperature:      common.GetPointer[float64](0.7),
		TopP:             common.GetPointer[float64](1),
		PresencePenalty:  common.GetPointer[float64](0.5),
		FrequencyPenalty: common.GetPointer[float64](0.5),
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			UpstreamModelName: "kimi-k3.1-pro",
		},
	}

	converted, err := (&Adaptor{}).ConvertOpenAIRequest(nil, info, request)

	require.NoError(t, err)
	convertedRequest, ok := converted.(*dto.GeneralOpenAIRequest)
	require.True(t, ok)
	require.NotNil(t, convertedRequest.Temperature)
	assert.Equal(t, 1.0, *convertedRequest.Temperature)
	require.NotNil(t, convertedRequest.TopP)
	assert.Equal(t, 0.95, *convertedRequest.TopP)
	require.NotNil(t, convertedRequest.PresencePenalty)
	assert.Equal(t, 0.0, *convertedRequest.PresencePenalty)
	require.NotNil(t, convertedRequest.FrequencyPenalty)
	assert.Equal(t, 0.0, *convertedRequest.FrequencyPenalty)

	// 未传的采样参数保持省略，不得被归一化填充成显式零值。
	omitted := &dto.GeneralOpenAIRequest{Model: "kimi-k3.1-pro"}
	converted, err = (&Adaptor{}).ConvertOpenAIRequest(nil, info, omitted)
	require.NoError(t, err)
	convertedRequest, ok = converted.(*dto.GeneralOpenAIRequest)
	require.True(t, ok)
	assert.Nil(t, convertedRequest.Temperature)
	assert.Nil(t, convertedRequest.TopP)
	assert.Nil(t, convertedRequest.PresencePenalty)
	assert.Nil(t, convertedRequest.FrequencyPenalty)
}

// OpenAI 兼容渠道转售 Kimi 时，codex 等客户端的递归工具 schema（steps
// 自引用 $defs/$ref）会被 Moonshot 校验器拒绝（"detected infinite recursion
// without termination condition"）；Responses 路径转发前必须内联并断环。
func TestConvertOpenAIResponsesRequestBreaksRecursiveKimiToolSchema(t *testing.T) {
	request := dto.OpenAIResponsesRequest{
		Model: "kimi-k3.1-pro",
		Tools: []byte(`[{
			"type": "function",
			"name": "update_plan",
			"parameters": {
				"type": "object",
				"properties": {
					"steps": {"type": "array", "items": {"$ref": "#/$defs/PlanStep"}}
				},
				"required": ["steps"],
				"$defs": {
					"PlanStep": {
						"type": "object",
						"properties": {
							"title": {"type": "string"},
							"substeps": {"type": "array", "items": {"$ref": "#/$defs/PlanStep"}}
						},
						"required": ["title"]
					}
				}
			}
		}]`),
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			UpstreamModelName: "kimi-k3.1-pro",
		},
	}

	converted, err := (&Adaptor{}).ConvertOpenAIResponsesRequest(nil, info, request)

	require.NoError(t, err)
	convertedRequest, ok := converted.(dto.OpenAIResponsesRequest)
	require.True(t, ok)
	toolsJSON := string(convertedRequest.Tools)
	assert.NotContains(t, toolsJSON, `"$ref"`, "recursive refs must be inlined")
	assert.NotContains(t, toolsJSON, `"$defs"`, "defs block must be removed")
	assert.True(t, strings.Contains(toolsJSON, `"title"`), "non-recursive schema content must survive")
}

// OpenAI 兼容渠道转售 claude-fable-5 时，上游对 temperature 返回
// 400 "'temperature' is deprecated for this model"；仅剥 temperature，
// top_p 等其余采样参数保持透传，chat 与 Responses 两路径一致。
func TestConvertOpenAIRequestStripsTemperatureOnlyForClaudeFable(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{
		Model:       "claude-fable-5",
		Temperature: common.GetPointer[float64](0.7),
		TopP:        common.GetPointer[float64](0.9),
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			UpstreamModelName: "claude-fable-5",
		},
	}

	converted, err := (&Adaptor{}).ConvertOpenAIRequest(nil, info, request)

	require.NoError(t, err)
	convertedRequest, ok := converted.(*dto.GeneralOpenAIRequest)
	require.True(t, ok)
	assert.Nil(t, convertedRequest.Temperature, "fable rejects temperature")
	require.NotNil(t, convertedRequest.TopP)
	assert.Equal(t, 0.9, *convertedRequest.TopP)

	responses := dto.OpenAIResponsesRequest{
		Model:       "claude-fable-5",
		Temperature: common.GetPointer[float64](0.7),
		TopP:        common.GetPointer[float64](0.9),
	}
	convertedResponses, err := (&Adaptor{}).ConvertOpenAIResponsesRequest(nil, info, responses)
	require.NoError(t, err)
	convertedResponsesRequest, ok := convertedResponses.(dto.OpenAIResponsesRequest)
	require.True(t, ok)
	assert.Nil(t, convertedResponsesRequest.Temperature, "fable rejects temperature on responses path")
	require.NotNil(t, convertedResponsesRequest.TopP)
	assert.Equal(t, 0.9, *convertedResponsesRequest.TopP)
}

// claude-fable-5-2 升级为整组拒收非默认采样参数（400 "does not support
// non-default top_p"），OpenAI 兼容渠道转售时 chat 与 Responses 两路径
// 均须剥除 temperature/top_p。
func TestConvertOpenAIRequestStripsSamplingParamsForClaudeFable52(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{
		Model:       "claude-fable-5-2",
		Temperature: common.GetPointer[float64](0.7),
		TopP:        common.GetPointer[float64](0.9),
	}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:       constant.ChannelTypeOpenAI,
			UpstreamModelName: "claude-fable-5-2",
		},
	}

	converted, err := (&Adaptor{}).ConvertOpenAIRequest(nil, info, request)

	require.NoError(t, err)
	convertedRequest, ok := converted.(*dto.GeneralOpenAIRequest)
	require.True(t, ok)
	assert.Nil(t, convertedRequest.Temperature, "fable-5-2 rejects temperature")
	assert.Nil(t, convertedRequest.TopP, "fable-5-2 rejects top_p")

	responses := dto.OpenAIResponsesRequest{
		Model:       "claude-fable-5-2",
		Temperature: common.GetPointer[float64](0.7),
		TopP:        common.GetPointer[float64](0.9),
	}
	convertedResponses, err := (&Adaptor{}).ConvertOpenAIResponsesRequest(nil, info, responses)
	require.NoError(t, err)
	convertedResponsesRequest, ok := convertedResponses.(dto.OpenAIResponsesRequest)
	require.True(t, ok)
	assert.Nil(t, convertedResponsesRequest.Temperature, "fable-5-2 rejects temperature on responses path")
	assert.Nil(t, convertedResponsesRequest.TopP, "fable-5-2 rejects top_p on responses path")
}
