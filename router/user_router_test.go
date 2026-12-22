package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 运营工作台只读用户菜单（operations_users）：授予后可走共享读接口，
// 但写接口仍由 MenuUsers 独占；撤销后读接口同样拒绝。
func TestOperationsUsersPermissionGrantsReadOnlyUserAccess(t *testing.T) {
	setupRouterAuthzTest(t)
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(c *gin.Context) {
		c.Set("id", 42)
		c.Set("role", common.RoleAdminUser)
	})
	engine.GET("/read", middleware.RequireAnyPermission(userReadPermissions...), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	engine.POST("/write", middleware.RequirePermission(authz.MenuUsers), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	// 仅授予 operations_users：其余共享读菜单（用户/费率/用户账单/代理商/运营工作台）
	// 全部显式撤销，证明放行确实来自 operations_users 而非默认基线；写拒绝。
	require.NoError(t, authz.SetUserPermissions(42, authz.PermissionsMap{
		authz.ResourceMenu: {
			authz.ActionMenuUsers:               false,
			authz.ActionMenuTokenRates:          false,
			authz.ActionMenuUserBilling:         false,
			authz.ActionMenuAgents:              false,
			authz.ActionMenuOperationsWorkbench: false,
			authz.ActionMenuOperationsUsers:     true,
		},
	}))
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/read", nil))
	assert.Equal(t, http.StatusNoContent, recorder.Code)

	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/write", nil))
	assert.Equal(t, http.StatusForbidden, recorder.Code)

	// 撤销 operations_users 后读接口也拒绝。
	require.NoError(t, authz.SetUserPermissions(42, authz.PermissionsMap{
		authz.ResourceMenu: {
			authz.ActionMenuUsers:               false,
			authz.ActionMenuTokenRates:          false,
			authz.ActionMenuUserBilling:         false,
			authz.ActionMenuAgents:              false,
			authz.ActionMenuOperationsWorkbench: false,
			authz.ActionMenuOperationsUsers:     false,
		},
	}))
	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/read", nil))
	assert.Equal(t, http.StatusForbidden, recorder.Code)
}
