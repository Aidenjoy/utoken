package i18n

// Message keys for i18n translations
// Use these constants instead of hardcoded strings

// Common error messages
const (
	MsgInvalidParams     = "common.invalid_params"
	MsgDatabaseError     = "common.database_error"
	MsgRetryLater        = "common.retry_later"
	MsgGenerateFailed    = "common.generate_failed"
	MsgNotFound          = "common.not_found"
	MsgUnauthorized      = "common.unauthorized"
	MsgForbidden         = "common.forbidden"
	MsgInvalidId         = "common.invalid_id"
	MsgIdEmpty           = "common.id_empty"
	MsgFeatureDisabled   = "common.feature_disabled"
	MsgOperationSuccess  = "common.operation_success"
	MsgOperationFailed   = "common.operation_failed"
	MsgUpdateSuccess     = "common.update_success"
	MsgUpdateFailed      = "common.update_failed"
	MsgCreateSuccess     = "common.create_success"
	MsgCreateFailed      = "common.create_failed"
	MsgDeleteSuccess     = "common.delete_success"
	MsgDeleteFailed      = "common.delete_failed"
	MsgAlreadyExists     = "common.already_exists"
	MsgNameCannotBeEmpty = "common.name_cannot_be_empty"
	MsgBatchTooMany      = "common.batch_too_many"
)

// Auth middleware messages
const (
	MsgAuthNotLoggedIn           = "auth.not_logged_in"
	MsgAuthAccessTokenInvalid    = "auth.access_token_invalid"
	MsgAuthUserInfoInvalid       = "auth.user_info_invalid"
	MsgAuthUserIdNotProvided     = "auth.user_id_not_provided"
	MsgAuthUserIdFormatError     = "auth.user_id_format_error"
	MsgAuthUserIdMismatch        = "auth.user_id_mismatch"
	MsgAuthUserBanned            = "auth.user_banned"
	MsgUserAutoDisabled          = "auth.user_auto_disabled"
	MsgAuthInsufficientPrivilege = "auth.insufficient_privilege"
)

// Token related messages
const (
	MsgTokenNameTooLong          = "token.name_too_long"
	MsgTokenQuotaNegative        = "token.quota_negative"
	MsgTokenQuotaExceedMax       = "token.quota_exceed_max"
	MsgTokenGenerateFailed       = "token.generate_failed"
	MsgTokenGetInfoFailed        = "token.get_info_failed"
	MsgTokenExpiredCannotEnable  = "token.expired_cannot_enable"
	MsgTokenExhaustedCannotEable = "token.exhausted_cannot_enable"
	MsgTokenInvalid              = "token.invalid"
	MsgTokenNotFoundOrForbidden  = "token.not_found_or_forbidden"
	MsgTokenNotProvided          = "token.not_provided"
	MsgTokenExpired              = "token.expired"
	MsgTokenExhausted            = "token.exhausted"
	MsgTokenStatusUnavailable    = "token.status_unavailable"
	MsgTokenDbError              = "token.db_error"
)

// Redemption related messages
const (
	MsgRedemptionNameLength        = "redemption.name_length"
	MsgRedemptionCountPositive     = "redemption.count_positive"
	MsgRedemptionCountMax          = "redemption.count_max"
	MsgRedemptionCreateFailed      = "redemption.create_failed"
	MsgRedemptionInvalid           = "redemption.invalid"
	MsgRedemptionUsed              = "redemption.used"
	MsgRedemptionExpired           = "redemption.expired"
	MsgRedemptionFailed            = "redemption.failed"
	MsgRedemptionNotProvided       = "redemption.not_provided"
	MsgRedemptionExpireTimeInvalid = "redemption.expire_time_invalid"
)

