package model

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// canvasRoleRel 只保存本站用户被明确分配的角色；基础角色仍由原有账户字段约束。
type canvasRoleRel struct {
	PointAudit
	UserID int                  `gorm:"uniqueIndex:uk_canvas_role_rel_user_id"`
	Roles  ConfigJSON[[]string] `gorm:"type:text"`
}

// TableName 使用稳定的角色关系表名。
func (canvasRoleRel) TableName() string { return "canvas_role_rel" }

// CanvasRole 保存后台权限集合。
type CanvasRole struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
	CreatedAt   int64    `json:"created_at"`
}

// CanvasMenu 绑定固定功能权限和前端路由，不能注册任意后端处理器。
type CanvasMenu struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Permission string `json:"permission"`
	Route      string `json:"route"`
	Type       string `json:"type"`
	Sort       int    `json:"sort"`
	Icon       string `json:"icon"`
	Enabled    bool   `json:"enabled"`
	CreatedAt  int64  `json:"created_at"`
}

// CanvasDictionaryItem 保存稳定标识、数据值与展示顺序。
type CanvasDictionaryItem struct {
	ID        string `json:"id"`
	Value     string `json:"value"`
	Sort      int    `json:"sort"`
	Remark    string `json:"remark"`
	CreatedAt int64  `json:"created_at"`
}

// CanvasDictionary 包含一个类型及其可选值。
type CanvasDictionary struct {
	ID        string                 `json:"id"`
	Name      string                 `json:"name"`
	Type      string                 `json:"type"`
	Sort      int                    `json:"sort"`
	Remark    string                 `json:"remark"`
	CreatedAt int64                  `json:"created_at"`
	Items     []CanvasDictionaryItem `json:"items"`
}

// CanvasAccessConfig 菜单和角色共享版本，避免读取尚未生效的权限标识。
type CanvasAccessConfig struct {
	Revision     int64              `json:"revision"`
	Roles        []CanvasRole       `json:"roles"`
	Menus        []CanvasMenu       `json:"menus"`
	Dictionaries []CanvasDictionary `json:"dictionaries"`
}

// CanvasPermissions 只返回当前用户生效的菜单及权限。
type CanvasPermissions struct {
	CanvasAccessConfig
	Permissions []string `json:"permissions"`
}

var canvasPermissions = []string{"usage", "accounts", "benefits", "products", "pricing", "members", "shop", "users", "access", "benefits.write", "products.write", "pricing.write", "members.write", "shop.write", "users.write", "access.write"}

// defaultCanvasAccess 按原始文档初始化六类字典和可控菜单。
func defaultCanvasAccess() CanvasAccessConfig {
	const created = 1798156800
	cfg := CanvasAccessConfig{Roles: []CanvasRole{{"member", "普通用户", []string{}, created}, {"operator", "运营", []string{"users", "users.write"}, created}, {"admin", "管理员", slices.Clone(canvasPermissions), created}}}
	for i, key := range canvasPermissions {
		kind := "menu"
		if strings.HasSuffix(key, ".write") {
			kind = "button"
		}
		cfg.Menus = append(cfg.Menus, CanvasMenu{ID: fmt.Sprintf("menu_%d", i+1), Name: []string{"使用日志", "用户积分管理", "赠送配置", "商品配置", "模型定价", "会员用户管理", "积分超市用户", "用户管理", "权限配置", "保存赠送配置", "保存商品配置", "保存模型定价", "会员代购", "超市代购", "管理用户", "管理权限"}[i], Permission: key, Type: kind, Sort: i + 1, Enabled: true, CreatedAt: created})
	}
	for i, values := range [][]string{
		{"Model Tag", "标签", "语言模型", "图片模型", "视频模型", "音频模型"},
		{"Billing Method", "计费方式", "按量计费", "按秒计费", "按张计费"},
		{"Pricing Mode", "模式", "按 Token", "按秒分辨率", "按秒输入/输出分辨率", "按Token分辨率", "按张输入输出"},
		{"Arrival Source", "到账来源", "注册礼", "每日登录", "积分超市", "会员发放", "升档补发", "失败退回"},
		{"Consume Source", "消耗来源", "生成消耗", "升档清零"},
		{"Expire Source", "过期来源", "到期清零"},
	} {
		d := CanvasDictionary{ID: fmt.Sprintf("dict_%d", i+1), Type: values[0], Name: values[1], Sort: i + 1, CreatedAt: created}
		d.Remark = []string{"模型标签", "模型计费方式", "模型定价模式", "积分到账来源", "积分消耗来源", "积分过期来源"}[i]
		for j, value := range values[2:] {
			d.Items = append(d.Items, CanvasDictionaryItem{ID: fmt.Sprintf("%s_%d", d.ID, j+1), Value: value, Sort: j + 1, CreatedAt: created})
		}
		if i == 2 {
			d.Items[0].Remark = "默认模式"
		}
		if i == 3 {
			d.Items[2].Remark = "到账 = 充 + 赠，记在同一批"
		}
		cfg.Dictionaries = append(cfg.Dictionaries, d)
	}
	return cfg
}

