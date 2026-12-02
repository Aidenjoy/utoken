package controller

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestDesktopPaymentMockHTTP 使用临时数据库及虚构密钥，完整验证 HTTP 下单、隔离、验签和重复到账。
// 不访问任何外部网关，所有回调均在进程内模拟。
func TestDesktopPaymentMockHTTP(t *testing.T) {
	oldDB, oldLog := model.DB, model.LOG_DB
	oldMain, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	oldRedis := common.RedisEnabled
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "payment.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	model.InitCol()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLog
		common.SetDatabaseTypes(oldMain, oldLogType)
		common.RedisEnabled = oldRedis
		model.InitCol()
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.TopUp{}, &model.Log{}, &model.OrgMember{}, &model.Organization{}, &model.DesktopAuthSession{}))
	setupDiscountPricing(t)
	confirmPaymentComplianceForTest(t)
	address, id, key, methods, min := operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey, operation_setting.PayMethods, operation_setting.MinTopUp
	t.Cleanup(func() {
		operation_setting.PayAddress = address
		operation_setting.EpayId = id
		operation_setting.EpayKey = key
		operation_setting.PayMethods = methods
		operation_setting.MinTopUp = min
	})
	operation_setting.PayAddress = "https://mock-pay.invalid"
	operation_setting.EpayId = "mock-merchant"
	operation_setting.EpayKey = "mock-secret"
	operation_setting.PayMethods = []map[string]string{{"type": "alipay"}}
	operation_setting.MinTopUp = 1
	user := model.User{Username: "payment-a", AffCode: "payment-a", Status: common.UserStatusEnabled, Role: common.RoleCommonUser, Group: "default"}
	require.NoError(t, db.Create(&user).Error)
	token, err := desktopRandom()
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.DesktopAuthSession{Digest: desktopDigest(token), UserID: user.Id, ExpiresAt: model.GetDBTimestamp() + 3600}).Error)
	router := gin.New()
	group := router.Group("/api/desktop-auth", DesktopPaymentAuth)
	group.GET("/topup/info", GetTopUpInfo)
	group.POST("/pay", DesktopRequestEpay)
	group.GET("/topup", GetUserTopUps)
	group.GET("/topup/:trade_no", DesktopTopUpStatus)
	router.GET("/api/user/epay/notify", EpayNotify)
	send := func(method, path, body, bearer string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if bearer != "" {
			r.Header.Set("Authorization", "Bearer "+bearer)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	assert.Equal(t, http.StatusUnauthorized, send("GET", "/api/desktop-auth/topup/info", "", "").Code)
	assert.Equal(t, http.StatusOK, send("GET", "/api/desktop-auth/topup/info", "", token).Code)
	assert.Contains(t, send("POST", "/api/desktop-auth/pay", `{"amount":0,"payment_method":"alipay"}`, token).Body.String(), `"message":"error"`)
	assert.Contains(t, send("POST", "/api/desktop-auth/pay", `{"amount":10,"payment_method":"unknown"}`, token).Body.String(), `"message":"error"`)
	w := send("POST", "/api/desktop-auth/pay", `{"amount":10,"payment_method":"alipay","user_id":999}`, token)
	var response struct {
		Message string            `json:"message"`
		URL     string            `json:"url"`
		Data    map[string]string `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &response))
	require.Equal(t, "success", response.Message)
	assert.Equal(t, "https://mock-pay.invalid/submit.php", response.URL)
	trade := response.Data["out_trade_no"]
	require.NotEmpty(t, trade)
	require.NotEmpty(t, response.Data["sign"])
	var order model.TopUp
	require.NoError(t, db.Where("trade_no = ?", trade).First(&order).Error)
	assert.Equal(t, user.Id, order.UserId)
	assert.Contains(t, send("GET", "/api/desktop-auth/topup/"+trade, "", token).Body.String(), `"status":"pending"`)
	foreign := model.TopUp{UserId: 999, TradeNo: "other-order", Status: common.TopUpStatusPending}
	require.NoError(t, db.Create(&foreign).Error)
	assert.Equal(t, 404, send("GET", "/api/desktop-auth/topup/other-order", "", token).Code)
	records := send("GET", "/api/desktop-auth/topup?p=1&page_size=10", "", token).Body.String()
	assert.Contains(t, records, trade)
	assert.NotContains(t, records, "other-order")
	params := epay.GenerateParams(map[string]string{"pid": "mock-merchant", "type": "alipay", "out_trade_no": trade, "trade_no": "mock-gateway-order", "trade_status": "TRADE_SUCCESS", "money": response.Data["money"], "sign_type": "MD5"}, "mock-secret")
	query := url.Values{}
	for k, v := range params {
		query.Set(k, v)
	}
	query.Set("sign", "invalid")
	assert.Equal(t, "fail", send("GET", "/api/user/epay/notify?"+query.Encode(), "", "").Body.String())
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Zero(t, user.Quota)
	query.Set("sign", params["sign"])
	for i := 0; i < 2; i++ {
		assert.Equal(t, "success", send("GET", "/api/user/epay/notify?"+query.Encode(), "", "").Body.String())
	}
	require.NoError(t, db.First(&user, user.Id).Error)
	assert.Equal(t, order.CreditQuota(), user.Quota)
	assert.Contains(t, send("GET", "/api/desktop-auth/topup/"+trade, "", token).Body.String(), `"status":"success"`)
	org := model.Organization{Name: "blocked-wallet", Status: model.OrgStatusEnabled, DisablePersonalWallet: true}
	require.NoError(t, db.Create(&org).Error)
	member := model.OrgMember{OrgId: org.Id, UserId: user.Id, OrgRole: model.OrgRoleMember, Status: model.OrgMemberStatusEnabled}
	require.NoError(t, db.Create(&member).Error)
	assert.Equal(t, 403, send("POST", "/api/desktop-auth/pay", `{"amount":10,"payment_method":"alipay"}`, token).Code)
	require.NoError(t, db.Delete(&member).Error)
	require.NoError(t, db.Model(&user).Update("status", common.UserStatusDisabled).Error)
	assert.Equal(t, 401, send("GET", "/api/desktop-auth/topup", "", token).Code)
	require.NoError(t, db.Model(&user).Update("status", common.UserStatusEnabled).Error)
	operation_setting.EpayKey = ""
	assert.Equal(t, 403, send("POST", "/api/desktop-auth/pay", `{"amount":10,"payment_method":"alipay"}`, token).Code)
	require.NoError(t, model.RevokeDesktopAuthSession(desktopDigest(token)))
	assert.Equal(t, 401, send("GET", "/api/desktop-auth/topup", "", token).Code)
}