// User related messages
const (
	MsgUserPasswordLoginDisabled     = "user.password_login_disabled"
	MsgUserRegisterDisabled          = "user.register_disabled"
	MsgUserPasswordRegisterDisabled  = "user.password_register_disabled"
	MsgUserUsernameOrPasswordEmpty   = "user.username_or_password_empty"
	MsgUserUsernameOrPasswordError   = "user.username_or_password_error"
	MsgUserEmailOrPasswordEmpty      = "user.email_or_password_empty"
	MsgUserExists                    = "user.exists"
	MsgUserNotExists                 = "user.not_exists"
	MsgUserDisabled                  = "user.disabled"
	MsgUserSessionSaveFailed         = "user.session_save_failed"
	MsgUserRequire2FA                = "user.require_2fa"
	MsgUserEmailVerificationRequired = "user.email_verification_required"
	MsgUserVerificationCodeError     = "user.verification_code_error"
	MsgUserVerifyCodeSendTooFrequent = "user.verification_code_send_too_frequent"
	MsgUserVerifyCodeSendDailyLimit  = "user.verification_code_send_daily_limit"
	MsgUserEmailAlreadyTaken         = "user.email_already_taken"
	MsgUserPhoneAlreadyTaken         = "user.phone_already_taken"
	MsgUserPhoneVerificationRequired = "user.phone_verification_required"
	MsgUserEmailAlreadyBound         = "user.email_already_bound"
	MsgUserPasswordUnset             = "user.password_unset"
	MsgUserPasswordResetLinkInvalid  = "user.password_reset_link_invalid"
	MsgUserInputInvalid              = "user.input_invalid"
	MsgUserNoPermissionSameLevel     = "user.no_permission_same_level"
	MsgUserNoPermissionHigherLevel   = "user.no_permission_higher_level"
	MsgUserCannotCreateHigherLevel   = "user.cannot_create_higher_level"
	MsgUserCannotDeleteRootUser      = "user.cannot_delete_root_user"
	MsgUserCannotDisableRootUser     = "user.cannot_disable_root_user"
	MsgUserCannotDemoteRootUser      = "user.cannot_demote_root_user"
	MsgUserAlreadyAdmin              = "user.already_admin"
	MsgUserAlreadyCommon             = "user.already_common"
	MsgUserAdminCannotPromote        = "user.admin_cannot_promote"
	MsgUserOriginalPasswordError     = "user.original_password_error"
	MsgUserInviteQuotaInsufficient   = "user.invite_quota_insufficient"
	MsgUserTransferQuotaMinimum      = "user.transfer_quota_minimum"
	MsgUserTransferSuccess           = "user.transfer_success"
	MsgUserTransferFailed            = "user.transfer_failed"
	MsgUserTopUpProcessing           = "user.topup_processing"
	MsgUserRegisterFailed            = "user.register_failed"
	MsgUserDefaultTokenFailed        = "user.default_token_failed"
	MsgUserAffCodeEmpty              = "user.aff_code_empty"
	MsgUserEmailEmpty                = "user.email_empty"
	MsgUserGitHubIdEmpty             = "user.github_id_empty"
	MsgUserDiscordIdEmpty            = "user.discord_id_empty"
	MsgUserOidcIdEmpty               = "user.oidc_id_empty"
	MsgUserWeChatIdEmpty             = "user.wechat_id_empty"
	MsgUserTelegramIdEmpty           = "user.telegram_id_empty"
	MsgUserTelegramNotBound          = "user.telegram_not_bound"
	MsgUserLinuxDOIdEmpty            = "user.linux_do_id_empty"
	MsgUserQuotaChangeZero           = "user.quota_change_zero"
	MsgUserQuotaMarkInvalid          = "user.quota_mark_invalid"
)

// Quota related messages
const (
	MsgQuotaNegative        = "quota.negative"
	MsgQuotaExceedMax       = "quota.exceed_max"
	MsgQuotaInsufficient    = "quota.insufficient"
	MsgQuotaWarningInvalid  = "quota.warning_invalid"
	MsgQuotaThresholdGtZero = "quota.threshold_gt_zero"
)

