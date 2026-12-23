package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCanvasBenefitsRevision 验证越权、并发覆盖和重启读取，不依赖生产配置。
func TestCanvasBenefitsRevision(t *testing.T) {
	ledgerDB(t)
	require.NoError(t, InitCanvasMembership())
	admin := &User{Username: "benefits_admin", Role: common.RoleAdminUser}
	member := &User{Username: "benefits_member"}
	require.NoError(t, admin.Insert())
	require.NoError(t, member.Insert())
	cfg, err := ReadCanvasBenefits(DB)
	require.NoError(t, err)
	require.Equal(t, int64(0), cfg.Revision)
	require.ErrorIs(t, SaveCanvasBenefits(t.Context(), member.Id, cfg), ErrCanvasForbidden)
	cfg.Revision = 9
	require.ErrorIs(t, SaveCanvasBenefits(t.Context(), admin.Id, cfg), ErrPointConflict)
	cfg.Revision = 0
	cfg.Support.QRURL = "javascript:void(0)"
	require.ErrorIs(t, SaveCanvasBenefits(t.Context(), admin.Id, cfg), ErrPointInput)
	cfg.Support = CanvasSupport{Email: "support@example.invalid", QRURL: "https://example.invalid/contact.png"}
	cfg.RegisterEnabled = false
	cfg.RegisterDays = 36501
	require.ErrorIs(t, SaveCanvasBenefits(t.Context(), admin.Id, cfg), ErrPointInput)
	cfg.RegisterDays = 14
	cfg.LoginPoints = 35
	updates := make(chan error, 2)
	for range 2 {
		go func() { updates <- SaveCanvasBenefits(t.Context(), admin.Id, cfg) }()
	}
	first, second := <-updates, <-updates
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, ErrPointConflict)
	require.NoError(t, InitCanvasMembership())
	current, err := ReadCanvasBenefits(DB)
	require.NoError(t, err)
	cfg.Revision++
	assert.Equal(t, cfg, current)
	current.LoginEnabled = false
	require.NoError(t, SaveCanvasBenefits(t.Context(), admin.Id, current))
	persisted, err := ReadCanvasBenefits(DB)
	require.NoError(t, err)
	assert.Equal(t, int64(2), persisted.Revision)
	assert.False(t, persisted.LoginEnabled)
	assert.False(t, persisted.RegisterEnabled)
}
