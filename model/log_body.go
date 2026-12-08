package model

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/QuantumNous/new-api/common"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LogBody 使用日志（同步中继：语言/生图等）的请求/返回体快照，按 request_id 与 logs 行
// 唯一关联。独立成表是为了不把大 JSON 放进最高频的 logs 表：列表查询仍只扫 logs，
// 详情弹窗才按 request_id 拉取本表。
//
// RequestData/ResponseData 刻意不加 gorm type 标签：string 默认映射为
// MySQL longtext / PostgreSQL text / SQLite text，跨库都是大文本，配合应用层
// 截断（见 controller 侧 maxRelayBodySnapshotBytes）杜绝字段溢出报错。
type LogBody struct {
	Id           int64  `json:"id" gorm:"primary_key;AUTO_INCREMENT"`
	RequestId    string `json:"request_id" gorm:"type:varchar(64);uniqueIndex"`
	RequestData  string `json:"request_data"`
	ResponseData string `json:"response_data"`
	CreatedAt    int64  `json:"created_at" gorm:"index"`
}

// SaveLogBody 落库一条请求/返回体快照。requestId 为空或两体皆空则跳过；
// request_id 唯一索引 + OnConflict DoNothing 天然幂等防重（重试产生的多次写入
// 只会保留第一条，且不报错），跨库分别落到 ON CONFLICT DO NOTHING / INSERT IGNORE。
func SaveLogBody(requestId string, request []byte, response []byte) error {
	if requestId == "" || (len(request) == 0 && len(response) == 0) {
		return nil
	}
	body := &LogBody{
		RequestId:    requestId,
		RequestData:  string(request),
		ResponseData: string(response),
		CreatedAt:    time.Now().Unix(),
	}
	return DB.Clauses(clause.OnConflict{DoNothing: true}).Create(body).Error
}

// LogBodyArchive 是 log_bodies 的本地冷表。归档只把超过热保留期的快照移动到本表，
// 不按时间清理冷表，也不触碰 logs 计费明细。冷数据之后可能被用户迁往外接库
// （LOG_BODY_ARCHIVE_SQL_DSN）或直接清空/删表：读取链路对此一律降级为「无数据」。
type LogBodyArchive struct {
	Id           int64  `json:"id" gorm:"primary_key;AUTO_INCREMENT"`
	RequestId    string `json:"request_id" gorm:"type:varchar(64);uniqueIndex"`
	RequestData  string `json:"request_data"`
	ResponseData string `json:"response_data"`
	CreatedAt    int64  `json:"created_at" gorm:"index"`
}

func (LogBodyArchive) TableName() string {
	return "log_bodies_archive"
}

// logBodyArchiveExternalDB 是用户外接的冷数据库（LOG_BODY_ARCHIVE_SQL_DSN，只读回退）。
// 归档任务始终写本地 log_bodies_archive（与热表同库同事务，保证「先写冷再删热」的原子性）；
// 用户把冷表数据迁走并清空本地后，本地未命中时回查外接库。未配置或连接失败时为 nil，
// 读取自动降级为「无数据」，不影响启动与在线请求。
var logBodyArchiveExternalDB *gorm.DB

// InitLogBodyArchiveExternalDB 在 InitDB/InitLogDB 之后调用（所有节点，含非 Master）。
// 只做连接，不做迁移：外接库的表结构由用户迁移时自行保证。
func InitLogBodyArchiveExternalDB() {
	if os.Getenv("LOG_BODY_ARCHIVE_SQL_DSN") == "" {
		return
	}
	db, _, err := chooseDB("LOG_BODY_ARCHIVE_SQL_DSN", true)
	if err != nil {
		common.SysError("external log body archive database unavailable, cold reads will degrade to no data: " + err.Error())
		return
	}
	if sqlDB, dbErr := db.DB(); dbErr == nil {
		sqlDB.SetMaxIdleConns(2)
		sqlDB.SetMaxOpenConns(5)
		sqlDB.SetConnMaxLifetime(time.Minute)
	}
	logBodyArchiveExternalDB = db
	common.SysLog("external log body archive database enabled (read-only fallback)")
}

