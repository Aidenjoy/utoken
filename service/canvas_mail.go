package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// SendCanvasVerification 先校验中继配置，再签发一次性凭证，注册和重置共用同一发信通道。
func SendCanvasVerification(ctx context.Context, email, purpose string) error {
	email = model.NormalizeEmail(email)
	if !model.ValidCanvasEmail(email) || (purpose != "register" && purpose != "reset") {
		return model.ErrPointInput
	}
	// 步骤1：未配置时不占用邮箱的每日次数和 60 秒重发窗口。
	cfg, password, err := model.ReadSMTP(ctx)
	if err != nil {
		common.SysError(fmt.Sprintf("smtp failed stage=read error=%T", err))
		return err
	}
	if !cfg.Configured || purpose == "reset" && !cfg.ValidResetURL() {
		common.SysError(fmt.Sprintf("smtp failed stage=config source=%s configured=%t reset_url=%t", cfg.Source, cfg.Configured, cfg.ValidResetURL()))
		return errors.Join(model.ErrDatabase, model.ErrSMTPConfig)
	}
	if !common.CheckDailySendLimit(email, purpose, 20) {
		return model.ErrPointInput
	}

	// 步骤2：重置链接只使用已校验的站点地址，不接受请求头指定的域名。
	var code, subject, body string
	if purpose == "reset" {
		code = rand.Text()
		query := url.Values{"email": {email}, "token": {code}, "reset": {"true"}}
		subject = "重置密码"
		body = "请打开以下链接重置密码。如非本人操作请忽略。\r\n" + cfg.PublicURL + "/sign-in?" + query.Encode()
	} else {
		code = common.GenerateNumericVerificationCode(6)
		if code == "" {
			return model.ErrDatabase
		}
		subject = "注册验证码"
		body = "注册验证码 " + code + "，请勿转发。"
	}
	// 步骤3：保留原有重复注册、重发间隔和未知邮箱静默处理规则。
	send, err := model.IssueCanvasCode(ctx, email, purpose, code)
	if err != nil || !send {
		return err
	}
	return sendSMTP(ctx, cfg, password, email, subject, body)
}

// SendSMTPTest 仅使用已生效的指定版本，固定内容，不能通过测试接口覆盖中继或发送任意正文。
func SendSMTPTest(ctx context.Context, recipient string, revision int64) error {
	recipient = model.NormalizeEmail(recipient)
	if !model.ValidCanvasEmail(recipient) {
		return model.ErrPointInput
	}
	cfg, password, err := model.ReadSMTP(ctx)
	if err != nil {
		return err
	}
	if cfg.Revision != revision {
		return model.ErrRevision
	}
	if !cfg.Configured {
		return model.ErrSMTPConfig
	}
	return sendSMTP(ctx, cfg, password, recipient, "SMTP 测试邮件", "此邮件由本站超级管理员发起，用于确认邮件投递是否正常。")
}
