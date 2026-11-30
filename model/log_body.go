package model

import (
	"context"
	"errors"
	"fmt"
	"time"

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

// LogBodyArchive 是 log_bodies 的永久冷表。归档只把超过热保留期的快照移动到
// 本表，不按时间清理冷表，也不触碰 logs 计费明细。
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

// GetLogBodyByRequestId 按 request_id 查询快照；热表未命中时回查永久冷表，
// 因此归档后历史详情仍可读取。不存在时返回 (nil, false, nil)。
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

	var archive LogBodyArchive
	err = DB.Where("request_id = ?", requestId).First(&archive).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &LogBody{
		Id:           archive.Id,
		RequestId:    archive.RequestId,
		RequestData:  archive.RequestData,
		ResponseData: archive.ResponseData,
		CreatedAt:    archive.CreatedAt,
	}, true, nil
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
