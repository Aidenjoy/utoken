package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestBillingLostResult 模拟已生成但客户端超时及只返回部分图片，禁止自动退款或重新领取提交权。
func TestBillingLostResult(t *testing.T) {
	prev, secret := model.DB, common.CryptoSecret
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "orders.sqlite")), &gorm.Config{})
	require.NoError(t, err)
	model.DB = db
	common.CryptoSecret = "fixture"
	t.Cleanup(func() { model.DB = prev; common.CryptoSecret = secret })
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	model.InitCol()
	require.NoError(t, model.MigrateCreativeTables())
	require.NoError(t, model.InitPoints())
	require.NoError(t, model.InitOperations())
	require.NoError(t, model.InitBilling())
	root := &model.User{Username: "admin", Role: 100}
	require.NoError(t, root.Insert())
	ctx := t.Context()
	timed, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	var completed atomic.Int32
	const key = "test-platform-key"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct{ N int }
		assert.NoError(t, common.DecodeJson(r.Body, &payload))
		assert.Equal(t, 2, payload.N)
		assert.Equal(t, "Bearer "+key, r.Header.Get("Authorization"))
		if completed.Add(1) == 1 {
			cancel(context.DeadlineExceeded)
			<-r.Context().Done()
			return
		}
		fmt.Fprint(w, `{"data":[{"url":"https://example.invalid/one"}]}`)
	}))
	defer srv.Close()
	t.Setenv("CREATIVE_MODEL_ALLOWED_HOSTS", "127.0.0.1")
	t.Setenv("YH_PLATFORM_BINDINGS", fmt.Sprintf("fixture|%s|%x", srv.URL, sha256.Sum256([]byte(key))))
	s := model.PlatformService{Code: "test", Name: "fixture", Account: "fixture", BaseURL: srv.URL, Status: "on", DailyCost: 100, Jobs: 3}
	s.Models.Data = []string{"pic"}
	require.NoError(t, model.SaveBilling(ctx, root, "service", model.BillingChange{Confirm: true, RequestID: "fixture", Reason: "test", Service: s, Key: key}))
	require.NoError(t, db.First(&s).Error)
	for i, requestCtx := range []context.Context{timed, ctx} {
		job := model.ConsumeOrder{PointAudit: model.PointAudit{ID: int64(i + 1)}, UserID: root.Id, RequestKey: fmt.Sprint(i), CredentialID: s.ID, CredentialVersion: s.Revision, Service: s.Code, Capability: "image", Model: "pic", Quantity: 2, Status: "submitting", Deadline: 1 << 32}
		require.NoError(t, db.Create(&job).Error)
		require.NoError(t, RunConsumption(requestCtx, job))
		var saved model.ConsumeOrder
		require.NoError(t, db.First(&saved, job.ID).Error)
		assert.Equal(t, "unknown", saved.Status)
		assert.Zero(t, saved.RecordID)
		next, err := model.ClaimConsumption(ctx)
		require.NoError(t, err)
		assert.Zero(t, next.ID)
	}
	assert.EqualValues(t, 2, completed.Load())
}
