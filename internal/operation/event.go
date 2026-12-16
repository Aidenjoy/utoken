// Package operation 定义独立于会话、ORM 和模型供应商的运营输入契约。
package operation

import (
	"fmt"
	"time"
)

// Subject 仅包含平台认证后提供的稳定本地身份和受众判断字段。
type Subject struct {
	ID     int
	Role   int
	Status int
}

// EventV1 描述已验证的业务事实。Object 必须来自持久业务编号或同一次登录的固定时间。
type EventV1 struct {
	UserID               int
	Kind, Source, Object string
	At                   time.Time
}

// Key 保留历史事件唯一键，避免重启、重试或更新规则后重复奖励。
func (e EventV1) Key() string {
	return fmt.Sprintf("%s:%d:%s", e.Kind, e.UserID, e.Object)
}
