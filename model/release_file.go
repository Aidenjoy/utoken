package model

import (
	"context"
	"errors"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const releaseFileOptionKey = "ReleaseFileCatalog"

// ListReleaseFiles reads the release registry directly from the primary database.
func ListReleaseFiles(ctx context.Context) ([]dto.ReleaseFile, error) {
	option := Option{Key: releaseFileOptionKey}
	err := DB.WithContext(ctx).Where(&option).Take(&option).Error
	rows := []dto.ReleaseFile{}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return rows, nil
	}
	if err != nil {
		return nil, err
	}
	err = common.UnmarshalJsonStr(option.Value, &rows)
	return rows, err
}

// ChangeReleaseFiles serializes writes so two requests cannot occupy one platform.
func ChangeReleaseFiles(ctx context.Context, change func([]dto.ReleaseFile) ([]dto.ReleaseFile, error)) error {
	return DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		key := Option{Key: releaseFileOptionKey}
		initial := Option{Key: key.Key, Value: "[]"}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&initial).Error; err != nil {
			return err
		}
		var option Option
		if err := lockForUpdate(tx).Where(&key).Take(&option).Error; err != nil {
			return err
		}
		var rows []dto.ReleaseFile
		if err := common.UnmarshalJsonStr(option.Value, &rows); err != nil {
			return err
		}
		rows, err := change(rows)
		if err != nil {
			return err
		}
		data, err := common.Marshal(rows)
		if err != nil {
			return err
		}
		return tx.Model(&Option{}).Where(&key).Update("value", string(data)).Error
	})
}
