package common

import (
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net/smtp"
	"slices"
	"strings"
	"time"
)

// EmailAttachment 是一封邮件携带的附件。ContentType 留空时按
// application/octet-stream 发送；Filename 仅作为展示名，不参与落盘路径。
type EmailAttachment struct {
	Filename    string
	ContentType string
	Data        []byte
}

func generateMessageID() (string, error) {
	split := strings.Split(SMTPFrom, "@")
	if len(split) < 2 {
		return "", fmt.Errorf("invalid SMTP account")
	}
	domain := strings.Split(SMTPFrom, "@")[1]
	return fmt.Sprintf("<%d.%s@%s>", time.Now().UnixNano(), GetRandomString(12), domain), nil
}

func shouldUseSMTPLoginAuth() bool {
	if SMTPForceAuthLogin {
		return true
	}
	return isOutlookServer(SMTPAccount) || slices.Contains(EmailLoginAuthServerList, SMTPServer)
}

func getSMTPAuth() smtp.Auth {
	return AutoSMTPAuth(SMTPAccount, SMTPToken)
}

func shouldAuthenticateSMTP() bool {
	return SMTPAccount != "" && SMTPToken != ""
}

func smtpTLSConfig() *tls.Config {
	return &tls.Config{
		ServerName:         SMTPServer,
		InsecureSkipVerify: SMTPInsecureSkipVerify, // #nosec G402 -- admin-controlled SMTP compatibility option.
	}
}

func newSMTPClient(addr string) (*smtp.Client, error) {
	if SMTPSSLEnabled || (SMTPPort == 465 && !SMTPStartTLSEnabled) {
		conn, err := tls.Dial("tcp", addr, smtpTLSConfig())
		if err != nil {
			return nil, err
		}
		client, err := smtp.NewClient(conn, SMTPServer)
		if err != nil {
			_ = conn.Close()
			return nil, err
		}
		return client, nil
	}

	client, err := smtp.Dial(addr)
	if err != nil {
		return nil, err
	}

	if SMTPStartTLSEnabled {
		startTLSSupported, _ := client.Extension("STARTTLS")
		if !startTLSSupported {
			_ = client.Close()
			return nil, fmt.Errorf("SMTP server does not support STARTTLS")
		}
		if err := client.StartTLS(smtpTLSConfig()); err != nil {
			_ = client.Close()
			return nil, err
		}
	}

	return client, nil
}

// sanitizeHeaderValue 去掉 CR/LF，避免收件人或附件名里的换行注入额外邮件头。
func sanitizeHeaderValue(value string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(value)
}

// encodeBase64Lines 按 RFC 2045 每行 76 字符折行，兼容对行长敏感的邮件网关。
func encodeBase64Lines(data []byte) string {
	encoded := base64.StdEncoding.EncodeToString(data)
	var builder strings.Builder
	for len(encoded) > 76 {
		builder.WriteString(encoded[:76])
		builder.WriteString("\r\n")
		encoded = encoded[76:]
	}
	builder.WriteString(encoded)
	return builder.String()
}

// buildAttachmentPart 渲染单个附件段（不含前后 boundary）。文件名通过
// mime.FormatMediaType 生成，非 ASCII 名称会按 RFC 2231 编码，避免乱码。
func buildAttachmentPart(attachment EmailAttachment, boundary string) string {
	contentType := attachment.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	filename := sanitizeHeaderValue(attachment.Filename)
	disposition := mime.FormatMediaType("attachment", map[string]string{"filename": filename})
	if disposition == "" {
		disposition = fmt.Sprintf(`attachment; filename="%s"`, strings.ReplaceAll(filename, `"`, ""))
	}
	return fmt.Sprintf("--%s\r\n"+
		"Content-Type: %s\r\n"+
		"Content-Transfer-Encoding: base64\r\n"+
		"Content-Disposition: %s\r\n\r\n"+
		"%s\r\n",
		boundary, contentType, disposition, encodeBase64Lines(attachment.Data))
}

// formatFromHeader 生成 From 头：显示名去 CR/LF 防注入，非 ASCII 名称按 RFC 2047
// 编码，保证「云大师」等中文发件人名称在各类邮件客户端正常显示。
func formatFromHeader(fromName string) string {
	name := strings.TrimSpace(sanitizeHeaderValue(fromName))
	if name == "" {
		name = SystemName
	}
	return fmt.Sprintf("%s <%s>", mime.QEncoding.Encode("utf-8", name), SMTPFrom)
}

