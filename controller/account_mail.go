package controller

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"os"
	"time"
)

// accountMailSender 优先使用测试夹具注入的发件器。正式服务只支持校验证书的隐式 TLS。
func accountMailSender() func(string, string, string) error {
	if AccountMailer != nil {
		return AccountMailer
	}
	host := os.Getenv("ACCOUNT_SMTP_HOST")
	user := os.Getenv("ACCOUNT_SMTP_USER")
	password := os.Getenv("ACCOUNT_SMTP_PASSWORD")
	from := os.Getenv("ACCOUNT_SMTP_FROM")
	sender, err := mail.ParseAddress(from)
	if host == "" || user == "" || password == "" || err != nil || sender.Address != from {
		return nil
	}
	return func(email, purpose, code string) error {
		conn, err := tls.DialWithDialer(&net.Dialer{Timeout: 8 * time.Second}, "tcp", net.JoinHostPort(host, "465"), &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		if err != nil {
			return err
		}
		defer conn.Close()
		if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
			return err
		}
		client, err := smtp.NewClient(conn, host)
		if err != nil {
			return err
		}
		defer client.Close()
		if err = client.Auth(smtp.PlainAuth("", user, password, host)); err != nil {
			return err
		}
		if err = client.Mail(from); err != nil {
			return err
		}
		if err = client.Rcpt(email); err != nil {
			return err
		}
		body, err := client.Data()
		if err != nil {
			return err
		}
		if _, err = fmt.Fprintf(body, "From: %s\r\nTo: %s\r\nSubject: Verification code (%s)\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n友画 %s 验证码为 %s，请勿向他人泄露。若非本人操作，请忽略此邮件。\r\n", from, email, purpose, purpose, code); err != nil {
			return err
		}
		return body.Close()
	}
}
