package model

import (
	"context"
	"os"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ChannelModel 保留已下架的型号，重新出现时恢复同一条记录。
type ChannelModel struct {
	ID        int    `gorm:"primaryKey"`
	Name      string `gorm:"size:191;index"`
	Category  string `gorm:"size:16"`
	Enabled   bool
	UpdatedAt int64
}

func (ChannelModel) TableName() string { return "channel_models" }

func (r channelRecord) saveModelStates(tx *gorm.DB) error {
	var rows []ChannelModel
	if err := tx.Find(&rows).Error; err != nil {
		return err
	}
	// 型号区分大小写，按原文比对并按主键写回，避免数据库排序规则合并不同型号。
	wanted := map[string]string{}
	for kind, catalog := range r.Catalogs {
		for _, name := range catalog.Models {
			wanted[name] = kind
		}
	}
	for _, row := range rows {
		kind, found := wanted[row.Name]
		delete(wanted, row.Name)
		if !found {
			kind = row.Category
		}
		enabled := found && r.Enabled && r.HasKey
		if row.Enabled == enabled && row.Category == kind {
			continue
		}
		row.Enabled, row.Category = enabled, kind
		if err := tx.Select("Category", "Enabled", "UpdatedAt").Updates(&row).Error; err != nil {
			return err
		}
	}
	additions := make([]ChannelModel, 0, len(wanted))
	for name, kind := range wanted {
		additions = append(additions, ChannelModel{Name: name, Category: kind, Enabled: r.Enabled && r.HasKey})
	}
	if len(additions) == 0 {
		return nil
	}
	return tx.CreateInBatches(additions, 100).Error
}

// RunChannelSync 串行执行，避免上一次请求未完成就开始下一轮。
func RunChannelSync(ctx context.Context) {
	if common.CryptoSecret == "" || (os.Getenv("CRYPTO_SECRET") == "" && os.Getenv("SESSION_SECRET") == "") {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			source, err := readChannel(DB.WithContext(ctx))
			if err != nil {
				common.SysError("channel sync: cannot read configuration")
				continue
			}
			if source.Enabled && source.HasKey {
				syncChannelCatalogs(ctx, source)
			}
		}
	}
}
