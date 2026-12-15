package model

import (
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// SegmentRange 包含上下界；nil 代表不设限，0 可筛选从未创作、零余额等情况。
type SegmentRange struct {
	Min, Max *int64
}

// SegmentRule 固定类型条件全部取交集，不解析 SQL、表达式、安装声明或客户端标签。
type SegmentRule struct {
	Users                                                  []int
	RegisteredFrom, RegisteredUntil, LoginFrom, LoginUntil int64
	RegisteredDays, ActiveDays, SilentDays, ExpiresDays    int64
	Creations, Images, Videos, Balance, Invitations        SegmentRange
	Level, Model                                           string
	Member, Paid, Client, Participated                     *bool
	ActivityID                                             int64 `json:",string"`
	EligibleID                                             int64 `json:",string"`
}

// validate 过滤非法范围和不完整的活动条件，防止意外扩大人群。
func (r SegmentRule) validate(tx *gorm.DB) error {
	if len(r.Users) > 500 || len(r.Level) > 64 || strings.TrimSpace(r.Level) != r.Level || r.Model != "" && !modelPattern.MatchString(r.Model) {
		return ErrOperation
	}
	for _, uid := range r.Users {
		if uid <= 0 || !validLimits(int64(uid)) {
			return ErrOperation
		}
	}
	for _, pair := range []SegmentRange{r.Creations, r.Images, r.Videos, r.Balance, r.Invitations} {
		if pair.Min != nil && !validLimits(*pair.Min) || pair.Max != nil && !validLimits(*pair.Max) || pair.Min != nil && pair.Max != nil && *pair.Min > *pair.Max {
			return ErrOperation
		}
	}
	for _, d := range []int64{r.RegisteredDays, r.ActiveDays, r.SilentDays, r.ExpiresDays} {
		if d < 0 || d > 36500 {
			return ErrOperation
		}
	}
	for _, span := range [][2]int64{{r.RegisteredFrom, r.RegisteredUntil}, {r.LoginFrom, r.LoginUntil}} {
		if span[0] < 0 || span[0] > 253402300799 || span[1] > 253402300799 || span[1] != 0 && span[1] <= span[0] {
			return ErrOperation
		}
	}
	if r.Member != nil && !*r.Member && (r.Level != "" || r.ExpiresDays > 0) || r.ActiveDays > 0 && r.SilentDays >= r.ActiveDays || r.ActivityID != 0 && r.Participated == nil {
		return ErrOperation
	}
	for _, id := range []int64{r.ActivityID, r.EligibleID} {
		if id == 0 {
			continue
		}
		var count int64
		if err := tx.Model(&Activity{}).Where("id=? AND deleted=0", id).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return ErrOperation
		}
	}
	return nil
}

// restrict 将多个按用户关联的可信计数相加后应用整数范围，仅使用内置子查询。
func (r SegmentRange) restrict(q *gorm.DB, queries ...*gorm.DB) *gorm.DB {
	if r.Min == nil && r.Max == nil {
		return q
	}
	args := make([]any, 0, len(queries)+2)
	for _, query := range queries {
		args = append(args, query)
	}
	expr := "((?)" + strings.Repeat(" + (?)", len(queries)-1) + ")"
	if r.Min == nil {
		return q.Where(expr+" <= ?", append(args, *r.Max)...)
	}
	if r.Max == nil {
		return q.Where(expr+" >= ?", append(args, *r.Min)...)
	}
	return q.Where(expr+" BETWEEN ? AND ?", append(args, *r.Min, *r.Max)...)
}

// segmentPresence 对明确要求存在或不存在的条件生成关联子查询。
func segmentPresence(q, records *gorm.DB, present bool) *gorm.DB {
	if present {
		return q.Where("EXISTS (?)", records.Select("1"))
	}
	return q.Where("NOT EXISTS (?)", records.Select("1"))
}