func buildMultipartEmail(senderName, receiver, encodedSubject, messageID string, content string, attachments []EmailAttachment) []byte {
	boundary := "newapi-" + GetRandomString(24)
	var builder strings.Builder
	builder.WriteString(fmt.Sprintf("To: %s\r\n"+
		"From: %s\r\n"+
		"Subject: %s\r\n"+
		"Date: %s\r\n"+
		"Message-ID: %s\r\n"+
		"MIME-Version: 1.0\r\n"+
		"Content-Type: multipart/mixed; boundary=\"%s\"\r\n\r\n",
		sanitizeHeaderValue(receiver), formatFromHeader(senderName), encodedSubject,
		time.Now().Format(time.RFC1123Z), messageID, boundary))
	builder.WriteString(fmt.Sprintf("--%s\r\n"+
		"Content-Type: text/html; charset=UTF-8\r\n"+
		"Content-Transfer-Encoding: 8bit\r\n\r\n"+
		"%s\r\n", boundary, content))
	for _, attachment := range attachments {
		builder.WriteString(buildAttachmentPart(attachment, boundary))
	}
	builder.WriteString("--" + boundary + "--\r\n")
	return []byte(builder.String())
}

// SendEmail 发送纯 HTML 邮件（无附件）。
func SendEmail(subject string, receiver string, content string) error {
	return SendEmailWithAttachments(subject, receiver, content, nil)
}

// SendEmailWithAttachments 发送 HTML 正文并携带附件（multipart/mixed）。
// 无附件时保持与历史一致的单一 text/html 报文，避免影响既有收件端行为。
func SendEmailWithAttachments(subject string, receiver string, content string, attachments []EmailAttachment) error {
	return SendEmailWithSenderName(SystemName, subject, receiver, content, attachments)
}

// SendEmailWithSenderName 同 SendEmailWithAttachments，但显式指定发件人显示名
// （如月度账单固定使用「云大师」，不随站点 SystemName 变化）；显示名留空时回退
// SystemName。
func SendEmailWithSenderName(senderName string, subject string, receiver string, content string, attachments []EmailAttachment) error {
	if SMTPFrom == "" { // for compatibility
		SMTPFrom = SMTPAccount
	}
	id, err2 := generateMessageID()
	if err2 != nil {
		return err2
	}
	if SMTPServer == "" && SMTPAccount == "" {
		return fmt.Errorf("SMTP 服务器未配置")
	}
	encodedSubject := fmt.Sprintf("=?UTF-8?B?%s?=", base64.StdEncoding.EncodeToString([]byte(subject)))
	var mail []byte
	if len(attachments) == 0 {
		mail = []byte(fmt.Sprintf("To: %s\r\n"+
			"From: %s\r\n"+
			"Subject: %s\r\n"+
			"Date: %s\r\n"+
			"Message-ID: %s\r\n"+ // 添加 Message-ID 头
			"Content-Type: text/html; charset=UTF-8\r\n\r\n%s\r\n",
			sanitizeHeaderValue(receiver), formatFromHeader(senderName), encodedSubject, time.Now().Format(time.RFC1123Z), id, content))
	} else {
		mail = buildMultipartEmail(senderName, receiver, encodedSubject, id, content, attachments)
	}
	auth := getSMTPAuth()
	addr := fmt.Sprintf("%s:%d", SMTPServer, SMTPPort)
	to := strings.Split(receiver, ";")
	var err error
	client, err := newSMTPClient(addr)
	if err != nil {
		return err
	}
	defer client.Close()
	if shouldAuthenticateSMTP() {
		if err = client.Auth(auth); err != nil {
			return err
		}
	}
	if err = client.Mail(SMTPFrom); err != nil {
		return err
	}
	for _, recipient := range to {
		recipient = strings.TrimSpace(recipient)
		if recipient == "" {
			continue
		}
		if err = client.Rcpt(recipient); err != nil {
			return err
		}
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	_, err = w.Write(mail)
	if err != nil {
		return err
	}
	err = w.Close()
	if err != nil {
		return err
	}
	err = client.Quit()
	if err != nil {
		SysError(fmt.Sprintf("failed to send email to %s: %v", receiver, err))
	}
	return err
}
