package model

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// PublicationSource 仅本人可查的媒体索引，永远不向客户端返回源路径或原始提示词。
type PublicationSource struct {
	SourceID                    int64 `json:",string"`
	Source, Origin, Model, Kind string
	Index                       int
	Created                     int64
	URL                         string `json:"-"`
}

// PublicationMedia 由服务端从本人成功结果读取后生成，禁止绑定外部 JSON。
type PublicationMedia struct {
	From        PublicationSource
	Data, Cover []byte
	Mime        string
}

// CommunitySources 按来源时间合并分页，同一订单的多张图片分别展示。
func CommunitySources(ctx context.Context, uid int, f CommunityQuery) (CommunityPage[PublicationSource], error) {
	db := DB.WithContext(ctx)
	var list CommunityPage[PublicationSource]
	p, err := communityPolicy(db)
	if err != nil || !p.Enabled || !p.Publishing || !communityAllowed(db, uid) || f.Page < 0 || f.Page > 999 {
		return list, ErrOperation
	}
	var media []PublicationSource
	for _, kind := range []string{"image", "video"} {
		var src any = &DirectorImageGeneration{}
		if kind == "video" {
			src = &DirectorVideoGeneration{}
		}
		var rows []PublicationSource
		q := db.Model(src).Where("user_id=? AND status=? AND completed_at>0 AND TRIM("+kind+"_url)<>''", uid, DirectorGenStatusSuccess)
		if err := q.Select("id AS source_id, model, completed_at AS created").Order("completed_at DESC,id DESC").Limit(2000).Scan(&rows).Error; err != nil {
			return list, err
		}
		for _, r := range rows {
			r.Kind = kind
			r.Source = kind
			r.Origin = "director"
			media = append(media, r)
		}
	}
	var orders []ConsumeOrder
	if err := sourceOrders(db, uid).Select("id,business,model,capability,results,create_time").Order("id DESC").Limit(2000).Find(&orders).Error; err != nil {
		return list, err
	}
	for _, order := range orders {
		for i, url := range order.Results.Data {
			if strings.TrimSpace(url) != "" {
				media = append(media, PublicationSource{SourceID: order.ID, Source: "order", Origin: order.Business, Model: order.Model, Kind: order.Capability, Index: i, Created: order.CreateTime.Unix()})
			}
		}
	}
	type publishedKey struct {
		Source      string
		SourceID    int64
		ResultIndex int
	}
	var keys []publishedKey
	if err := db.Model(&CommunityWork{}).Select("source,source_id,result_index").Where("user_id=?", uid).Scan(&keys).Error; err != nil {
		return list, err
	}
	seen := make(map[publishedKey]bool, len(keys))
	for _, key := range keys {
		seen[key] = true
	}
	media = slices.DeleteFunc(media, func(s PublicationSource) bool { return seen[publishedKey{s.Source, s.SourceID, s.Index}] })
	slices.SortStableFunc(media, func(a, b PublicationSource) int { return int(b.Created - a.Created) })
	list.Total = int64(min(len(media), 20000))
	list.Rows = append([]PublicationSource{}, media[min(len(media), 20*f.Page):min(len(media), 20*(f.Page+1))]...)
	return list, nil
}

func sourceOrders(db *gorm.DB, uid int) *gorm.DB {
	return db.Model(&ConsumeOrder{}).Where("user_id=? AND status='settled' AND business IN ? AND capability IN ? AND issue NOT LIKE ? AND deleted=0", uid, []string{"canvas", "workbench"}, []string{"image", "video"}, "reconciled%")
}

// ReadPublicationSource 禁止接受用户传入的 URL、路径、凭证或任意素材引用。
func ReadPublicationSource(ctx context.Context, uid int, f CommunityQuery) (PublicationSource, error) {
	db := DB.WithContext(ctx)
	p, err := communityPolicy(db)
	if err != nil || !p.Enabled || !p.Publishing || !communityAllowed(db, uid) {
		return PublicationSource{}, ErrOperation
	}
	return publicationSource(db, uid, f)
}

func publicationSource(db *gorm.DB, uid int, f CommunityQuery) (PublicationSource, error) {
	s := PublicationSource{SourceID: f.ID, Index: f.Index, Source: f.Source, Origin: "director", Kind: f.Source}
	if f.ID < 1 || f.Index < 0 || f.Source != "order" && f.Index != 0 {
		return s, ErrOperation
	}
	switch f.Source {
	case "image", "video":
		var table any = &DirectorImageGeneration{}
		if f.Source == "video" {
			table = &DirectorVideoGeneration{}
		}
		var r struct {
			Model, URL  string
			CompletedAt int64
		}
		if err := db.Model(table).Select("model,completed_at,"+f.Source+"_url AS url").Where("id=? AND user_id=? AND status=? AND completed_at>0", f.ID, uid, DirectorGenStatusSuccess).Take(&r).Error; err != nil {
			return s, ErrOperation
		}
		s.Model, s.URL, s.Created = r.Model, r.URL, r.CompletedAt
	case "order":
		var o ConsumeOrder
		if err := sourceOrders(db, uid).Select("id,business,model,results,capability,create_time").First(&o, f.ID).Error; err != nil || f.Index >= len(o.Results.Data) {
			return s, ErrOperation
		}
		s.Model, s.URL, s.Created, s.Origin, s.Kind = o.Model, o.Results.Data[f.Index], o.CreateTime.Unix(), o.Business, o.Capability
	default:
		return s, ErrOperation
	}
	if strings.TrimSpace(s.URL) == "" || !communityText(s.Model, 128) {
		return s, ErrOperation
	}
	return s, nil
}

