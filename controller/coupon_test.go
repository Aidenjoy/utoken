package controller

import (
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupCouponControllerFixture 提供独立 sqlite 库与管理员路由（模拟 AdminAuth
// 写入的操作者上下文），测试结束恢复全局 DB。
func setupCouponControllerFixture(t *testing.T) (*gorm.DB, *gin.Engine) {
	t.Helper()
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMainType, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "coupon.db")), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	model.DB, model.LOG_DB = db, db
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false
	common.BatchUpdateEnabled = false
	common.LogConsumeEnabled = true
	model.InitCol()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.SetDatabaseTypes(oldMainType, oldLogType)
		_ = sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Coupon{}, &model.CouponPreConsumeRecord{}, &model.Log{}))

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("id", 900)
		c.Set("username", "coupon-admin")
		c.Set("role", common.RoleAdminUser)
		c.Next()
	})
	router.POST("/coupons", AdminCreateCoupons)
	router.POST("/coupons/:id/revoke", AdminRevokeCoupon)
	return db, router
}

func postCouponJSON(t *testing.T, router *gin.Engine, path string, payload any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := common.Marshal(payload)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	return w
}

type couponAdminResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    struct {
		Created []model.Coupon `json:"created"`
		Failed  []struct {
			UserId int    `json:"user_id"`
			Error  string `json:"error"`
		} `json:"failed"`
	} `json:"data"`
}

func decodeCouponResponse(t *testing.T, w *httptest.ResponseRecorder) couponAdminResponse {
	t.Helper()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var resp couponAdminResponse
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &resp))
	return resp
}

// TestAdminCreateCouponsValidation 锁定发券参数边界：批量用户数、32 位面额上界、
// 有效期二选一与上下限、备注长度、模型数量。任何非法请求都不得落库。
func TestAdminCreateCouponsValidation(t *testing.T) {
	db, router := setupCouponControllerFixture(t)
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "coupon-user", AffCode: "coupon-aff", Status: common.UserStatusEnabled}).Error)
	now := common.GetTimestamp()

	tests := []struct {
		name   string
		mutate func(req *AdminCreateCouponRequest)
	}{
		{"no users", func(req *AdminCreateCouponRequest) { req.UserIds = nil }},
		{"too many users", func(req *AdminCreateCouponRequest) {
			req.UserIds = make([]int, 101)
			for i := range req.UserIds {
				req.UserIds[i] = i + 1
			}
		}},
		{"zero amount", func(req *AdminCreateCouponRequest) { req.Amount = 0 }},
		{"amount over int32", func(req *AdminCreateCouponRequest) { req.Amount = math.MaxInt32 + 1 }},
		{"both expiry fields", func(req *AdminCreateCouponRequest) { req.ValidDays = 7 }},
		{"no expiry", func(req *AdminCreateCouponRequest) { req.ExpiresAt = 0 }},
		{"valid days over cap", func(req *AdminCreateCouponRequest) { req.ExpiresAt = 0; req.ValidDays = 3651 }},
		{"expires in past", func(req *AdminCreateCouponRequest) { req.ExpiresAt = now - 10 }},
		{"expires beyond ten years", func(req *AdminCreateCouponRequest) { req.ExpiresAt = now + 3651*86400 }},
		{"remark too long", func(req *AdminCreateCouponRequest) { req.Remark = strings.Repeat("券", 256) }},
		{"too many models", func(req *AdminCreateCouponRequest) {
			req.Models = make([]string, 201)
			for i := range req.Models {
				req.Models[i] = "model-" + strconv.Itoa(i)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := AdminCreateCouponRequest{UserIds: []int{1}, Amount: 1000, ExpiresAt: now + 86400}
			tt.mutate(&req)
			resp := decodeCouponResponse(t, postCouponJSON(t, router, "/coupons", req))
			assert.False(t, resp.Success, "validation must reject: %s", tt.name)
			var count int64
			require.NoError(t, db.Model(&model.Coupon{}).Count(&count).Error)
			assert.Equal(t, int64(0), count)
		})
	}
}

