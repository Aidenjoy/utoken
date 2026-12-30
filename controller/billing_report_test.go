package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/billing_report_setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupBillingReportControllerDB(t *testing.T) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	common.RedisEnabled = false

	wasMaster := common.IsMasterNode
	common.IsMasterNode = true
	t.Cleanup(func() { common.IsMasterNode = wasMaster })

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB, oldLogDB := model.DB, model.LOG_DB
	model.DB = db
	model.LOG_DB = db
	require.NoError(t, db.AutoMigrate(&model.SystemTask{}, &model.SystemTaskLock{}, &model.Log{}))
	t.Cleanup(func() {
		model.DB = oldDB
		model.LOG_DB = oldLogDB
		_ = sqlDB.Close()
	})
}

func withBillingReportRecipients(t *testing.T, raw string) {
	t.Helper()
	cfg := config.GlobalConfig.Get("billing_report_setting")
	require.NotNil(t, cfg)
	saved := billing_report_setting.GetSetting()
	t.Cleanup(func() {
		require.NoError(t, config.UpdateConfigFromMap(cfg, map[string]string{
			"enabled":    boolText(saved.Enabled),
			"recipients": saved.Recipients,
			"send_day":   strconv.Itoa(saved.SendDay),
			"send_hour":  strconv.Itoa(saved.SendHour),
			"timezone":   saved.Timezone,
		}))
	})
	require.NoError(t, config.UpdateConfigFromMap(cfg, map[string]string{"recipients": raw}))
}

func boolText(v bool) string {
	if v {
		return "true"
	}
	return "false"
}

func postBillingReportSend(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/billing/report/send", bytes.NewBufferString(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Set("id", 1)
	ctx.Set("username", "root")
	ctx.Set("role", common.RoleRootUser)
	SendBillingReport(ctx)
	return recorder
}

type billingReportSendResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Data    struct {
		Created bool `json:"created"`
		Task    struct {
			TaskID string `json:"task_id"`
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"task"`
	} `json:"data"`
}

func TestSendBillingReportRejectsInvalidMonth(t *testing.T) {
	setupBillingReportControllerDB(t)
	withBillingReportRecipients(t, "finance@example.com")

	recorder := postBillingReportSend(t, `{"month":"2025/01"}`)
	require.Equal(t, http.StatusOK, recorder.Code)
	var response billingReportSendResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.False(t, response.Success)
	assert.Contains(t, response.Message, "YYYY-MM")
}

func TestSendBillingReportRequiresRecipients(t *testing.T) {
	setupBillingReportControllerDB(t)
	withBillingReportRecipients(t, "  ")

	recorder := postBillingReportSend(t, `{"month":"2025-01"}`)
	require.Equal(t, http.StatusOK, recorder.Code)
	var response billingReportSendResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.False(t, response.Success)
	assert.Contains(t, response.Message, "recipients")
}

func TestSendBillingReportEnqueuesTaskAndDeduplicates(t *testing.T) {
	setupBillingReportControllerDB(t)
	withBillingReportRecipients(t, "finance@example.com; billing@example.com")

	recorder := postBillingReportSend(t, `{"month":"2025-01","resend":true}`)
	require.Equal(t, http.StatusOK, recorder.Code)
	var first billingReportSendResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &first))
	require.True(t, first.Success, first.Message)
	assert.True(t, first.Data.Created)
	assert.Equal(t, model.SystemTaskTypeBillingReport, first.Data.Task.Type)
	assert.Equal(t, string(model.SystemTaskStatusPending), first.Data.Task.Status)

	payloadTask, err := model.GetActiveSystemTask(model.SystemTaskTypeBillingReport)
	require.NoError(t, err)
	require.NotNil(t, payloadTask)
	var payload struct {
		Month       string `json:"month"`
		Resend      bool   `json:"resend"`
		Trigger     string `json:"trigger"`
		RequestedBy string `json:"requested_by"`
	}
	require.NoError(t, payloadTask.DecodePayload(&payload))
	assert.Equal(t, "2025-01", payload.Month)
	assert.True(t, payload.Resend)
	assert.Equal(t, "manual", payload.Trigger)
	assert.Equal(t, "root", payload.RequestedBy)

	// 活动任务存在时再次触发不会新建任务。
	againRecorder := postBillingReportSend(t, `{"month":"2025-01"}`)
	require.Equal(t, http.StatusOK, againRecorder.Code)
	var again billingReportSendResponse
	require.NoError(t, common.Unmarshal(againRecorder.Body.Bytes(), &again))
	require.True(t, again.Success, again.Message)
	assert.False(t, again.Data.Created)
	assert.Equal(t, first.Data.Task.TaskID, again.Data.Task.TaskID)
}

func TestGetBillingReportTaskReturnsActiveOrLatest(t *testing.T) {
	setupBillingReportControllerDB(t)

	// 无任务时返回 null 数据。
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/billing/report/task", nil)
	GetBillingReportTask(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	var empty struct {
		Success bool        `json:"success"`
		Data    interface{} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &empty))
	assert.True(t, empty.Success)
	assert.Nil(t, empty.Data)

	task, err := model.CreateSystemTask(model.SystemTaskTypeBillingReport, map[string]interface{}{"month": "2025-01"}, nil)
	require.NoError(t, err)

	recorder = httptest.NewRecorder()
	ctx, _ = gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/billing/report/task", nil)
	GetBillingReportTask(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			TaskID string `json:"task_id"`
			Status string `json:"status"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	assert.True(t, response.Success)
	assert.Equal(t, task.TaskID, response.Data.TaskID)
	assert.Equal(t, string(model.SystemTaskStatusPending), response.Data.Status)
}