// persistMedia 在事务内再次比对源记录，存储脱敏快照。封面独立为 -1，原媒体以 0 为起点。
func persistMedia(tx *gorm.DB, work *CommunityWork, media PublicationMedia, actor string) error {
	if len(media.Data) != 0 {
		s := media.From
		actual, err := publicationSource(tx, work.UserID, CommunityQuery{ID: s.SourceID, Source: s.Source, Index: s.Index})
		if err != nil || s != actual || len(media.Data) > 24<<20 {
			return ErrOperation
		}
		work.SourceID, work.Source, work.ResultIndex, work.Model, work.Kind, work.Origin = s.SourceID, s.Source, s.Index, s.Model, s.Kind, s.Origin
		work.Digest = fmt.Sprintf("%x", sha256.Sum256(media.Data))
		var n int64
		if tx.Model(&CommunityWork{}).Where("user_id=? AND source=? AND source_id=? AND result_index=?", work.UserID, s.Source, s.SourceID, s.Index).Count(&n).Error != nil || n > 0 {
			return ErrOperation
		}
		if s.Kind == "video" && len(media.Cover) == 0 {
			return ErrOperation
		}
		i := 0
		for part := range slices.Chunk(media.Data, 1<<20) {
			if err := tx.Create(&communityMedia{PointAudit: pointAudit(actor), CommunityWorkID: work.ID, Part: i, Mime: media.Mime, Data: part}).Error; err != nil {
				return err
			}
			i++
		}
	}
	if len(media.Cover) > 0 {
		if err := tx.Where("community_work_id=? AND part=-1", work.ID).Delete(&communityMedia{}).Error; err != nil {
			return err
		}
		return tx.Create(&communityMedia{PointAudit: pointAudit(actor), CommunityWorkID: work.ID, Part: -1, Mime: "image/png", Data: media.Cover}).Error
	}
	return nil
}

// CommunityBytes 所有媒体访问与详情共用可见性，不向浏览器重定向临时签名 URL。
func CommunityBytes(ctx context.Context, uid int, admin bool, resource, id string) ([]byte, string, error) {
	db := DB.WithContext(ctx)
	key, err := strconv.ParseInt(id, 10, 64)
	if err != nil || key < 1 {
		return nil, "", ErrOperation
	}
	p, err := communityPolicy(db)
	if err != nil || !admin && !p.Enabled {
		return nil, "", ErrOperation
	}
	if resource == "avatar" {
		if !admin && (!communityAllowed(db, uid) || !communityAllowed(db, int(key)) || communityBlocked(db, uid, int(key))) {
			return nil, "", ErrOperation
		}
		var creator creatorProfile
		if db.Select("avatar").Where("user_id=?", key).First(&creator).Error != nil || len(creator.Avatar) == 0 {
			return nil, "", ErrOperation
		}
		return creator.Avatar, "image/png", nil
	}
	var w CommunityWork
	if db.Select("user_id,status").First(&w, key).Error != nil || w.Status == "deleted" {
		return nil, "", ErrOperation
	}
	// 运营审核仅能预览已提交的内容。普通路径不因访问者的角色放宽权限。
	if admin && (w.Status == "draft" || w.Status == "withdrawn") {
		return nil, "", ErrOperation
	}
	if uid != w.UserID && !admin {
		if _, err := communityWork(db, uid, key); err != nil {
			return nil, "", err
		}
	}
	if resource == "cover" {
		var cover communityMedia
		if err := db.Where("community_work_id=? AND part=-1", key).Limit(1).Find(&cover).Error; err != nil {
			return nil, "", err
		}
		if cover.ID > 0 {
			return cover.Data, cover.Mime, nil
		}
	}
	var chunks []communityMedia
	if err := db.Where("community_work_id=? AND part>=0", key).Order("part").Find(&chunks).Error; err != nil || len(chunks) == 0 {
		return nil, "", ErrOperation
	}
	var out []byte
	for i, part := range chunks {
		if i != part.Part || len(out)+len(part.Data) > 24<<20 {
			return nil, "", ErrOperation
		}
		out = append(out, part.Data...)
	}
	return out, chunks[0].Mime, nil
}
