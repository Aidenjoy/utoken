package controller

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// GetOperationSMTP 仅供本站超管读取发件人和中继参数，凭据仅返回是否已设置。
func GetOperationSMTP(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	cfg, _, err := model.ReadSMTP(c.Request.Context())
	smtpResponse(c, cfg, err)
}

// UpdateOperationSMTP 保存超管已确认的 SMTP 设置，禁止把解码错误或请求正文写入日志。
func UpdateOperationSMTP(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	var in model.SMTPChange
	if common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10), &in) != nil {
		common.ApiError(c, model.ErrOperation)
		return
	}
	actor := &model.User{Id: c.GetInt("id")}
	cfg, err := model.SaveSMTP(c.Request.Context(), actor, in)
	smtpResponse(c, cfg, err)
}

// TestOperationSMTP 只允许超管向单个邮箱试发一封固定邮件，不创建验证码或重置令牌。
func TestOperationSMTP(c *gin.Context) {
	c.Header("Cache-Control", "private, no-store")
	var in struct {
		Email    string
		Revision int64
		Confirm  bool
	}
	if common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 4096), &in) != nil || !in.Confirm {
		common.ApiError(c, model.ErrOperation)
		return
	}
	err := service.SendSMTPTest(c.Request.Context(), in.Email, in.Revision)
	if err == nil {
		common.SysLog(fmt.Sprintf("smtp test accepted actor=%d revision=%d", c.GetInt("id"), in.Revision))
	}
	smtpResponse(c, nil, err)
}

// smtpResponse 对超管只显示可定位问题的固定错误，不透传 SMTP 回包、命令或数据库信息。
func smtpResponse(c *gin.Context, data any, err error) {
	if err == nil {
		common.ApiSuccess(c, data)
		return
	}
	for _, known := range []error{model.ErrSMTPConfig, model.ErrSMTPSecret, model.ErrRevision, model.ErrOperation,
		model.ErrPointInput, service.ErrSMTPConnect, service.ErrSMTPAuth, service.ErrSMTPDelivery} {
		if errors.Is(err, known) {
			common.ApiError(c, known)
			return
		}
	}
	common.SysError(fmt.Sprintf("smtp failed path=%s actor=%d error=%T", c.FullPath(), c.GetInt("id"), err))
	common.ApiErrorMsg(c, "邮件配置读写失败，请检查数据库和本站加密密钥")
}
