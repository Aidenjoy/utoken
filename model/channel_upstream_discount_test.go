package model

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestChannelUpstreamDiscountsRoundTrip 锁定进货折扣持久化契约：未配置读回 nil、
// 保存后可完整读回、空保存清空（回到未记录态，日志显示「—」）。
func TestChannelUpstreamDiscountsRoundTrip(t *testing.T) {
	truncateTables(t)
	seedChannelBillingChannel(t, 1, "east")

	initial, err := GetChannelUpstreamDiscountsRaw(1)
	require.NoError(t, err)
	assert.Nil(t, initial)

	discounts := ChannelUpstreamDiscounts{"gpt-a": 0.8, "gpt-b": 0.55}
	require.NoError(t, SaveChannelUpstreamDiscounts(1, discounts))

	got, err := GetChannelUpstreamDiscountsRaw(1)
	require.NoError(t, err)
	assert.Equal(t, discounts, got)

	require.NoError(t, SaveChannelUpstreamDiscounts(1, nil))
	cleared, err := GetChannelUpstreamDiscountsRaw(1)
	require.NoError(t, err)
	assert.Nil(t, cleared)
}

// TestGetChannelUpstreamDiscountsRawHandlesNullColumn 复现存量渠道行：
// upstream_discounts 由 ALTER TABLE 追加，旧行持有 SQL NULL，读取不得报错。
func TestGetChannelUpstreamDiscountsRawHandlesNullColumn(t *testing.T) {
	truncateTables(t)
	seedChannelBillingChannel(t, 1, "east")

	require.NoError(t, DB.Table("channels").
		Where("id = ?", 1).
		Update("upstream_discounts", nil).Error)

	discounts, err := GetChannelUpstreamDiscountsRaw(1)
	require.NoError(t, err)
	assert.Nil(t, discounts)
}

