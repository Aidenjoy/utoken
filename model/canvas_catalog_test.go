package model

import (
	"encoding/csv"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCanvasCatalogContract 对照用户文档逐规格的独立期望值，校验初始目录、批量保存、恢复默认与删除。
func TestCanvasCatalogContract(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&Option{}))
	root := User{Username: "price_owner", Role: common.RoleRootUser}
	require.NoError(t, root.Insert())
	p, err := ReadCanvasPricing(ctx)
	require.NoError(t, err)
	f, err := os.Open("testdata/canvas_prices.csv")
	require.NoError(t, err)
	defer f.Close()
	golden, err := csv.NewReader(f).ReadAll()
	require.NoError(t, err)
	require.Len(t, p.Items, len(golden)-1)
	expected := map[string][]string{}
	for _, row := range golden[1:] {
		expected[row[1]+"/"+row[4]] = row
	}
	for _, row := range p.Items {
		key := row.Model + "/" + row.Spec
		ref := expected[key]
		require.NotEmpty(t, ref, key)
		values := []string{row.Model, row.Multiplier, row.Unit, row.Spec}
		for _, v := range []*string{row.Input, row.Output, row.CacheRead, row.CacheWrite, row.VideoWithInput, row.VideoWithoutInput} {
			x := ""
			if v != nil {
				x = *v
			}
			values = append(values, x)
		}
		assert.Equal(t, ref[1:], values, "U%s", ref[0])
		delete(expected, key)
	}
	assert.Empty(t, expected)
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	p.FreeUnitPrice = "0.02300000"
	input := "1.22"
	p.Items = append(p.Items, CanvasPrice{Model: "company-text", Unit: "million_tokens", Mode: "token", Multiplier: "3", Input: &input})
	p.Items[0].Multiplier = "7"
	_, err = SaveCanvasPricing(ctx, root.Id, p)
	require.ErrorIs(t, err, ErrPointInput)
	p.Items[0].Multiplier = "1"
	p, err = SaveCanvasPricing(ctx, root.Id, p)
	require.NoError(t, err)
	require.NoError(t, grantCanvasGift(DB, uid, false, *now))
	view, err := CanvasAccountEntries(ctx, uid, false, CanvasAdminFilter{Page: 1, PageSize: 10})
	require.NoError(t, err)
	require.Len(t, view.Items, 2)
	assert.Equal(t, "0.02300000", view.Items[0].UnitPrice)
	assert.Equal(t, "0.03200000", view.Items[1].UnitPrice)
	_, err = ResetCanvasPricing(ctx, root.Id, 0)
	require.ErrorIs(t, err, ErrPointConflict)
	reset, err := ResetCanvasPricing(ctx, root.Id, p.Revision)
	require.NoError(t, err)
	custom, err := reset.rate("company-text", "")
	require.NoError(t, err)
	assert.Equal(t, "1", custom.Multiplier)
	assert.Equal(t, input, *custom.Input)
	reset.Items = []CanvasPrice{}
	reset.Replace = true
	_, err = SaveCanvasPricing(ctx, root.Id, reset)
	require.NoError(t, err)
	fresh, err := ReadCanvasRates(ctx)
	require.NoError(t, err)
	assert.Empty(t, fresh.Items)
}

