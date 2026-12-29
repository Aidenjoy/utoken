package controller

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"gorm.io/gorm"
)

// operationUserOption 用户选择器只提供本地账号编号和用户名。
type operationUserOption struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
}

// operationUserIDs 只收集当前查询已有权限返回的本地账号，不把订单或流水编号当作用户。
type operationUserIDs map[int]struct{}

// add 去重并排除系统操作使用的零值。
func (ids operationUserIDs) add(id int) {
	if id > 0 {
		ids[id] = struct{}{}
	}
}

// addCreator 创建人既可能是本地账号编号，也可能是 system 等系统标记。
func (ids operationUserIDs) addCreator(raw string) {
	if id, err := strconv.Atoi(raw); err == nil {
		ids.add(id)
	}
}

// usernames 沿用调用方的账号可见范围和请求上下文，历史版本分块以兼容数据库参数上限。
func (ids operationUserIDs) usernames(db *gorm.DB) (map[int]string, error) {
	names := make(map[int]string, len(ids))
	for batch := range slices.Chunk(slices.Collect(maps.Keys(ids)), 500) {
		var users []operationUserOption
		if err := db.Model(&model.User{}).Select("id", "username").Where("id IN ?", batch).Find(&users).Error; err != nil {
			return nil, err
		}
		for _, user := range users {
			names[user.ID] = user.Username
		}
	}
	return names, nil
}

// operationUserFilter 在分页前按用户名筛选。下划线、百分号按字面量匹配。
func operationUserFilter(db *gorm.DB, username string) *gorm.DB {
	name := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(username))
	return db.Model(&model.User{}).Select("id").Where("LOWER(username) LIKE ? ESCAPE '!'", "%"+name+"%")
}

// collectRecord 账户、创建人和审计对象彼此独立。只有 user/ 前缀的对象是本地账号。
func (ids operationUserIDs) collectRecord(record any) {
	switch row := record.(type) {
	case model.PointRecord:
		ids.add(row.UserID)
		ids.addCreator(row.CreateBy)
	case model.PointBatch:
		ids.add(row.UserID)
	case model.Reward:
		ids.add(row.UserID)
	case model.Participation:
		ids.add(row.UserID)
	case model.ActivityEvent:
		ids.add(row.UserID)
	case model.OperationRisk:
		ids.add(row.UserID)
	case model.Redemption:
		ids.add(row.UserID)
	case model.ActivityVersion:
		ids.addCreator(row.CreateBy)
	case canvasConfigAuditRow:
		ids.add(row.ActorID)
	case model.OperationAudit:
		ids.add(row.ActorID)
		if raw, ok := strings.CutPrefix(row.Object, "user/"); ok {
			ids.addCreator(raw)
		}
	}
}
