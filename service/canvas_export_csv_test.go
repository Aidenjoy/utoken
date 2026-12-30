package service

import (
	"bytes"
	"encoding/csv"
	"slices"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestUsageCSVExcludesAmountDue(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	previous := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = previous; _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(&model.CanvasUsageLog{}))
	entry := model.CanvasUsageLog{PointAudit: model.PointAudit{ID: 1}}
	entry.Snapshot.Data = model.CanvasUsageView{
		Prepaid: "1.20", Due: "1.50", Paid: "1.00", Unpaid: "0.50",
		Details: []model.CanvasPortion{{Due: "1.50", Paid: "1.00"}},
	}
	require.NoError(t, db.Create(&entry).Error)

	var out bytes.Buffer
	count, err := writeCanvasCSV(t.Context(), &out, &model.CanvasExportTask{Kind: "usage"})
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	rows, err := csv.NewReader(&out).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.NotContains(t, rows[0], "应付金额（元）")
	require.NotContains(t, rows[1], "1.50")
	for label, value := range map[string]string{"预扣金额（元）": "1.20", "实付金额（元）": "1.00", "未收金额（元）": "0.50"} {
		col := slices.Index(rows[0], label)
		require.GreaterOrEqual(t, col, 0)
		require.Equal(t, value, rows[1][col])
	}
	details := rows[1][len(rows[1])-1]
	require.NotContains(t, details, `"due":`)
	require.Contains(t, details, `"paid":"1.00"`)
}
