package relay

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/model"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTaskModel2DtoUpstreamSnapshot 锁定管理端任务 DTO 的上游快照暴露口径：
// 配置过折扣（ratio>0）才输出，退款清零/未配置时省略（前端显示「—」）；
// 公开 DTO 无论何时都不得携带上游成本字段。
func TestTaskModel2DtoUpstreamSnapshot(t *testing.T) {
	task := &model.Task{
		TaskID: "task_dto",
		Data:   json.RawMessage(`{}`),
		Properties: model.Properties{
			OriginModelName: "test-model",
		},
		PrivateData: model.TaskPrivateData{
			BillingSource: "wallet",
		},
		UpstreamPaidQuota: 5000,
		UpstreamDiscount:  0.5,
	}

	dto := TaskModel2Dto(task)
	require.NotNil(t, dto.UpstreamPaidQuota)
	require.NotNil(t, dto.UpstreamDiscount)
	assert.Equal(t, int64(5000), *dto.UpstreamPaidQuota)
	assert.Equal(t, 0.5, *dto.UpstreamDiscount)
	assert.Equal(t, "wallet", dto.BillingSource)

	task.UpstreamPaidQuota = 0
	task.UpstreamDiscount = 0
	cleared := TaskModel2Dto(task)
	data, err := json.Marshal(cleared)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "upstream_paid_quota")
	assert.NotContains(t, string(data), "upstream_discount")

	task.UpstreamPaidQuota = 5000
	task.UpstreamDiscount = 0.5
	publicData, err := json.Marshal(TaskModel2PublicDto(task))
	require.NoError(t, err)
	assert.NotContains(t, string(publicData), "upstream_paid_quota")
	assert.NotContains(t, string(publicData), "upstream_discount")
	assert.NotContains(t, string(publicData), "billing_source")
}