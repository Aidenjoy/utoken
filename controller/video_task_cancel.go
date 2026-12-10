package controller

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relay"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// RelayTaskCancel DELETE /v1/video/generations/:task_id —— 用 Bearer API Key 取消在途视频任务。
//
// 与方舟官方协议删除接口同一套不变量：平台支持官方取消协议时先向上游发起取消，
// 上游成功后才 CAS 迁到 CANCELLED 并退还预扣，避免上游失败却提前退款或隐藏任务。
// 平台不支持官方取消协议时退回本地取消（与体验页取消一致），上游是否仍在出片需在渠道侧核实。
// 已处于终态的任务幂等返回当前状态，不重复退款。
func RelayTaskCancel(c *gin.Context) {
	taskId := strings.TrimSpace(c.Param("task_id"))
	if taskId == "" {
		respondTaskError(c, service.TaskErrorWrapperLocal(errors.New("task_id is required"), "invalid_request", http.StatusBadRequest))
		return
	}
	task, exist, err := model.GetByTaskId(c.GetInt("id"), taskId)
	if err != nil {
		respondTaskError(c, service.TaskErrorWrapper(err, "get_task_failed", http.StatusInternalServerError))
		return
	}
	if !exist || task.IsDeleted() {
		message := fmt.Sprintf("The specified resource `%s` is not found.", taskId)
		respondTaskError(c, service.TaskErrorWrapperLocal(errors.New(message), "ResourceNotFound", http.StatusNotFound))
		return
	}

	switch task.Status {
	case model.TaskStatusSuccess, model.TaskStatusFailure, model.TaskStatusCancelled, model.TaskStatusTimeoutUnresolved:
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"data":    gin.H{"status": string(task.Status), "upstream_cancelled": false},
		})
		return
	}

	upstreamCancelled, ok := cancelUpstreamTask(c, task)
	if !ok {
		return
	}

	status, err := service.CancelVideoTask(c.Request.Context(), task)
	if err != nil {
		respondTaskError(c, service.TaskErrorWrapper(err, "cancel_task_failed", http.StatusInternalServerError))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data":    gin.H{"status": string(status), "upstream_cancelled": upstreamCancelled},
	})
}

// cancelUpstreamTask 在平台支持官方取消协议时向上游发起取消。
// 返回 (是否已成功取消上游, 是否继续本地取消)。上游明确拒绝时已写出错误响应并返回 false，
// 由调用方停止，让调用方能区分「上游已取消」与「仅本地取消」。
func cancelUpstreamTask(c *gin.Context, task *model.Task) (bool, bool) {
	adaptor := relay.GetTaskAdaptor(task.Platform)
	if adaptor == nil {
		return false, true
	}
	deleter, ok := adaptor.(channel.TaskDeleteAdaptor)
	if !ok {
		return false, true
	}
	channelModel, err := model.GetChannelById(task.ChannelId, true)
	if err != nil {
		respondTaskError(c, service.TaskErrorWrapper(err, "channel_not_found", http.StatusBadGateway))
		return false, false
	}
	baseURL := channelModel.GetBaseURL()
	if baseURL == "" {
		baseURL = constant.ChannelBaseURLs[channelModel.Type]
	}
	resp, err := deleter.DeleteTask(baseURL, channelModel.Key, task.GetUpstreamTaskID(), channelModel.GetSetting().Proxy)
	if err != nil {
		respondTaskError(c, service.TaskErrorWrapper(err, "cancel_upstream_task_failed", http.StatusBadGateway))
		return false, false
	}
	if resp == nil {
		respondTaskError(c, service.TaskErrorWrapperLocal(errors.New("upstream returned empty response"), "cancel_upstream_task_failed", http.StatusBadGateway))
		return false, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		body, readErr := io.ReadAll(resp.Body)
		if readErr == nil && len(body) > 0 {
			c.Data(resp.StatusCode, "application/json", body)
			return false, false
		}
		respondTaskError(c, service.TaskErrorWrapperLocal(fmt.Errorf("upstream returned status %d", resp.StatusCode), "upstream_error", resp.StatusCode))
		return false, false
	}
	return true, true
}