// TestCanvasMixedRounding 在倍率为 2 时，首批 10 分承担 0.390625 元，剩余 0.109375 元向上取整为 4 分。
func TestCanvasMixedRounding(t *testing.T) {
	batches := []canvasBatchPrice{
		{BatchID: 1, UnitPrice: "0.032", Discount: "0.64", Points: 10, Source: "register"},
		{BatchID: 2, UnitPrice: "0.045", Discount: "0.9", Points: 50, Source: "recharge"},
	}
	out, err := allocateCanvasMoney(canvasDecimalValue("0.5"), batches, "2")
	require.NoError(t, err)
	assert.Zero(t, out.remaining.Sign())
	assert.EqualValues(t, 14, out.points)
	require.Len(t, out.parts, 2)
	assert.Equal(t, "0.39062500", out.parts[0].Due)
	assert.Equal(t, "0.10937500", out.parts[1].Due)
	assert.Equal(t, "0.18000000", out.parts[1].Paid)
	terms := canvasTerms{Batches: batches, Parts: out.parts, Price: CanvasPrice{Multiplier: "2"}}
	kept, refunds, err := terms.reverseCanvasRefund(canvasDecimalValue("0.25"))
	require.NoError(t, err)
	require.Len(t, kept, 1)
	require.Len(t, refunds, 2)
	assert.EqualValues(t, 2, refunds[0].BatchID)
	assert.EqualValues(t, 7, kept[0].Points)
	assert.Equal(t, "0.25000000", kept[0].Due)
	assert.Equal(t, "0.22400000", kept[0].Paid)
}
func TestCanvasHistoricUnitMigration(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&Option{}))
	admin := User{Username: "historical", Role: common.RoleAdminUser}
	require.NoError(t, admin.Insert())
	p := defaultCanvasPricing()
	p.FreeUnitPrice = "0.023"
	p, err := SaveCanvasPricing(ctx, admin.Id, p)
	require.NoError(t, err)
	*now = now.Add(time.Minute)
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	_, err = ApplyPoints(ctx, uid, uid, PointCommand{Canvas: true, Action: "grant", Source: "recharge", RequestKey: "historic_price", PriceCents: 100, PricePoints: 3, Amount: 3, ExpiresAt: now.Add(time.Hour).Unix()})
	require.NoError(t, err)
	*now = now.Add(time.Minute)
	p.FreeUnitPrice = "0.1"
	_, err = SaveCanvasPricing(ctx, admin.Id, p)
	require.NoError(t, err)
	require.NoError(t, DB.Model(&PointBatch{}).Where("user_id=?", uid).UpdateColumn("unit_price", nil).Error)
	for range 2 {
		require.NoError(t, InitCanvasMembership())
		rows, err := CanvasAccountEntries(ctx, uid, false, CanvasAdminFilter{Page: 1, PageSize: 20})
		require.NoError(t, err)
		require.Len(t, rows.Items, 2)
		assert.Equal(t, "0.33333333", rows.Items[0].UnitPrice)
		assert.Equal(t, "0.02300000", rows.Items[1].UnitPrice)
		assert.Equal(t, "1.84000000", rows.Items[1].Amount)
	}
}

