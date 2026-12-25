package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLocalAccountOwnership 沿用身份迁移的归属、重复转换和冲突保护约束。
func TestLocalAccountOwnership(t *testing.T) {
	t.Setenv("YH_TEST_MYSQL_PASSWORD", "")
	ledgerDB(t)
	require.NoError(t, DB.AutoMigrate(&OperationAudit{}))
	legacy := &User{Username: "legacy", Password: "!disabled", Role: common.RoleAdminUser, Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(legacy).Error)
	_, err := CreateLocalAccount(t.Context(), "existing", "fixture-password")
	require.NoError(t, err)
	require.Error(t, ConvertLegacyAccount(legacy.Id, "wrong", "alice", "fixture-password"))
	require.Error(t, ConvertLegacyAccount(legacy.Id, "legacy", "existing", "fixture-password"))
	require.Error(t, ConvertLegacyAccount(9999, "legacy", "alice", "fixture-password"))
	require.NoError(t, ConvertLegacyAccount(legacy.Id, "legacy", "alice", "fixture-password"))
	require.Error(t, ConvertLegacyAccount(legacy.Id, "alice", "other", "other-password"))
	current, err := VerifyLocalAccount(t.Context(), "alice", "fixture-password")
	require.NoError(t, err)
	assert.Equal(t, legacy.Id, current.Id)
	assert.Equal(t, legacy.Role, current.Role)
}
