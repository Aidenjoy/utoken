package model

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ErrCanvasStorageFull 只拒绝新增原件。会员到期后仍允许查看、复用和移除已有素材。
var ErrCanvasStorageFull = errors.New("云端存储空间不足，请先释放空间或升级会员")

// CheckCanvasStorage 在文件写入前预检。登记时仍需在用户锁内按最新权益和已登记文件复核。
func CheckCanvasStorage(uid int, incoming int64) error {
	if !CanvasBillingEnabled() || !CanvasMembershipReady() || incoming == 0 {
		return nil
	}
	_, err := canvasStorageAdmission(DB, uid, "", incoming)
	return err
}

// canvasStorageAdmission 对两个素材布局均按本人托管的原件地址去重，返回新引用应继承的实际字节。
// 不下载外链，不根据文件名、图片尺寸或客户端声明估算未知历史记录。
func canvasStorageAdmission(tx *gorm.DB, uid int, raw string, incoming int64) (int64, error) {
	if incoming < 0 || uid <= 0 {
		return 0, ErrPointInput
	}
	// 步骤1。独立库只核算有效登记，共享库沿用两张旧表，不能假设扩展字段存在。
	type storedFile struct {
		URL      string
		FileSize int64
	}
	var files []storedFile
	query := tx.Model(&SourceAsset{}).Select("source_url AS url, file_size").Where("user_id = ? AND file_size > 0", uid)
	if !SharedCreativeDB() {
		query = query.Where("deleted = 0")
	}
	if incoming == 0 {
		query = query.Where("source_url = ?", raw)
	}
	if err := query.Find(&files).Error; err != nil {
		return 0, err
	}
	if SharedCreativeDB() {
		var director []storedFile
		query = tx.Model(&DirectorAsset{}).Select("url", "file_size").Where("user_id = ? AND file_size > 0", uid)
		if incoming == 0 {
			query = query.Where("url = ?", raw)
		}
		if err := query.Find(&director).Error; err != nil {
			return 0, err
		}
		files = append(files, director...)
	}
	// 步骤2。仅本站上传路径或配置的 TOS 桶可占用空间。路径区分大小写，多个引用只计一次。
	cfg, configured := common.GetTOSUploadConfig()
	host := strings.TrimPrefix(strings.TrimPrefix(cfg.Endpoint, "https://"), "http://")
	tos := "https://" + cfg.Bucket + "." + host + "/"
	owner := strconv.Itoa(uid) + "_"
	sizes := make(map[string]int64, len(files))
	for _, f := range files {
		if name, local := strings.CutPrefix(f.URL, "/api/local-file/"); local {
			if _, id, ok := common.LocalUploadPath(name); !ok || id != uid {
				continue
			}
		} else {
			path, inBucket := strings.CutPrefix(f.URL, tos)
			_, object, _ := strings.Cut(path, "/")
			if !configured || !inBucket || !strings.HasPrefix(object, owner) {
				continue
			}
		}
		sizes[f.URL] = max(sizes[f.URL], f.FileSize)
	}
	if inherited := sizes[raw]; inherited > 0 || incoming == 0 {
		return inherited, nil
	}
	// 步骤3。用减法比较剩余空间，配置极大或历史用量异常时不允许整数回绕。
	member, _, err := canvasMembership(tx, uid, tx.NowFunc().Unix())
	if err != nil {
		return 0, err
	}
	const gb int64 = 1 << 30
	left := min(max(member.StorageGB, 0), math.MaxInt64/gb) * gb
	for _, size := range sizes {
		if size > left {
			return 0, ErrCanvasStorageFull
		}
		left -= size
	}
	if incoming > left {
		return 0, ErrCanvasStorageFull
	}
	return incoming, nil
}

// admitCanvasSource 在登记事务中串行化本人新增文件。同键重放沿用原登记，即使后来降档也不重复占用。
func admitCanvasSource(tx *gorm.DB, s *SourceAsset, o AssetOrigin) error {
	if !CanvasBillingEnabled() || !CanvasMembershipReady() || s.SourceURL == "" {
		return nil
	}
	if s.FileSize == 0 && !strings.HasPrefix(s.SourceURL, "/api/local-file/") {
		cfg, configured := common.GetTOSUploadConfig()
		if !configured || !strings.HasPrefix(s.SourceURL, "https://"+cfg.Bucket+".") {
			return nil
		}
	}
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		// 首句取得 SQLite 写事务，不更新用户内容。
		if err := tx.Model(&User{}).Where("1 = 0").UpdateColumn("id", gorm.Expr("id")).Error; err != nil {
			return err
		}
	}
	if err := lockForUpdate(tx).Select("id").Where("id = ?", s.UserID).Take(&User{}).Error; err != nil {
		return err
	}
	if o.Key != "" && !SharedCreativeDB() {
		var saved SourceAsset
		row := tx.Select("id").Where("registration_key = ? AND user_id = ?", o.RegistrationKey(s.UserID, s.Library), s.UserID).Limit(1).Find(&saved)
		if row.Error != nil || row.RowsAffected > 0 {
			return row.Error
		}
	}
	size, err := canvasStorageAdmission(tx, s.UserID, s.SourceURL, s.FileSize)
	if err != nil {
		return err
	}
	s.FileSize = size
	return nil
}
