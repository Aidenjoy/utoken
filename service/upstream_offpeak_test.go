package service

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// offpeakBJUnix 构造北京时间（UTC+8）时刻的秒级时间戳（分时测试固定时刻）。
func offpeakBJUnix(year int, month time.Month, day, hour, minute int) int64 {
	return time.Date(year, month, day, hour, minute, 0, 0, time.FixedZone("", 8*3600)).Unix()
}

// seedOffpeakCalendar 设置节假日日历并在测试结束后恢复（不触库）。
func seedOffpeakCalendar(t *testing.T, calendar map[string]operation_setting.UpstreamYearCalendar) {
	t.Helper()
	cfg := config.GlobalConfig.Get("upstream_peak_setting")
	require.NotNil(t, cfg)
	saved, err := config.ConfigToMap(cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, config.UpdateConfigFromMap(cfg, saved))
	})
	data, err := json.Marshal(calendar)
	require.NoError(t, err)
	require.NoError(t, config.UpdateConfigFromMap(cfg, map[string]string{"calendar": string(data)}))
}

// seedOffpeakChannel 配置渠道折扣与分时模型集合并强制走查库路径。
func seedOffpeakChannel(t *testing.T, channelId int, discounts model.ChannelUpstreamDiscounts, offpeak []string) {
	t.Helper()
	prev := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = prev })
	require.NoError(t, model.SaveChannelUpstreamDiscounts(channelId, discounts))
	require.NoError(t, model.SaveChannelUpstreamOffpeakModels(channelId, offpeak))
}

// TestUpstreamSnapshotOffpeak 锁定分时快照口径：空闲时段最终因子 = 基础
// 因子 × 0.5（折扣行与 100% 行同规则），非分时模型不受影响，快照自洽
// （落库官方价 × 落库因子 = 应收），0 折扣测试渠道空闲仍记 0。
// 基准日：2026-12-11 周五（10:00 高峰、20:00 空闲）、2026-12-12 周六。
func TestUpstreamSnapshotOffpeak(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedOffpeakChannel(t, 1, model.ChannelUpstreamDiscounts{
		"test-model": 0.5, "plain-model": 0.5,
	}, []string{"test-model"})
	seedChannel(t, 2)
	seedOffpeakChannel(t, 2, model.ChannelUpstreamDiscounts{"test-model": 1}, []string{"test-model"})
	seedChannel(t, 3)
	seedOffpeakChannel(t, 3, model.ChannelUpstreamDiscounts{"test-model": 0}, []string{"test-model"})
	seedChannel(t, 4) // 勾选分时但缺折扣键（服务端保存时会自动补 1.0，此处防御）
	seedOffpeakChannel(t, 4, nil, []string{"test-model"})
	seedOffpeakCalendar(t, map[string]operation_setting.UpstreamYearCalendar{})

	peakAt := offpeakBJUnix(2026, 12, 11, 10, 0)
	offpeakAt := offpeakBJUnix(2026, 12, 11, 20, 0)
	weekendAt := offpeakBJUnix(2026, 12, 12, 10, 0)
	official := decimal.NewFromInt(5000)

	t.Run("高峰时段折扣不变", func(t *testing.T) {
		snap, ok := computeUpstreamSnapshotAt(1, "test-model", official, peakAt)
		require.True(t, ok)
		assert.Equal(t, 0.5, snap.Ratio)
		assert.Equal(t, int64(2_500_000_000), snap.Receivable)
		assert.Equal(t, int64(2_500_000_000), snap.Paid)
		assert.False(t, snap.Offpeak)
		assert.False(t, snap.FullPrice)
	})

	t.Run("空闲时段折扣叠半价且快照自洽", func(t *testing.T) {
		snap, ok := computeUpstreamSnapshotAt(1, "test-model", official, offpeakAt)
		require.True(t, ok)
		assert.Equal(t, 0.25, snap.Ratio)
		assert.Equal(t, int64(1_250_000_000), snap.Receivable)
		assert.True(t, snap.Offpeak)
		assert.Equal(t, common.QuotaScale(snap.Official, snap.Ratio), snap.Receivable, "落库官方价×落库因子可精确复算应收")
	})

	t.Run("非分时模型同时刻不变", func(t *testing.T) {
		snap, ok := computeUpstreamSnapshotAt(1, "plain-model", official, offpeakAt)
		require.True(t, ok)
		assert.Equal(t, 0.5, snap.Ratio)
		assert.Equal(t, int64(2_500_000_000), snap.Receivable)
		assert.False(t, snap.Offpeak)
	})

	t.Run("周末白天仍空闲", func(t *testing.T) {
		snap, ok := computeUpstreamSnapshotAt(1, "test-model", official, weekendAt)
		require.True(t, ok)
		assert.Equal(t, 0.25, snap.Ratio)
		assert.True(t, snap.Offpeak)
	})

	t.Run("100% 折扣行空闲半价、高峰走原价快路径", func(t *testing.T) {
		snap, ok := computeUpstreamSnapshotAt(2, "test-model", official, offpeakAt)
		require.True(t, ok)
		assert.Equal(t, 0.5, snap.Ratio)
		assert.Equal(t, int64(2_500_000_000), snap.Receivable)
		assert.True(t, snap.Offpeak)

		snap, ok = computeUpstreamSnapshotAt(2, "test-model", official, peakAt)
		require.True(t, ok)
		assert.Equal(t, float64(1), snap.Ratio)
		assert.Equal(t, int64(5_000_000_000), snap.Receivable)
		assert.False(t, snap.Offpeak)
	})

	t.Run("测试渠道 0 折扣空闲仍记 0", func(t *testing.T) {
		snap, ok := computeUpstreamSnapshotAt(3, "test-model", official, offpeakAt)
		require.True(t, ok)
		assert.Equal(t, float64(0), snap.Ratio)
		assert.Equal(t, int64(0), snap.Receivable)
		assert.True(t, snap.Offpeak)
	})

	t.Run("缺折扣键且不在窗口内不记录", func(t *testing.T) {
		_, ok := computeUpstreamSnapshotAt(4, "test-model", official, offpeakAt)
		assert.False(t, ok)
	})

	t.Run("法定节假日全天空闲", func(t *testing.T) {
		seedOffpeakCalendar(t, map[string]operation_setting.UpstreamYearCalendar{
			"2026": {Holidays: []string{"2026-12-11"}},
		})
		snap, ok := computeUpstreamSnapshotAt(1, "test-model", official, peakAt)
		require.True(t, ok)
		assert.Equal(t, 0.25, snap.Ratio)
		assert.True(t, snap.Offpeak)
	})

	t.Run("快照标记写入与清除", func(t *testing.T) {
		snap, ok := computeUpstreamSnapshotAt(1, "test-model", official, offpeakAt)
		require.True(t, ok)
		adminInfo := map[string]interface{}{}
		model.MergeUpstreamSnapshotIntoAdminInfo(adminInfo, snap.Paid, snap.Ratio, snap.Official, snap.Receivable, snap.Deducted, snap.FullPrice, snap.Offpeak)
		assert.Equal(t, true, adminInfo["upstream_offpeak"])
		assert.Equal(t, 0.25, adminInfo["upstream_discount"])

		model.MergeUpstreamSnapshotIntoAdminInfo(adminInfo, snap.Paid, 0.5, snap.Official, 2_500_000_000, 0, false, false)
		assert.NotContains(t, adminInfo, "upstream_offpeak", "非空闲清除标记键")
	})
}

