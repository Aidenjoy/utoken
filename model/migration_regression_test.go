//go:build migrationcheck

package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUATMigration 仅在空白测试库单独运行，避免共用其他用例已开启的运营开关。
func TestUATMigration(t *testing.T) {
	ledgerDB(t)
	InitCol()
	migrate := func() {
		for _, run := range []func() error{MigrateCreativeTables, InitPoints, InitOperations, InitSegments, InitReach, InitCommunity, InitMarket, InitContests, InitAccounts, InitClientAuth, InitCommerce, InitBilling, InitNotifications} {
			require.NoError(t, run())
		}
	}
	migrate()
	u, err := ResolveLocalUserForUtoken(211197, "fixturemigration", "fixturemigration")
	require.NoError(t, err)
	_, err = ApplyPoints(t.Context(), u.Id, u.Id, PointCommand{Action: "grant", Amount: 37, RequestKey: "migration"})
	require.NoError(t, err)
	migrate()
	old, err := GetUserByUtokenUserID(211197)
	require.NoError(t, err)
	require.Equal(t, u.Id, old.Id)
	result, err := ApplyPoints(t.Context(), old.Id, old.Id, PointCommand{Action: "balance"})
	require.NoError(t, err)
	assert.Equal(t, int64(37), result.Balance)
	var c OperationConfig
	require.NoError(t, DB.First(&c).Error)
	assert.False(t, c.Settings.Data.Enabled)
}
