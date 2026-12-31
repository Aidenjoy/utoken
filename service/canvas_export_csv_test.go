package service

import (
	"bytes"
	"encoding/csv"
	"slices"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func canvasCSVFixture(t *testing.T, tables ...any) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := db.DB()
	require.NoError(t, err)
	conn.SetMaxOpenConns(1)
	previous := model.DB
	model.DB = db
	t.Cleanup(func() { model.DB = previous; _ = conn.Close() })
	require.NoError(t, db.AutoMigrate(tables...))
	return db
}

func canvasBatchCSVFixture(t *testing.T) *gorm.DB {
	t.Helper()
	db := canvasCSVFixture(t, &model.User{}, &model.PointBatch{}, &model.PointRecord{}, &model.PointFlow{}, &model.OperationAudit{})
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "batch_owner"}).Error)
	require.NoError(t, db.Create(&model.PointRecord{
		PointAudit: model.PointAudit{ID: 2}, UserID: 1, Action: "grant", Amount: 80,
	}).Error)
	require.NoError(t, db.Create(&model.PointBatch{
		PointAudit: model.PointAudit{ID: 3}, UserID: 1, PointRecordID: 2, Source: "register",
		UnitPrice: "0.03200000", Remaining: 17, ExpiresAt: db.NowFunc().Add(time.Hour).Unix(),
	}).Error)
	return db
}

func TestBatchCSVExcludesRemainingAmount(t *testing.T) {
	canvasBatchCSVFixture(t)
	var out bytes.Buffer
	count, err := writeCanvasCSV(t.Context(), &out, &model.CanvasExportTask{Kind: "batches", AccountID: 1})
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	rows, err := csv.NewReader(&out).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.NotContains(t, rows[0], "剩余金额（元）")
	assert.NotContains(t, rows[1], "0.54400000")
	for label, value := range map[string]string{
		"剩余积分": "17", "批次金额（元）": "2.56000000", "积分单价（元）": "0.03200000",
	} {
		col := slices.Index(rows[0], label)
		require.GreaterOrEqual(t, col, 0, label)
		assert.Equal(t, value, rows[1][col], label)
	}
}

func TestFlowCSVExcludesBatchAmountDue(t *testing.T) {
	db := canvasBatchCSVFixture(t)
	require.NoError(t, db.Create(&model.PointRecord{
		PointAudit: model.PointAudit{ID: 4}, UserID: 1, RequestKey: "consume", Action: "debit", Amount: 63, Delta: -63,
	}).Error)
	require.NoError(t, db.Create(&model.PointFlow{
		PointAudit: model.PointAudit{ID: 5}, PointRecordID: 4, PointBatchID: 3, Delta: -63,
		Due: "4.90000000", Paid: "2.01600000",
	}).Error)

	var out bytes.Buffer
	count, err := writeCanvasCSV(t.Context(), &out, &model.CanvasExportTask{Kind: "flows", AccountID: 1})
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	rows, err := csv.NewReader(&out).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.NotContains(t, rows[0], "批次应付（元）")
	assert.NotContains(t, rows[1], "4.90000000")
	col := slices.Index(rows[0], "批次实付（元）")
	require.GreaterOrEqual(t, col, 0)
	assert.Equal(t, "2.01600000", rows[1][col])
}

func TestUsageCSVExcludesAmountDue(t *testing.T) {
	db := canvasCSVFixture(t, &model.CanvasUsageLog{})
	entry := model.CanvasUsageLog{PointAudit: model.PointAudit{ID: 2}, RequestID: "shortfall", Kind: "consume", Status: "success"}
	entry.Snapshot.Data = model.CanvasUsageView{
		Prepaid: "1.20000000", Due: "1.50000000", Delta: "0.30000000", Paid: "1.35000000", Unpaid: "0.15000000",
		Details: []model.CanvasPortion{{Due: "1.35000000", Paid: "1.35000000"}},
	}
	require.NoError(t, db.Create(&entry).Error)
	returned := model.CanvasUsageLog{PointAudit: model.PointAudit{ID: 1}, RequestID: "overpayment", Kind: "consume", Status: "success"}
	returned.Snapshot.Data = model.CanvasUsageView{
		Prepaid: "1.20000000", Due: "0.90000000", Delta: "-0.30000000", Paid: "0.90000000", Unpaid: "0.00000000",
	}
	require.NoError(t, db.Create(&returned).Error)

	var out bytes.Buffer
	count, err := writeCanvasCSV(t.Context(), &out, &model.CanvasExportTask{Kind: "usage"})
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
	rows, err := csv.NewReader(&out).ReadAll()
	require.NoError(t, err)
	require.Len(t, rows, 3)
	require.NotContains(t, rows[0], "应付金额（元）")
	require.NotContains(t, rows[1], "1.50000000")
	for label, values := range map[string][2]string{
		"预扣金额（元）": {"1.20000000", "1.20000000"},
		"尾差（元）":   {"0.30000000", "-0.30000000"},
		"实付金额（元）": {"1.35000000", "0.90000000"},
		"未扣尾差（元）": {"0.15000000", "0.00000000"},
	} {
		col := slices.Index(rows[0], label)
		require.GreaterOrEqual(t, col, 0)
		require.Equal(t, values[0], rows[1][col], label)
		require.Equal(t, values[1], rows[2][col], label)
	}
	details := rows[1][len(rows[1])-1]
	require.NotContains(t, details, `"due":`)
	require.Contains(t, details, `"paid":"1.35000000"`)
}
