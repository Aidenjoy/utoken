package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

type fundingBackfillStartRequest struct {
	// Restart 为 true 时忽略旧断点，从第一个用户全量重跑（写回幂等）。
	Restart bool `json:"restart"`
}

// StartFundingBackfillSystemTask 触发历史资金来源清洗（只建任务行，立即返回）。
func StartFundingBackfillSystemTask(c *gin.Context) {
	var req fundingBackfillStartRequest
	if c.Request.Body != nil {
		if err := common.DecodeJson(c.Request.Body, &req); err != nil {
			common.ApiErrorMsg(c, "请求体解析失败")
			return
		}
	}
	task, err := service.StartFundingBackfill(c.GetString("username"), req.Restart)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"success": true, "message": "", "data": task.ToResponse()})
}

// ListFundingBackfillSystemTasks 清洗任务列表（进度/断点/清洗报告可查询）。
func ListFundingBackfillSystemTasks(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	tasks, err := service.ListFundingBackfillTasks(limit)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	responses := make([]model.SystemTaskResponse, 0, len(tasks))
	for _, task := range tasks {
		responses = append(responses, task.ToResponse())
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": responses})
}

type fundingBackfillControlRequest struct {
	TaskId string `json:"task_id"`
	Action string `json:"action"` // pause/cancel/resume
}

// ControlFundingBackfillSystemTask 暂停/取消/续跑清洗任务。
func ControlFundingBackfillSystemTask(c *gin.Context) {
	var req fundingBackfillControlRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	task, err := service.ControlFundingBackfill(req.TaskId, req.Action, c.GetString("username"))
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": task.ToResponse()})
}
