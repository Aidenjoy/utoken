package model

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ErrCanvasStorageFull 只拒绝新增原件。会员到期后仍允许查看、复用和移除已有素材。
var ErrCanvasStorageFull = errors.New("云端存储空间不足，请先释放空间或升级会员")

// CheckCanvasStorage 在文件写入前预检。登记时仍需在用户锁内按最新权益和已登记文件复核。
func CheckCanvasStorage(uid int, incoming int64) error {
	if !CanvasBillingEnabled() || incoming == 0 {
		return nil
	}
	if !CanvasMembershipReady() {
		return ErrDatabase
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
	query := tx.Model(&SourceAsset{}).Select("source_url AS url, file_size").Where("user_id = ?", uid)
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
		query = tx.Model(&DirectorAsset{}).Select("url", "file_size").Where("user_id = ?", uid)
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
			path, id, ok := common.LocalUploadPath(name)
			if !ok || id != uid {
				continue
			}
			if f.FileSize <= 0 {
				if info, e := os.Lstat(path); e == nil && info.Mode().IsRegular() {
					f.FileSize = info.Size()
				}
			}
		} else {
			path, inBucket := strings.CutPrefix(f.URL, tos)
			_, object, _ := strings.Cut(path, "/")
			if !configured || !inBucket || !strings.HasPrefix(object, owner) {
				continue
			}
		}
		key := canvasObjectDigest(f.URL)
		sizes[key] = max(sizes[key], f.FileSize)
	}
	// 并发上传、仅引用的封面等还未进入素材库。只保存路径摘要，避免记录带签名的地址。
	var held []canvasStorageRecord
	query = tx.Model(&canvasStorageRecord{}).Where("user_id=? AND deleted=0", uid)
	digest := canvasObjectDigest(raw)
	if incoming == 0 {
		query = query.Where("object_digest=?", digest)
	}
	if err := query.Find(&held).Error; err != nil {
		return 0, err
	}
	for _, h := range held {
		key := h.ObjectDigest
		if key == "" {
			key = strconv.FormatInt(h.ID, 10)
		}
		sizes[key] = max(sizes[key], h.ByteSize)
	}
	if inherited := sizes[digest]; inherited > 0 || incoming == 0 {
		if inherited > 0 && raw != "" {
			// 与原件登记同一事务移交字节，登记失败时原预留自动恢复。
			err := tx.Model(&canvasStorageRecord{}).Where("user_id=? AND deleted=0 AND object_digest=?", uid, digest).Updates(map[string]any{"deleted": 1, "update_by": "system"}).Error
			if err != nil {
				return 0, err
			}
		}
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
		if size <= 0 {
			return 0, ErrCanvasStorageUnknown
		}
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
	if !CanvasBillingEnabled() || s.SourceURL == "" {
		return nil
	}
	if !CanvasMembershipReady() {
		return ErrDatabase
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

// ErrCanvasStorageUnknown 已有托管原件没有可信大小时暂停扩容，不能把未知占用当作零。
var ErrCanvasStorageUnknown = errors.New("存在未核实大小的托管文件，请先核对存储用量")

// canvasStorageRecord 在写入对象存储前按用户预留实际字节。已登记素材仍沿用原素材库释放规则。
type canvasStorageRecord struct {
	PointAudit
	UserID       int    `gorm:"not null;index:idx_canvas_storage_record_user_id"`
	ByteSize     int64  `gorm:"not null"`
	ObjectDigest string `gorm:"size:64;not null"`
}

// TableName 返回托管上传和在途上传记录表。
func (canvasStorageRecord) TableName() string { return "canvas_storage_record" }

// canvasObjectDigest 对存储对象地址做稳定标识，不落原地址和凭据。
func canvasObjectDigest(raw string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
}

// StoreCanvasFile 先在数据库锁内为本次新文件预留空间，再执行回调。上传失败释放预留，中断时保守保留待核实的占用。
func StoreCanvasFile(uid int, size int64, upload func() (string, error)) (string, error) {
	if !CanvasBillingEnabled() {
		return upload()
	}
	if !CanvasMembershipReady() {
		return "", ErrDatabase
	}
	if uid <= 0 || size <= 0 {
		return "", ErrPointInput
	}
	record := canvasStorageRecord{PointAudit: pointAudit(strconv.Itoa(uid)), UserID: uid, ByteSize: size}
	// 步骤1：用户行锁与素材登记一致，SQLite 在读之前取得写锁，不跨文件 I/O 持锁。
	err := canvasOrderTx(DB, func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Select("id").First(&User{}, uid).Error; err != nil {
			return err
		}
		if _, err := canvasStorageAdmission(tx, uid, "", size); err != nil {
			return err
		}
		return tx.Create(&record).Error
	})
	if err != nil {
		return "", err
	}
	// 步骤2：只有经过服务端上传的地址才可移交预留，不采用外部 URL 的自报字节。
	link, err := upload()
	if err != nil || link == "" {
		if err == nil {
			err = ErrPointConflict
		}
		e := DB.Model(&record).Update("deleted", 1).Error
		return "", errors.Join(err, e)
	}
	if err := DB.Model(&record).Update("object_digest", canvasObjectDigest(link)).Error; err != nil {
		common.SysError(fmt.Sprintf("canvas storage pending uid=%d reservation=%d", uid, record.ID))
		return "", err
	}
	return link, nil
}