// Subscription related messages
const (
	MsgSubscriptionNotEnabled       = "subscription.not_enabled"
	MsgSubscriptionTitleEmpty       = "subscription.title_empty"
	MsgSubscriptionPriceNegative    = "subscription.price_negative"
	MsgSubscriptionPriceMax         = "subscription.price_max"
	MsgSubscriptionPurchaseLimitNeg = "subscription.purchase_limit_negative"
	MsgSubscriptionQuotaNegative    = "subscription.quota_negative"
	MsgSubscriptionGroupNotExists   = "subscription.group_not_exists"
	MsgSubscriptionResetCycleGtZero = "subscription.reset_cycle_gt_zero"
	MsgSubscriptionPurchaseMax      = "subscription.purchase_max"
	MsgSubscriptionInvalidId        = "subscription.invalid_id"
	MsgSubscriptionInvalidUserId    = "subscription.invalid_user_id"
)

// Payment related messages
const (
	MsgPaymentNotConfigured      = "payment.not_configured"
	MsgPaymentMethodNotExists    = "payment.method_not_exists"
	MsgPaymentCallbackError      = "payment.callback_error"
	MsgPaymentCreateFailed       = "payment.create_failed"
	MsgPaymentStartFailed        = "payment.start_failed"
	MsgPaymentAmountTooLow       = "payment.amount_too_low"
	MsgPaymentStripeNotConfig    = "payment.stripe_not_configured"
	MsgPaymentWebhookNotConfig   = "payment.webhook_not_configured"
	MsgPaymentPriceIdNotConfig   = "payment.price_id_not_configured"
	MsgPaymentCreemNotConfig     = "payment.creem_not_configured"
	MsgPaymentComplianceRequired = "payment.compliance_required"
)

// Topup related messages
const (
	MsgTopupNotProvided    = "topup.not_provided"
	MsgTopupOrderNotExists = "topup.order_not_exists"
	MsgTopupOrderStatus    = "topup.order_status"
	MsgTopupFailed         = "topup.failed"
	MsgTopupInvalidQuota   = "topup.invalid_quota"
)

// Channel related messages
const (
	MsgChannelNotExists          = "channel.not_exists"
	MsgChannelIdFormatError      = "channel.id_format_error"
	MsgChannelNoAvailableKey     = "channel.no_available_key"
	MsgChannelGetListFailed      = "channel.get_list_failed"
	MsgChannelGetTagsFailed      = "channel.get_tags_failed"
	MsgChannelGetKeyFailed       = "channel.get_key_failed"
	MsgChannelGetOllamaFailed    = "channel.get_ollama_failed"
	MsgChannelQueryFailed        = "channel.query_failed"
	MsgChannelNoValidUpstream    = "channel.no_valid_upstream"
	MsgChannelUpstreamSaturated  = "channel.upstream_saturated"
	MsgChannelGetAvailableFailed = "channel.get_available_failed"
)

// Model related messages
const (
	MsgModelNameEmpty     = "model.name_empty"
	MsgModelNameExists    = "model.name_exists"
	MsgModelIdMissing     = "model.id_missing"
	MsgModelGetListFailed = "model.get_list_failed"
	MsgModelGetFailed     = "model.get_failed"
	MsgModelResetSuccess  = "model.reset_success"
)

// Vendor related messages
const (
	MsgVendorNameEmpty  = "vendor.name_empty"
	MsgVendorNameExists = "vendor.name_exists"
	MsgVendorIdMissing  = "vendor.id_missing"
)

// Group related messages
const (
	MsgGroupNameTypeEmpty = "group.name_type_empty"
	MsgGroupNameExists    = "group.name_exists"
	MsgGroupIdMissing     = "group.id_missing"
)

// Checkin related messages
const (
	MsgCheckinDisabled     = "checkin.disabled"
	MsgCheckinAlreadyToday = "checkin.already_today"
	MsgCheckinFailed       = "checkin.failed"
	MsgCheckinQuotaFailed  = "checkin.quota_failed"
)

