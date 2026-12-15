package model

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ChangeCommunity 使用运营事务串行化权限、审核、幂等和活动事件；媒体下载在锁外完成。
func ChangeCommunity(ctx context.Context, actor *User, action string, in CommunityChange, admin bool, media PublicationMedia) (any, error) {
	if actor == nil || actor.Id <= 0 || !codePattern.MatchString(in.RequestID) {
		return nil, ErrOperation
	}
	uid := actor.Id
	name := strconv.Itoa(uid)
	data, err := common.Marshal(in)
	if err != nil {
		return nil, err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	var out any = true
	err = operationTx(ctx, func(tx *gorm.DB, c *OperationConfig) error {
		// 步骤1：在运营事务锁内重新核准操作人和当前策略，用户接口不得继承审核权限。
		var settings communitySettings
		if err := tx.First(&settings).Error; err != nil {
			return err
		}
		p := settings.Policy.Data
		if admin {
			min := 10
			if action == "policy" {
				min = 100
			}
			if err := operationActor(tx, actor, min); err != nil {
				return err
			}
			if !in.Confirm || !communityText(in.Reason, 500) || strings.TrimSpace(in.Reason) == "" {
				return ErrOperation
			}
		} else {
			protective := slices.Contains([]string{"appeal", "withdraw", "delete", "remove"}, action) || action == "block" && !in.Active
			if !p.Enabled || !protective && !communityAllowed(tx, uid) {
				return ErrOperation
			}
		}
		key := action
		if admin && (action == "work" || action == "comment") {
			key += "_" + in.Action
		}
		// 步骤2：先查已提交的请求和指纹，防止重复动作或复用请求号修改意图。
		var log communityLog
		if err := tx.Where("user_id=? AND request_id=?", uid, in.RequestID).Limit(1).Find(&log).Error; err != nil {
			return err
		}
		if log.ID != 0 {
			if log.Fingerprint != digest || log.Action != key {
				return ErrOperation
			}
			if !admin && slices.Contains([]string{"save", "submit", "withdraw", "delete"}, action) {
				var w CommunityWork
				if tx.Where("user_id=?", uid).First(&w, log.ObjectID).Error != nil {
					return ErrOperation
				}
				var err error
				out, err = workView(tx, w, uid, false, p)
				return err
			}
			return nil
		}
		log = communityLog{PointAudit: pointAudit(name), UserID: uid, RequestID: in.RequestID, Fingerprint: digest, Action: key, ObjectID: in.ID}
		// 步骤3：按动作核验目标归属、可操作状态和用户确认。
		var before, after any
		switch {
		case action == "policy" && admin:
			if settings.Revision != in.Revision || !in.Policy.valid() {
				return ErrOperation
			}
			before = p
			settings.Revision++
			settings.Policy.Data = in.Policy
			settings.UpdateBy = name
			if err := tx.Save(&settings).Error; err != nil {
				return err
			}
			log.ObjectID = settings.ID
			after = in.Policy
		case action == "creator" && admin || action == "profile" && !admin:
			target := uid
			if admin {
				target = in.UserID
			}
			row, err := creatorRecord(tx, target)
			if err != nil {
				return err
			}
			before = row
			log.ObjectID = int64(target)
			if admin {
				if target == uid || !communityText(in.Honor, 60) {
					return ErrOperation
				}
				// 防止旧荣誉表单覆盖另一管理员刚设置的限制。
				if in.PreviousRestricted == nil || in.PreviousHonor == nil || *in.PreviousRestricted != row.Restricted || *in.PreviousHonor != row.Honor {
					return ErrRevision
				}
				row.Restricted, row.Honor = in.Restricted, strings.TrimSpace(in.Honor)
				log.RecipientID = target
			} else {
				if strings.TrimSpace(in.Nickname) == "" || !communityText(in.Nickname, 40) || !communityText(in.Bio, 300) {
					return ErrOperation
				}
				row.Nickname, row.Bio = strings.TrimSpace(in.Nickname), in.Bio
				if in.RemoveAvatar {
					row.Avatar = nil
				} else if len(media.Cover) > 0 {
					row.Avatar = media.Cover
				}
			}
			row.UpdateBy = name
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
			after = row
			if admin && row.Honor != "" && row.Honor != before.(creatorProfile).Honor {
				// 同一用户同一荣誉只计一次，不允许反复撤销再授予刷奖。
				hash := sha256.Sum256([]byte(row.Honor))
				id := int64(0)
				for _, b := range hash[:7] {
					id = id<<8 | int64(b)
				}
				if err := creatorFact(tx, c, target, "creator_growth", id, row.Honor, id); err != nil {
					return err
				}
			}
		case action == "work" && admin || !admin && slices.Contains([]string{"save", "submit", "withdraw", "delete"}, action):
			var w CommunityWork
			if in.ID != 0 {
				if in.ID < 1 || tx.First(&w, in.ID).Error != nil || w.Revision != in.Revision || w.Status == "deleted" || admin && w.UserID == uid || !admin && w.UserID != uid {
					return ErrOperation
				}
			} else if action != "save" || len(media.Data) == 0 {
				return ErrOperation
			} else {
				w = CommunityWork{PointAudit: pointAudit(name), UserID: uid, Status: "draft"}
			}
			before = w
			if err := changeWork(tx, c, &w, p, action, in, media, name); err != nil {
				return err
			}
			log.ObjectID, log.Status = w.ID, w.Status
			after = w
			if admin {
				log.RecipientID = w.UserID
			} else {
				var err error
				out, err = workView(tx, w, uid, false, p)
				if err != nil {
					return err
				}
			}
		case action == "comment" || action == "remove" && !admin:
			var row communityComment
			if admin || action == "remove" {
				if in.ID <= 0 || tx.First(&row, in.ID).Error != nil || row.Status == "deleted" {
					return ErrOperation
				}
				before = row
				if admin {
					if row.UserID == uid || row.Revision != in.Revision {
						return ErrOperation
					}
					status, err := reviewStatus(row.Status, row.Reviewed, in.Action)
					if err != nil {
						return err
					}
					row.Status, row.Reviewed, row.Reason = status, true, in.Reason
					log.RecipientID = row.UserID
				} else {
					if row.UserID != uid {
						return ErrOperation
					}
					row.Status, row.Body = "deleted", ""
				}
			} else {
				if !p.Comments || strings.TrimSpace(in.Body) == "" || !communityText(in.Body, 1000) || in.ParentID < 0 {
					return ErrOperation
				}
				w, err := communityWork(tx, uid, in.WorkID)
				if err != nil {
					return err
				}
				if err := communityRate(tx, uid, "comment", p.CommentLimit); err != nil {
					return err
				}
				log.RecipientID = w.UserID
				if in.ParentID > 0 {
					var parent communityComment
					if visibleComments(tx, uid).Where("community_work_id=? AND parent_id=0", w.ID).First(&parent, in.ParentID).Error != nil {
						return ErrOperation
					}
					log.RecipientID = parent.UserID
				}
				row = communityComment{PointAudit: pointAudit(name), UserID: uid, Body: strings.TrimSpace(in.Body), ParentID: in.ParentID, CommunityWorkID: w.ID, Status: "pending", Reviewed: slices.Contains(p.Exempt, uid)}
				if row.Reviewed || p.Review == "post" {
					row.Status = "published"
				} else {
					log.RecipientID = 0
				}
			}
			row.UpdateBy = name
			row.Revision++
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
			log.ObjectID, log.Status = row.ID, row.Status
			after = row
		case !admin && slices.Contains([]string{"like", "block", "follow", "savepoint"}, action):
			if err := communityEdge(tx, p, in, &log); err != nil {
				return err
			}
		case !admin && (action == "report" || action == "appeal"):
			if err := openCase(tx, in, &log); err != nil {
				return err
			}
		case admin && action == "resolve":
			var row communityCase
			if in.ID <= 0 || tx.Where("status='pending'").First(&row, in.ID).Error != nil || row.UserID == uid || !slices.Contains([]string{"resolved", "dismissed"}, in.Action) {
				return ErrOperation
			}
			before = row
			row.Status, row.Reason, row.UpdateBy = in.Action, in.Reason, name
			if err := tx.Save(&row).Error; err != nil {
				return err
			}
			log.Status, log.RecipientID = row.Status, row.UserID
			after = row
		default:
			return ErrOperation
		}
		if admin {
			// 步骤4：审计与状态在同一事务写入，消息工作线程仅消费已提交日志。
			if err := auditOperation(tx, actor, "community_"+key, fmt.Sprintf("%s/%d", action, log.ObjectID), in.Reason, in.RequestID, before, after); err != nil {
				return err
			}
		}
		if !p.Enabled || !p.Notifications || log.RecipientID == uid {
			log.RecipientID = 0
		}
		return tx.Create(&log).Error
	})
	return out, err
}

// reviewStatus 已审记录不可二次批准，只有被运营下架的内容允许恢复。
func reviewStatus(status string, reviewed bool, action string) (string, error) {
	switch action {
	case "approve", "reject":
		if status == "pending" || status == "published" && !reviewed {
			if action == "reject" {
				return "rejected", nil
			}
			return "published", nil
		}
	case "remove":
		if status == "published" {
			return "removed", nil
		}
	case "restore":
		if status == "removed" {
			return "published", nil
		}
	}
	return "", ErrOperation
}

// changeWork 只有私有草稿可编辑，重新提交会更换发布批次，历史参赛记录不跟随新版本。
func changeWork(tx *gorm.DB, c *OperationConfig, w *CommunityWork, p CommunityPolicy, action string, in CommunityChange, m PublicationMedia, name string) error {
	var fact string
	switch action {
	case "save":
		if !p.Publishing || !slices.Contains([]string{"draft", "rejected", "withdrawn"}, w.Status) || strings.TrimSpace(in.Title) == "" || !communityText(in.Title, 120) || !communityText(in.Description, 2000) || !communityText(in.Prompt, 2000) || !communityText(in.Category, 32) || len(in.Tags) > 8 || in.TemplateID < 0 || in.TemplateID > 0 && (!p.Templates || !marketOwned(tx, w.UserID, in.TemplateID)) {
			return ErrOperation
		}
		if w.TemplateID != 0 && in.TemplateID == 0 && !in.RemoveTemplate {
			return ErrOperation
		}
		if in.ID != 0 && len(m.Data) != 0 {
			return ErrOperation
		}
		if err := persistMedia(tx, w, m, name); err != nil {
			return err
		}
		w.Title, w.Description, w.Prompt, w.Category, w.Tags.Data, w.TemplateID = strings.TrimSpace(in.Title), in.Description, in.Prompt, in.Category, in.Tags, in.TemplateID
		w.Status, w.Reason, w.Reviewed = "draft", "", false
	case "submit":
		if !p.Publishing || !in.Confirm || w.Status != "draft" || w.TemplateID > 0 && (!p.Templates || !marketOwned(tx, w.UserID, w.TemplateID)) {
			return ErrOperation
		}
		if err := communityRate(tx, w.UserID, "submit", p.PublishLimit); err != nil {
			return err
		}
		w.PublicationID = pointAudit(name).ID
		w.Reviewed = slices.Contains(p.Exempt, w.UserID)
		w.Status = "pending"
		if w.Reviewed || p.Review == "post" {
			w.Status = "published"
		}
		if w.Reviewed {
			fact = "work_publish"
		}
	case "withdraw":
		if !in.Confirm || w.Status != "pending" && w.Status != "published" {
			return ErrOperation
		}
		w.Status = "withdrawn"
	case "delete":
		if !in.Confirm {
			return ErrOperation
		}
		w.Status = "deleted"
		w.Title, w.Prompt, w.Description = "", "", ""
		w.Tags.Data = nil
		if err := tx.Where("community_work_id=?", w.ID).Delete(&communityMedia{}).Error; err != nil {
			return err
		}
	case "work":
		switch in.Action {
		case "feature", "recommend", "quality":
			if !p.Recommendations && in.Action != "quality" && in.Active {
				return ErrOperation
			}
			if w.Status != "published" || !w.Reviewed || !communityAllowed(tx, w.UserID) {
				return ErrOperation
			}
			if in.Action == "feature" {
				w.Featured = in.Active
				if in.Active {
					fact = "work_feature"
				}
			} else if in.Action == "recommend" {
				w.Recommended = in.Active
			} else {
				w.Quality = true
				fact = "work_quality"
			}
		default:
			status, err := reviewStatus(w.Status, w.Reviewed, in.Action)
			if err != nil {
				return err
			}
			w.Status, w.Reviewed = status, true
			if status == "published" {
				if !communityAllowed(tx, w.UserID) {
					return ErrOperation
				}
				fact = "work_publish"
			}
		}
		w.Reason = in.Reason
	default:
		return ErrOperation
	}
	if action == "save" || action == "submit" {
		if len(p.Categories) > 0 && !slices.Contains(p.Categories, w.Category) {
			return ErrOperation
		}
		for i, tag := range w.Tags.Data {
			if strings.TrimSpace(tag) == "" || !communityText(tag, 32) || strings.ContainsAny(tag, `%_\"`) || slices.Contains(w.Tags.Data[:i], tag) || len(p.Tags) > 0 && !slices.Contains(p.Tags, tag) {
				return ErrOperation
			}
		}
	}
	if w.Status != "published" {
		w.Featured, w.Recommended, w.Quality = false, false, false
		w.PublishedAt = 0
	} else if w.PublishedAt == 0 {
		w.PublishedAt = time.Now().Unix()
	}
	w.UpdateBy = name
	w.Revision++
	if err := tx.Save(w).Error; err != nil {
		return err
	}
	if fact != "" {
		return creatorFact(tx, c, w.UserID, fact, w.ID, w.Model, w.PublicationID)
	}
	return nil
}

// communityEdge 按关系自然键去重；首次生效才通知，反复切换不会重置热度时间。
func communityEdge(tx *gorm.DB, p CommunityPolicy, in CommunityChange, log *communityLog) error {
	uid, kind := log.UserID, log.Action
	if kind != "block" && !p.Interactions {
		return ErrOperation
	}
	target, owner := in.ID, in.UserID
	if kind == "follow" || kind == "block" {
		target = int64(owner)
		if uid == owner || owner <= 0 || kind == "follow" && (!communityAllowed(tx, owner) || communityBlocked(tx, uid, owner)) {
			return ErrOperation
		}
		if kind == "block" && in.Active {
			var n int64
			if tx.Model(&User{}).Where("id=?", owner).Count(&n).Error != nil || n != 1 {
				return ErrOperation
			}
			if err := tx.Model(&communityRelation{}).Where("kind<>'block' AND ((user_id=? AND owner_id=?) OR (user_id=? AND owner_id=?))", uid, owner, owner, uid).Update("is_active", false).Error; err != nil {
				return err
			}
		}
	} else {
		w, err := communityWork(tx, uid, target)
		if err != nil || kind == "like" && uid == w.UserID {
			return ErrOperation
		}
		owner = w.UserID
	}
	log.ObjectID = target
	var edge communityRelation
	if err := tx.Where("user_id=? AND kind=? AND target_id=?", uid, kind, target).Limit(1).Find(&edge).Error; err != nil {
		return err
	}
	if in.Active == edge.Active {
		return nil
	}
	if edge.ID == 0 {
		edge = communityRelation{PointAudit: pointAudit(strconv.Itoa(uid)), Kind: kind, UserID: uid, OwnerID: owner, TargetID: target}
		if kind == "like" || kind == "follow" {
			log.RecipientID = owner
		}
	}
	if kind == "block" && in.Active {
		if err := withdrawUnscoredEntries(tx, uid, owner, log.ID, time.Now().Unix()); err != nil {
			return err
		}
	}
	edge.Active = in.Active
	return tx.Save(&edge).Error
}

// openCase 举报只能针对自己可见的对象，申诉只能针对本人被限制的对象。
func openCase(tx *gorm.DB, in CommunityChange, log *communityLog) error {
	uid, id := log.UserID, in.ID
	appeal := log.Action == "appeal"
	if strings.TrimSpace(in.Body) == "" || !communityText(in.Body, 1000) {
		return ErrOperation
	}
	switch in.Target {
	case "user":
		id = int64(in.UserID)
		if appeal {
			row, err := creatorRecord(tx, uid)
			if err != nil || !row.Restricted || in.UserID != uid {
				return ErrOperation
			}
		} else if uid == in.UserID || !communityAllowed(tx, in.UserID) || communityBlocked(tx, uid, in.UserID) {
			return ErrOperation
		}
	case "work":
		if id <= 0 {
			return ErrOperation
		}
		if appeal {
			var w CommunityWork
			if tx.Where("user_id=? AND status IN ?", uid, []string{"removed", "rejected"}).First(&w, id).Error != nil {
				return ErrOperation
			}
		} else if w, err := communityWork(tx, uid, id); err != nil || w.UserID == uid {
			return ErrOperation
		}
	case "comment":
		if id <= 0 {
			return ErrOperation
		}
		var row communityComment
		if appeal {
			if tx.Where("user_id=? AND status IN ?", uid, []string{"removed", "rejected"}).First(&row, id).Error != nil {
				return ErrOperation
			}
		} else {
			if visibleComments(tx, uid).First(&row, id).Error != nil || row.UserID == uid {
				return ErrOperation
			}
			if _, err := communityWork(tx, uid, row.CommunityWorkID); err != nil {
				return ErrOperation
			}
		}
	default:
		return ErrOperation
	}
	var count int64
	if tx.Model(&communityCase{}).Where("user_id=? AND kind=? AND target=? AND target_id=? AND status='pending'", uid, log.Action, in.Target, id).Count(&count).Error != nil || count != 0 {
		return ErrOperation
	}
	row := communityCase{PointAudit: pointAudit(strconv.Itoa(uid)), UserID: uid, Kind: log.Action, Target: in.Target, TargetID: id, Body: in.Body, Status: "pending"}
	log.ObjectID = row.ID
	return tx.Create(&row).Error
}