// candidates 预览、初次冻结、动态触达共用同一套 SQL 条件，外层只选择可用账户。
func (r SegmentRule) candidates(tx, q *gorm.DB, now int64) *gorm.DB {
	if len(r.Users) > 0 {
		q = q.Where("users.id IN ?", r.Users)
	}
	if r.RegisteredDays > 0 || r.RegisteredFrom > 0 {
		from := r.RegisteredFrom
		if r.RegisteredDays > 0 {
			from = max(from, now-r.RegisteredDays*86400)
		}
		q = q.Where("users.created_at>0 AND users.created_at>=?", from)
	}
	if r.RegisteredUntil > 0 {
		q = q.Where("users.created_at>0 AND users.created_at<?", r.RegisteredUntil)
	}
	if r.ActiveDays > 0 || r.LoginFrom > 0 {
		from := r.LoginFrom
		if r.ActiveDays > 0 {
			from = max(from, now-r.ActiveDays*86400)
		}
		q = q.Where("users.last_login_at>0 AND users.last_login_at>=?", from)
	}
	if r.LoginUntil > 0 {
		q = q.Where("users.last_login_at>0 AND users.last_login_at<?", r.LoginUntil)
	}
	if r.SilentDays > 0 {
		q = q.Where("COALESCE(NULLIF(users.last_login_at,0),users.created_at) BETWEEN 1 AND ?", now-r.SilentDays*86400)
	}
	if r.Member != nil || r.Level != "" || r.ExpiresDays > 0 {
		member := tx.Model(&UserMembership{}).Where("user_id=users.id AND deleted=0 AND status='active' AND starts_at<=? AND ends_at>?", now, now)
		if r.Level != "" {
			member = member.Where("level=?", r.Level)
		}
		if r.ExpiresDays > 0 {
			// 排除已经续费，且续期后有效期超过提醒窗口的用户。
			end := now + r.ExpiresDays*86400
			member = member.Where("ends_at<=?", end)
			q = segmentPresence(q, tx.Model(&UserMembership{}).Where("user_id=users.id AND deleted=0 AND status='active' AND ends_at>?", end), false)
		}
		q = segmentPresence(q, member, r.Member == nil || *r.Member)
	}
	if r.Paid != nil {
		q = segmentPresence(q, tx.Model(&PaymentOrder{}).Where("user_id=users.id AND deleted=0 AND paid_at>0 AND status='done' AND amount>0 AND channel<>'' AND trade<>'' AND channel NOT IN ?", []string{"admin", "sandbox"}), *r.Paid)
	}
	if r.Client != nil {
		// 换码会同时写入两个时间；仅计后续有鉴权访问证据的授权，不视为客户端安装证明。
		used := tx.Model(&ClientGrant{}).Where("user_id=users.id AND deleted=0 AND client_id=? AND authorized_at>0 AND last_used_at>authorized_at", DesktopClientID)
		q = segmentPresence(q, used, *r.Client)
	}
	if r.Participated != nil {
		p := tx.Model(&Participation{}).Where("user_id=users.id AND deleted=0 AND status<>'limited'")
		if r.ActivityID > 0 {
			p = p.Where("activity_id=?", r.ActivityID)
		}
		q = segmentPresence(q, p, *r.Participated)
	}
	balance := tx.Model(&PointBatch{}).Select("COALESCE(SUM(remaining),0)").Where("user_id=users.id AND deleted=0 AND remaining>0 AND (expires_at=0 OR expires_at>?)", now)
	q = r.Balance.restrict(q, balance)
	q = r.Invitations.restrict(q, tx.Model(&Invitation{}).Select("COUNT(*)").Where("inviter_id=users.id AND deleted=0 AND status='valid'"))
	if r.Model == "" && r.Creations == (SegmentRange{}) && r.Images == (SegmentRange{}) && r.Videos == (SegmentRange{}) {
		return q
	}
	// 导演积分订单已写入导演结果，不能再计入订单。画布、工作台按结算成功且有实际产物的节点计数。
	image := tx.Model(&DirectorImageGeneration{}).Select("COUNT(*)").Where("user_id=users.id AND status=? AND completed_at>0 AND TRIM(image_url)<>''", DirectorGenStatusSuccess).Session(&gorm.Session{})
	video := tx.Model(&DirectorVideoGeneration{}).Select("COUNT(*)").Where("user_id=users.id AND status=? AND completed_at>0 AND TRIM(video_url)<>''", DirectorGenStatusSuccess).Session(&gorm.Session{})
	orders := tx.Model(&ConsumeOrder{}).Select("COUNT(*)").Where("user_id=users.id AND deleted=0 AND business IN ? AND status='settled' AND issue NOT LIKE ? AND results NOT IN ?", []string{"workbench", "canvas"}, "reconciled%", []string{"", "null", "[]"}).Session(&gorm.Session{})
	q = r.Images.restrict(q, image, orders.Where("capability=?", "image"))
	q = r.Videos.restrict(q, video, orders.Where("capability=?", "video"))
	q = r.Creations.restrict(q, image, video, orders)
	if r.Model != "" {
		one := int64(1)
		q = SegmentRange{Min: &one}.restrict(q, image.Where("model=?", r.Model), video.Where("model=?", r.Model), orders.Where("model=?", r.Model))
	}
	return q
}

// audience 单人触达必须显式指定用户；批量预览和固化不截断，超出同步上限需收窄筛选。
func (s UserSegment) audience(tx *gorm.DB, uid int, now int64, includeIDs bool) (SegmentAudience, error) {
	var out SegmentAudience
	q := tx.Model(&User{}).Where("users.status=?", common.UserStatusEnabled)
	if uid > 0 {
		q = q.Where("users.id=?", uid)
	}
	eligibleID := s.Rule.Data.EligibleID
	if s.Mode == "fixed" && s.FrozenAt > 0 {
		eligibleID = 0
		q = q.Where("users.id IN (?)", tx.Model(&SegmentMember{}).Select("user_id").Where("user_segment_id=? AND deleted=0", s.ID))
	} else {
		q = s.Rule.Data.candidates(tx, q, now)
	}
	if !includeIDs && eligibleID == 0 {
		err := q.Count(&out.Count).Error
		return out, err
	}
	limit := 2000
	if eligibleID > 0 {
		// 活动资格须逐人复核预算和个人上限，限制单次同步的引擎预检开销。
		limit = 200
	}
	var ids []int
	if err := q.Order("users.id").Limit(limit+1).Pluck("users.id", &ids).Error; err != nil {
		return out, err
	}
	if len(ids) > limit {
		return out, ErrOperation
	}
	for _, id := range ids {
		if eligibleID > 0 {
			rows, err := benefitsAt(tx, id, eligibleID, time.Unix(now, 0))
			if err != nil {
				return SegmentAudience{}, err
			}
			if len(rows) != 1 || rows[0].Runtime != "running" || rows[0].Reason != "" {
				continue
			}
		}
		out.Count++
		if includeIDs {
			out.Users = append(out.Users, id)
		}
	}
	return out, nil
}
