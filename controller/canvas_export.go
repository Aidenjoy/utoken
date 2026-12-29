package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// CanvasExportScope 使用服务端认可的四种导出类型复核实时读权限。
func CanvasExportScope(c *gin.Context) {
	if err := model.CheckCanvasExportAccess(c.Request.Context(), c.GetInt("id"), c.GetInt("role"), c.Param("kind")); err != nil {
		canvasError(c, err)
		return
	}
	c.Next()
}

// CanvasExportCreate 与列表共用筛选参数，批次和流水另指定所在账户。落库后只通知后台执行器。
func CanvasExportCreate(c *gin.Context) {
	var q model.CanvasAdminFilter
	accountID, err := strconv.Atoi(c.DefaultQuery("account_id", "0"))
	if err != nil || len(c.Request.URL.RawQuery) > 8192 || c.ShouldBindQuery(&q) != nil {
		canvasError(c, model.ErrPointInput)
		return
	}
	task, err := model.CreateCanvasExport(c.Request.Context(), c.GetInt("id"), c.GetString("username"), c.Param("kind"), accountID, q)
	if err != nil {
		canvasError(c, err)
		return
	}
	service.WakeCanvasExports()
	common.ApiSuccess(c, task)
}

// CanvasExportList 返回本人的任务分页，区分提交任务的操作人和批次、流水对应的目标用户。
func CanvasExportList(c *gin.Context) {
	var q model.CanvasAdminFilter
	if c.ShouldBindQuery(&q) != nil || !q.Valid() {
		canvasError(c, model.ErrPointInput)
		return
	}
	page, err := model.ListCanvasExports(c.Request.Context(), c.GetInt("id"), c.Param("kind"), q)
	if err != nil {
		canvasError(c, err)
		return
	}
	// 同一操作人可为不同用户导出明细。只批量解析本页的目标账号，注销后仅保留编号。
	ids := operationUserIDs{}
	for _, task := range page.Items {
		ids.add(task.AccountID)
	}
	names, err := ids.usernames(model.DB.WithContext(c.Request.Context()))
	if err != nil {
		canvasError(c, err)
		return
	}
	for i := range page.Items {
		page.Items[i].AccountUsername = names[page.Items[i].AccountID]
	}
	common.ApiSuccess(c, page)
}

// canvasOwnedExport 仅按当前会话和路径中的数字任务号取记录，不接受客户端文件名。
func canvasOwnedExport(c *gin.Context) (model.CanvasExportTask, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id < 1 {
		return model.CanvasExportTask{}, model.ErrPointInput
	}
	return model.FindCanvasExport(c.Request.Context(), c.GetInt("id"), c.Param("kind"), id)
}

// CanvasExportDownload 仅传输已就绪且在有效期内的文件，不在请求线程重跑导出。
func CanvasExportDownload(c *gin.Context) {
	task, err := canvasOwnedExport(c)
	if err != nil {
		canvasError(c, err)
		return
	}
	file, err := service.OpenCanvasExport(c.Request.Context(), task)
	if err != nil {
		canvasError(c, err)
		return
	}
	defer file.Close()
	name := task.View().FileName
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+name+`"`)
	c.Header("X-Content-Type-Options", "nosniff")
	http.ServeContent(c.Writer, c.Request, name, task.UpdateTime, file)
}

// CanvasExportDelete 只允许删除本人已结束的任务，同时移除私有文件。
func CanvasExportDelete(c *gin.Context) {
	task, err := canvasOwnedExport(c)
	if err == nil {
		err = service.DeleteCanvasExport(c.Request.Context(), task)
	}
	if err != nil {
		canvasError(c, err)
		return
	}
	common.ApiSuccess(c, true)
}
