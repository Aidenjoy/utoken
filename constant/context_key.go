package constant

type ContextKey string

const (
	// ContextKeyUserSetting 携带当前登录用户的界面设置（语言等）。
	ContextKeyUserSetting ContextKey = "user_setting"

	// ContextKeyLanguage stores the user's language preference for i18n
	ContextKeyLanguage ContextKey = "language"
)
