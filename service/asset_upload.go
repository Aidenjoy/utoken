package service

import (
	"errors"

	"github.com/QuantumNous/new-api/model"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
)

var assetUploads singleflight.Group
var ErrAssetStorage = errors.New("素材文件存储失败")

// StoreAssetUpload 先查已提交的请求，再上传。文件 I/O 不占数据库事务。
// 不带重试号的两次主动上传仍是两个独立动作，不以文件名或 URL 合并。
func StoreAssetUpload(s model.SourceAsset, o model.AssetOrigin, store func() (string, error)) (*model.SourceAsset, error) {
	expectedType, expectedSize := model.CanonicalAssetType(s.AssetType), s.FileSize
	write := func() (any, error) {
		if old, err := model.RegisteredSource(s.UserID, s.Library, o); old != nil || err != nil {
			return old, err
		}
		if err := model.CheckCanvasStorage(s.UserID, s.FileSize); err != nil {
			return nil, err
		}
		link, err := store()
		if err != nil {
			return nil, errors.Join(ErrAssetStorage, err)
		}
		s.SourceURL = link
		err = model.DB.Transaction(func(tx *gorm.DB) error {
			return model.RegisterSourceAsset(tx, &s, o)
		})
		return &s, err
	}
	var result any
	var err error
	if o.Key == "" {
		result, err = write()
	} else {
		result, err, _ = assetUploads.Do(o.RegistrationKey(s.UserID, s.Library), write)
	}
	if err != nil {
		return nil, err
	}
	src := result.(*model.SourceAsset)
	if src.Deleted != 0 || src.AssetType != expectedType || src.FileSize != expectedSize {
		return nil, errors.New("上传请求号已用于其他素材")
	}
	return src, nil
}