// ReadCanvasAccess 未保存过时返回出厂配置，读取失败拒绝授权。
func ReadCanvasAccess(tx *gorm.DB) (CanvasAccessConfig, error) {
	var cfg CanvasAccessConfig
	rev, e := readCanvasConfig(tx, "access", &cfg)
	if e == nil && rev == 0 {
		cfg = defaultCanvasAccess()
	}
	cfg.Revision = rev
	return cfg, e
}

// defaultCanvasRoles 仅给新建或历史上从未分配过权限的账号设置初值。明确清空视为撤权。
func defaultCanvasRoles(role int) []string {
	switch role {
	case common.RoleAdminUser:
		return []string{"admin"}
	case common.RoleOperator:
		return []string{"operator"}
	}
	return []string{}
}

// EffectiveCanvasPermissions 每次请求读取实时绑定，角色只能在账号级别允许的范围内授权。
func EffectiveCanvasPermissions(tx *gorm.DB, uid, role int) (CanvasPermissions, error) {
	out := CanvasPermissions{Permissions: []string{}}
	if role != common.RoleRootUser && role != common.RoleAdminUser && role != common.RoleOperator {
		return out, nil
	}
	cfg, e := ReadCanvasAccess(tx)
	if e != nil {
		return out, e
	}
	return cfg.permissions(tx, uid, role)
}

// permissions 按指定版本计算授权，修改权限时分别核对修改前后版本。
func (cfg CanvasAccessConfig) permissions(tx *gorm.DB, uid, role int) (CanvasPermissions, error) {
	out := CanvasPermissions{Permissions: []string{}}
	var rel canvasRoleRel
	if e := tx.Where("user_id=? AND deleted=0", uid).Limit(1).Find(&rel).Error; e != nil {
		return out, e
	}
	assigned := rel.Roles.Data
	if rel.ID == 0 {
		assigned = defaultCanvasRoles(role)
	}
	for _, perm := range canvasPermissions {
		if role == common.RoleOperator && perm != "users" && perm != "users.write" {
			continue
		}
		allowed := role == common.RoleRootUser
		for _, r := range cfg.Roles {
			if slices.Contains(assigned, r.ID) && slices.Contains(r.Permissions, perm) {
				allowed = true
			}
		}
		if !allowed {
			continue
		}
		// 删除菜单或按钮与禁用一样撤销授权。保留超管恢复权限配置的入口。
		if role != common.RoleRootUser || !strings.HasPrefix(perm, "access") {
			exists := false
			for _, m := range cfg.Menus {
				if m.Permission == perm {
					exists = true
					if !m.Enabled {
						allowed = false
					}
				}
			}
			allowed = allowed && exists
			if module, write := strings.CutSuffix(perm, ".write"); write && !slices.Contains(out.Permissions, module) {
				allowed = false
			}
		}
		if allowed {
			out.Permissions = append(out.Permissions, perm)
		}
	}
	out.Revision = cfg.Revision
	out.Dictionaries = cfg.Dictionaries
	out.Menus = []CanvasMenu{}
	for _, m := range cfg.Menus {
		if slices.Contains(out.Permissions, m.Permission) {
			out.Menus = append(out.Menus, m)
		}
	}
	if slices.Contains(out.Permissions, "users") {
		out.Roles = cfg.Roles
	}
	return out, nil
}

