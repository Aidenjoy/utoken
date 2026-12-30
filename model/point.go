package model

import (
	"errors"
	"os"
	"strconv"
	"sync"
	"time"
)

// PointAudit 记录积分资产的雪花主键、创建人与最后变更人。系统到期使用 system。
type PointAudit struct {
	ID         int64     `gorm:"primaryKey;autoIncrement:false" json:",string"`
	CreateTime time.Time `gorm:"autoCreateTime;not null"`
	UpdateTime time.Time `gorm:"autoUpdateTime;not null"`
	CreateBy   string    `gorm:"size:32;not null"`
	UpdateBy   string    `gorm:"size:32;not null"`
	Deleted    int8      `gorm:"not null"`
}

// PointAccount 为本地用户保存唯一的可用和冻结余额，作为全部变动的锁定对象。
type PointAccount struct {
	PointAudit
	UserID         int                      `gorm:"uniqueIndex:uk_point_account_info_user_id;not null"`
	Frozen         int64                    `json:",string" gorm:"not null;default:0"`
	Balance        int64                    `json:",string" gorm:"not null"`
	CanvasOrder    string                   `json:"-" gorm:"size:32"`
	CanvasLoginDay int64                    `json:"-"`
	CanvasGifts    *ConfigJSON[canvasGifts] `gorm:"type:text" json:"-"`
}

// TableName 使用独立积分账户表。
func (PointAccount) TableName() string { return "point_account_info" }

// PointBatch 保存单次发放形成的批次，零到期时间代表永久有效。
type PointBatch struct {
	Source string `gorm:"size:24"`
	// PointSource 记录资金来源，独立于注册礼、会员等业务来源。历史批次在读取时兼容。
	PointSource string `json:"-" gorm:"size:16"`
	// UnitPrice 是到账时锁定的元单价，八位小数。历史批次缺价时不伪造已有流水金额。
	UnitPrice string `json:"-" gorm:"size:64"`
	// Discount 按到账时锁定的单价除以固定积分单价计算，与单价一起保存。
	Discount string `json:"-" gorm:"size:64"`
	Status   string `json:"-" gorm:"size:16"`
	PointAudit
	UserID        int   `gorm:"index:idx_point_batch_info_user_id_expires_at;not null"`
	ExpiresAt     int64 `gorm:"index:idx_point_batch_info_user_id_expires_at;not null"`
	PointRecordID int64 `json:",string" gorm:"uniqueIndex:uk_point_batch_info_point_record_id;not null"`
	Remaining     int64 `json:",string" gorm:"not null"`
	// 购买时的人民币分和覆盖的总积分，保留分子分母，不能用卡面近似单价计费。
	PriceCents  int64 `json:"-"`
	PricePoints int64 `json:"-"`
	// 升档和高精度商品批次保存每积分的精确元价（RatString），与整笔金额、积分二选一。
	PriceRatio string `json:"-" gorm:"type:text"`
	// 会员批次独立保留发放时的适用型号，跨期、改价、下架后不再查询当前套餐。
	CanvasModels *ConfigJSON[[]string] `json:"-" gorm:"type:text"`
}

// TableName 使用独立积分批次表。
func (PointBatch) TableName() string { return "point_batch_info" }

// PointRecord 统一保存发放记录和其他操作的原始入参、幂等键与结算结果。
type PointRecord struct {
	PointAudit
	UserID        int    `gorm:"uniqueIndex:uk_point_record_user_id_request_key;index:idx_point_record_user_id;not null"`
	RequestKey    string `gorm:"size:64;uniqueIndex:uk_point_record_user_id_request_key;not null"`
	Action        string `gorm:"size:16;not null"`
	Amount        int64  `json:",string" gorm:"not null"`
	ExpiresAt     int64  `gorm:"not null"`
	DebitRecordID *int64 `json:",string" gorm:"uniqueIndex:uk_point_record_debit_record_id"`
	Delta         int64  `json:",string" gorm:"not null"`
	Balance       int64  `json:",string" gorm:"not null"`
	Detail        string `json:"-" gorm:"size:512"`
	TaskType      string `json:"-" gorm:"size:16"`
	TaskID        string `json:"-" gorm:"size:180"`
	Async         bool   `json:"-"`
	Project       string `json:"-" gorm:"size:256"`
	Model         string `json:"-" gorm:"size:256"`
}

// TableName 使用统一操作记录表。
func (PointRecord) TableName() string { return "point_record" }

// PointFlow 按批次拆分一次操作的变化量，保留原始扣减分配供退回核对。
type PointFlow struct {
	PointAudit
	PointRecordID int64 `json:",string" gorm:"index:idx_point_flow_point_record_id;not null"`
	PointBatchID  int64 `gorm:"index:idx_point_flow_point_batch_id;not null"`
	Delta         int64 `json:",string" gorm:"not null"`
	// 逐批金额和余额快照。旧版仅留痕的过期退款通过 ExpiredReturn 读取。
	Due             string `gorm:"size:128" json:"-"`
	Paid            string `gorm:"size:128" json:"-"`
	BatchBalance    *int64 `json:"-"`
	CategoryBalance *int64 `json:"-"`
	ExpiredReturn   int64  `json:"-"`
}

// TableName 使用不可覆盖的积分流水表。
func (PointFlow) TableName() string { return "point_flow" }

var pointIDs struct {
	sync.Mutex
	node, tick int64
}
var pointsReady bool

// InitPoints 补齐积分账本依赖，失败时关闭积分能力，不影响创作平台启动。
func InitPoints() error {
	pointsReady = false
	node, err := strconv.ParseInt(os.Getenv("POINT_NODE_ID"), 10, 64)
	if os.Getenv("POINT_NODE_ID") != "" && (err != nil || node < 0 || node > 1023) {
		return errors.New("invalid POINT_NODE_ID")
	}
	pointIDs.node = node
	if err := prepareTables(&PointAccount{}, &PointBatch{}, &PointRecord{}, &PointFlow{}); err != nil {
		return err
	}
	pointsReady = true
	return nil
}

// pointAudit 生成 41 位毫秒、10 位节点和 12 位序列的雪花 ID，进程内回拨时推进逻辑时钟。
func pointAudit(actor string) PointAudit {
	pointIDs.Lock()
	defer pointIDs.Unlock()
	const epoch = 1704067200000 // 2024-01-01 UTC
	pointIDs.tick = max(pointIDs.tick+1, (time.Now().UnixMilli()-epoch)<<12)
	id := (pointIDs.tick>>12)<<22 | pointIDs.node<<12 | pointIDs.tick&4095
	return PointAudit{ID: id, CreateBy: actor, UpdateBy: actor}
}