// Passkey related messages
const (
	MsgPasskeyCreateFailed  = "passkey.create_failed"
	MsgPasskeyLoginAbnormal = "passkey.login_abnormal"
	MsgPasskeyUpdateFailed  = "passkey.update_failed"
	MsgPasskeyInvalidUserId = "passkey.invalid_user_id"
	MsgPasskeyVerifyFailed  = "passkey.verify_failed"
)

// 2FA related messages
const (
	MsgTwoFANotEnabled    = "twofa.not_enabled"
	MsgTwoFAUserIdEmpty   = "twofa.user_id_empty"
	MsgTwoFAAlreadyExists = "twofa.already_exists"
	MsgTwoFARecordIdEmpty = "twofa.record_id_empty"
	MsgTwoFACodeInvalid   = "twofa.code_invalid"
)

// Rate limit related messages
const (
	MsgRateLimitReached      = "rate_limit.reached"
	MsgRateLimitTotalReached = "rate_limit.total_reached"
)

// Setting related messages
const (
	MsgSettingInvalidType      = "setting.invalid_type"
	MsgSettingWebhookEmpty     = "setting.webhook_empty"
	MsgSettingWebhookInvalid   = "setting.webhook_invalid"
	MsgSettingEmailInvalid     = "setting.email_invalid"
	MsgSettingBarkUrlEmpty     = "setting.bark_url_empty"
	MsgSettingBarkUrlInvalid   = "setting.bark_url_invalid"
	MsgSettingGotifyUrlEmpty   = "setting.gotify_url_empty"
	MsgSettingGotifyTokenEmpty = "setting.gotify_token_empty"
	MsgSettingGotifyUrlInvalid = "setting.gotify_url_invalid"
	MsgSettingUrlMustHttp      = "setting.url_must_http"
	MsgSettingSaved            = "setting.saved"
)

// Deployment related messages (io.net)
const (
	MsgDeploymentNotEnabled     = "deployment.not_enabled"
	MsgDeploymentIdRequired     = "deployment.id_required"
	MsgDeploymentContainerIdReq = "deployment.container_id_required"
	MsgDeploymentNameEmpty      = "deployment.name_empty"
	MsgDeploymentNameTaken      = "deployment.name_taken"
	MsgDeploymentHardwareIdReq  = "deployment.hardware_id_required"
	MsgDeploymentHardwareInvId  = "deployment.hardware_invalid_id"
	MsgDeploymentApiKeyRequired = "deployment.api_key_required"
	MsgDeploymentInvalidPayload = "deployment.invalid_payload"
	MsgDeploymentNotFound       = "deployment.not_found"
)

// Performance related messages
const (
	MsgPerfDiskCacheCleared = "performance.disk_cache_cleared"
	MsgPerfStatsReset       = "performance.stats_reset"
	MsgPerfGcExecuted       = "performance.gc_executed"
)

// Ability related messages
const (
	MsgAbilityDbCorrupted   = "ability.db_corrupted"
	MsgAbilityRepairRunning = "ability.repair_running"
)

// OAuth related messages
const (
	MsgOAuthInvalidCode     = "oauth.invalid_code"
	MsgOAuthGetUserErr      = "oauth.get_user_error"
	MsgOAuthAccountUsed     = "oauth.account_used"
	MsgOAuthUnknownProvider = "oauth.unknown_provider"
	MsgOAuthStateInvalid    = "oauth.state_invalid"
	MsgOAuthNotEnabled      = "oauth.not_enabled"
	MsgOAuthUserDeleted     = "oauth.user_deleted"
	MsgOAuthUserBanned      = "oauth.user_banned"
	MsgOAuthBindSuccess     = "oauth.bind_success"
	MsgOAuthAlreadyBound    = "oauth.already_bound"
	MsgOAuthConnectFailed   = "oauth.connect_failed"
	MsgOAuthTokenFailed     = "oauth.token_failed"
	MsgOAuthUserInfoEmpty   = "oauth.user_info_empty"
	MsgOAuthTrustLevelLow   = "oauth.trust_level_low"
)

