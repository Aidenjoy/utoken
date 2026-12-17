package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUpdateUserPermissionMatrixFollowsNewRole 锁定角色与权限矩阵的联动：
// 超管把普通用户提升为管理员并同次提交勾选矩阵时，矩阵必须按新角色落库
// （未勾选的菜单产生 deny override）；降回普通角色时清空全部 override。
func TestUpdateUserPermissionMatrixFollowsNewRole(t *testing.T) {
	db, router, opRole, identity := setupUserRemarkFixture(t)
	signIntoUserRemarkFixture(t, db, identity)
	require.NoError(t, db.Create(&model.User{
		Id: 2, Username: "role-target", DisplayName: "role-target",
		Password: "password123", Status: common.UserStatusEnabled,
		Role: common.RoleCommonUser,
	}).Error)

	// Rewriting the permission matrix is a risk operation in the merged admin
	// API: each submission needs its own single-use step-up proof for
	// admin.user.update on the target account.
	putUser := func(payload map[string]any) bool {
		t.Helper()
		body, err := common.Marshal(payload)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPut, "/users", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		if _, ok := payload["admin_permissions"]; ok {
			targetID, err := strconv.Atoi(fmt.Sprint(payload["id"]))
			require.NoError(t, err)
			context, err := common.Marshal(service.AdminUserContext{UserID: targetID})
			require.NoError(t, err)
			req.Header.Set("X-Security-Proof", issueSecurityEnrollmentProof(t, *identity,
				service.VerificationOperation{Scope: service.VerificationScopeAdminUserUpdate, Context: context},
				service.VerificationMethodPassword))
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		var resp struct {
			Success bool `json:"success"`
		}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &resp))
		return resp.Success
	}

	*opRole = common.RoleRootUser
	require.True(t, putUser(map[string]any{
		"id": 2, "username": "role-target", "role": common.RoleAdminUser,
		"admin_permissions": map[string]any{
			"menu": map[string]any{
				"operations_workbench": true,
				"usage_logs":           false,
			},
		},
	}))
	assert.True(t, authz.Can(2, common.RoleAdminUser, authz.MenuOperationsWorkbench))
	assert.False(t, authz.Can(2, common.RoleAdminUser, authz.MenuUsageLogs),
		"unchecked menu must stay denied after promotion")

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/users/2", nil))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var detail struct {
		Success bool       `json:"success"`
		Data    model.User `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &detail))
	require.True(t, detail.Success)
	assert.False(t, detail.Data.AdminPermissions["menu"]["usage_logs"])

	require.True(t, putUser(map[string]any{
		"id": 2, "username": "role-target", "role": common.RoleCommonUser,
	}))
	var overrides int64
	require.NoError(t, db.Model(&model.CasbinRule{}).
		Where("v0 = ?", authz.UserSubject(2)).Count(&overrides).Error)
	assert.Zero(t, overrides, "demotion must clear per-user overrides")
	assert.False(t, authz.Can(2, common.RoleCommonUser, authz.MenuOperationsWorkbench))
}

// TestUpdateUserPermissionsRootOnly 锁定权限矩阵的写权限：非超管即使通过
// 通用更新接口提交权限矩阵也必须被拒绝。
func TestUpdateUserPermissionsRootOnly(t *testing.T) {
	db, router, opRole, _ := setupUserRemarkFixture(t)
	require.NoError(t, db.Create(&model.User{
		Id: 3, Username: "admin-target", DisplayName: "admin-target",
		Password: "password123", Status: common.UserStatusEnabled,
		Role: common.RoleCommonUser,
	}).Error)

	*opRole = common.RoleAdminUser
	body, err := common.Marshal(map[string]any{
		"id": 3, "username": "admin-target",
		"admin_permissions": map[string]any{
			"menu": map[string]any{"channels": false},
		},
	})
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPut, "/users", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	var resp struct {
		Success bool `json:"success"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &resp))
	assert.False(t, resp.Success, "only root may write admin permissions")
	assert.True(t, authz.Can(3, common.RoleAdminUser, authz.MenuChannels))
}
