package main

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/internal/paytest"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// shopFixture 只在显式启动的回环测试中注册邮件接收、重复通知及会员账期夹具。
func shopFixture(t *testing.T, app *gin.Engine) {
	var key [32]byte
	_, err := rand.Read(key[:])
	require.NoError(t, err)
	provider := paytest.New(key[:])
	model.Sandbox = provider
	var mail sync.Map
	controller.AccountMailer = func(email, purpose, code string) error { mail.Store(email, code); return nil }
	_, err = model.ApplyPoints(t.Context(), 3, 3, model.PointCommand{Action: "grant", RequestKey: "pre_binding", Amount: 37})
	require.NoError(t, err)
	// 升级前的本地素材只创建元数据，不访问对象存储。
	asset := model.SourceAsset{UserID: 3, RefID: "fixture-owned-before-bind", AssetType: "Image", Name: "Before binding", Status: model.AssetStatusActive}
	require.NoError(t, model.DB.Where("ref_id=?", asset.RefID).FirstOrCreate(&asset).Error)
	app.GET("/fixture/mail", func(c *gin.Context) {
		code, ok := mail.LoadAndDelete(c.Query("email"))
		if !ok {
			c.AbortWithStatus(404)
			return
		}
		c.String(200, "%s", code)
	})
	app.POST("/fixture/replay", func(c *gin.Context) {
		id, err := strconv.ParseInt(c.Query("order"), 10, 64)
		var o model.PaymentOrder
		if err != nil || id <= 0 || model.DB.First(&o, id).Error != nil {
			c.AbortWithStatus(400)
			return
		}
		notice := provider.Result(o.PaymentRequest(), "paid")
		if c.Query("tampered") == "1" {
			notice.Amount++
		}
		body, err := common.Marshal(notice)
		if err != nil {
			c.AbortWithStatus(400)
			return
		}
		// 重放经过正式通知路由与反序列化流程。签名载荷不会返回浏览器。
		req := httptest.NewRequestWithContext(c.Request.Context(), "POST", "/api/shop/notify", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		c.Data(w.Code, "application/json", w.Body.Bytes())
	})
	app.POST("/fixture/member", func(c *gin.Context) {
		uid, err := strconv.Atoi(c.Query("user"))
		var m model.UserMembership
		if err != nil || uid <= 0 || model.DB.Where("user_id=?", uid).First(&m).Error != nil {
			c.AbortWithStatus(400)
			return
		}
		now := time.Now().Unix()
		switch c.Query("step") {
		case "grant":
			if m.NextGrant <= m.Start {
				c.AbortWithStatus(400)
				return
			}
			elapsed := m.NextGrant - m.Start
			err = model.DB.Model(&m).Updates(map[string]any{"starts_at": now - elapsed - 1, "next_grant": now - 1}).Error
		case "expire":
			err = model.DB.Model(&m).Update("ends_at", now).Error
		default:
			c.AbortWithStatus(400)
			return
		}
		if err == nil {
			err = model.RunMembership(c.Request.Context())
		}
		if err != nil {
			c.AbortWithStatus(500)
			return
		}
		common.ApiSuccess(c, fmt.Sprint(m.ID))
	})
}
