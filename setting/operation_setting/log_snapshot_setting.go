package operation_setting

import "github.com/QuantumNous/new-api/setting/config"

// LogSnapshotSetting 使用日志请求/返回体快照（log_bodies、tasks.request_data）的
// 截断策略配置。快照只用于查错对账，不参与计费与转发；这里的上限只约束落库副本。
type LogSnapshotSetting struct {
	// MaxBytes 单侧（请求或响应）快照落库上限（字节）。超限走结构化截断：
	// 保留系统提示词与首尾消息、剥离二进制，仍超限再按字节首尾保留。
	MaxBytes int `json:"max_bytes"`
	// HeadMessages 超限时消息数组（messages/contents/input）开头保留的条数。
	HeadMessages int `json:"head_messages"`
	// TailMessages 超限时消息数组结尾保留的条数（最近的上下文对查错更有价值）。
	TailMessages int `json:"tail_messages"`
}

const (
	// LogSnapshotMaxBytesDefault 1 MiB：与历史快照上限一致，足够覆盖绝大多数
	// 纯文本对话；二进制剥离后仍超限的长上下文按首尾保留。
	LogSnapshotMaxBytesDefault = 1 << 20
	// LogSnapshotMaxBytesMax 8 MiB：管理员可调上限，防止单行快照撑爆数据库包。
	LogSnapshotMaxBytesMax = 8 << 20
	// LogSnapshotMaxBytesMin 4 KiB：下限保护，过小的上限会让快照失去查错价值。
	LogSnapshotMaxBytesMin = 4 << 10
	// LogSnapshotHeadMessagesDefault 开头保留 2 条（系统提示词之外的开场上下文）。
	LogSnapshotHeadMessagesDefault = 2
	// LogSnapshotTailMessagesDefault 结尾保留 4 条（最近几轮问答）。
	LogSnapshotTailMessagesDefault = 4
	// LogSnapshotMessagesMax 首尾保留条数的可调上限。
	LogSnapshotMessagesMax = 100
)

var logSnapshotSetting = LogSnapshotSetting{
	MaxBytes:     LogSnapshotMaxBytesDefault,
	HeadMessages: LogSnapshotHeadMessagesDefault,
	TailMessages: LogSnapshotTailMessagesDefault,
}

func init() {
	config.GlobalConfig.Register("log_snapshot_setting", &logSnapshotSetting)
}

func GetLogSnapshotSetting() *LogSnapshotSetting {
	return &logSnapshotSetting
}

// GetLogSnapshotMaxBytes 返回归一化后的单侧快照上限。配置从数据库读取，
// 可能被改成 0 或超大值，每次读取都夹紧一次。
func GetLogSnapshotMaxBytes() int {
	if logSnapshotSetting.MaxBytes <= 0 {
		return LogSnapshotMaxBytesDefault
	}
	if logSnapshotSetting.MaxBytes < LogSnapshotMaxBytesMin {
		return LogSnapshotMaxBytesMin
	}
	if logSnapshotSetting.MaxBytes > LogSnapshotMaxBytesMax {
		return LogSnapshotMaxBytesMax
	}
	return logSnapshotSetting.MaxBytes
}

// GetLogSnapshotHeadMessages 返回归一化后的开头保留条数（0 表示不保留开头）。
func GetLogSnapshotHeadMessages() int {
	if logSnapshotSetting.HeadMessages < 0 {
		return LogSnapshotHeadMessagesDefault
	}
	if logSnapshotSetting.HeadMessages > LogSnapshotMessagesMax {
		return LogSnapshotMessagesMax
	}
	return logSnapshotSetting.HeadMessages
}

// GetLogSnapshotTailMessages 返回归一化后的结尾保留条数（0 表示不保留结尾）。
func GetLogSnapshotTailMessages() int {
	if logSnapshotSetting.TailMessages < 0 {
		return LogSnapshotTailMessagesDefault
	}
	if logSnapshotSetting.TailMessages > LogSnapshotMessagesMax {
		return LogSnapshotMessagesMax
	}
	return logSnapshotSetting.TailMessages
}
