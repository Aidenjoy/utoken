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

// TestCanvasMixedRounding 以管理文档的 1 元示例核对跨价、逆序退差与不足一积分不发起。
func TestCanvasMixedRounding(t *testing.T) {
	batches := []canvasBatchPrice{{BatchID: 1, UnitPrice: "0.032", Points: 20, Source: "register"}, {BatchID: 2, UnitPrice: "0.05", Points: 50, Source: "recharge"}}
	parts, n, full, err := allocateCanvasMoney("1.00000000", batches)
	require.NoError(t, err)
	require.True(t, full)
	assert.EqualValues(t, 27, n)
	require.Len(t, parts, 2)
	assert.Equal(t, "0.64000000", parts[0].Paid)
	assert.Equal(t, "0.36000000", parts[1].Due)
	assert.Equal(t, "0.35000000", parts[1].Paid)
	kept, refunds := reverseCanvasRefund(parts, canvasDecimalValue("0.38"))
	require.Len(t, kept, 1)
	require.Len(t, refunds, 2)
	assert.EqualValues(t, 2, refunds[0].BatchID)
	assert.EqualValues(t, 19, kept[0].Points)
	assert.Equal(t, "0.62000000", kept[0].Due)
	assert.Equal(t, "0.60800000", kept[0].Paid)
	_, n, full, err = allocateCanvasMoney("0.015", batches)
	require.NoError(t, err)
	assert.False(t, full)
	assert.Zero(t, n)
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