// Model layer error messages (for translation in controller)
const (
	MsgRedeemFailed          = "redeem.failed"
	MsgCreateDefaultTokenErr = "user.create_default_token_error"
	MsgUuidDuplicate         = "common.uuid_duplicate"
	MsgInvalidInput          = "common.invalid_input"
)

// Distributor related messages
const (
	MsgDistributorInvalidRequest           = "distributor.invalid_request"
	MsgDistributorInvalidChannelId         = "distributor.invalid_channel_id"
	MsgDistributorChannelDisabled          = "distributor.channel_disabled"
	MsgDistributorAffinityChannelDisabled  = "distributor.affinity_channel_disabled"
	MsgDistributorTokenNoModelAccess       = "distributor.token_no_model_access"
	MsgDistributorTokenModelForbidden      = "distributor.token_model_forbidden"
	MsgDistributorUserModelForbidden       = "distributor.user_model_forbidden"
	MsgDistributorModelNameRequired        = "distributor.model_name_required"
	MsgDistributorInvalidPlayground        = "distributor.invalid_playground_request"
	MsgDistributorGroupAccessDenied        = "distributor.group_access_denied"
	MsgDistributorGetChannelFailed         = "distributor.get_channel_failed"
	MsgDistributorNoAvailableChannel       = "distributor.no_available_channel"
	MsgDistributorNoChannelForResolution   = "distributor.no_available_channel_for_resolution"
	MsgDistributorInvalidMidjourney        = "distributor.invalid_midjourney_request"
	MsgDistributorInvalidParseModel        = "distributor.invalid_request_parse_model"
	MsgDistributorAssetNotFound            = "distributor.asset_not_found"
	MsgDistributorAssetChannelConflict     = "distributor.asset_channel_conflict"
	MsgDistributorAssetChannelUnavailable  = "distributor.asset_channel_unavailable"
	MsgDistributorAssetNotReady            = "distributor.asset_not_ready"
	MsgDistributorAssetNoProtocolChannel   = "distributor.asset_no_protocol_channel"
	MsgDistributorAssetSmartSyncFailed     = "distributor.asset_smart_sync_failed"
	MsgDistributorUserChannelUnavailable   = "distributor.user_channel_unavailable"
	MsgDistributorUserChannelResolution    = "distributor.user_channel_resolution"
	MsgDistributorUserChannelAssetConflict = "distributor.user_channel_asset_conflict"
)

// Custom OAuth provider related messages
const (
	MsgCustomOAuthNotFound          = "custom_oauth.not_found"
	MsgCustomOAuthSlugEmpty         = "custom_oauth.slug_empty"
	MsgCustomOAuthSlugExists        = "custom_oauth.slug_exists"
	MsgCustomOAuthNameEmpty         = "custom_oauth.name_empty"
	MsgCustomOAuthHasBindings       = "custom_oauth.has_bindings"
	MsgCustomOAuthBindingNotFound   = "custom_oauth.binding_not_found"
	MsgCustomOAuthProviderIdInvalid = "custom_oauth.provider_id_field_invalid"
)

