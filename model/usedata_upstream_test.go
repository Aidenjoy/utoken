package model

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUpstreamPaidFromOther 锁定上游快照解析：整数/浮点/json.Number 统一走
// common.QuotaRound（禁裸 cast），缺失或非法结构记 0，绝不造成本。
func TestUpstreamPaidFromOther(t *testing.T) {
	cases := []struct {
		name  string
		other map[string]interface{}
		want  int64
	}{
		{name: "int", other: map[string]interface{}{"admin_info": map[string]interface{}{"upstream_paid_quota": 80}}, want: 80},
		{name: "negative int", other: map[string]interface{}{"admin_info": map[string]interface{}{"upstream_paid_quota": -30}}, want: -30},
		{name: "float rounds", other: map[string]interface{}{"admin_info": map[string]interface{}{"upstream_paid_quota": 80.6}}, want: 81},
		{name: "json number", other: map[string]interface{}{"admin_info": map[string]interface{}{"upstream_paid_quota": json.Number("80")}}, want: 80},
		{name: "invalid json number", other: map[string]interface{}{"admin_info": map[string]interface{}{"upstream_paid_quota": json.Number("abc")}}, want: 0},
		{name: "missing admin info", other: map[string]interface{}{"model_ratio": 2}, want: 0},
		{name: "missing key", other: map[string]interface{}{"admin_info": map[string]interface{}{}}, want: 0},
		{name: "admin info not a map", other: map[string]interface{}{"admin_info": "x"}, want: 0},
		{name: "nil other", other: nil, want: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, upstreamPaidFromOther(tc.other))
		})
	}
}

// TestLogQuotaDataUpstreamSigned 上游快照带符号累加进同一小时桶（退款冲销为负），
// 缓存命中行恒 0 且单独计次。
func TestLogQuotaDataUpstreamSigned(t *testing.T) {
	truncateTables(t)
	CacheQuotaDataLock.Lock()
	CacheQuotaData = make(map[string]*QuotaData)
	CacheQuotaDataLock.Unlock()
	t.Cleanup(func() {
		CacheQuotaDataLock.Lock()
		CacheQuotaData = make(map[string]*QuotaData)
		CacheQuotaDataLock.Unlock()
	})

	hour := int64(1_700_000_000)
	base := QuotaDataLogParams{UserID: 1, Username: "u1", ModelName: "m1", CreatedAt: hour + 100, UseGroup: "default"}
	consume := base
	consume.Quota = 1000
	consume.UpstreamPaidQuota = 80
	LogQuotaData(consume)
	refund := base
	refund.Quota = -300
	refund.Adjustment = true
	refund.UpstreamPaidQuota = -30
	LogQuotaData(refund)
	hit := base
	hit.ModelName = "m2"
	hit.CacheHit = true
	hit.CacheSavedQuota = 500
	LogQuotaData(hit)

	SaveQuotaDataCache()

	var rows []QuotaData
	require.NoError(t, DB.Order("model_name ASC").Find(&rows).Error)
	require.Len(t, rows, 2)
	assert.Equal(t, "m1", rows[0].ModelName)
	assert.Equal(t, int64(50), rows[0].UpstreamPaidQuota)
	assert.Equal(t, int64(700), rows[0].Quota)
	assert.Equal(t, 1, rows[0].Count)
	assert.Equal(t, "m2", rows[1].ModelName)
	assert.Equal(t, int64(0), rows[1].UpstreamPaidQuota)
	assert.Equal(t, 1, rows[1].CacheHits)
	assert.Equal(t, int64(500), rows[1].CacheSavedQuota)
}

// TestRecordTaskBillingLogRefundKeepsSnapshotSign 任务退款行的上游快照已带符号，
// 额度取负时快照不得二次取负，否则退款会变成成本增加。
func TestRecordTaskBillingLogRefundKeepsSnapshotSign(t *testing.T) {
	truncateTables(t)
	wasExport := common.DataExportEnabled
	common.DataExportEnabled = true
	t.Cleanup(func() { common.DataExportEnabled = wasExport })
	CacheQuotaDataLock.Lock()
	CacheQuotaData = make(map[string]*QuotaData)
	CacheQuotaDataLock.Unlock()
	t.Cleanup(func() {
		CacheQuotaDataLock.Lock()
		CacheQuotaData = make(map[string]*QuotaData)
		CacheQuotaDataLock.Unlock()
	})

	submit := int64(1_700_000_000)
	refundOther := NewLogOther()
	refundOther.SetAdmin("upstream_paid_quota", int64(-30))
	RecordTaskBillingLog(RecordTaskBillingLogParams{
		UserId:             1,
		LogType:            LogTypeRefund,
		ModelName:          "m1",
		Quota:              300,
		Group:              "default",
		OrgId:              0,
		NodeName:           "node-a",
		QuotaDataCreatedAt: submit + 10,
		CreatedAt:          submit + 7200,
		Other:              refundOther,
	})
	SaveQuotaDataCache()

	var row QuotaData
	require.NoError(t, DB.Where("user_id = ?", 1).First(&row).Error)
	assert.Equal(t, int64(-30), row.UpstreamPaidQuota)
	assert.Equal(t, int64(-300), row.Quota)
	assert.Equal(t, 0, row.Count)
	assert.Equal(t, submit-(submit%3600), row.CreatedAt)
}