// logBodyArchiveReadEnabled 是冷表读取总开关（LOG_BODY_ARCHIVE_READ_ENABLED，默认开）。
// 关闭后详情/预览只读热表，冷数据一律按「无数据」降级。
func logBodyArchiveReadEnabled() bool {
	return common.GetEnvOrDefaultBool("LOG_BODY_ARCHIVE_READ_ENABLED", true)
}

// GetLogBodyByRequestId 按 request_id 查询快照：热表 → 本地冷表 → 外接冷库（若配置）。
// 冷数据可能已被迁移、清空（表被删）或外接库不可达：任何冷读失败都只记系统日志并
// 降级为「无数据」(nil, false, nil)，绝不向接口报错。不存在时同样返回 (nil, false, nil)。
func GetLogBodyByRequestId(requestId string) (*LogBody, bool, error) {
	if requestId == "" {
		return nil, false, nil
	}
	var body LogBody
	err := DB.Where("request_id = ?", requestId).First(&body).Error
	if err == nil {
		return &body, true, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, err
	}
	if !logBodyArchiveReadEnabled() {
		return nil, false, nil
	}

	coldDBs := []*gorm.DB{DB}
	if logBodyArchiveExternalDB != nil {
		coldDBs = append(coldDBs, logBodyArchiveExternalDB)
	}
	for _, coldDB := range coldDBs {
		var archive LogBodyArchive
		err := coldDB.Where("request_id = ?", requestId).First(&archive).Error
		if err == nil {
			return &LogBody{
				Id:           archive.Id,
				RequestId:    archive.RequestId,
				RequestData:  archive.RequestData,
				ResponseData: archive.ResponseData,
				CreatedAt:    archive.CreatedAt,
			}, true, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			common.SysError("log body archive read failed, degraded to no data: " + err.Error())
		}
	}
	return nil, false, nil
}

// ArchiveOldLogBodies 将 cutoff 之前的一批快照原子地移动到冷表。每批都在同一
// 事务内先写冷表并逐条核对正文、再删除热表对应行：任一步失败或进程中断都会回滚。
// 冷表使用独立自增主键；已有归档必须与原行完全一致，否则保留热表并报错等待排查。
func ArchiveOldLogBodies(ctx context.Context, cutoff int64, limit int) (int64, error) {
	if cutoff <= 0 {
		return 0, errors.New("archive cutoff is required")
	}
	if limit <= 0 {
		limit = 10
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}

	var archived int64
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var bodies []LogBody
		if err := tx.Where("created_at < ?", cutoff).Order("id ASC").Limit(limit).Find(&bodies).Error; err != nil {
			return err
		}
		if len(bodies) == 0 {
			return nil
		}

		archives := make([]LogBodyArchive, 0, len(bodies))
		ids := make([]int64, 0, len(bodies))
		requestIDs := make([]string, 0, len(bodies))
		for _, body := range bodies {
			ids = append(ids, body.Id)
			requestIDs = append(requestIDs, body.RequestId)
			archives = append(archives, LogBodyArchive{
				RequestId:    body.RequestId,
				RequestData:  body.RequestData,
				ResponseData: body.ResponseData,
				CreatedAt:    body.CreatedAt,
			})
		}
		// 逐行写入限制单个 SQL 数据包大小，避免超长正文触发 MySQL max_allowed_packet。
		for i := range archives {
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&archives[i]).Error; err != nil {
				return err
			}
		}

		var saved []LogBodyArchive
		if err := tx.Where("request_id IN ?", requestIDs).Find(&saved).Error; err != nil {
			return err
		}
		savedByRequestID := make(map[string]LogBodyArchive, len(saved))
		for _, archive := range saved {
			savedByRequestID[archive.RequestId] = archive
		}
		for _, body := range bodies {
			archive, ok := savedByRequestID[body.RequestId]
			if !ok || archive.RequestData != body.RequestData || archive.ResponseData != body.ResponseData || archive.CreatedAt != body.CreatedAt {
				return fmt.Errorf("log body archive verification failed: request_id=%s", body.RequestId)
			}
		}

		result := tx.Where("id IN ?", ids).Delete(&LogBody{})
		if result.Error != nil {
			return result.Error
		}
		archived = result.RowsAffected
		return nil
	})
	return archived, err
}