// Organization (enterprise) related messages
const (
	MsgOrgNotFound               = "org.not_found"
	MsgOrgDisabled               = "org.disabled"
	MsgOrgMemberOnly             = "org.member_only"
	MsgOrgAdminOnly              = "org.admin_only"
	MsgOrgCrossAccessDenied      = "org.cross_access_denied"
	MsgOrgNameInvalid            = "org.name_invalid"
	MsgOrgNameTaken              = "org.name_taken"
	MsgOrgDisplayNameEmpty       = "org.display_name_empty"
	MsgOrgGroupInvalid           = "org.group_invalid"
	MsgOrgCacheTTLInvalid        = "org.cache_ttl_invalid"
	MsgOrgUserAlreadyInOrg       = "org.user_already_in_org"
	MsgOrgMemberNotFound         = "org.member_not_found"
	MsgOrgUserNotFound           = "org.user_not_found"
	MsgOrgLastAdmin              = "org.last_admin"
	MsgOrgRemoveSelf             = "org.remove_self"
	MsgOrgRoleInvalid            = "org.role_invalid"
	MsgOrgQuotaInvalid           = "org.quota_invalid"
	MsgOrgQuotaInsufficient      = "org.quota_insufficient"
	MsgOrgMemberQuotaExceeded    = "org.member_quota_exceeded"
	MsgOrgMemberQuotaInvalid     = "org.member_quota_invalid"
	MsgOrgMemberQuotaExceedsPool = "org.member_quota_exceeds_pool"
	MsgOrgPoolBelowCommitments   = "org.pool_below_member_commitments"
	MsgOrgCreateFailed           = "org.create_failed"
	MsgOrgMemberCreateFailed     = "org.member_create_failed"
	MsgOrgInviteSelf             = "org.invite_self"
	MsgOrgUsernameRequired       = "org.username_required"
	MsgOrgPasswordInvalid        = "org.password_invalid"
	MsgOrgNotifyTypeInvalid      = "org.notify_type_invalid"
	MsgOrgNotifyTargetInvalid    = "org.notify_target_invalid"
	MsgOrgThresholdInvalid       = "org.threshold_invalid"
	MsgOrgCacheFeatureDisabled   = "org.cache_feature_disabled"
	MsgOrgNotEmpty               = "org.not_empty"
	MsgOrgMemberStatusInvalid    = "org.member_status_invalid"
	MsgOrgWalletTransferInvalid  = "org.wallet_transfer_invalid"
	MsgOrgWalletInsufficient     = "org.wallet_insufficient"
	// 企业钱包管控（禁用个人账户）与企业↔代理商归属
	MsgOrgPersonalWalletDisabled   = "org.personal_wallet_disabled"
	MsgOrgSubUserNoWallet          = "org.sub_user_no_wallet"
	MsgOrgMemberAgentBound         = "org.member_agent_bound"
	MsgOrgNotOwnedByAgent          = "org.not_owned_by_agent"
	MsgOrgAlreadyBoundOtherAgent   = "org.already_bound_other_agent"
	MsgOrgMemberIsAgent            = "org.member_is_agent"
	MsgOrgAgentSelfBind            = "org.agent_self_bind"
	MsgOrgDiscountBelowFloor       = "org.discount_below_floor"
	MsgOrgDiscountInvalid          = "org.discount_invalid"
	MsgOrgMemberDiscountFollowsOrg = "org.member_discount_follows_org"
)

// Agent (model authorization) related messages
const (
	MsgAgentNotFound             = "agent.not_found"
	MsgAgentDisabled             = "agent.disabled"
	MsgAgentAlreadyExists        = "agent.already_exists"
	MsgAgentUserNotFound         = "agent.user_not_found"
	MsgAgentUserInOrg            = "agent.user_in_org"
	MsgAgentModelDiscountsEmpty  = "agent.model_discounts_empty"
	MsgAgentModelDiscountInvalid = "agent.model_discounts_invalid"
	MsgAgentModelNotAuthorized   = "agent.model_not_authorized"
	MsgAgentDiscountBelowFloor   = "agent.discount_below_floor"
	MsgAgentDiscountLowered      = "agent.discount_lowered"
	MsgAgentMemberNotOwned       = "agent.member_not_owned"
)

