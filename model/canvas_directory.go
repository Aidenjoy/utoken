package model

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

// CanvasDirectoryRow 后台身份投影不含口令、凭据或站点设置。
type CanvasDirectoryRow struct {
	ID              int      `json:"id"`
	Username        string   `json:"username"`
	Email           string   `json:"email"`
	Role            int      `json:"role"`
	Roles           []string `json:"roles" gorm:"-"`
	Status          int      `json:"status"`
	Deleted         bool     `json:"deleted"`
	CreatedAt       int64    `json:"created_at"`
	LastLoginAt     int64    `json:"last_login_at"`
	Requests        int64    `json:"requests"`
	PasswordChanged bool     `json:"password_changed,omitempty"`
}

// CanvasUserAction 仅接受选定用户和操作字段，不能修改任何资产。
type CanvasUserAction struct {
	Action   string   `json:"action"`
	IDs      []int    `json:"ids"`
	Username string   `json:"username"`
	Email    string   `json:"email"`
	Password string   `json:"password"`
	Role     int      `json:"role"`
	Roles    []string `json:"roles"`
	Status   int      `json:"status"`
}

// CanvasDirectory 用户名模糊匹配，邮箱及状态精确匹配，在分页后批量加载角色。
func CanvasDirectory(ctx context.Context, q CanvasAdminFilter) (CanvasAdminPage[CanvasDirectoryRow], error) {
	out := CanvasAdminPage[CanvasDirectoryRow]{Items: []CanvasDirectoryRow{}}
	db := DB.WithContext(ctx).Table("users AS u")
	if q.Username != "" {
		db = db.Where("u.username LIKE ?", "%"+q.Username+"%")
	}
	if q.Email != "" {
		db = db.Where("LOWER(u.email)=?", NormalizeEmail(q.Email))
	}
	if q.Status == "4" {
		db = db.Where("u.deleted_at IS NOT NULL")
	} else if q.Status != "" {
		n, e := strconv.Atoi(q.Status)
		if e != nil || n < 1 || n > 3 {
			return out, ErrPointInput
		}
		db = db.Where("u.status=? AND u.deleted_at IS NULL", n)
	}
	if err := db.Count(&out.Total).Error; err != nil {
		return out, err
	}
	cols := "u.id,u.username,u.email,u.role,u.status,u.created_at,u.last_login_at,CASE WHEN u.deleted_at IS NULL THEN 0 ELSE 1 END AS deleted,(SELECT COUNT(*) FROM compat_request_record AS c WHERE c.user_id=u.id AND c.deleted=0) AS requests"
	if err := db.Select(cols).Order("u.id DESC").Offset((q.Page - 1) * q.PageSize).Limit(q.PageSize).Scan(&out.Items).Error; err != nil {
		return out, err
	}
	var ids []int
	for _, r := range out.Items {
		ids = append(ids, r.ID)
	}
	var rels []canvasRoleRel
	if err := DB.WithContext(ctx).Where("user_id IN ? AND deleted=0", ids).Find(&rels).Error; err != nil {
		return out, err
	}
	roles := map[int][]string{}
	for _, r := range rels {
		roles[r.UserID] = r.Roles.Data
	}
	for i, row := range out.Items {
		if ids, ok := roles[row.ID]; ok {
			out.Items[i].Roles = append([]string{}, ids...)
		} else {
			out.Items[i].Roles = defaultCanvasRoles(row.Role)
		}
		if row.Deleted {
			out.Items[i].Status = 4
		}
	}
	return out, nil
}

