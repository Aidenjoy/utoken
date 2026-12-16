package controller

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
)

// 日志异步导出管理端：创建/列表/下载/重试/取消/删除。
// 权限跟随运营工作台现有口径：使用日志导出需 usage_logs 或 operations_workbench，
// 任务日志导出需 task_logs 或 operations_workbench（路由层任一命中放行，
// 创建时再按 kind 细分校验）。下载链接 24h 有效，过期拒绝。

type logExportCreateRequest struct {
	Kind           string `json:"kind"` // usage / task
	StartTimestamp int64  `json:"start_timestamp"`
	EndTimestamp   int64  `json:"end_timestamp"`
	Username       string `json:"username"`
	TaskID         string `json:"task_id"`
	Status         string `json:"status"`
	Filename       string `json:"filename"`
	// 使用日志筛选（与 GET /api/log/ 查询参数同名同义）
	LogType           int    `json:"log_type"`
	ModelName         string `json:"model_name"`
	TokenName         string `json:"token_name"`
	Channel           int    `json:"channel"`
	Group             string `json:"group"`
	RequestId         string `json:"request_id"`
	UpstreamRequestId string `json:"upstream_request_id"`
	// 多值筛选（渠道看板计费导出）：log_types 限定计费行类型（consume/refund），
	// channel_ids 限定多渠道范围；空表示不限，与单值字段叠加生效。
	LogTypes   []int `json:"log_types"`
	ChannelIDs []int `json:"channel_ids"`
	// 任务日志筛选（与 GET /api/task/ 查询参数同名同义）
	Platform  string `json:"platform"`
	Action    string `json:"action"`
	ChannelID string `json:"channel_id"`
}

// CreateLogExport 按当前筛选条件创建异步导出任务（排队执行，立即返回）。
func CreateLogExport(c *gin.Context) {
	var req logExportCreateRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	role := c.GetInt("role")
	if role >= common.RoleAdminUser {
		userID := c.GetInt("id")
		allowed := authz.Can(userID, role, authz.MenuOperationsWorkbench)
		if req.Kind == service.LogExportKindUsage {
			allowed = allowed || authz.Can(userID, role, authz.MenuUsageLogs)
		} else if req.Kind == service.LogExportKindTask {
			allowed = allowed || authz.Can(userID, role, authz.MenuTaskLogs)
		}
		if !allowed {
			common.ApiErrorMsg(c, "无权导出该类型日志")
			return
		}
	}
	// 多值筛选限长，防超大 IN 子句（渠道数同渠道看板上限；日志类型共 10 种）。
	if len(req.ChannelIDs) > channelDashboardMaxChannelIDs {
		common.ApiErrorMsg(c, "渠道数超出上限")
		return
	}
	if len(req.LogTypes) > 16 {
		common.ApiErrorMsg(c, "日志类型数超出上限")
		return
	}
	logFilter := model.LogListFilter{
		LogType:           req.LogType,
		StartTimestamp:    req.StartTimestamp,
		EndTimestamp:      req.EndTimestamp,
		ModelName:         req.ModelName,
		Username:          req.Username,
		TokenName:         req.TokenName,
		Channel:           req.Channel,
		Group:             req.Group,
		RequestId:         req.RequestId,
		UpstreamRequestId: req.UpstreamRequestId,
		TaskID:            req.TaskID,
		Status:            req.Status,
		LogTypes:          req.LogTypes,
		ChannelIDs:        req.ChannelIDs,
	}
	taskFilter := model.SyncTaskQueryParams{
		Platform:       constant.TaskPlatform(req.Platform),
		TaskID:         req.TaskID,
		Status:         req.Status,
		Action:         req.Action,
		StartTimestamp: req.StartTimestamp,
		EndTimestamp:   req.EndTimestamp,
		ChannelID:      req.ChannelID,
		Username:       req.Username,
	}
	task, err := service.StartLogExport(req.Kind, logFilter, taskFilter, req.Filename, c.GetString("username"))
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": task.ToResponse()})
}

// ListLogExports 导出任务列表（「导出任务」抽屉：排队/生成中/完成/失败、
// 行数、文件大小、下载/重试/删除入口）。
func ListLogExports(c *gin.Context) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	tasks, err := service.ListLogExportTasks(limit)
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

// DownloadLogExport 下载导出文件：仅完成任务、链接未过期（24h）、文件在盘。
// 磁盘路径只按任务行 TaskID 拼接，不接受客户端文件名，杜绝路径穿越。
func DownloadLogExport(c *gin.Context) {
	taskID := c.Query("task_id")
	task, err := model.GetSystemTaskByTaskID(taskID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if task == nil || task.Type != model.SystemTaskTypeLogExport {
		common.ApiErrorMsg(c, "导出任务不存在")
		return
	}
	if task.Status != model.SystemTaskStatusSucceeded {
		common.ApiErrorMsg(c, "导出尚未完成")
		return
	}
	result := service.LogExportResult{}
	if err := common.UnmarshalJsonStr(task.Result, &result); err != nil {
		common.ApiErrorMsg(c, "导出结果解析失败")
		return
	}
	if result.ExpiresAt <= common.GetTimestamp() {
		common.ApiErrorMsg(c, "下载链接已过期（24 小时有效），请重新导出")
		return
	}
	path := service.LogExportFilePath(task.TaskID)
	if _, err := os.Stat(path); err != nil {
		common.ApiErrorMsg(c, "导出文件已被清理，请重新导出")
		return
	}
	filename := filepath.Base(strings.TrimSpace(result.Filename))
	if filename == "" || filename == "." || filename == string(filepath.Separator) {
		filename = task.TaskID + ".csv"
	}
	c.FileAttachment(path, filename)
}

type logExportTaskRequest struct {
	TaskId string `json:"task_id"`
}

// RetryLogExport 失败任务重试（按原参数新建任务）。
func RetryLogExport(c *gin.Context) {
	var req logExportTaskRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	task, err := service.RetryLogExport(req.TaskId)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": task.ToResponse()})
}

// CancelLogExport 取消排队/生成中的导出任务。
func CancelLogExport(c *gin.Context) {
	var req logExportTaskRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	task, err := service.CancelLogExport(req.TaskId)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": task.ToResponse()})
}

// DeleteLogExport 删除终态导出任务并回收文件。
func DeleteLogExport(c *gin.Context) {
	var req logExportTaskRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "请求体解析失败")
		return
	}
	if err := service.DeleteLogExport(req.TaskId); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": nil})
}
