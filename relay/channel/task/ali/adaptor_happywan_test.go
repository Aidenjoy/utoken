package ali

import (
	"testing"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// happyWanSettleFixture 注入 happywan 输入/输出按秒计费配置（单价取二进制可精确表示的值，
// 避免截断取整带来的期望值歧义）：
// 480p 输入 0（只计生成视频）、720p 输出 0（该档不支持）、1080p 输入/输出分别计价、
// 4k-hdr 独立档。
func happyWanSettleFixture(t *testing.T) {
	t.Helper()
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
	})
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode":    `{"happywan-settle-model":"happywan"}`,
		"billing_setting.happywan_config": `{"happywan-settle-model":"{\"480p\":{\"input\":0,\"output\":0.25},\"720p\":{\"input\":0.5,\"output\":0},\"1080p\":{\"input\":0.125,\"output\":0.5},\"4k-hdr\":{\"input\":0.25,\"output\":1}}"}`,
		"group_ratio_setting.group_ratio": `{"default":1}`,
	}))
}

func happyWanSettleTask() *model.Task {
	return &model.Task{
		Group: "default",
		Properties: model.Properties{
			OriginModelName: "happywan-settle-model",
		},
		PrivateData: model.TaskPrivateData{
			BillingContext: &model.TaskBillingContext{
				OriginModelName: "happywan-settle-model",
			},
		},
	}
}

// TestAdjustBillingOnCompleteHappyWan 锁定 happywan 结算边界：按上游真实
// input_video_duration × 输入档价 + output_video_duration × 输出档价重算；
// 上游未拆分时长时整段 duration 归为输出秒数；输入单价为 0 只计生成视频；
// 非 happywan 模式 / 失败任务 / 档未配置时返回 0 保持预扣。
func TestAdjustBillingOnCompleteHappyWan(t *testing.T) {
	happyWanSettleFixture(t)
	adaptor := &TaskAdaptor{}

	t.Run("输入输出分别计价", func(t *testing.T) {
		taskResult := &relaycommon.TaskInfo{
			Status:         model.TaskStatusSuccess,
			Resolution:     "1080p",
			Duration:       12,
			InputDuration:  4,
			OutputDuration: 8,
		}
		// (4s × $0.125 + 8s × $0.5) × 500000 = 4.5 × 500000
		assert.Equal(t, 2_250_000, adaptor.AdjustBillingOnComplete(happyWanSettleTask(), taskResult))
	})

	t.Run("上游未拆分时长回落总时长", func(t *testing.T) {
		taskResult := &relaycommon.TaskInfo{
			Status:     model.TaskStatusSuccess,
			Resolution: "1080p",
			Duration:   8,
		}
		// 整段 duration 归为输出秒数：8s × $0.5 × 500000
		assert.Equal(t, 2_000_000, adaptor.AdjustBillingOnComplete(happyWanSettleTask(), taskResult))
	})

	t.Run("输入单价为0只计生成视频", func(t *testing.T) {
		taskResult := &relaycommon.TaskInfo{
			Status:         model.TaskStatusSuccess,
			Resolution:     "480p",
			Duration:       12,
			InputDuration:  4,
			OutputDuration: 8,
		}
		// 输入档价 0：8s × $0.25 × 500000
		assert.Equal(t, 1_000_000, adaptor.AdjustBillingOnComplete(happyWanSettleTask(), taskResult))
	})

	t.Run("4k-hdr独立档", func(t *testing.T) {
		taskResult := &relaycommon.TaskInfo{
			Status:         model.TaskStatusSuccess,
			Resolution:     HappyWanHDRResolution,
			Duration:       10,
			InputDuration:  2,
			OutputDuration: 8,
		}
		// (2s × $0.25 + 8s × $1) × 500000 = 8.5 × 500000
		assert.Equal(t, 4_250_000, adaptor.AdjustBillingOnComplete(happyWanSettleTask(), taskResult))
	})

	t.Run("非happywan模式保持预扣", func(t *testing.T) {
		task := happyWanSettleTask()
		task.PrivateData.BillingContext.OriginModelName = "other-model"
		taskResult := &relaycommon.TaskInfo{
			Status:         model.TaskStatusSuccess,
			Resolution:     "1080p",
			Duration:       12,
			InputDuration:  4,
			OutputDuration: 8,
		}
		assert.Equal(t, 0, adaptor.AdjustBillingOnComplete(task, taskResult))
	})

	t.Run("缺结算依据保持预扣", func(t *testing.T) {
		cases := []*relaycommon.TaskInfo{
			{Status: model.TaskStatusSuccess, Resolution: "", Duration: 8, OutputDuration: 8},
			{Status: model.TaskStatusSuccess, Resolution: "1080p"},
			{Status: model.TaskStatusFailure, Resolution: "1080p", Duration: 8, OutputDuration: 8},
		}
		for _, taskResult := range cases {
			assert.Equal(t, 0, adaptor.AdjustBillingOnComplete(happyWanSettleTask(), taskResult))
		}
	})

	t.Run("档未配置保持预扣", func(t *testing.T) {
		taskResult := &relaycommon.TaskInfo{
			Status:         model.TaskStatusSuccess,
			Resolution:     "720p",
			Duration:       12,
			InputDuration:  4,
			OutputDuration: 8,
		}
		assert.Equal(t, 0, adaptor.AdjustBillingOnComplete(happyWanSettleTask(), taskResult))
	})
}

// TestParseTaskResultHappyWanUsage 锁定 happywan 结算依据解析：usage 拆出
// input_video_duration / output_video_duration，SR>=2160 且 dynamic_range=hdr
// 归入独立的 4k-hdr 计费档。
func TestParseTaskResultHappyWanUsage(t *testing.T) {
	adaptor := &TaskAdaptor{}

	tests := []struct {
		name           string
		usage          string
		wantResolution string
		wantInput      float64
		wantOutput     float64
	}{
		{
			name:           "拆分输入输出时长",
			usage:          `"usage":{"duration":12,"input_video_duration":4,"output_video_duration":8,"video_count":1,"SR":1080}`,
			wantResolution: "1080p",
			wantInput:      4,
			wantOutput:     8,
		},
		{
			name:           "4K HDR归入独立档",
			usage:          `"usage":{"duration":10,"input_video_duration":2,"output_video_duration":8,"video_count":1,"SR":2160,"dynamic_range":"hdr"}`,
			wantResolution: HappyWanHDRResolution,
			wantInput:      2,
			wantOutput:     8,
		},
		{
			name:           "4K SDR归入4k档",
			usage:          `"usage":{"duration":10,"input_video_duration":2,"output_video_duration":8,"video_count":1,"SR":2160}`,
			wantResolution: "4k",
			wantInput:      2,
			wantOutput:     8,
		},
		{
			name:           "未拆分时长时留空由结算侧回落",
			usage:          `"usage":{"duration":8,"video_count":1,"SR":720}`,
			wantResolution: "720p",
			wantInput:      0,
			wantOutput:     0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := `{"output":{"task_id":"t-1","task_status":"SUCCEEDED","video_url":"https://example.com/v.mp4"},` + tt.usage + `}`
			taskResult, err := adaptor.ParseTaskResult([]byte(body))
			require.NoError(t, err)
			require.Equal(t, model.TaskStatusSuccess, taskResult.Status)
			assert.Equal(t, tt.wantResolution, taskResult.Resolution)
			assert.InDelta(t, tt.wantInput, taskResult.InputDuration, 1e-9)
			assert.InDelta(t, tt.wantOutput, taskResult.OutputDuration, 1e-9)
		})
	}
}