// Invite code related messages
// 邀请码只做「用户 ↔ 代理商」绑定，本身不再携带折扣，因此原 discount_code.invalid_discount 已删除。
const (
	MsgInviteCodeNotFound    = "invite_code.not_found"
	MsgInviteCodeDisabled    = "invite_code.disabled"
	MsgInviteCodeExpired     = "invite_code.expired"
	MsgInviteCodeExhausted   = "invite_code.exhausted"
	MsgInviteCodeGenerateErr = "invite_code.generate_failed"
	MsgInviteCodeNotOwned    = "invite_code.not_owned"
)

// Prompt template library related messages
const (
	MsgPromptNotFound             = "prompt.not_found"
	MsgPromptForbidden            = "prompt.forbidden"
	MsgPromptTitleEmpty           = "prompt.title_empty"
	MsgPromptTitleTooLong         = "prompt.title_too_long"
	MsgPromptContentEmpty         = "prompt.content_empty"
	MsgPromptContentTooLong       = "prompt.content_too_long"
	MsgPromptDescriptionTooLong   = "prompt.description_too_long"
	MsgPromptVisibilityInvalid    = "prompt.visibility_invalid"
	MsgPromptVisibilityPublicOnly = "prompt.visibility_public_root_only"
	MsgPromptVisibilityOrgNoOrg   = "prompt.visibility_org_needs_org"
	MsgPromptTagsTooMany          = "prompt.tags_too_many"
	MsgPromptCreateFailed         = "prompt.create_failed"
	MsgPromptUpdateFailed         = "prompt.update_failed"
	MsgPromptDeleteFailed         = "prompt.delete_failed"
)

// Smart canvas related messages
const (
	MsgCanvasUntitledTitle = "canvas.untitled_title"
	MsgCanvasCopySuffix    = "canvas.copy_suffix"
)

