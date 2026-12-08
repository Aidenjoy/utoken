package controller

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

// 冷库配置 + 冷数据迁移（运营工作台）。权限：authz.MenuColdStorage（整页授权，
// 默认仅超管）。密码只进不出：保存时加密落库，读取一律脱敏。

type coldStorageConfigRequest struct {
	Enabled      bool   `json:"enabled"`
	Host         string `json:"host"`
	Port         int    `json:"port"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	DatabaseName string `json:"database_name"`
}

func validateColdStorageConfigRequest(req *coldStorageConfigRequest) error {
	req.Host = strings.TrimSpace(req.Host)
	req.Username = strings.TrimSpace(req.Username)
	req.DatabaseName = strings.TrimSpace(req.DatabaseName)
	if req.Host == "" || len(req.Host) > 255 {
		return errors.New("host is required (max 255 chars)")
	}
	if req.Port < 1 || req.Port > 65535 {
		return errors.New("port must be between 1 and 65535")
	}
	if req.Username == "" || len(req.Username) > 128 {
		return errors.New("username is required (max 128 chars)")
	}
	if req.DatabaseName == "" || len(req.DatabaseName) > 128 {
		return errors.New("database name is required (max 128 chars)")
	}
	if len(req.Password) > 256 {
		return errors.New("password is too long (max 256 chars)")
	}
	return nil
}

// GetColdStorageConfig 返回脱敏配置与回退连接状态；绝不回显密码明文/密文。
func GetColdStorageConfig(c *gin.Context) {
	cfg, err := model.GetColdStorageConfig()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	_, source := model.ResolveLogBodyArchiveExternalDSN()
	data := gin.H{
		"configured":     cfg != nil,
		"enabled":        cfg != nil && cfg.Enabled,
		"host":           "",
		"port":           3306,
		"username":       "",
		"database_name":  "",
		"password_set":   false,
		"updated_at":     int64(0),
		"source":         source,
		"external_ready": model.LogBodyArchiveExternalReady(),
	}
	if cfg != nil {
		data["host"] = cfg.Host
		data["port"] = cfg.Port
		data["username"] = cfg.Username
		data["database_name"] = cfg.DatabaseName
		data["password_set"] = cfg.PasswordEncrypted != ""
		data["updated_at"] = cfg.UpdatedAt
	}
	common.ApiSuccess(c, data)
}

// SaveColdStorageConfig 保存即生效：加密落库 → 本节点重建回退连接 → 广播其它节点。
// password 留空表示沿用已存密码。
func SaveColdStorageConfig(c *gin.Context) {
	var req coldStorageConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	if err := validateColdStorageConfigRequest(&req); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	if req.Enabled && req.Password == "" {
		existing, err := model.GetColdStorageConfig()
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if existing == nil || existing.PasswordEncrypted == "" {
			common.ApiErrorMsg(c, "password is required when cold storage is enabled")
			return
		}
	}
	cfg := &model.ColdStorageConfig{
		Enabled:      req.Enabled,
		Host:         req.Host,
		Port:         req.Port,
		Username:     req.Username,
		DatabaseName: req.DatabaseName,
	}
	if err := model.SaveColdStorageConfig(cfg, req.Password); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"password_set": cfg.PasswordEncrypted != ""})
}

// TestColdStorageConnection 测试连接：优先用请求里的参数（密码留空用已存密码），
// 单连接 5s 超时，测完即关。错误信息脱敏后返回。
func TestColdStorageConnection(c *gin.Context) {
	var req coldStorageConfigRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	if err := validateColdStorageConfigRequest(&req); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	password := req.Password
	if password == "" {
		existing, err := model.GetColdStorageConfig()
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if existing == nil || existing.PasswordEncrypted == "" {
			common.ApiErrorMsg(c, "password is required for the connection test")
			return
		}
		decrypted, err := common.DecryptSecret(existing.PasswordEncrypted)
		if err != nil {
			common.ApiErrorMsg(c, "stored password cannot be decrypted, please re-enter it")
			return
		}
		password = decrypted
	}
	dsn := model.BuildColdStorageMySQLDSN(req.Host, req.Port, req.Username, password, req.DatabaseName)
	latencyMs, err := model.TestColdStorageConnection(dsn)
	if err != nil {
		message := err.Error()
		if password != "" {
			message = strings.ReplaceAll(message, password, "******")
		}
		common.ApiErrorMsg(c, message)
		return
	}
	common.ApiSuccess(c, gin.H{"latency_ms": latencyMs})
}

// GetColdMigrationStatus 返回活动/最近迁移任务、源表规模与归档任务占用状态，
// 前端据此渲染进度并在任务活动时轮询。
func GetColdMigrationStatus(c *gin.Context) {
	activeTask, err := model.GetActiveSystemTask(model.SystemTaskTypeLogBodyColdMigrate)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	latestTask, err := model.GetLatestSystemTask(model.SystemTaskTypeLogBodyColdMigrate)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	archiveTask, err := model.GetActiveSystemTask(model.SystemTaskTypeLogBodyArchive)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var sourceMaxId int64
	if err := model.DB.Model(&model.LogBodyArchive{}).Select("COALESCE(MAX(id), 0)").Scan(&sourceMaxId).Error; err != nil {
		sourceMaxId = 0
	}
	_, source := model.ResolveLogBodyArchiveExternalDSN()
	data := gin.H{
		"active":         nil,
		"latest":         nil,
		"source_max_id":  sourceMaxId,
		"archive_active": archiveTask != nil,
		"config_source":  source,
		"external_ready": model.LogBodyArchiveExternalReady(),
	}
	if activeTask != nil {
		data["active"] = activeTask.ToResponse()
	}
	if latestTask != nil {
		data["latest"] = latestTask.ToResponse()
	}
	common.ApiSuccess(c, data)
}

type coldMigrateStartRequest struct {
	service.LogBodyColdMigratePayload
	Restart bool `json:"restart"`
}

// StartColdMigration 创建/续跑迁移任务（断点续传；restart=true 全量幂等重跑）。
func StartColdMigration(c *gin.Context) {
	var req coldMigrateStartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	task, err := service.StartLogBodyColdMigrate(req.LogBodyColdMigratePayload, req.Restart)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, task.ToResponse())
}

type coldMigrateControlRequest struct {
	Action string `json:"action"`
	service.LogBodyColdMigratePayload
}

// ControlColdMigration 暂停/继续/取消；可同时热更新限速参数（下一批生效）。
func ControlColdMigration(c *gin.Context) {
	var req coldMigrateControlRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	task, err := service.ControlLogBodyColdMigrate(req.Action, &req.LogBodyColdMigratePayload)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, task.ToResponse())
}

type coldMigratePurgeRequest struct {
	Confirm     bool   `json:"confirm"`
	ConfirmText string `json:"confirm_text"`
	service.LogBodyColdMigratePayload
}

// StartColdMigrationPurge 删除本地已迁移数据：必须 confirm=true 且输入 DELETE
// 二次确认，且存在已完成的迁移断点；只删目标库核对一致的行。
func StartColdMigrationPurge(c *gin.Context) {
	var req coldMigratePurgeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	if !req.Confirm || req.ConfirmText != "DELETE" {
		common.ApiErrorMsg(c, "purge requires confirm=true and confirm_text=DELETE")
		return
	}
	task, err := service.StartLogBodyColdPurge(req.LogBodyColdMigratePayload, req.Confirm)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, task.ToResponse())
}
