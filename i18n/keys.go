package i18n

// Message keys for i18n translations
// Use these constants instead of hardcoded strings

// Common error messages
const (
	MsgInvalidParams = "common.invalid_params"
	MsgDatabaseError = "common.database_error"
)

// Auth middleware messages
const (
	MsgAuthNotLoggedIn           = "auth.not_logged_in"
	MsgAuthUserInfoInvalid       = "auth.user_info_invalid"
	MsgAuthUserBanned            = "auth.user_banned"
	MsgAuthInsufficientPrivilege = "auth.insufficient_privilege"
)

// User related messages
const (
	MsgUserPasswordLoginDisabled   = "user.password_login_disabled"
	MsgUserRegisterDisabled        = "user.register_disabled"
	MsgUserNameUnavailable         = "user.name_unavailable"
	MsgUserEmailRegistered         = "user.email_registered"
	MsgUserMailCooldown            = "user.mail_cooldown"
	MsgUserUsernameOrPasswordError = "user.username_or_password_error"
	MsgUserSessionSaveFailed       = "user.session_save_failed"
)
