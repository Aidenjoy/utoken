package dto

// UserSetting 创作平台的用户偏好。平台不保存任何额度预警、通知渠道或扣费策略。
type UserSetting struct {
	Language string `json:"language,omitempty"` // 用户语言偏好 (zh, en)
}