// Upstream keys added by the main-branch merge
const (
	MsgAuthChannelSelectForbidden              = "auth.channel_select_forbidden"
	MsgAuthClientIPUnresolved                  = "auth.client_ip_unresolved"
	MsgAuthTokenGroupDeprecated                = "auth.token_group_deprecated"
	MsgAuthTokenGroupForbidden                 = "auth.token_group_forbidden"
	MsgAuthTokenIPNotAllowed                   = "auth.token_ip_not_allowed"
	MsgChannelNotifyDisabledContent            = "channel.notify_disabled_content"
	MsgChannelNotifyDisabledSubject            = "channel.notify_disabled_subject"
	MsgChannelNotifyEnabledContent             = "channel.notify_enabled_content"
	MsgChannelNotifyEnabledSubject             = "channel.notify_enabled_subject"
	MsgChannelNotifyScheduledSubject           = "channel.notify_scheduled_subject"
	MsgChannelResponseTimeExceeded             = "channel.response_time_exceeded"
	MsgChannelTestCompletedContent             = "channel.test_completed_content"
	MsgChannelTestCompletedSubject             = "channel.test_completed_subject"
	MsgChannelUpstreamUpdateAddedModels        = "channel.upstream_update_added_models"
	MsgChannelUpstreamUpdateChangedChannels    = "channel.upstream_update_changed_channels"
	MsgChannelUpstreamUpdateFailedChannels     = "channel.upstream_update_failed_channels"
	MsgChannelUpstreamUpdateMoreChannels       = "channel.upstream_update_more_channels"
	MsgChannelUpstreamUpdateMoreOmitted        = "channel.upstream_update_more_omitted"
	MsgChannelUpstreamUpdateNotifySubject      = "channel.upstream_update_notify_subject"
	MsgChannelUpstreamUpdateRemovedModels      = "channel.upstream_update_removed_models"
	MsgChannelUpstreamUpdateSummary            = "channel.upstream_update_summary"
	MsgDistributorModelNotFound                = "distributor.model_not_found"
	MsgDistributorNoAvailableChannelTaskPlugin = "distributor.no_available_channel_task_plugin"
	MsgEmailBindingCode                        = "email.binding.code"
	MsgEmailBindingNewIntro                    = "email.binding.new_intro"
	MsgEmailBindingNewValidity                 = "email.binding.new_validity"
	MsgEmailBindingOldIntro                    = "email.binding.old_intro"
	MsgEmailBindingOldValidity                 = "email.binding.old_validity"
	MsgEmailBindingSubject                     = "email.binding.subject"
	MsgEmailPasswordResetGreeting              = "email.password_reset.greeting"
	MsgEmailPasswordResetLink                  = "email.password_reset.link"
	MsgEmailPasswordResetLinkFallback          = "email.password_reset.link_fallback"
	MsgEmailPasswordResetSubject               = "email.password_reset.subject"
	MsgEmailPasswordResetValidity              = "email.password_reset.validity"
	MsgEmailSecurityNoticeAdvice               = "email.security_notice.advice"
	MsgEmailSecurityNoticeChanged              = "email.security_notice.changed"
	MsgEmailSecurityNoticeSubject              = "email.security_notice.subject"
	MsgEmailVerificationCode                   = "email.verification.code"
	MsgEmailVerificationGreeting               = "email.verification.greeting"
	MsgEmailVerificationSubject                = "email.verification.subject"
	MsgEmailVerificationValidity               = "email.verification.validity"
	MsgNotifyQuotaLowBark                      = "notify.quota_low_bark"
	MsgNotifyQuotaLowEmail                     = "notify.quota_low_email"
	MsgNotifyQuotaLowGotify                    = "notify.quota_low_gotify"
	MsgNotifyQuotaLowTitle                     = "notify.quota_low_title"
	MsgNotifySubscriptionQuotaLowTitle         = "notify.subscription_quota_low_title"
	MsgQuotaPreConsumeInsufficient             = "quota.pre_consume_insufficient"
	MsgQuotaSubscriptionInsufficient           = "quota.subscription_insufficient"
	MsgQuotaUserInsufficient                   = "quota.user_insufficient"
	MsgRelayAccessTokenUnsupported             = "relay.access_token_unsupported"
	MsgRelayGroupSaturated                     = "relay.group_saturated"
	MsgRelayGroupUpstreamSaturated             = "relay.group_upstream_saturated"
	MsgRelayModelPriceNotConfigured            = "relay.model_price_not_configured"
	MsgRelayModelPriceNotConfiguredAdmin       = "relay.model_price_not_configured_admin"
	MsgRelayRequestPluginFailed                = "relay.request_plugin_failed"
	MsgRelayRequestRejected                    = "relay.request_rejected"
	MsgRelayResponseRejected                   = "relay.response_rejected"
	MsgRelayRetryGetChannelFailed              = "relay.retry_get_channel_failed"
	MsgRelayRetryNoAvailableChannel            = "relay.retry_no_available_channel"
	MsgRelaySharedTaskPriceNeedsOverride       = "relay.shared_task_price_needs_override"
	MsgRelayTaskChannelDisabled                = "relay.task_channel_disabled"
	MsgRelayTaskPriceNotConfigured             = "relay.task_price_not_configured"
	MsgRelayTaskUsagePriceUnsupported          = "relay.task_usage_price_unsupported"
	MsgRelayUpstreamNoOutput                   = "relay.upstream_no_output"
	MsgSecurityEventEmailChangeRequested       = "email.security_event.email_change_requested"
	MsgSecurityEventEmailChanged               = "email.security_event.email_changed"
	MsgSecurityEventEmailConfirmed             = "email.security_event.email_confirmed"
	MsgSecurityEventLoginLinked                = "email.security_event.login_linked"
	MsgSecurityEventLoginUnlinked              = "email.security_event.login_unlinked"
	MsgSecurityEventPasswordUpdated            = "email.security_event.password_updated"
	MsgSecurityEventWeChatLinked               = "email.security_event.wechat_linked"
	MsgUserDefaultTokenName                    = "user.default_token_name"
)
