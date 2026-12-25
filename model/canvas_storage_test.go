package model

import (
	"errors"
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// TestCanvasStorageReservation 上传在途、独立托管、素材登记和登记回滚都只占一份存储空间。
func TestCanvasStorageReservation(t *testing.T) {
	_, uid, admin := canvasShopFixture(t)
	t.Setenv("CANVAS_POINTS_BILLING", "true")
	require.NoError(t, prepareTables(&SourceAsset{}))
	const gb int64 = 1 << 30
	link, err := StoreCanvasFile(uid, 2*gb, func() (string, error) {
		require.ErrorIs(t, CheckCanvasStorage(uid, gb+1), ErrCanvasStorageFull)
		require.NoError(t, CheckCanvasStorage(admin, 3*gb))
		return fmt.Sprintf("/api/local-file/%d_aaaa1111-bbbb-cccc-dddd-eeeeeeeeeeee.png", uid), nil
	})
	require.NoError(t, err)
	attempted := false
	_, err = StoreCanvasFile(uid, gb+1, func() (string, error) {
		attempted = true
		return "", nil
	})
	require.ErrorIs(t, err, ErrCanvasStorageFull)
	assert.False(t, attempted)
	uploadErr := errors.New("isolated mock failure")
	_, err = StoreCanvasFile(uid, gb, func() (string, error) { return "", uploadErr })
	require.ErrorIs(t, err, uploadErr)
	require.NoError(t, CheckCanvasStorage(uid, gb))
	origin := AssetOrigin{Module: "asset-library", Type: "upload", Action: "library_upload", Client: "web"}
	for _, rollback := range []bool{true, false, false} {
		s := SourceAsset{Library: "smart", Name: "mock", AssetType: "image", SourceURL: link, UserID: uid}
		err := DB.Transaction(func(tx *gorm.DB) error {
			if err := RegisterSourceAsset(tx, &s, origin); err != nil {
				return err
			}
			if rollback {
				return uploadErr
			}
			return nil
		})
		if rollback {
			require.ErrorIs(t, err, uploadErr)
		} else {
			require.NoError(t, err)
		}
		assert.EqualValues(t, 2*gb, s.FileSize)
		require.NoError(t, CheckCanvasStorage(uid, gb))
		require.ErrorIs(t, CheckCanvasStorage(uid, gb+1), ErrCanvasStorageFull)
	}
	var held int64
	require.NoError(t, DB.Model(&canvasStorageRecord{}).Where("user_id=? AND deleted=0", uid).Count(&held).Error)
	assert.Zero(t, held)
	require.NoError(t, DB.Model(&SourceAsset{}).Where("user_id=?", uid).Update("deleted", 1).Error)
	require.NoError(t, CheckCanvasStorage(uid, 3*gb))
}

// TestCanvasStorageLegacyLocal 只在临时上传目录核实历史文件的真实大小，用户 B 的文件不能冲减或占用用户 A 额度。
func TestCanvasStorageLegacyLocal(t *testing.T) {
	_, uid, other := canvasShopFixture(t)
	t.Setenv("CANVAS_POINTS_BILLING", "true")
	t.Chdir(t.TempDir())
	require.NoError(t, prepareTables(&SourceAsset{}))
	payload := []byte("owned file")
	owned, err := common.SaveUploadLocal(payload, "mock.png", uid)
	require.NoError(t, err)
	foreign, err := common.SaveUploadLocal(payload, "mock.png", other)
	require.NoError(t, err)
	require.NoError(t, DB.Create(&SourceAsset{UserID: uid, RefID: "old", SourceURL: owned}).Error)
	require.NoError(t, DB.Create(&SourceAsset{UserID: uid, RefID: "foreign", SourceURL: foreign}).Error)
	remaining := int64(3<<30) - int64(len(payload))
	require.NoError(t, CheckCanvasStorage(uid, remaining))
	require.ErrorIs(t, CheckCanvasStorage(uid, remaining+1), ErrCanvasStorageFull)
	require.ErrorIs(t, CheckCanvasStorage(uid, -1), ErrPointInput)
}

// TestCanvasStorageConcurrent 独立连接争用同一账户的最后 2GB 额度，只有取得预留的一方进入上传。
func TestCanvasStorageConcurrent(t *testing.T) {
	_, uid, _ := canvasShopFixture(t)
	t.Setenv("CANVAS_POINTS_BILLING", "true")
	require.NoError(t, prepareTables(&SourceAsset{}))
	results := make(chan error, 2)
	for i := range 2 {
		go func() {
			_, err := StoreCanvasFile(uid, 2<<30, func() (string, error) {
				return fmt.Sprintf("https://objects.invalid/%d/%d_mock/file.mp4", i, uid), nil
			})
			results <- err
		}()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	require.NoError(t, first)
	require.ErrorIs(t, second, ErrCanvasStorageFull)
	require.NoError(t, CheckCanvasStorage(uid, 1<<30))
}

// TestCanvasStorageUnknown 不访问外链或对象存储，大小不明的本人历史原件必须先核实。
func TestCanvasStorageUnknown(t *testing.T) {
	_, uid, _ := canvasShopFixture(t)
	t.Setenv("CANVAS_POINTS_BILLING", "true")
	t.Setenv("TOS_ACCESS_KEY", "isolated")
	t.Setenv("TOS_SECRET_KEY", "isolated")
	t.Setenv("TOS_BUCKET", "mock")
	t.Setenv("TOS_ENDPOINT", "https://objects.invalid")
	require.NoError(t, prepareTables(&SourceAsset{}))
	require.NoError(t, DB.Create(&SourceAsset{UserID: uid, RefID: "external", SourceURL: "https://others.invalid/video.mp4", FileSize: 1 << 40}).Error)
	require.NoError(t, CheckCanvasStorage(uid, 1))
	require.NoError(t, DB.Create(&SourceAsset{UserID: uid, RefID: "unknown", SourceURL: fmt.Sprintf("https://mock.objects.invalid/20261225/%d_mock/file.mp4", uid)}).Error)
	require.ErrorIs(t, CheckCanvasStorage(uid, 1), ErrCanvasStorageUnknown)
}