// TestMaskedJSONHidesUpstreamDiscounts 守住敏感信息契约：渠道序列化必须抹掉
// 进货折扣，管理端渠道列表与缓存同步都不能把它带出去。
func TestMaskedJSONHidesUpstreamDiscounts(t *testing.T) {
	channel := Channel{
		Id:                1,
		Name:              "east",
		UpstreamDiscounts: MaskedJSON(`{"gpt-a":0.8}`),
	}
	data, err := json.Marshal(channel)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"upstream_discounts":""`)
	assert.NotContains(t, string(data), `0.8`)
}

// TestGetUpstreamDiscountConfiguredChannelIds 锁定列表状态标签口径：
// 只有真实保存过折扣的渠道算「已配置」；NULL（存量行）、空串（清空后）、
// 空对象都算未配置，且清空后必须从已配置集合中消失。
func TestGetUpstreamDiscountConfiguredChannelIds(t *testing.T) {
	truncateTables(t)
	seedChannelBillingChannel(t, 1, "configured")
	seedChannelBillingChannel(t, 2, "null-column")
	seedChannelBillingChannel(t, 3, "empty-string")
	seedChannelBillingChannel(t, 4, "empty-object")

	require.NoError(t, SaveChannelUpstreamDiscounts(1, ChannelUpstreamDiscounts{"gpt-a": 0.8}))
	require.NoError(t, DB.Table("channels").Where("id = ?", 2).
		Update("upstream_discounts", nil).Error)
	require.NoError(t, DB.Table("channels").Where("id = ?", 3).
		Update("upstream_discounts", "").Error)
	require.NoError(t, DB.Table("channels").Where("id = ?", 4).
		Update("upstream_discounts", "{}").Error)

	ids, err := GetUpstreamDiscountConfiguredChannelIds()
	require.NoError(t, err)
	assert.Equal(t, []int{1}, ids)

	require.NoError(t, SaveChannelUpstreamDiscounts(1, nil))
	ids, err = GetUpstreamDiscountConfiguredChannelIds()
	require.NoError(t, err)
	assert.Empty(t, ids)
}

// TestUpstreamDiscountNoDiscountConfiguredStatus 锁定显式「无折扣」配置口径：
// 全价 1.0 的非空折扣记录算「已配置」（列表状态标签与统计口径同源），
// 空保存（打开配置页未改直接保存的等价载荷）仍算未配置，不得被「保存过就算配置」覆盖。
func TestUpstreamDiscountNoDiscountConfiguredStatus(t *testing.T) {
	truncateTables(t)
	seedChannelBillingChannel(t, 1, "volcengine-ark")

	ids, err := GetUpstreamDiscountConfiguredChannelIds()
	require.NoError(t, err)
	assert.Empty(t, ids)

	// 勾选「无折扣」保存：整表按全价 1.0 提交。
	require.NoError(t, SaveChannelUpstreamDiscounts(1, ChannelUpstreamDiscounts{"doubao-pro": 1}))
	ids, err = GetUpstreamDiscountConfiguredChannelIds()
	require.NoError(t, err)
	assert.Equal(t, []int{1}, ids)

	got, err := GetChannelUpstreamDiscountsRaw(1)
	require.NoError(t, err)
	assert.Equal(t, ChannelUpstreamDiscounts{"doubao-pro": 1}, got)

	// 取消勾选后保存：行全部停在 100% 不提交，等价空 map，回到未配置。
	require.NoError(t, SaveChannelUpstreamDiscounts(1, ChannelUpstreamDiscounts{}))
	ids, err = GetUpstreamDiscountConfiguredChannelIds()
	require.NoError(t, err)
	assert.Empty(t, ids)
}

// TestUpstreamDiscountTrialConfiguredStatus 锁定「测试渠道」状态口径：
// 显式全 0 折扣算已配置且进入测试渠道集合；混合折扣只算已配置；
// 空保存（未勾未改直接保存的等价载荷）两者都不算，0 值不得与未配置混淆。
func TestUpstreamDiscountTrialConfiguredStatus(t *testing.T) {
	truncateTables(t)
	seedChannelBillingChannel(t, 1, "trial")
	seedChannelBillingChannel(t, 2, "mixed")
	seedChannelBillingChannel(t, 3, "untouched")

	require.NoError(t, SaveChannelUpstreamDiscounts(1, ChannelUpstreamDiscounts{"doubao-pro": 0, "doubao-lite": 0}))
	require.NoError(t, SaveChannelUpstreamDiscounts(2, ChannelUpstreamDiscounts{"doubao-pro": 0, "doubao-lite": 0.8}))
	require.NoError(t, SaveChannelUpstreamDiscounts(3, ChannelUpstreamDiscounts{}))

	ids, err := GetUpstreamDiscountConfiguredChannelIds()
	require.NoError(t, err)
	assert.Equal(t, []int{1, 2}, ids)

	trialIds, err := GetUpstreamDiscountTrialChannelIds()
	require.NoError(t, err)
	assert.Equal(t, []int{1}, trialIds)
}

// seedDiscountCacheChannel 建渠道及其能力行：reloadChannelCacheFromDB 按能力表
// 初始化分组 map，缺能力行的分组会触发 nil map（生产由能力同步保证）。
func seedDiscountCacheChannel(t *testing.T, id int) {
	t.Helper()
	require.NoError(t, DB.Create(&Channel{
		Id: id, Name: "east", Group: "default", Models: "m-ok",
		Status: common.ChannelStatusEnabled,
	}).Error)
	require.NoError(t, DB.Create(&Ability{Group: "default", Model: "m-ok", ChannelId: id, Enabled: true}).Error)
}

// TestGetChannelUpstreamDiscountRatio 锁定计费热路径读取口径：缓存开启读预解析
// map、关闭回退查库，两条路径结果一致；未配置（缺失键）或非法值（<0 / >1 / NaN / Inf）
// 一律返回 false，调用方不记录上游金额；显式 0 = 测试渠道，返回 (0, true)。
func TestGetChannelUpstreamDiscountRatio(t *testing.T) {
	truncateTables(t)
	seedDiscountCacheChannel(t, 1)
	require.NoError(t, SaveChannelUpstreamDiscounts(1, ChannelUpstreamDiscounts{
		"m-ok":   0.8,
		"m-full": 1,
		"m-zero": 0,
		"m-neg":  -0.5,
		"m-over": 1.5,
	}))

	cases := []struct {
		name      string
		channelId int
		modelName string
		wantRatio float64
		wantOk    bool
	}{
		{"configured model", 1, "m-ok", 0.8, true},
		{"full price ratio 1 allowed", 1, "m-full", 1, true},
		{"unconfigured model", 1, "m-missing", 0, false},
		{"test channel zero allowed", 1, "m-zero", 0, true},
		{"negative rejected", 1, "m-neg", 0, false},
		{"above one rejected", 1, "m-over", 0, false},
		{"unknown channel", 99, "m-ok", 0, false},
		{"non-positive channel id", 0, "m-ok", 0, false},
		{"empty model name", 1, "", 0, false},
	}

	for _, mode := range []struct {
		name         string
		cacheEnabled bool
	}{
		{"memory cache", true},
		{"db fallback", false},
	} {
		t.Run(mode.name, func(t *testing.T) {
			prev := common.MemoryCacheEnabled
			common.MemoryCacheEnabled = mode.cacheEnabled
			t.Cleanup(func() { common.MemoryCacheEnabled = prev })
			if mode.cacheEnabled {
				reloadChannelCacheFromDB()
			}
			for _, tt := range cases {
				t.Run(tt.name, func(t *testing.T) {
					ratio, ok := GetChannelUpstreamDiscountRatio(tt.channelId, tt.modelName)
					assert.Equal(t, tt.wantOk, ok)
					assert.Equal(t, tt.wantRatio, ratio)
				})
			}
		})
	}
}

// TestGetChannelUpstreamDiscountRatioRejectsNaNInf 防守 JSON 之外的坏数据：
// 即使缓存 map 中出现 NaN/Inf（历史脏数据/手工改库），也不得进入计费乘法。
func TestGetChannelUpstreamDiscountRatioRejectsNaNInf(t *testing.T) {
	prev := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() {
		common.MemoryCacheEnabled = prev
		channelSyncLock.Lock()
		delete(channel2upstreamDiscounts, 42)
		channelSyncLock.Unlock()
	})

	channelSyncLock.Lock()
	if channel2upstreamDiscounts == nil {
		channel2upstreamDiscounts = make(map[int]map[string]float64)
	}
	channel2upstreamDiscounts[42] = map[string]float64{
		"m-nan": math.NaN(),
		"m-inf": math.Inf(1),
	}
	channelSyncLock.Unlock()

	for _, modelName := range []string{"m-nan", "m-inf"} {
		ratio, ok := GetChannelUpstreamDiscountRatio(42, modelName)
		assert.False(t, ok, modelName)
		assert.Equal(t, 0.0, ratio)
	}
}

// TestUpstreamDiscountCacheRefresh 锁定编辑生效路径：保存新折扣并重建缓存后，
// 热路径立即读到新值（对应 SaveChannelUpstreamDiscounts 控制器触发 InitChannelCache）。
func TestUpstreamDiscountCacheRefresh(t *testing.T) {
	truncateTables(t)
	seedDiscountCacheChannel(t, 1)

	prev := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = prev })

	require.NoError(t, SaveChannelUpstreamDiscounts(1, ChannelUpstreamDiscounts{"gpt-a": 0.8}))
	reloadChannelCacheFromDB()
	ratio, ok := GetChannelUpstreamDiscountRatio(1, "gpt-a")
	require.True(t, ok)
	assert.Equal(t, 0.8, ratio)

	require.NoError(t, SaveChannelUpstreamDiscounts(1, ChannelUpstreamDiscounts{"gpt-a": 0.5}))
	reloadChannelCacheFromDB()
	ratio, ok = GetChannelUpstreamDiscountRatio(1, "gpt-a")
	require.True(t, ok)
	assert.Equal(t, 0.5, ratio)

	require.NoError(t, SaveChannelUpstreamDiscounts(1, nil))
	reloadChannelCacheFromDB()
	_, ok = GetChannelUpstreamDiscountRatio(1, "gpt-a")
	assert.False(t, ok)
}