// TestAdminCreateCouponsGrantsAndAudits 守护发券成功路径：用户去重、不存在用户
// 记入 failed 不阻塞其他人、模型去空白去重、操作者落 created_by，且审计落库。
func TestAdminCreateCouponsGrantsAndAudits(t *testing.T) {
	db, router := setupCouponControllerFixture(t)
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "coupon-a", AffCode: "coupon-a", Status: common.UserStatusEnabled}).Error)
	require.NoError(t, db.Create(&model.User{Id: 2, Username: "coupon-b", AffCode: "coupon-b", Status: common.UserStatusEnabled}).Error)
	now := common.GetTimestamp()

	req := AdminCreateCouponRequest{
		UserIds:   []int{1, 1, 2, 999, -3},
		Amount:    1500,
		Models:    []string{" gpt-a ", "gpt-a", "gpt-b", ""},
		ValidDays: 7,
		Remark:    "测试发放",
	}
	resp := decodeCouponResponse(t, postCouponJSON(t, router, "/coupons", req))
	require.True(t, resp.Success, resp.Message)
	require.Len(t, resp.Data.Created, 2)
	require.Len(t, resp.Data.Failed, 1)
	assert.Equal(t, 999, resp.Data.Failed[0].UserId)

	for _, coupon := range resp.Data.Created {
		assert.Equal(t, int64(1500), coupon.AmountTotal)
		assert.Equal(t, int64(0), coupon.AmountUsed)
		assert.Equal(t, model.CouponStatusActive, coupon.Status)
		assert.Equal(t, 900, coupon.CreatedBy)
		assert.Equal(t, `["gpt-a","gpt-b"]`, coupon.Models)
		assert.Greater(t, coupon.ExpiresAt, now)
		assert.LessOrEqual(t, coupon.ExpiresAt, now+7*86400+5)
	}

	var audits []model.Log
	require.NoError(t, db.Where("type = ?", model.LogTypeManage).Find(&audits).Error)
	require.Len(t, audits, 1)
	assert.Contains(t, audits[0].Other, "coupon.create")
}

// TestAdminRevokeCouponActiveOnlyAndAudits 守护手动作废仅对 active 生效：
// 重复作废、过期券作废都失败；成功作废落审计且记录 revoked_at。
func TestAdminRevokeCouponActiveOnlyAndAudits(t *testing.T) {
	db, router := setupCouponControllerFixture(t)
	now := common.GetTimestamp()
	active := &model.Coupon{UserId: 1, AmountTotal: 100, Status: model.CouponStatusActive, ExpiresAt: now + 3600}
	require.NoError(t, db.Create(active).Error)
	expired := &model.Coupon{UserId: 1, AmountTotal: 100, Status: model.CouponStatusExpired, ExpiresAt: now - 10}
	require.NoError(t, db.Create(expired).Error)

	resp := decodeCouponResponse(t, postCouponJSON(t, router, "/coupons/"+strconv.Itoa(active.Id)+"/revoke", nil))
	require.True(t, resp.Success, resp.Message)
	revoked, err := model.GetCouponById(active.Id)
	require.NoError(t, err)
	assert.Equal(t, model.CouponStatusRevoked, revoked.Status)
	assert.Greater(t, revoked.RevokedAt, int64(0))

	// 重复作废失败
	resp = decodeCouponResponse(t, postCouponJSON(t, router, "/coupons/"+strconv.Itoa(active.Id)+"/revoke", nil))
	assert.False(t, resp.Success)

	// 过期券不可作废
	resp = decodeCouponResponse(t, postCouponJSON(t, router, "/coupons/"+strconv.Itoa(expired.Id)+"/revoke", nil))
	assert.False(t, resp.Success)
	stillExpired, err := model.GetCouponById(expired.Id)
	require.NoError(t, err)
	assert.Equal(t, model.CouponStatusExpired, stillExpired.Status)

	// 非法 ID
	resp = decodeCouponResponse(t, postCouponJSON(t, router, "/coupons/0/revoke", nil))
	assert.False(t, resp.Success)

	var audits []model.Log
	require.NoError(t, db.Where("type = ?", model.LogTypeManage).Find(&audits).Error)
	require.Len(t, audits, 1, "only the successful revoke is audited")
	assert.Contains(t, audits[0].Other, "coupon.revoke")
}