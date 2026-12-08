package controller

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// 上游对账（运营工作台）：模板下载、渠道选项、上传账单执行对账、结果导出。
// run 与 export 均为无状态 multipart 请求（file + channel_id + start/end + 容差），
// export 用同一份文件重新对账后输出全量明细，服务端不缓存结果。

const (
	upstreamReconRunDetailCap  = 5000 // run 响应明细上限，超出截断（export 全量）
	upstreamReconFileIssueCap  = 100  // run 响应文件问题行上限
	upstreamReconMultipartSlop = 1 << 20
)

// GetUpstreamReconTemplate 下载对账模板（必需列表头 + 填写说明）。
func GetUpstreamReconTemplate(c *gin.Context) {
	f, err := service.BuildUpstreamReconTemplate()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	defer f.Close()
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", `attachment; filename="upstream-recon-template.xlsx"`)
	if err := f.Write(c.Writer); err != nil {
		common.SysError("upstream recon template write failed: " + err.Error())
	}
}

// GetUpstreamReconChannels 渠道下拉选项。复用运营工作台权限组，
// 不走 /api/channel（其权限面向渠道管理页）。
func GetUpstreamReconChannels(c *gin.Context) {
	options, err := model.GetUpstreamReconChannelOptions()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, options)
}

// parseUpstreamReconForm 解析 run/export 共用的 multipart 表单。
// 出错时已写入响应，返回 ok=false。
func parseUpstreamReconForm(c *gin.Context) (channelId int, start, end int64, opts service.UpstreamReconOptions, filename string, data []byte, ok bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, service.UpstreamReconMaxFileSize+upstreamReconMultipartSlop)
	channelId, _ = strconv.Atoi(c.PostForm("channel_id"))
	if channelId <= 0 {
		common.ApiErrorMsg(c, "请选择要对账的渠道")
		return
	}
	start, _ = strconv.ParseInt(c.PostForm("start"), 10, 64)
	end, _ = strconv.ParseInt(c.PostForm("end"), 10, 64)
	if start <= 0 || end <= 0 {
		common.ApiErrorMsg(c, "请选择对账时间范围")
		return
	}
	if start > end {
		common.ApiErrorMsg(c, "开始时间不能晚于结束时间")
		return
	}
	if v := c.PostForm("time_tolerance_minutes"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 || n > service.UpstreamReconMaxTimeToleranceMinutes {
			common.ApiErrorMsg(c, fmt.Sprintf("时间容差须为 0~%d 的整数（分钟），0 表示使用默认值 %d", service.UpstreamReconMaxTimeToleranceMinutes, service.UpstreamReconDefaultTimeToleranceMinutes))
			return
		}
		opts.TimeToleranceMinutes = n
	}
	if v := c.PostForm("cost_tolerance"); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 || f > service.UpstreamReconMaxCostTolerance {
			common.ApiErrorMsg(c, fmt.Sprintf("金额容差须为 0~%g 的数字，0 表示使用默认值 %g", service.UpstreamReconMaxCostTolerance, service.UpstreamReconDefaultCostTolerance))
			return
		}
		opts.CostTolerance = f
	}
	fileHeader, err := c.FormFile("file")
	if err != nil {
		common.ApiErrorMsg(c, "请上传对账文件（.xlsx / .xls / .csv）")
		return
	}
	file, err := fileHeader.Open()
	if err != nil {
		common.ApiErrorMsg(c, "读取上传文件失败，请重试")
		return
	}
	defer file.Close()
	data, err = io.ReadAll(io.LimitReader(file, service.UpstreamReconMaxFileSize+1))
	if err != nil {
		common.ApiErrorMsg(c, "读取上传文件失败，请重试")
		return
	}
	if len(data) > service.UpstreamReconMaxFileSize {
		common.ApiErrorMsg(c, "文件大小超过上限 10MB，请拆分后分批对账")
		return
	}
	filename = fileHeader.Filename
	ok = true
	return
}

// RunUpstreamRecon 上传账单执行对账，返回汇总 + 明细（明细/文件问题有截断上限）。
func RunUpstreamRecon(c *gin.Context) {
	channelId, start, end, opts, filename, data, ok := parseUpstreamReconForm(c)
	if !ok {
		return
	}
	parsed, err := service.ParseUpstreamReconFile(filename, data)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	result, err := service.RunUpstreamRecon(channelId, start, end, opts, parsed)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if len(result.Details) > upstreamReconRunDetailCap {
		result.Details = result.Details[:upstreamReconRunDetailCap]
		result.DetailsTruncated = true
	}
	if len(result.FileIssues) > upstreamReconFileIssueCap {
		result.FileIssues = result.FileIssues[:upstreamReconFileIssueCap]
		result.FileIssuesTruncated = true
	}
	common.ApiSuccess(c, result)
}

// ExportUpstreamRecon 用同一份文件重新对账并导出全量结果 Excel。
func ExportUpstreamRecon(c *gin.Context) {
	channelId, start, end, opts, filename, data, ok := parseUpstreamReconForm(c)
	if !ok {
		return
	}
	parsed, err := service.ParseUpstreamReconFile(filename, data)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	result, err := service.RunUpstreamRecon(channelId, start, end, opts, parsed)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	f, err := service.BuildUpstreamReconExport(result)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	defer f.Close()
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", `attachment; filename="upstream-recon-`+time.Now().Format("20060102-150405")+`.xlsx"`)
	if err := f.Write(c.Writer); err != nil {
		common.SysError("upstream recon export write failed: " + err.Error())
	}
}