// TestCanvasSpecificationRates 管理端发布后，宿主读取新倍率。多规格单价按精确档位、像素档、通用价顺序匹配。
func TestCanvasSpecificationRates(t *testing.T) {
	uid, now := canvasLedgerFixture(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&Option{}))
	root := User{Username: "spec_owner", Role: common.RoleRootUser}
	require.NoError(t, root.Insert())
	require.NoError(t, grantCanvasGift(DB, uid, true, *now))
	pricing, err := ReadCanvasPricing(ctx)
	require.NoError(t, err)
	pricing.Replace = true
	pricing.Items = []CanvasPrice{}
	for spec, value := range map[string]string{"": "0.04", "1.5k": "0.05", "2k": "0.06", "3k": "0.09"} {
		pricing.Items = append(pricing.Items, CanvasPrice{Model: "qa-image", Spec: spec, Output: &value, Mode: "image", Unit: "image", Multiplier: "1.5", Tags: []string{"图片模型", "测试"}, BillingMethod: "按张计费"})
	}
	for spec, value := range map[string]string{"8k": "20", "16k": "40", "24k": "60", "48k": "100"} {
		pricing.Items = append(pricing.Items, CanvasPrice{Model: "qa-audio", Spec: spec, Input: &value, Mode: "token", Unit: "million_tokens", Multiplier: "2", Tags: []string{"音频模型"}})
	}
	saved, err := SaveCanvasPricing(ctx, root.Id, pricing)
	require.NoError(t, err)
	rates, err := ReadCanvasRates(ctx)
	require.NoError(t, err)
	assert.Equal(t, saved.Revision, rates.Revision)
	require.Len(t, rates.Items, 8)
	for _, rate := range rates.Items {
		if rate.Model == "qa-image" {
			assert.Equal(t, []string{"图片模型", "测试"}, rate.Tags)
			assert.Equal(t, "1.5", rate.Multiplier)
			assert.Equal(t, "按张计费", rate.BillingMethod)
			assert.Equal(t, "image", rate.Mode)
		}
	}
	for _, tc := range []struct{ model, spec, amount string }{
		{"qa-image", "", "0.04000000"}, {"qa-image", "1536x1536", "0.05000000"}, {"qa-image", "2K", "0.06000000"}, {"qa-image", "3072x3072", "0.09000000"},
		{"qa-audio", "8k", "0.01000000"}, {"qa-audio", "16K", "0.02000000"}, {"qa-audio", "24k", "0.03000000"}, {"qa-audio", "48k", "0.05000000"},
	} {
		quote, err := QuoteCanvasPoints(ctx, uid, CanvasEstimateRequest{Model: tc.model, Spec: tc.spec})
		require.NoError(t, err, tc.spec)
		assert.Equal(t, tc.amount, quote.Amount)
	}
	_, err = QuoteCanvasPoints(ctx, uid, CanvasEstimateRequest{Model: "qa-audio", Spec: "32k"})
	assert.ErrorIs(t, err, ErrCanvasPrice)
	_, err = QuoteCanvasPoints(ctx, uid, CanvasEstimateRequest{Model: "qa-audio"})
	assert.ErrorIs(t, err, ErrCanvasPrice)
	// 整表替换允许移除旧规格，不能靠「旧行丢失」的校验掩盖非法规格。
	saved.Replace = true
	for _, mode := range []string{"image", ""} {
		saved.Items[0].Spec, saved.Items[0].Mode = "unsupported", mode
		_, err = SaveCanvasPricing(ctx, root.Id, saved)
		require.ErrorIs(t, err, ErrPointInput)
	}
}

// TestCanvasLegacyPriceTier 验证历史未标注模式的非标准价仍能读取和重置倍率，但不能新建或改价。
func TestCanvasLegacyPriceTier(t *testing.T) {
	canvasLedgerFixture(t)
	ctx := t.Context()
	require.NoError(t, prepareTables(&Option{}))
	root := User{Username: "legacy_tier_owner", Role: common.RoleRootUser}
	require.NoError(t, root.Insert())
	value := "15"
	legacy := CanvasPricing{FreeUnitPrice: "0.032", Items: []CanvasPrice{
		{Model: "legacy-audio", Unit: "million_tokens", Spec: "32k", Input: &value, Multiplier: "2"},
	}}
	// 直接装载上一版允许的配置，不能用现版本的新增逻辑创建历史数据。
	require.NoError(t, saveCanvasConfig(ctx, root.Id, "pricing", 0, legacy))
	reset, err := ResetCanvasPricing(ctx, root.Id, 1)
	require.NoError(t, err)
	require.Len(t, reset.Items, 1)
	assert.Equal(t, "1", reset.Items[0].Multiplier)
	assert.Equal(t, "32k", reset.Items[0].Spec)
	require.NotNil(t, reset.Items[0].Input)
	assert.Equal(t, value, *reset.Items[0].Input)
	*reset.Items[0].Input = "16"
	_, err = SaveCanvasPricing(ctx, root.Id, reset)
	require.ErrorIs(t, err, ErrPointInput)
	reset.Items[0].Spec = "24k"
	reset.Replace = true
	_, err = SaveCanvasPricing(ctx, root.Id, reset)
	require.NoError(t, err)
}
