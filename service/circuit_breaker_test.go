package service

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAutoDisableUserGuards 锁定熔断自动禁用的三条真实契约：
// 普通启用用户被置为 status=3；root 用户永不被自动禁用；已手动禁用(status=2)的用户
// 保持原状态不被覆盖，保证幂等且不丢失“手动禁用”这一标识。
// 该逻辑不依赖 Redis（TestMain 已设 RedisEnabled=false，缓存失效函数直接返回 nil）。
func TestAutoDisableUserGuards(t *testing.T) {
	require.NoError(t, model.DB.AutoMigrate(&model.User{}, &model.Log{}))
	cleanup := func() {
		model.DB.Exec("DELETE FROM users")
		model.DB.Exec("DELETE FROM logs")
	}
	cleanup()
	t.Cleanup(cleanup)

	tests := []struct {
		name         string
		userId       int
		role         int
		status       int
		expectStatus int
	}{
		{
			name:         "common enabled user is auto-disabled",
			userId:       9101,
			role:         common.RoleCommonUser,
			status:       common.UserStatusEnabled,
			expectStatus: common.UserStatusAutoDisabled,
		},
		{
			name:         "root user is never auto-disabled",
			userId:       9102,
			role:         common.RoleRootUser,
			status:       common.UserStatusEnabled,
			expectStatus: common.UserStatusEnabled,
		},
		{
			name:         "already manually disabled user stays disabled",
			userId:       9103,
			role:         common.RoleCommonUser,
			status:       common.UserStatusDisabled,
			expectStatus: common.UserStatusDisabled,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			user := &model.User{
				Id:       tt.userId,
				Username: fmt.Sprintf("cb-user-%d", tt.userId),
				AffCode:  fmt.Sprintf("cb-aff-%d", tt.userId),
				Role:     tt.role,
				Status:   tt.status,
				Group:    "default",
			}
			require.NoError(t, model.DB.Create(user).Error)

			autoDisableUser(tt.userId, int64(videoErrorThreshold))

			var reloaded model.User
			require.NoError(t, model.DB.First(&reloaded, "id = ?", tt.userId).Error)
			assert.Equal(t, tt.expectStatus, reloaded.Status)
		})
	}
}

// TestShouldCountTowardUserCircuitBreaker 锁定用户级熔断的计数口径：只有上游 5xx
// （渠道侧故障）才计入，上游 4xx 与本地类型化错误一律不计。任务提交把上游非 200 统一
// 包成 bad_response_status_code，因此只能按状态码判定——参数试错被误封正是这条契约
// 缺失时的后果。
func TestShouldCountTowardUserCircuitBreaker(t *testing.T) {
	upstream := func(statusCode int) *types.NewAPIError {
		return types.NewOpenAIError(errors.New("upstream rejected"), types.ErrorCodeBadResponseStatusCode, statusCode)
	}

	tests := []struct {
		name  string
		err   *types.NewAPIError
		count bool
	}{
		{"nil error", nil, false},
		{"upstream 400 invalid parameter", upstream(http.StatusBadRequest), false},
		{"upstream 401 bad key", upstream(http.StatusUnauthorized), false},
		{"upstream 403 forbidden", upstream(http.StatusForbidden), false},
		{"upstream 404 model not found", upstream(http.StatusNotFound), false},
		{"upstream 429 rate limited", upstream(http.StatusTooManyRequests), false},
		{"upstream 500 server error", upstream(http.StatusInternalServerError), true},
		{"upstream 502 bad gateway", upstream(http.StatusBadGateway), true},
		{"upstream 503 unavailable", upstream(http.StatusServiceUnavailable), true},
		{"network failure defaults to 500", types.NewError(errors.New("dial tcp: timeout"), types.ErrorCodeDoRequestFailed), true},
		{"insufficient user quota", types.NewError(errors.New("no quota"), types.ErrorCodeInsufficientUserQuota), false},
		{"pre-consume failure", types.NewError(errors.New("pre-consume failed"), types.ErrorCodePreConsumeTokenQuotaFailed), false},
		{"invalid request", types.NewError(errors.New("bad request"), types.ErrorCodeInvalidRequest), false},
		{
			"no-record-error-log option",
			types.NewOpenAIError(errors.New("duplicate request id"), types.ErrorCodeBadResponseStatusCode, http.StatusInternalServerError, types.ErrOptionWithNoRecordErrorLog()),
			false,
		},
		{
			"skip-retry option",
			types.NewOpenAIError(errors.New("stream already started"), types.ErrorCodeBadResponseStatusCode, http.StatusInternalServerError, types.ErrOptionWithSkipRetry()),
			false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.count, ShouldCountTowardUserCircuitBreaker(tt.err))
		})
	}
}