// TestUpstreamSnapshotOffpeakWindow 锁定「窗口内仍分忙闲」：未优惠时间
// 窗口内基础因子为 1，分时模型空闲时再乘 0.5（快照记复合因子 0.5），
// 高峰时段保持 100% 官方价；窗口外按折扣叠系数，与热路径同口径。
func TestUpstreamSnapshotOffpeakWindow(t *testing.T) {
	truncate(t)
	seedChannel(t, 1)
	seedOffpeakChannel(t, 1, model.ChannelUpstreamDiscounts{"test-model": 0.5}, []string{"test-model"})
	seedOffpeakCalendar(t, map[string]operation_setting.UpstreamYearCalendar{})
	// 窗口覆盖周五 9:00~21:00（含高峰与空闲钟点）。
	require.NoError(t, model.CreateChannelDiscountRecord(&model.ChannelDiscountRecord{
		ChannelId: 1,
		StartAt:   offpeakBJUnix(2026, 12, 11, 9, 0),
		EndAt:     offpeakBJUnix(2026, 12, 11, 21, 0),
	}))
	official := decimal.NewFromInt(5000)

	t.Run("窗口内高峰 100% 官方价", func(t *testing.T) {
		snap, ok := computeUpstreamSnapshotAt(1, "test-model", official, offpeakBJUnix(2026, 12, 11, 10, 0))
		require.True(t, ok)
		assert.True(t, snap.FullPrice)
		assert.Equal(t, float64(1), snap.Ratio)
		assert.Equal(t, int64(5_000_000_000), snap.Receivable)
		assert.False(t, snap.Offpeak)
	})

	t.Run("窗口内空闲仍叠半价", func(t *testing.T) {
		snap, ok := computeUpstreamSnapshotAt(1, "test-model", official, offpeakBJUnix(2026, 12, 11, 20, 0))
		require.True(t, ok)
		assert.True(t, snap.FullPrice)
		assert.Equal(t, 0.5, snap.Ratio, "窗口因子 1 × 空闲 0.5")
		assert.Equal(t, int64(2_500_000_000), snap.Receivable)
		assert.True(t, snap.Offpeak)
		assert.Equal(t, common.QuotaScale(snap.Official, snap.Ratio), snap.Receivable)
	})

	t.Run("窗口外周末按折扣叠系数", func(t *testing.T) {
		snap, ok := computeUpstreamSnapshotAt(1, "test-model", official, offpeakBJUnix(2026, 12, 12, 10, 0))
		require.True(t, ok)
		assert.False(t, snap.FullPrice)
		assert.Equal(t, 0.25, snap.Ratio)
		assert.Equal(t, int64(1_250_000_000), snap.Receivable)
		assert.True(t, snap.Offpeak)
	})
}
