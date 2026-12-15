package model

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const reachImagePrefix = "/api/reach/image/"

var reachHash = regexp.MustCompile("^[a-f0-9]{64}$")

type reachImage struct {
	PointAudit
	Digest  string `gorm:"size:64;uniqueIndex:uk_reach_image_info_digest"`
	Mime    string `gorm:"size:16"`
	Content []byte
}

func (reachImage) TableName() string { return "reach_image_info" }

// UploadReachImage 先限制压缩前后大小和尺寸，再重新编码像素，舍弃附带脚本、元数据和尾随内容。
func UploadReachImage(ctx context.Context, actor *User, in ReachChange) (string, error) {
	prefix, data, ok := strings.Cut(in.Image, ",")
	if !ok || !codePattern.MatchString(in.RequestID) || !slices.Contains([]string{"data:image/jpeg;base64", "data:image/png;base64"}, prefix) {
		return "", ErrOperation
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil || len(raw) > 2<<20 {
		return "", ErrOperation
	}
	conf, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || conf.Width <= 0 || conf.Height <= 0 || conf.Width > 4096 || conf.Height > 4096 || conf.Width*conf.Height > 8<<20 || prefix != "data:image/"+format+";base64" {
		return "", ErrOperation
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", ErrOperation
	}
	var out bytes.Buffer
	if format == "jpeg" {
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 90})
	} else {
		err = png.Encode(&out, img)
	}
	if err != nil || out.Len() > 2<<20 {
		return "", ErrOperation
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(out.Bytes()))
	err = operationTx(ctx, func(tx *gorm.DB, _ *OperationConfig) error {
		if err := operationActor(tx, actor, 5); err != nil {
			return err
		}
		row := reachImage{PointAudit: pointAudit(strconv.Itoa(actor.Id)), Digest: digest, Mime: "image/" + format, Content: out.Bytes()}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
		return auditOperation(tx, actor, "content_image", "image/"+digest, "上传运营图片", in.RequestID, nil, digest)
	})
	return reachImagePrefix + digest, err
}

// ReachImage 预览使用实时运营角色。普通用户必须命中至少一项引用该图片的有效投放。
func ReachImage(ctx context.Context, uid, role int, digest string) ([]byte, string, error) {
	if !reachHash.MatchString(digest) {
		return nil, "", ErrOperation
	}
	db := DB.WithContext(ctx)
	if !slices.Contains([]int{5, 10, 100}, role) {
		var cfg reachConfig
		if db.First(&cfg).Error != nil || !cfg.Policy.Data.Enabled {
			return nil, "", ErrOperation
		}
		var rows []reachContent
		if err := db.Where("status=? AND spec LIKE ?", "published", "%"+digest+"%").Find(&rows).Error; err != nil {
			return nil, "", err
		}
		allowed := false
		for _, row := range rows {
			if slices.Contains(row.Spec.Data.images(), reachImagePrefix+digest) && row.eligible(db, cfg.Policy.Data, uid, time.Now().Unix()) {
				allowed = true
				break
			}
		}
		if !allowed {
			return nil, "", ErrOperation
		}
	}
	var r reachImage
	err := db.Where("digest=?", digest).First(&r).Error
	return r.Content, r.Mime, err
}
