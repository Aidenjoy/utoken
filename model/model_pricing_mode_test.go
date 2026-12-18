package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/stretchr/testify/require"
)

// 回归：wan / seedance / seedream 三种档价计费模式是本分支独有的计费方式，写入路径
// （模型级 API 与系统设置页的整表写入共用 validateModelPricing）必须接受它们。
// 上游新增的 billing_mode 校验曾只放行 ratio 与 tiered_expr，使这三种模式经任何接口
// 都写不进去，已配置的档价表随之成为惰性数据、不再生效计费。
func TestModelPricingAcceptsEveryBillingMode(t *testing.T) {
	const modeModel = "billing-mode-model"

	// updateOptionMap 直接写 map，nil 会 panic；测试内隔离一份。
	oldOptionMap := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() { common.OptionMap = oldOptionMap })

	for _, mode := range []string{
		billing_setting.BillingModeRatio,
		billing_setting.BillingModeWan,
		billing_setting.BillingModeSeedance,
		billing_setting.BillingModeSeedream,
	} {
		t.Run(mode, func(t *testing.T) {
			restorePricingOptions(t)

			snapshot, err := GetModelPricingSnapshot([]string{modeModel})
			require.NoError(t, err)
			require.Len(t, snapshot.Entries, 1)

			require.NoError(t, UpdateModelPricing([]ModelPricingChange{{
				ModelName:       modeModel,
				ExpectedVersion: snapshot.Entries[0].Version,
				Pricing:         PricingValues{"billing_setting.billing_mode": mode},
			}}), "billing mode %s must stay writable", mode)

			require.Equal(t, mode, pricingOptionValue(t, "billing_setting.billing_mode")[modeModel])
		})
	}

	// tiered_expr 按上游契约必须同时带一个可编译的计费表达式。这里只走校验入口：
	// 带表达式的写入会在定价事务内用事务外的 DB 句柄重建任务别名视图，而测试库只有
	// 一条连接，该查询等不到连接会让整次写入挂起。
	t.Run("tiered_expr keeps requiring an expression", func(t *testing.T) {
		require.NoError(t, ValidateModelPricing(modeModel, PricingValues{
			"billing_setting.billing_mode": billing_setting.BillingModeTieredExpr,
			"billing_setting.billing_expr": `tier("flat", 0.05)`,
		}))
		require.Error(t, ValidateModelPricing(modeModel, PricingValues{
			"billing_setting.billing_mode": billing_setting.BillingModeTieredExpr,
		}))
	})

	t.Run("unknown mode is rejected", func(t *testing.T) {
		restorePricingOptions(t)

		snapshot, err := GetModelPricingSnapshot([]string{modeModel})
		require.NoError(t, err)
		require.Len(t, snapshot.Entries, 1)

		err = UpdateModelPricing([]ModelPricingChange{{
			ModelName:       modeModel,
			ExpectedVersion: snapshot.Entries[0].Version,
			Pricing:         PricingValues{"billing_setting.billing_mode": "not_a_billing_mode"},
		}})
		require.ErrorContains(t, err, "invalid billing mode")
	})
}