// SaveCanvasAccess 对照稳定 ID 验证不可修改的流水来源，权限变更和审计同事务落库。
func SaveCanvasAccess(ctx context.Context, uid int, cfg CanvasAccessConfig) error {
	if cfg.Roles == nil || cfg.Menus == nil || cfg.Dictionaries == nil {
		return ErrPointInput
	}
	prior, e := ReadCanvasAccess(DB.WithContext(ctx))
	if e != nil {
		return e
	}
	if prior.Revision != cfg.Revision {
		return ErrRevision
	}
	// 步骤1：创建时间仅由服务端维护；同组名称与内部标识均不能重复。
	created := map[string]int64{}
	for _, r := range prior.Roles {
		created[r.ID] = r.CreatedAt
	}
	for _, m := range prior.Menus {
		created[m.ID] = m.CreatedAt
	}
	for _, d := range prior.Dictionaries {
		created[d.ID] = d.CreatedAt
		for _, v := range d.Items {
			created[v.ID] = v.CreatedAt
		}
	}
	ids, names := map[string]bool{}, map[string]bool{}
	validate := func(id, group, name string, at *int64) bool {
		key := group + "/" + strings.ToLower(strings.TrimSpace(name))
		if !pointKey.MatchString(id) || ids[id] || names[key] || strings.TrimSpace(name) == "" || len(name) > 128 {
			return false
		}
		ids[id], names[key] = true, true
		*at = created[id]
		if *at == 0 {
			*at = time.Now().Unix()
		}
		return true
	}
	for i := range cfg.Roles {
		r := &cfg.Roles[i]
		if !validate(r.ID, "roles", r.Name, &r.CreatedAt) {
			return ErrPointInput
		}
		for _, perm := range r.Permissions {
			if !slices.Contains(canvasPermissions, perm) {
				return ErrPointInput
			}
		}
	}
	for i := range cfg.Menus {
		m := &cfg.Menus[i]
		if !validate(m.ID, "menus", m.Name, &m.CreatedAt) || m.Sort < 0 || len(m.Route) > 256 || len(m.Icon) > 128 || !slices.Contains(canvasPermissions, m.Permission) || m.Type != "menu" && m.Type != "button" || m.Route != "" && !strings.HasPrefix(m.Route, "/operation?tab=") {
			return ErrPointInput
		}
	}
	// 步骤2：金额来源固定，其他字典项允许增删改。
	byType := map[string]CanvasDictionary{}
	for i := range cfg.Dictionaries {
		d := &cfg.Dictionaries[i]
		if !validate(d.ID, "dict", d.Name, &d.CreatedAt) || strings.TrimSpace(d.Type) == "" || byType[d.Type].ID != "" || d.Sort < 0 {
			return ErrPointInput
		}
		for j := range d.Items {
			v := &d.Items[j]
			if !validate(v.ID, d.ID, v.Value, &v.CreatedAt) || v.Sort < 0 {
				return ErrPointInput
			}
		}
		byType[d.Type] = *d
	}
	for _, orig := range defaultCanvasAccess().Dictionaries[3:] {
		d := byType[orig.Type]
		if d.ID != orig.ID || len(d.Items) != len(orig.Items) {
			return ErrPointInput
		}
		for _, v := range orig.Items {
			if !slices.ContainsFunc(d.Items, func(x CanvasDictionaryItem) bool { return x.ID == v.ID && x.Value == v.Value }) {
				return ErrPointInput
			}
		}
	}
	for _, role := range prior.Roles {
		if slices.ContainsFunc(cfg.Roles, func(r CanvasRole) bool { return r.ID == role.ID }) {
			continue
		}
		var count int64
		if err := DB.WithContext(ctx).Model(&canvasRoleRel{}).Where("roles LIKE ? AND deleted=0", "%\""+role.ID+"\"%").Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return ErrPointConflict
		}
	}
	return saveCanvasConfig(ctx, uid, "access", cfg.Revision, cfg)
}
