//go:build canvasqa

package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// TestCanvasMailDelivery 只在回环 SMTP 捕获邮件内容，验证重置链接来源、接收人及失败时的重发限制。
func TestCanvasMailDelivery(t *testing.T) {
	database(t)
	t.Setenv("CANVAS_SMTP_FROM", "noreply@example.invalid")
	t.Setenv("CANVAS_SMTP_ADDR", "invalid")
	send := func(to, purpose string) error { return service.SendCanvasVerification(t.Context(), to, purpose) }
	const to = "receiver@example.invalid"
	require.ErrorIs(t, send(to, "register"), model.ErrDatabase)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer listener.Close()
	require.NoError(t, listener.(*net.TCPListener).SetDeadline(time.Now().Add(8*time.Second)))
	t.Setenv("CANVAS_SMTP_ADDR", listener.Addr().String())
	t.Setenv("CANVAS_PUBLIC_URL", "http://bad.invalid")
	require.ErrorIs(t, send(to, "reset"), model.ErrDatabase)
	require.ErrorIs(t, send("a\r\nb@example.invalid", "register"), model.ErrPointInput)
	t.Setenv("CANVAS_PUBLIC_URL", "https://qa.example.invalid")
	done := make(chan error, 1)
	go func() { done <- send(to, "register") }()
	conn, err := listener.Accept()
	require.NoError(t, err)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(5*time.Second)))
	_, err = io.WriteString(conn, "220 qa.invalid\r\n")
	require.NoError(t, err)
	r := textproto.NewReader(bufio.NewReader(conn))
	for _, cmd := range []string{"EHLO ", "MAIL FROM:<noreply@example.invalid>", "RCPT TO:<" + to + ">", "DATA"} {
		line, err := r.ReadLine()
		require.NoError(t, err)
		require.True(t, strings.HasPrefix(line, cmd), cmd)
		code := 250
		if cmd == "DATA" {
			code = 354
		}
		_, err = fmt.Fprintf(conn, "%d ok\r\n", code)
		require.NoError(t, err)
	}
	msg, err := r.ReadDotBytes()
	require.NoError(t, err)
	require.Contains(t, string(msg), "To: "+to)
	require.Regexp(t, "注册验证码 [0-9]{6}", string(msg))
	_, err = io.WriteString(conn, "550 Rejected\r\n")
	require.NoError(t, err)
	require.ErrorContains(t, <-done, "550")
	require.ErrorIs(t, send(to, "register"), model.ErrPointConflict)
}

// TestCanvasMailResetHTTP 核对跨站拒绝、未知邮箱不泄漏、一次性密码及重置结果缓存策略。
func TestCanvasMailResetHTTP(t *testing.T) {
	database(t)
	t.Setenv("CANVAS_SMTP_FROM", "noreply@example.invalid")
	t.Setenv("CANVAS_SMTP_ADDR", "127.0.0.1:0")
	t.Setenv("CANVAS_PUBLIC_URL", "https://qa.example.invalid")
	setup, login := constant.Setup, common.PasswordLoginEnabled
	constant.Setup, common.PasswordLoginEnabled = true, true
	t.Cleanup(func() { constant.Setup, common.PasswordLoginEnabled = setup, login })
	const email = "reset@qa.invalid"
	const token = "0000000000000000000000000000"
	_, err := model.IssueCanvasCode(t.Context(), email, "register", "234567")
	require.NoError(t, err)
	_, err = service.RegisterLocal(t.Context(), "newuser", "qa-original-password", model.CanvasRegistration{Email: email, Code: "234567"})
	require.NoError(t, err)
	_, err = model.IssueCanvasCode(t.Context(), email, "reset", token)
	require.NoError(t, err)
	r := gin.New()
	r.POST("/api/user/reset", controller.CanvasMail)
	r.POST("/api/user/verification", controller.CanvasMail)
	const payload = `{"email":"reset@qa.invalid","token":"` + token + `"}`
	for _, step := range []struct {
		action, body, origin string
		status               int
	}{
		{"verification", `{"email":"unknown@qa.invalid","purpose":"reset"}`, "", 200},
		{"verification", `{"email":"unknown@qa.invalid","purpose":"invalid"}`, "", 400},
		{"verification", `{"email":"broken","purpose":"reset"}`, "", 400},
		{"reset", payload, "https://cross.invalid", 400},
		{"reset", payload, "", 200},
		{"reset", payload, "", 400},
	} {
		req := httptest.NewRequest("POST", "/api/user/"+step.action, strings.NewReader(step.body))
		req.Header.Set("Content-Type", "application/json")
		if step.origin != "" {
			req.Header.Set("Origin", step.origin)
		}
		res := httptest.NewRecorder()
		r.ServeHTTP(res, req)
		require.Equal(t, step.status, res.Code, step.action)
		require.Contains(t, res.Header().Get("Cache-Control"), "no-store")
		if step.action == "reset" && res.Code == 200 {
			var body struct{ Data struct{ Password string } }
			require.NoError(t, common.Unmarshal(res.Body.Bytes(), &body))
			require.NotEmpty(t, body.Data.Password)
			_, err = service.LoginLocal(t.Context(), email, body.Data.Password)
			require.NoError(t, err)
		}
	}
}