// checkCanvasDeletion 锁定账户后检查余额和历史会员。未完成的订单及在途任务也不能丢失归属。
func checkCanvasDeletion(tx *gorm.DB, uid int) error {
	if _, err := ledgerOn(tx).Apply(uid, uid, PointCommand{Action: "balance"}); err != nil {
		return err
	}
	var account PointAccount
	if err := lockForUpdate(tx).Where("user_id=?", uid).First(&account).Error; err != nil {
		return err
	}
	if account.Balance > 0 || account.Frozen > 0 {
		return ErrPointConflict
	}
	var orders []canvasOrder
	if err := lockForUpdate(tx).Select("id").Where("user_id=? AND deleted=0 AND ((kind=? AND status=?) OR status IN ?)", uid, "plan", "fulfilled", []string{"pending", "paid", "review"}).Limit(1).Find(&orders).Error; err != nil {
		return err
	}
	if len(orders) != 0 {
		return ErrPointConflict
	}
	var requests []CompatRequest
	if err := tx.Select("id").Where("user_id=? AND canvas_terms IS NOT NULL AND state IN ?", uid, []string{"running", "accepted", "review", "unknown"}).Limit(1).Find(&requests).Error; err != nil {
		return err
	}
	if len(requests) > 0 {
		return ErrPointConflict
	}
	return nil
}

