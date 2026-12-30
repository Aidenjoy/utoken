package model

import (
	"time"
)

// 渠道上游充值记录：运营者给上游渠道充值的金额流水，仅作档案记录。
// 不参与任何计费、余额或抵扣计算——与 ChannelUpstreamRecharge（上游测试期
// 余额推算）和 ChannelDiscountRecord（渠道优惠余额抵扣）都无关，改动本表
// 不影响任何计费口径。
// 金额按站点展示币种录入，内部换算 quota 存储（口径同渠道优惠金额），
// 展示时按当前系统币种设置换算。

// ChannelTopup 单条上游充值记录。ToppedUpAt 是运营者填写的充值发生时刻，
// CreatedAt / UpdatedAt 是系统记录与最后修改时刻。
type ChannelTopup struct {
	Id           int    `json:"id" gorm:"primaryKey"`
	ChannelId    int    `json:"channel_id" gorm:"index"`
	AmountQuota  int64  `json:"amount_quota" gorm:"bigint"`
	ToppedUpAt   int64  `json:"topped_up_at" gorm:"bigint"`
	Note         string `json:"note" gorm:"type:varchar(512)"`
	OperatorId   int    `json:"operator_id"`
	OperatorName string `json:"operator_name" gorm:"size:64"`
	CreatedAt    int64  `json:"created_at" gorm:"bigint"`
	UpdatedAt    int64  `json:"updated_at" gorm:"bigint"`
}

// ChannelTopupSummary 渠道维度的充值累计：金额合计与笔数（列表页展示用）。
type ChannelTopupSummary struct {
	ChannelId  int   `json:"channel_id" gorm:"column:channel_id"`
	TotalQuota int64 `json:"total_quota" gorm:"column:total_quota"`
	Count      int   `json:"count" gorm:"column:count"`
}

func ListChannelTopups(channelId int) ([]ChannelTopup, error) {
	records := make([]ChannelTopup, 0)
	err := DB.Where("channel_id = ?", channelId).
		Order("topped_up_at desc, id desc").Limit(500).Find(&records).Error
	return records, err
}

func GetChannelTopup(id int) (*ChannelTopup, error) {
	var record ChannelTopup
	if err := DB.First(&record, id).Error; err != nil {
		return nil, err
	}
	return &record, nil
}

func CreateChannelTopup(record *ChannelTopup) error {
	now := time.Now().Unix()
	record.CreatedAt = now
	record.UpdatedAt = now
	return DB.Create(record).Error
}

// UpdateChannelTopup 覆写可编辑字段（金额 / 充值时间 / 备注）与最后修改痕迹，
// 渠道归属不可变更。
func UpdateChannelTopup(record *ChannelTopup) error {
	record.UpdatedAt = time.Now().Unix()
	return DB.Model(&ChannelTopup{}).Where("id = ?", record.Id).Updates(map[string]any{
		"amount_quota":  record.AmountQuota,
		"topped_up_at":  record.ToppedUpAt,
		"note":          record.Note,
		"operator_id":   record.OperatorId,
		"operator_name": record.OperatorName,
		"updated_at":    record.UpdatedAt,
	}).Error
}

func DeleteChannelTopup(id int) error {
	return DB.Where("id = ?", id).Delete(&ChannelTopup{}).Error
}

// SummarizeChannelTopups 全部有充值记录的渠道累计（金额合计 + 笔数）。
func SummarizeChannelTopups() ([]ChannelTopupSummary, error) {
	summaries := make([]ChannelTopupSummary, 0)
	err := DB.Model(&ChannelTopup{}).
		Select("channel_id, SUM(amount_quota) AS total_quota, COUNT(*) AS count").
		Group("channel_id").
		Scan(&summaries).Error
	return summaries, err
}
