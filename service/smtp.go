package service

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	ntlmssp "github.com/Azure/go-ntlmssp"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

var (
	ErrSMTPConnect  = errors.New("邮件服务器连接或 TLS 握手失败")
	ErrSMTPAuth     = errors.New("邮件服务器认证失败")
	ErrSMTPDelivery = errors.New("邮件服务器未接受邮件")
)

// smtpFailure 仅保留失败阶段、错误类型和 SMTP 状态码，服务端原始响应可能包含账号或邮件内容。
func smtpFailure(stage string, kind, err error) error {
	var reply *textproto.Error
	if errors.As(err, &reply) {
		common.SysError(fmt.Sprintf("smtp failed stage=%s error=%T code=%d", stage, err, reply.Code))
		return fmt.Errorf("%w (SMTP %d)", kind, reply.Code)
	}
	common.SysError(fmt.Sprintf("smtp failed stage=%s error=%T", stage, err))
	return kind
}

// sendSMTP 按本次配置快照投递单封纯文本邮件，只有 DATA 被服务器确认才表示受理成功。
func sendSMTP(ctx context.Context, cfg model.SMTPSettings, password, recipient, subject, body string) error {
	if !model.ValidCanvasEmail(cfg.From) || !model.ValidCanvasEmail(recipient) || strings.ContainsAny(subject, "\r\n") {
		return model.ErrPointInput
	}
	// 步骤1：后台配置必须拨到已校验的公网 IP，避免域名在检查后重新解析到内网。
	dialer := protectedFetchDialer{
		resolver:    net.DefaultResolver,
		dialContext: (&net.Dialer{}).DialContext,
		getProtection: func() (*common.SSRFProtection, bool, error) {
			return &common.SSRFProtection{ApplyIPFilterForDomain: true}, cfg.Source != "environment", nil
		},
	}
	dialCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	conn, err := dialer.DialContext(dialCtx, "tcp", net.JoinHostPort(cfg.Server, strconv.Itoa(cfg.Port)))
	cancel()
	if err != nil {
		return smtpFailure("dial", ErrSMTPConnect, err)
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if err = conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return smtpFailure("deadline", ErrSMTPConnect, err)
	}

	// 步骤2：仅允许环境变量中的回环 IP 用于明文模拟，外部中继必须验证 TLS 证书。
	tlsConfig := &tls.Config{ServerName: cfg.Server, MinVersion: tls.VersionTLS12}
	transport := conn
	if cfg.SSL {
		transport = tls.Client(conn, tlsConfig)
	}
	client, err := smtp.NewClient(transport, cfg.Server)
	if err != nil {
		return smtpFailure("greeting", ErrSMTPConnect, err)
	}
	defer client.Close()
	local := cfg.Source == "environment" && net.ParseIP(cfg.Server).IsLoopback()
	if !cfg.SSL && !local {
		if err = client.StartTLS(tlsConfig); err != nil {
			return smtpFailure("starttls", ErrSMTPConnect, err)
		}
	}
	if cfg.Account != "" {
		auth := &smtpAuth{username: cfg.Account, password: password, forceLogin: cfg.ForceLogin}
		if err = client.Auth(auth); err != nil {
			return smtpFailure("auth", ErrSMTPAuth, err)
		}
	}

	// 步骤3：仅投递给已校验的单一收件人。确认受理后不因连接关闭失败而重复投递。
	if err = client.Mail(cfg.From); err != nil {
		return smtpFailure("sender", ErrSMTPDelivery, err)
	}
	if err = client.Rcpt(recipient); err != nil {
		return smtpFailure("recipient", ErrSMTPDelivery, err)
	}
	writer, err := client.Data()
	if err != nil {
		return smtpFailure("data", ErrSMTPDelivery, err)
	}
	_, domain, _ := strings.Cut(cfg.From, "@")
	_, err = fmt.Fprintf(writer, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <%s@%s>\r\n"+
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n",
		cfg.From, recipient, mime.BEncoding.Encode("UTF-8", subject), time.Now().Format(time.RFC1123Z), rand.Text(), domain, body)
	if err != nil {
		return smtpFailure("body", ErrSMTPDelivery, err)
	}
	if err = writer.Close(); err != nil {
		return smtpFailure("accept", ErrSMTPDelivery, err)
	}
	_ = client.Quit()
	return nil
}

// smtpAuth 将认证状态限定在单条 SMTP 连接，不在配置切换时共享账号或口令。
type smtpAuth struct {
	username, password string
	forceLogin         bool
	mechanism          string
}

// Start 根据中继声明选择认证机制，兼容原站的强制 LOGIN 和企业邮箱设置。
func (a *smtpAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS && !net.ParseIP(server.Name).IsLoopback() {
		return "", nil, ErrSMTPAuth
	}
	var plain, login, ntlm bool
	for _, mechanism := range server.Auth {
		switch strings.ToUpper(mechanism) {
		case "PLAIN":
			plain = true
		case "LOGIN":
			login = true
		case "NTLM":
			ntlm = true
		}
	}
	name := strings.ToLower(a.username)
	preferLogin := strings.Contains(name, "outlook") || strings.Contains(name, "onmicrosoft") ||
		strings.EqualFold(server.Name, "smtp.sendcloud.net") || strings.EqualFold(server.Name, "smtp.azurecomm.net")
	if len(server.Auth) == 0 {
		login = preferLogin
	}
	switch {
	case a.forceLogin || login && (preferLogin || !plain):
		a.mechanism = "LOGIN"
		return a.mechanism, nil, nil
	case ntlm && !plain:
		a.mechanism = "NTLM"
		message, err := ntlmssp.NewNegotiateMessage("", "")
		return a.mechanism, message, err
	default:
		return smtp.PlainAuth("", a.username, a.password, server.Name).Start(server)
	}
}

// Next 仅响应当前认证机制的挑战，拒绝意外响应，避免把服务端内容写入错误。
func (a *smtpAuth) Next(challenge []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch a.mechanism {
	case "LOGIN":
		switch strings.ToLower(strings.TrimSpace(string(challenge))) {
		case "username:":
			return []byte(a.username), nil
		case "password:":
			return []byte(a.password), nil
		}
	case "NTLM":
		return ntlmssp.NewAuthenticateMessage(challenge, a.username, a.password, nil)
	}
	return nil, ErrSMTPAuth
}