// ManageCanvasUsers 批量操作全成全败，按账号顺序锁定，禁止越级和修改自己。
func ManageCanvasUsers(ctx context.Context, uid int, in CanvasUserAction) error {
	if !slices.Contains([]string{"create", "edit", "roles", "status", "bind", "delete"}, in.Action) {
		return ErrPointInput
	}
	create := in.Action == "create"
	if create && len(in.IDs) != 0 || !create && (len(in.IDs) == 0 || len(in.IDs) > 100) || len(in.IDs) > 1 && in.Action != "roles" && in.Action != "status" {
		return ErrPointInput
	}
	var hash string
	if create || in.Action == "edit" {
		in.Username = strings.ToLower(strings.TrimSpace(in.Username))
		if in.Username == "root" || in.Username == "admin" || in.Username == "system" || strings.HasPrefix(in.Username, "utoken_") {
			return ErrPointInput
		}
		if create || in.Password != "" {
			if n := utf8.RuneCountInString(in.Password); n < 8 || n > 20 || len(in.Password) > 72 {
				return ErrPointInput
			}
			var err error
			hash, err = localPasswordHash(in.Password)
			if err != nil {
				return err
			}
		}
	}
	if create {
		in.IDs = []int{0}
	}
	slices.Sort(in.IDs)
	return DB.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		// 步骤1：实时复核操作者。运营只能管理低级账号，创建时固定普通身份。
		actor := User{Id: uid}
		if err := operationActor(tx, &actor, common.RoleOperator); err != nil {
			return ErrCanvasForbidden
		}
		perms, err := EffectiveCanvasPermissions(tx, uid, actor.Role)
		if err != nil {
			return err
		}
		if !slices.Contains(perms.Permissions, "users.write") {
			return ErrCanvasForbidden
		}
		if actor.Role == common.RoleOperator {
			if !slices.Contains([]string{"create", "status", "delete"}, in.Action) {
				return ErrCanvasForbidden
			}
			if create && (in.Role != 1 || len(in.Roles) != 0) {
				return ErrCanvasForbidden
			}
		}
		if create || in.Action == "roles" || in.Action == "edit" {
			if in.Role >= actor.Role || in.Role != 1 && in.Role != 5 && !(actor.Role == common.RoleRootUser && in.Role == 10) {
				return ErrCanvasForbidden
			}
			cfg, e := ReadCanvasAccess(tx)
			if e != nil {
				return e
			}
			if create && len(in.Roles) == 0 {
				in.Roles = defaultCanvasRoles(in.Role)
			}
			slices.Sort(in.Roles)
			in.Roles = slices.Compact(in.Roles)
			for _, id := range in.Roles {
				if !slices.ContainsFunc(cfg.Roles, func(r CanvasRole) bool { return r.ID == id }) {
					return ErrPointInput
				}
			}
		}
		// 步骤2：目标必须是本站有效身份，软删除记录不能再操作。
		for i, id := range in.IDs {
			if !create && (id <= 0 || id == uid || i > 0 && in.IDs[i-1] == id) {
				return ErrPointInput
			}
			var u User
			var rel canvasRoleRel
			if !create {
				if err := lockForUpdate(tx).First(&u, id).Error; err != nil || u.Role >= actor.Role || !u.IsLocalAccount() {
					return ErrCanvasForbidden
				}
				if in.Role == common.RoleAdminUser && u.Role != common.RoleAdminUser {
					return ErrCanvasForbidden
				}
				if err := lockForUpdate(tx).Where("user_id=?", id).Limit(1).Find(&rel).Error; err != nil {
					return err
				}
			}
			before := CanvasDirectoryRow{ID: u.Id, Username: u.Username, Email: u.Email, Role: u.Role, Status: u.Status, Roles: rel.Roles.Data}
			if !create && rel.ID == 0 {
				before.Roles = defaultCanvasRoles(u.Role)
			}
			after := before
			switch in.Action {
			case "create":
				u = User{Username: in.Username, DisplayName: in.Username, Password: hash, Role: in.Role, Status: common.UserStatusEnabled}
				if err := tx.Create(&u).Error; err != nil {
					if isUniqueViolation(err) {
						return ErrPointConflict
					}
					return err
				}
				after.ID, after.Username, after.Status = u.Id, u.Username, u.Status
				if err := grantCanvasGift(tx, u.Id, true, tx.NowFunc()); err != nil {
					return err
				}
			case "edit", "roles":
				u.Role = in.Role
				if in.Action == "edit" {
					u.Username = in.Username
					after.Username = u.Username
					if hash != "" {
						u.Password = hash
						after.PasswordChanged = true
					}
				}
				if err := tx.Model(&u).Select("role", "username", "password").Updates(u).Error; err != nil {
					if isUniqueViolation(err) {
						return ErrPointConflict
					}
					return err
				}
			case "status":
				if in.Status != 1 && in.Status != 2 {
					return ErrPointInput
				}
				if err := tx.Model(&u).Update("status", in.Status).Error; err != nil {
					return err
				}
				after.Status = in.Status
			case "bind":
				if u.Email != "" {
					return ErrPointConflict
				}
				email := NormalizeEmail(in.Email)
				lock, e := lockCanvasEmail(tx, email)
				if e != nil {
					return e
				}
				var count int64
				if err := tx.Model(&User{}).Where("LOWER(email)=?", email).Count(&count).Error; err != nil {
					return err
				}
				if count != 0 || lock.UserID != 0 {
					return ErrPointConflict
				}
				lock.UserID, lock.Digest = u.Id, ""
				if err := tx.Save(&lock).Error; err != nil {
					return err
				}
				if err := tx.Model(&u).Update("email", email).Error; err != nil {
					return err
				}
				after.Email = email
			case "delete":
				if err := checkCanvasDeletion(tx, id); err != nil {
					return err
				}
				// 仅此处允许通过资产校验后停用并标记删除，通用删除钩子仍拒绝直接删除账户。
				if err := tx.Model(&u).Updates(map[string]any{"deleted_at": tx.NowFunc(), "status": 2}).Error; err != nil {
					return err
				}
				after.Deleted, after.Status = true, 2
			}
			if create || in.Action == "roles" || in.Action == "edit" {
				after.Role, after.Roles = in.Role, in.Roles
				row := canvasRoleRel{PointAudit: pointAudit(strconv.Itoa(uid)), UserID: u.Id, Roles: ConfigJSON[[]string]{Data: in.Roles}}
				if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "user_id"}}, DoUpdates: clause.AssignmentColumns([]string{"roles", "update_time", "update_by"})}).Create(&row).Error; err != nil {
					return err
				}
			}
			// 步骤3：仅记录业务字段和密码是否改变，避免泄露口令和完整邮箱。
			if before.Email != "" {
				before.Email = "***" + before.Email[strings.LastIndex(before.Email, "@")+1:]
			}
			if after.Email != "" {
				after.Email = "***" + after.Email[strings.LastIndex(after.Email, "@")+1:]
			}
			if err := auditOperation(tx, &actor, "user."+in.Action, fmt.Sprintf("user/%d", u.Id), "", fmt.Sprintf("user:%d", pointAudit("system").ID), before, after); err != nil {
				return err
			}
		}
		return nil
	})
}
