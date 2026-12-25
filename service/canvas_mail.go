package service

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"fmt"
	"net"
	"net/smtp"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

// SendCanvasVerification 按固定站点地址构造邮件，外部 SMTP 必须使用经过证书校验的 TLS。
func SendCanvasVerification(ctx context.Context, email, purpose string) error {
	email = model.NormalizeEmail(email)
	addr, from := os.Getenv("CANVAS_SMTP_ADDR"), os.Getenv("CANVAS_SMTP_FROM")
	host, port, err := net.SplitHostPort(addr)
	if err != nil || !model.ValidCanvasEmail(from) {
		return model.ErrDatabase
	}
	local := net.ParseIP(host).IsLoopback()
	if !model.ValidCanvasEmail(email) || !common.CheckDailySendLimit(email, purpose, 20) {
		return model.ErrPointInput
	}
	code := common.GenerateNumericVerificationCode(6)
	if code == "" {
		return model.ErrDatabase
	}
	body := "注册验证码 " + code + "，请勿转发。"
	if purpose == "reset" {
		code = rand.Text()
		origin, e := url.Parse(os.Getenv("CANVAS_PUBLIC_URL"))
		if e != nil || origin.Hostname() == "" || origin.User != nil || origin.Scheme != "https" && !(local && origin.Scheme == "http" && net.ParseIP(origin.Hostname()).IsLoopback()) {
			return model.ErrDatabase
		}
		origin.Path = "/sign-in"
		origin.RawQuery = url.Values{"email": {email}, "token": {code}, "reset": {"true"}}.Encode()
		body = "请打开以下链接重置密码。如非本人操作请忽略。\r\n" + origin.String()
	}
	send, err := model.IssueCanvasCode(ctx, email, purpose, code)
	if err != nil || !send {
		return err
	}
	// 步骤1：只连接管理员配置的邮件中继。测试允许纯回环明文，外部强制 TLS。
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if port == "465" {
		conn = tls.Client(conn, cfg)
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer client.Close()
	if !local && port != "465" {
		if err = client.StartTLS(cfg); err != nil {
			return err
		}
	}
	if name := os.Getenv("CANVAS_SMTP_USER"); name != "" {
		if err = client.Auth(smtp.PlainAuth("", name, os.Getenv("CANVAS_SMTP_PASSWORD"), host)); err != nil {
			return err
		}
	}
	// 步骤2：发送失败不记录邮件内容或令牌，保留重发间隔。
	if err = client.Mail(from); err != nil {
		return err
	}
	if err = client.Rcpt(email); err != nil {
		return err
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(writer, "From: %s\r\nTo: %s\r\nSubject: Canvas %s\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s\r\n", from, email, strings.ToUpper(purpose), body)
	if err != nil {
		return err
	}
	return writer.Close()
}
