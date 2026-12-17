package controller

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"

	"github.com/QuantumNous/new-api/constant"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type LoginRequest struct {
	Username          string `json:"username"`
	Password          string `json:"password"`
	PasswordEncrypted string `json:"password_encrypted"`
	EncryptionKeyID   string `json:"encryption_key_id"`
}

func GetPasswordEncryptionKey(c *gin.Context) {
	if !common.PasswordLoginEncryptionEnabled {
		common.ApiSuccess(c, gin.H{"enabled": false})
		return
	}
	keyID, publicKey := common.PasswordEncryptionPublicKey()
	if keyID == "" || publicKey == "" {
		common.ApiErrorT(c, "Database error, please contact the administrator")
		return
	}
	common.ApiSuccess(c, gin.H{
		"enabled":    true,
		"kid":        keyID,
		"public_key": publicKey,
	})
}

func requirePasswordLogin(c *gin.Context) bool {
	common.OptionMapRWMutex.RLock()
	enabled := common.PasswordLoginEnabled
	common.OptionMapRWMutex.RUnlock()
	if !enabled {
		common.ApiErrorT(c, "Password login has been disabled by administrator")
	}
	return enabled
}

func Login(c *gin.Context) {
	if !requirePasswordLogin(c) {
		return
	}
	var loginRequest LoginRequest
	err := common.DecodeJson(c.Request.Body, &loginRequest)
	if err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	username := loginRequest.Username
	password := loginRequest.Password
	if common.PasswordLoginEncryptionEnabled {
		if loginRequest.PasswordEncrypted == "" || loginRequest.EncryptionKeyID == "" {
			common.ApiErrorT(c, "Invalid parameters")
			return
		}
		password, err = common.DecryptPassword(loginRequest.PasswordEncrypted, loginRequest.EncryptionKeyID)
		if err != nil {
			common.ApiErrorT(c, "Username or password is incorrect, or user has been banned")
			return
		}
	}
	if username == "" || password == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	user := model.User{
		Username: username,
		Password: password,
	}
	err = user.ValidateAndFill()
	if err != nil {
		switch {
		case errors.Is(err, model.ErrDatabase):
			common.SysLog(common.LogText("Login database error for user %s: %v", username, err))
			common.ApiErrorT(c, "Database error, please contact the administrator")
		case errors.Is(err, model.ErrUserEmptyCredentials):
			common.ApiErrorT(c, "Invalid parameters")
		default:
			common.ApiErrorT(c, "Username or password is incorrect, or user has been banned")
		}
		return
	}

	setupLogin(&user, nil, c)
}

// loginMethodFromContext 根据请求路径推导登录方式，用于登录审计日志。
func loginMethodFromContext(c *gin.Context) string {
	if method := c.GetString("login_method"); method != "" {
		return method
	}
	switch c.FullPath() {
	case "/api/user/login":
		return "password"
	case "/api/desktop-auth/session":
		return "desktop_pkce"
	case "/api/user/login/2fa":
		return "2fa"
	case "/api/user/passkey/login/finish":
		return "passkey"
	case "/api/oauth/wechat":
		return "wechat"
	case "/api/oauth/telegram/login":
		return "telegram"
	case "/api/oauth/:provider":
		if provider := c.Param("provider"); provider != "" {
			return "oauth:" + provider
		}
		return "oauth"
	default:
		return "unknown"
	}
}

// recordLoginAudit 记录登录成功审计日志（对所有用户启用，仅记录成功，不记录失败）。
func recordLoginAudit(user *model.User, c *gin.Context) {
	method := loginMethodFromContext(c)
	ip := c.ClientIP()
	extra := model.AuditOther{
		LoginMethod: method,
		UserAgent:   c.Request.UserAgent(),
	}
	content := fmt.Sprintf("Logged in successfully via %s", method)
	params := map[string]any{
		"method": method,
	}
	if verifiedMethod := c.GetString("login_verification_method"); verifiedMethod != "" {
		params["verification_method"] = verifiedMethod
	}
	model.RecordLoginLog(user.Id, user.Role, user.Username, content, ip, "login", params, extra, c)
}

// setupLogin evaluates the shared login policy after primary authentication.
// Only a completed Passkey ceremony may go directly to session issuance. A
// pending legacy GitHub binding rewrite travels inside the challenge and is
// written only when the verification completes.
func setupLogin(user *model.User, migration *service.LegacyGitHubMigration, c *gin.Context) {
	challenge, err := service.StartLoginVerification(user, loginMethodFromContext(c), migration)
	if err != nil {
		writeSecurityOperationError(c, err)
		return
	}
	if challenge != nil {
		setAuthNoStore(c)
		common.ApiSuccess(c, challenge)
		return
	}
	setupLoginAtAuthVersion(user, user.AuthVersion, c)
}

func setupLoginAtAuthVersion(user *model.User, expectedAuthVersion int64, c *gin.Context) {
	if user == nil || user.Id <= 0 || user.Status != common.UserStatusEnabled {
		common.ApiErrorT(c, "User has been banned")
		return
	}
	currentUser, err := model.GetSelfUserById(user.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var bundle *service.AuthBundle
	if expectedAuthVersion > 0 {
		bundle, err = service.CreateLoginSessionAtAuthVersion(
			user.Id,
			expectedAuthVersion,
			loginMethodFromContext(c),
			c.ClientIP(),
			c.Request.UserAgent(),
		)
	} else {
		bundle, err = service.CreateLoginSession(
			user.Id,
			loginMethodFromContext(c),
			c.ClientIP(),
			c.Request.UserAgent(),
		)
	}
	if err != nil {
		writeAuthSessionError(c, err)
		return
	}
	writeLoginResponse(c, currentUser, bundle)
}

func writeLoginResponse(c *gin.Context, user *model.User, bundle *service.AuthBundle) {
	c.Set("login_method", bundle.Session.LoginMethod)
	model.UpdateUserLastLoginAt(user.Id)
	service.WriteRefreshCookie(c, bundle.RefreshToken)
	// 面板会话 Cookie 与 Refresh Cookie 描述同一条 user_sessions 记录：Electron 把它
	// 注入内置窗口，系统浏览器用它完成桌面授权。绑定 sid 后每次请求都会复核吊销与过期，
	// 不会成为绕过新会话体系的第二登录通道。未挂存储的入口（纯 Bearer 测试、独立路由）
	// 下该调用是空操作。
	if err := middleware.IssueDashboardSession(c, user, bundle.Session.SID); err != nil {
		logger.LogError(c.Request.Context(), common.LogText("dashboard session cookie save failed (user_id=%d): %v", user.Id, err))
	}
	setAuthNoStore(c)
	recordLoginAudit(user, c)
	data := gin.H{
		"access_token":      bundle.AccessToken,
		"token_type":        bundle.TokenType,
		"access_expires_at": bundle.AccessExpiresAt,
		"session":           bundle.Session,
		"user":              buildSelfUserData(user),
	}
	if c.GetBool(desktopSessionResponseKey) {
		// electron 的 createDashboardSession() 先校验 data.id 才会保存 Cookie，所以桌面
		// 兑换响应在 Bearer 字段之外再平铺一份账号快照（与 /api/desktop-auth/me 同源）。
		for key, value := range desktopUserPayload(user) {
			data[key] = value
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "",
		"success": true,
		"data":    data,
	})
}

// Read the registration and email requirements together so a settings change
// cannot make a single request skip verification and still bind an email.
func passwordRegistrationPolicy() (requireEmail bool, err error) {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	if !common.RegisterEnabled {
		return false, common.NewMessage("New user registration has been disabled by administrator")
	}
	if !common.PasswordRegisterEnabled {
		return false, common.NewMessage("Password registration has been disabled by administrator, please use third-party account verification")
	}
	return common.EmailVerificationEnabled, nil
}

func Register(c *gin.Context) {
	requireEmail, err := passwordRegistrationPolicy()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var user model.User
	if err := common.DecodeJson(c.Request.Body, &user); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	user.Username = strings.TrimSpace(user.Username)
	user.Email = model.NormalizeEmail(user.Email)
	user.Phone = model.NormalizePhone(user.Phone)
	if user.Username == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err := common.Validate.Struct(&user); err != nil {
		common.ApiErrorT(c, "Invalid input {{error}}", map[string]any{"error": err.Error()})
		return
	}
	// 注册方式二选一：手机号验证开启且提交了手机号时走手机方式，
	// 否则回落到邮箱方式（邮件验证开启时邮箱+邮箱码必填）。
	usePhoneMethod := common.PhoneVerificationEnabled && user.Phone != ""
	verifiedEmail := ""
	if requireEmail && !usePhoneMethod {
		if user.Email == "" || user.VerificationCode == "" {
			common.ApiErrorT(c, "Email verification is enabled, please enter email address and verification code")
			return
		}
		if !common.VerifyCodeWithKey(user.Email, user.VerificationCode, common.EmailVerificationPurpose) {
			common.ApiErrorT(c, "Verification code is incorrect or has expired")
			return
		}
		if err := model.EnsureEmailAvailable(user.Email, 0); err != nil {
			if errors.Is(err, model.ErrEmailAlreadyTaken) {
				common.ApiErrorT(c, "Email address is already in use")
				return
			}
			common.ApiErrorT(c, "Database error, please contact the administrator")
			return
		}
		verifiedEmail = user.Email
	}
	if usePhoneMethod {
		if user.VerificationCode == "" {
			common.ApiErrorI18n(c, i18n.MsgUserPhoneVerificationRequired)
			return
		}
		if !common.VerifyCodeWithKey(user.Phone, user.VerificationCode, common.PhoneVerificationPurpose) {
			common.ApiErrorI18n(c, i18n.MsgUserVerificationCodeError)
			return
		}
		if err := model.EnsurePhoneAvailable(user.Phone, 0); err != nil {
			if errors.Is(err, model.ErrPhoneAlreadyTaken) {
				common.ApiErrorI18n(c, i18n.MsgUserPhoneAlreadyTaken)
				return
			}
			common.ApiErrorI18n(c, i18n.MsgDatabaseError)
			return
		}
	}
	exist, err := model.CheckUserExistOrDeleted(user.Username, verifiedEmail)
	if err != nil {
		common.ApiErrorT(c, "Database error, please contact the administrator")
		common.SysLog(common.LogText("CheckUserExistOrDeleted error: %v", err))
		return
	}
	if exist {
		common.ApiErrorT(c, "Username already exists or has been deleted")
		return
	}
	// Allow correcting a taken username, then claim the code atomically before insertion.
	if requireEmail && !usePhoneMethod && !common.ConsumeCodeWithKey(verifiedEmail, user.VerificationCode, common.EmailVerificationPurpose) {
		common.ApiErrorT(c, "Verification code is incorrect or has expired")
		return
	}
	affCode := user.AffCode // this code is the inviter's code, not the user's own code
	inviterId, _ := model.GetUserIdByAffCode(affCode)
	// 邀请码：注册时原子消费，把新用户绑定到码归属的代理商。码本身不带折扣、不发佣金，
	// 因此不改 InviterId、不触发 aff 奖励；绑定后该用户能调哪些模型、能享多少折扣，
	// 全由代理商的授权配置与其为成员单独设置的按模型折扣决定。
	// 归属管理员的码只做引流记录，agentId 保持 0（不受模型白名单限制）。
	var consumedInviteCode *model.InviteCode
	agentId := 0
	if code := strings.TrimSpace(user.InviteCode); code != "" {
		ic, consumeErr := model.ConsumeInviteCode(code)
		if consumeErr != nil {
			respondInviteCodeError(c, consumeErr)
			return
		}
		consumedInviteCode = ic
		if ic.OwnerType == model.OwnerTypeAgent {
			// 存 agents 表主键而不是 user_id：它才是 DeleteAgent 解绑与
			// InvalidateAgentMembersCache 失效缓存所用的同一个键。
			if agent, agentErr := model.GetAgentByUserId(ic.OwnerUserId); agentErr != nil {
				// 码还挂在一个已被删除的代理商名下：不阻断注册，按无归属处理并回滚码次数。
				// 否则用户会被绑到一个不存在的代理，白名单只能永远 fail-open。
				common.SysLog(fmt.Sprintf("invite code %s references missing agent (owner user %d): %s", ic.Code, ic.OwnerUserId, agentErr.Error()))
				model.ReleaseInviteCode(ic.Id)
				consumedInviteCode = nil
			} else {
				agentId = agent.Id
			}
		}
	}
	cleanUser := model.User{
		Username:    user.Username,
		Password:    user.Password,
		Email:       verifiedEmail,
		DisplayName: user.Username,
		InviterId:   inviterId,
		Role:        common.RoleCommonUser, // 明确设置角色为普通用户
		AgentId:     agentId,
	}
	// 邀请人在企业内时，新用户继承企业归属与分组并登记为普通成员。
	// 邀请裂变是企业扩员的主要来源；成员登记失败只记日志，不阻断注册。
	inviterOrgId := 0
	if inviterId > 0 {
		if inviterOrg, inviterMember, orgErr := model.GetActiveOrganizationForUser(inviterId); orgErr != nil {
			common.SysLog(fmt.Sprintf("failed to load inviter organization for user %d: %s", inviterId, orgErr.Error()))
		} else if inviterOrg != nil && inviterMember != nil {
			inviterOrgId = inviterOrg.Id
			cleanUser.OrgId = inviterOrg.Id
			cleanUser.Group = inviterOrg.Group
		}
	}
	if usePhoneMethod {
		cleanUser.Phone = user.Phone
	}
	if err := cleanUser.Insert(inviterId); err != nil {
		// 注册失败，补偿回滚已消费的邀请码次数，避免占用名额。
		if consumedInviteCode != nil {
			model.ReleaseInviteCode(consumedInviteCode.Id)
		}
		if errors.Is(err, model.ErrEmailAlreadyTaken) {
			common.ApiErrorT(c, "Email address is already in use")
			return
		}
		if errors.Is(err, model.ErrPhoneAlreadyTaken) {
			common.ApiErrorI18n(c, i18n.MsgUserPhoneAlreadyTaken)
			return
		}
		common.ApiError(c, err)
		return
	}

	// 获取插入后的用户ID
	var insertedUser model.User
	if err := model.DB.Where("username = ?", cleanUser.Username).First(&insertedUser).Error; err != nil {
		common.ApiErrorT(c, "User registration failed or user ID retrieval failed")
		return
	}
	// 补登成员记录：User.OrgId 只是归属快照，鉴权与计费均以 org_members 为准
	if inviterOrgId > 0 {
		if err := model.AddOrgMember(&model.OrgMember{
			OrgId:   inviterOrgId,
			UserId:  insertedUser.Id,
			OrgRole: model.OrgRoleMember,
		}); err != nil {
			common.SysLog(fmt.Sprintf("failed to attach new user %d to organization %d: %s", insertedUser.Id, inviterOrgId, err.Error()))
			// 成员记录没登记上就同步撤掉快照：留着 org_id 会让用户归属一个
			// org_members 里查无此人的企业——企业侧看不到这个成员，他却按企业分组走量。
			if rbErr := model.DB.Model(&model.User{}).Where("id = ?", insertedUser.Id).
				Updates(map[string]interface{}{"org_id": 0, "group": model.DefaultUserGroup}).Error; rbErr != nil {
				common.SysLog(fmt.Sprintf("failed to clear organization snapshot for new user %d: %s", insertedUser.Id, rbErr.Error()))
			}
			if cacheErr := model.InvalidateUserCache(insertedUser.Id); cacheErr != nil {
				common.SysLog(fmt.Sprintf("failed to invalidate user cache for new user %d: %s", insertedUser.Id, cacheErr.Error()))
			}
		}
	}
	// 生成默认令牌
	if constant.GenerateDefaultToken {
		key, err := common.GenerateKey()
		if err != nil {
			common.ApiErrorT(c, "Failed to generate default token")
			common.SysLog(common.LogText("failed to generate token key: %s", err.Error()))
			return
		}
		// 生成默认令牌
		token := model.Token{
			UserId:             insertedUser.Id, // 使用插入后的用户ID
			Name:               i18n.T(c, i18n.MsgUserDefaultTokenName, map[string]any{"Username": cleanUser.Username}),
			Key:                key,
			CreatedTime:        common.GetTimestamp(),
			AccessedTime:       common.GetTimestamp(),
			ExpiredTime:        -1,                            // 永不过期
			RemainQuota:        500000 * common.MicroPerQuota, // 示例额度
			UnlimitedQuota:     true,
			ModelLimitsEnabled: false,
		}
		token.AllowUserQuotaQuery = true
		if setting.DefaultUseAutoGroup {
			token.Group = "auto"
		}
		if err := token.Insert(); err != nil {
			common.ApiErrorT(c, "Failed to create default token")
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

// respondInviteCodeError 把邀请码类型化错误映射为 i18n 响应。
func respondInviteCodeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrInviteCodeNotFound):
		common.ApiErrorI18n(c, i18n.MsgInviteCodeNotFound)
	case errors.Is(err, model.ErrInviteCodeDisabled):
		common.ApiErrorI18n(c, i18n.MsgInviteCodeDisabled)
	case errors.Is(err, model.ErrInviteCodeExpired):
		common.ApiErrorI18n(c, i18n.MsgInviteCodeExpired)
	case errors.Is(err, model.ErrInviteCodeExhausted):
		common.ApiErrorI18n(c, i18n.MsgInviteCodeExhausted)
	default:
		common.ApiError(c, err)
	}
}

func GetAllUsers(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	sortOptions := model.NewUserSortOptions(c.Query("sort_by"), c.Query("sort_order"))
	users, total, err := model.GetAllUsers(pageInfo, sortOptions)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(users)

	common.ApiSuccess(c, pageInfo)
	return
}

func SearchUsers(c *gin.Context) {
	keyword := c.Query("keyword")
	group := c.Query("group")
	// 归属筛选：agent 命中代理商名下的人与其名下企业的成员，org 只命中该企业的成员。
	agentKeyword := c.Query("agent")
	orgKeyword := c.Query("org")
	var role *int
	if roleStr := c.Query("role"); roleStr != "" {
		if parsed, err := strconv.Atoi(roleStr); err == nil {
			role = &parsed
		}
	}
	var status *int
	if statusStr := c.Query("status"); statusStr != "" {
		if parsed, err := strconv.Atoi(statusStr); err == nil {
			status = &parsed
		}
	}
	pageInfo := common.GetPageQuery(c)
	sortOptions := model.NewUserSortOptions(c.Query("sort_by"), c.Query("sort_order"))
	users, total, err := model.SearchUsers(keyword, group, role, status, agentKeyword, orgKeyword, pageInfo.GetStartIdx(), pageInfo.GetPageSize(), sortOptions)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(users)
	common.ApiSuccess(c, pageInfo)
	return
}

func canManageTargetRole(myRole int, targetRole int) bool {
	return myRole == common.RoleRootUser || myRole > targetRole
}

func GetUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	myRole := c.GetInt("role")
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorT(c, "No permission to access users of same or higher level")
		return
	}
	user.AdminPermissions = authz.Capabilities(user.Id, user.Role)
	if attachErr := model.AttachCouponQuotaUsed([]*model.User{user}); attachErr != nil {
		common.SysError("failed to attach coupon quota used: " + attachErr.Error())
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    user,
	})
	return
}

type TransferAffQuotaRequest struct {
	Quota int64 `json:"quota" binding:"required"`
}

func TransferAffQuota(c *gin.Context) {
	if !requirePaymentCompliance(c) {
		return
	}

	id := c.GetInt("id")
	user, err := model.GetUserById(id, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	tran := TransferAffQuotaRequest{}
	if err := c.ShouldBindJSON(&tran); err != nil {
		common.ApiError(c, err)
		return
	}
	err = user.TransferAffQuotaToQuota(tran.Quota)
	var message *common.Message
	if errors.As(err, &message) {
		common.ApiError(c, err)
		return
	}
	if err != nil {
		common.ApiErrorT(c, "Transfer failed {{error}}", map[string]any{"error": err.Error()})
		return
	}
	common.ApiSuccessT(c, "Transfer successful", nil)
}

func GetAffCode(c *gin.Context) {
	id := c.GetInt("id")
	user, err := model.GetUserById(id, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if user.AffCode == "" {
		user.AffCode = common.GetRandomString(4)
		if err := user.Update(false); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    user.AffCode,
	})
	return
}

func GetSelf(c *gin.Context) {
	id := c.GetInt("id")
	userRole := c.GetInt("role")
	user, err := model.GetSelfUserById(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	responseData := buildSelfUserData(user)
	// The authenticated role is loaded from GetUserCache. It should equal the
	// row role, but use it for capabilities so GetSelf and login/refresh remain
	// consistent with the authorization decision made for this request.
	permissions := calculateUserPermissions(userRole)
	permissions["admin_permissions"] = authz.Capabilities(id, userRole)
	responseData["permissions"] = permissions

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    responseData,
	})
	return
}

// buildSelfUserData is the single safe dashboard-user DTO used by GetSelf,
// login and refresh. It intentionally excludes password, management PAT and
// administrator-only remarks.
func buildSelfUserData(user *model.User) map[string]any {
	userSetting := user.GetSetting()

	// 企业（组织）上下文：前端据此决定是否展示"组织"入口以及是否按企业管理员渲染。
	// 无企业时下发 org_id=0，不是错误状态。
	orgId := 0
	orgName := ""
	orgRole := ""
	// 成员子额度随 self 下发：前端创作功能门禁据此判断企业代付来源，
	// 个人余额为 0 但子额度不限（limit<=0）或仍有剩余时不应拦截。
	var orgQuotaLimit int64
	var orgQuotaUsed int64
	if org, member, orgErr := model.GetActiveOrganizationForUser(user.Id); orgErr != nil {
		common.SysLog(fmt.Sprintf("failed to load organization context for user %d: %s", user.Id, orgErr.Error()))
	} else if org != nil && member != nil {
		orgId = org.Id
		orgName = org.DisplayName
		if orgName == "" {
			orgName = org.Name
		}
		orgRole = member.OrgRole
		orgQuotaLimit = member.QuotaLimit
		orgQuotaUsed = member.QuotaUsed
	}

	// 代理商身份：前端据此决定是否展示"代理商控制台"入口（按 is_agent 而非角色 gating），
	// 并拿到自己的授权配置（授权模型清单 + 每模型折扣下限）用于成员折扣编辑器。
	// 仅启用状态的代理商才算数；查不到或已禁用一律按普通用户处理，不阻断。
	isAgent := false
	agentModelDiscounts := map[string]float64{}
	agentMenuVisibility := []string{}
	if agent, agentErr := model.GetAgentByUserId(user.Id); agentErr == nil && agent != nil && agent.Status == model.AgentStatusEnabled {
		isAgent = true
		if floors := agent.ModelFloors(); floors != nil {
			agentModelDiscounts = model.FilterDiscountsToOnlineModels(floors)
		}
		agentMenuVisibility = agent.MenuVisibilityList
	}

	// 本人按模型折扣明细：个人资料页徽章按模型列出自己的折扣，仅下发给本人。
	// 无折扣时下发空对象，前端据此隐藏徽章。
	selfModelDiscounts := model.FilterDiscountsToOnlineModels(common.ParseModelDiscounts(user.ModelDiscounts))

	// 构建响应数据，包含用户信息和权限
	if attachErr := model.AttachCouponQuotaUsed([]*model.User{user}); attachErr != nil {
		common.SysError("failed to attach coupon quota used: " + attachErr.Error())
	}
	permissions := calculateUserPermissions(user.Role)
	permissions["admin_permissions"] = authz.Capabilities(user.Id, user.Role)
	return map[string]any{
		"id":                         user.Id,
		"username":                   user.Username,
		"display_name":               user.DisplayName,
		"has_password":               user.HasPassword,
		"role":                       user.Role,
		"status":                     user.Status,
		"email":                      user.Email,
		"github_id":                  user.GitHubId,
		"discord_id":                 user.DiscordId,
		"oidc_id":                    user.OidcId,
		"wechat_id":                  user.WeChatId,
		"telegram_id":                user.TelegramId,
		"group":                      user.Group,
		"quota":                      user.Quota,
		"used_quota":                 user.UsedQuota,
		"request_count":              user.RequestCount,
		"subscription_request_count": user.SubscriptionRequestCount,
		"aff_code":                   user.AffCode,
		"aff_count":                  user.AffCount,
		"aff_quota":                  user.AffQuota,
		"aff_history_quota":          user.AffHistoryQuota,
		"inviter_id":                 user.InviterId,
		"linux_do_id":                user.LinuxDOId,
		"setting":                    user.Setting,
		"stripe_customer":            user.StripeCustomer,
		"sidebar_modules":            userSetting.SidebarModules, // 正确提取sidebar_modules字段
		"permissions":                permissions,                // 新增权限字段
		"org_id":                     orgId,
		"org_name":                   orgName,
		"org_role":                   orgRole,
		"org_quota_limit":            orgQuotaLimit,
		"org_quota_used":             orgQuotaUsed,
		"coupon_quota_used":          user.CouponQuotaUsed,
		// has_model_discount 仅告知本人“是否配有模型折扣”，前端据此决定使用日志
		// 原价/折扣两列是否默认显示。
		"has_model_discount": common.HasEffectiveModelDiscount(selfModelDiscounts),
		// model_discounts 是本人按模型折扣明细 {模型名: 付费倍率}，供个人资料页
		// 徽章展示；他人视角的接口不下发该字段。
		"model_discounts": selfModelDiscounts,
		"is_agent":        isAgent,
		// agent_model_discounts 是本人作为代理商的授权配置 {模型名: 折扣下限}，
		// 非代理商时为空对象。前端用它约束「成员折扣编辑器」的模型下拉与百分比下限。
		"agent_model_discounts": agentModelDiscounts,
		// agent_menu_visibility 是本人作为代理商被允许在侧栏看到的功能菜单键集合，
		// 空数组表示全部隐藏（代理商默认只发展客户）。非代理商恒为空数组，前端据此不隐藏任何菜单。
		"agent_menu_visibility": agentMenuVisibility,
	}
}

// 计算用户权限的辅助函数
func calculateUserPermissions(userRole int) map[string]any {
	permissions := map[string]any{}

	// 根据用户角色计算权限
	if userRole == common.RoleRootUser {
		// 超级管理员不需要边栏设置功能
		permissions["sidebar_settings"] = false
		permissions["sidebar_modules"] = map[string]any{}
	} else if userRole == common.RoleAdminUser {
		// 管理员可以设置边栏，但不包含系统设置功能
		permissions["sidebar_settings"] = true
		permissions["sidebar_modules"] = map[string]any{
			"admin": map[string]any{
				"setting": false, // 管理员不能访问系统设置
			},
		}
	} else if userRole == common.RoleUserManager {
		// 用户管理员（运营）：边栏仅开放用户管理入口
		permissions["sidebar_settings"] = true
		permissions["sidebar_modules"] = map[string]interface{}{
			"admin": map[string]interface{}{
				"enabled":      true,
				"channel":      false,
				"models":       false,
				"redemption":   false,
				"user":         true,
				"organization": false,
				"setting":      false,
				"subscription": false,
				"log":          false,
			},
		}
	} else {
		// 普通用户只能设置个人功能，不包含管理员区域
		permissions["sidebar_settings"] = true
		permissions["sidebar_modules"] = map[string]any{
			"admin": false, // 普通用户不能访问管理员区域
		}
	}

	return permissions
}

// 根据用户角色生成默认的边栏配置
func generateDefaultSidebarConfig(userRole int) string {
	defaultConfig := map[string]any{}

	// 聊天区域 - 所有用户都可以访问
	defaultConfig["chat"] = map[string]any{
		"enabled":    true,
		"playground": true,
		"chat":       true,
		"prompt":     true,
	}

	// 控制台区域 - 所有用户都可以访问
	defaultConfig["console"] = map[string]any{
		"enabled":    true,
		"detail":     true,
		"token":      true,
		"log":        true,
		"midjourney": true,
		"task":       true,
	}

	// 个人中心区域 - 所有用户都可以访问
	defaultConfig["personal"] = map[string]any{
		"enabled":      true,
		"topup":        true,
		"personal":     true,
		"organization": true,
	}

	// 管理员区域 - 根据角色决定
	if userRole == common.RoleAdminUser {
		// 管理员可以访问管理员区域，但不能访问系统设置
		defaultConfig["admin"] = map[string]any{
			"enabled":      true,
			"channel":      true,
			"models":       true,
			"redemption":   true,
			"user":         true,
			"organization": true,
			"setting":      false, // 管理员不能访问系统设置
		}
	} else if userRole == common.RoleUserManager {
		// 用户管理员（运营）：仅开放用户管理入口
		defaultConfig["admin"] = map[string]any{
			"enabled":      true,
			"channel":      false,
			"models":       false,
			"redemption":   false,
			"user":         true,
			"organization": false,
			"setting":      false,
			"subscription": false,
			"log":          false,
		}
	} else if userRole == common.RoleRootUser {
		// 超级管理员可以访问所有功能
		defaultConfig["admin"] = map[string]any{
			"enabled":      true,
			"channel":      true,
			"models":       true,
			"redemption":   true,
			"user":         true,
			"organization": true,
			"setting":      true,
		}
	}
	// 普通用户不包含admin区域

	// 转换为JSON字符串
	configBytes, err := common.Marshal(defaultConfig)
	if err != nil {
		common.SysLog(common.LogText("failed to generate the default sidebar config: %s", err.Error()))
		return ""
	}

	return string(configBytes)
}

func GetUserModels(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		id = c.GetInt("id")
	}
	user, err := model.GetUserCache(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// 代理商授权模型白名单：取**目标用户**的快照而不是当前请求者的上下文，
	// 否则管理员代查成员可用模型时会看到自己的白名单。
	// 过滤后的结果与分发层的拦截口径一致，避免“列表里能选、调用却 403”。
	allowed := model.ResolveAllowedModels(user.AgentId, user.AllowedModels)
	groups := service.GetUserUsableGroups(user.Group)
	group := c.Query("group")
	var groupsToQuery []string
	switch {
	case group == "":
		for g := range groups {
			groupsToQuery = append(groupsToQuery, g)
		}
	case group == "auto":
		if _, ok := groups[group]; ok {
			groupsToQuery = service.GetUserAutoGroup(user.Group)
		}
	default:
		if _, ok := groups[group]; ok {
			groupsToQuery = []string{group}
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    allowed.Filter(service.GetGroupsEnabledModels(groupsToQuery)),
	})
}

func UpdateUser(c *gin.Context) {
	var updatedUser model.User
	err := common.DecodeJson(c.Request.Body, &updatedUser)
	if err != nil || updatedUser.Id == 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	updatedUser.Username = strings.TrimSpace(updatedUser.Username)
	if updatedUser.Username == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err := common.Validate.StructExcept(&updatedUser, "Password"); err != nil {
		common.ApiErrorT(c, "Invalid input {{error}}", map[string]any{"error": err.Error()})
		return
	}
	originUser, err := model.GetUserById(updatedUser.Id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	myRole := c.GetInt("role")
	if updatedUser.Role != 0 && updatedUser.Role != originUser.Role {
		// Only super-admin can change user role
		if myRole != common.RoleRootUser {
			common.ApiErrorI18n(c, i18n.MsgAuthInsufficientPrivilege)
			return
		}
		if !common.IsValidateRole(updatedUser.Role) || updatedUser.Role == common.RoleRootUser || updatedUser.Role == common.RoleGuestUser {
			common.ApiErrorI18n(c, i18n.MsgInvalidParams)
			return
		}
	} else {
		updatedUser.Role = originUser.Role
	}
	if !canManageTargetRole(myRole, originUser.Role) {
		common.ApiErrorT(c, "No permission to update users of same or higher permission level")
		return
	}
	updatePassword := updatedUser.Password != ""
	auditParams := map[string]any{
		"username": originUser.Username,
		"id":       updatedUser.Id,
	}
	// Resetting a password or rewriting the admin permission matrix changes what
	// the managed account can do or who can sign in to it.
	if updatePassword || updatedUser.AdminPermissions != nil {
		authorization := requireAdminUserProof(c, service.VerificationScopeAdminUserUpdate, service.AdminUserContext{UserID: updatedUser.Id})
		if authorization == nil {
			return
		}
		auditParams["verification_method"] = authorization.Method
		auditParams["password_reset"] = updatePassword
		auditParams["admin_permissions_updated"] = updatedUser.AdminPermissions != nil
	}
	authzTouched := false
	if err := model.DB.Transaction(func(tx *gorm.DB) error {
		if err := updatedUser.EditWithTx(tx, updatePassword); err != nil {
			return err
		}
		touched, err := updateAdminPermissionsForUserInTx(c, tx, updatedUser.Id, updatedUser.Role, updatedUser.AdminPermissions)
		authzTouched = touched
		return err
	}); err != nil {
		common.ApiError(c, err)
		return
	}
	// 管理员重置在外层事务提交后通知，回滚不撤销登录。
	if updatePassword {
		common.NotifyYunControlPasswordChanged(updatedUser.Id)
	}

	if authzTouched {
		if err := authz.ReloadPolicyAndBroadcast(); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	if updatedUser.AuthVersion > originUser.AuthVersion {
		if _, err := model.RevokeAllUserSessions(updatedUser.Id, "admin_user_update"); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	if err := model.PublishUserAuthCache(updatedUser.Id); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, updatedUser.Id, "user.update", auditParams)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func AdminClearUserBinding(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}

	bindingType := strings.ToLower(strings.TrimSpace(c.Param("binding_type")))
	if bindingType == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}

	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	myRole := c.GetInt("role")
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorT(c, "No permission to access users of same or higher level")
		return
	}
	authorization := requireAdminUserProof(c, service.VerificationScopeAdminUserBindingClear, service.AdminUserBindingContext{UserID: user.Id, BindingType: bindingType})
	if authorization == nil {
		return
	}

	if err := user.ClearBinding(bindingType); err != nil {
		common.ApiError(c, err)
		return
	}

	recordManageAuditFor(c, user.Id, "user.binding_clear", map[string]any{
		"bindingType":         bindingType,
		"username":            user.Username,
		"verification_method": authorization.Method,
	})

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "success",
	})
}

type adminBindUserEmailRequest struct {
	Email string `json:"email"`
}

// AdminBindUserEmail 管理员为未绑定邮箱的账号（如管理员代创建的账号）补绑邮箱。
// 已绑定的账号直接拒绝：邮箱是登录与找回密码的凭据，静默改写等于接管账号。
func AdminBindUserEmail(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	var req adminBindUserEmailRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	email := model.NormalizeEmail(req.Email)
	if err := common.Validate.Var(email, "required,email"); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !canManageTargetRole(c.GetInt("role"), user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return
	}
	if user.Email != "" {
		common.ApiErrorI18n(c, i18n.MsgUserEmailAlreadyBound)
		return
	}
	if err := model.BindEmailToUser(user, email); err != nil {
		if errors.Is(err, model.ErrEmailAlreadyTaken) {
			common.ApiErrorI18n(c, i18n.MsgUserEmailAlreadyTaken)
			return
		}
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, user.Id, "user.email_bind", map[string]interface{}{
		"username": user.Username,
		"email":    email,
	})
	common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, nil)
}

type adminBindUserAgentRequest struct {
	// AgentId 是 agents 表主键，0 表示解绑（恢复全模型访问、不再受白名单约束）。
	AgentId int `json:"agent_id"`
}

// AdminBindUserAgent 管理员把用户绑定到代理商（agent_id），或传 0 解绑。
// 绑定等价于该用户用代理商邀请码注册：成为其成员、受授权模型白名单约束、
// 享受代理商为其配置的按模型折扣。agent_id 是权限字段，故只走此专用端点，
// 不并入通用 UpdateUser，避免用户自行 PUT agent_id=0 绕开白名单。
func AdminBindUserAgent(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	var req adminBindUserAgentRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	if req.AgentId < 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !canManageTargetRole(c.GetInt("role"), user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionSameLevel)
		return
	}
	// 绑定到具体代理商时校验其存在且启用；解绑（0）无需校验。
	// 与注册消费邀请码不同：那里码已隐含一个有效代理商，这里是管理员直接指定 agent_id。
	if req.AgentId > 0 {
		agent, agentErr := model.GetAgentById(req.AgentId)
		if agentErr != nil {
			if errors.Is(agentErr, model.ErrAgentNotFound) {
				common.ApiErrorI18n(c, i18n.MsgAgentNotFound)
				return
			}
			common.ApiError(c, agentErr)
			return
		}
		if agent.Status != model.AgentStatusEnabled {
			common.ApiErrorI18n(c, i18n.MsgAgentDisabled)
			return
		}
	}
	if err := model.SetUserAgentBinding(user.Id, req.AgentId); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, user.Id, "user.agent_bind", map[string]interface{}{
		"username": user.Username,
		"agent_id": req.AgentId,
	})
	common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, nil)
}

func UpdateSelf(c *gin.Context) {
	var requestData map[string]any
	if err := common.DecodeJson(c.Request.Body, &requestData); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}

	passwordRequested := false
	if value, exists := requestData["password"]; exists && value != nil {
		password, isString := value.(string)
		passwordRequested = !isString || password != ""
	}
	succeeded, notificationFailed := false, false
	if passwordRequested {
		defer func() {
			recordUserSecurityAudit(c, c.GetInt("id"), "user.password_change", map[string]any{"success": succeeded, "notification_failed": notificationFailed})
		}()
	}
	// 检查是否是用户设置更新请求 (sidebar_modules 或 language)
	if sidebarModules, sidebarExists := requestData["sidebar_modules"]; sidebarExists && !passwordRequested {
		userId := c.GetInt("id")
		user, err := model.GetUserById(userId, false)
		if err != nil {
			common.ApiError(c, err)
			return
		}

		// 获取当前用户设置
		currentSetting := user.GetSetting()

		// 更新sidebar_modules字段
		if sidebarModulesStr, ok := sidebarModules.(string); ok {
			currentSetting.SidebarModules = sidebarModulesStr
		}

		if err := model.UpdateUserSetting(user.Id, currentSetting); err != nil {
			common.ApiErrorT(c, "Update failed")
			return
		}

		common.ApiSuccessT(c, "Update successful", nil)
		return
	}

	// 检查是否是语言偏好更新请求
	if language, langExists := requestData["language"]; langExists && !passwordRequested {
		userId := c.GetInt("id")
		user, err := model.GetUserById(userId, false)
		if err != nil {
			common.ApiError(c, err)
			return
		}

		// 获取当前用户设置
		currentSetting := user.GetSetting()

		// 更新language字段
		if langStr, ok := language.(string); ok {
			currentSetting.Language = langStr
		}

		if err := model.UpdateUserSetting(user.Id, currentSetting); err != nil {
			common.ApiErrorT(c, "Update failed")
			return
		}

		common.ApiSuccessT(c, "Update successful", nil)
		return
	}

	// 原有的用户信息更新逻辑
	var user model.User
	requestDataBytes, err := common.Marshal(requestData)
	if err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err = common.Unmarshal(requestDataBytes, &user); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}

	if err := common.Validate.StructExcept(&user, "Password"); err != nil {
		common.ApiErrorT(c, "Invalid input")
		return
	}

	cleanUser := model.User{
		Id:          c.GetInt("id"),
		Username:    user.Username,
		Password:    user.Password,
		DisplayName: user.DisplayName,
	}
	if user.Password != "" {
		identity, ok := middleware.GetStepUpIdentity(c)
		if !ok {
			writeSecurityOperationError(c, service.ErrAuthTokenInvalid)
			return
		}
		current, err := model.GetUserById(identity.UserID, true)
		if err != nil {
			writeSecurityOperationError(c, err)
			return
		}
		firstPassword := current.Password == ""
		scope := service.VerificationScopePasswordChange
		if firstPassword {
			scope = service.VerificationScopePasswordSet
		}
		if middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: scope}) == nil {
			return
		}
		cleanUser.OriginalPassword = user.OriginalPassword
		if err := model.ChangeUserPassword(identity, &cleanUser, firstPassword); err != nil {
			writeSecurityOperationError(c, err)
			return
		}
		succeeded = true
		notificationFailed = service.NotifyAccountSecurityChange(service.AccountMailLanguage(c, current.Id), current.Email, i18n.MsgSecurityEventPasswordUpdated) != nil
		if err := model.PublishUserAuthCache(cleanUser.Id); err != nil {
			writeSecurityOperationError(c, err)
			return
		}
		bundle, err := service.AdvanceCurrentSessionToUserVersion(identity, "password_changed")
		if err != nil {
			writeSecurityOperationError(c, err)
			return
		}
		data := authRotationData(bundle)
		data["has_password"] = true
		data["notification_warning"] = notificationFailed
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
			"data":    data,
		})
		return
	}
	if err := cleanUser.Update(false); err != nil {
		common.ApiError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
	return
}

func DeleteUser(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	originUser, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	myRole := c.GetInt("role")
	if myRole <= originUser.Role {
		common.ApiErrorT(c, "No permission to update users of same or higher permission level")
		return
	}
	authorization := requireAdminUserProof(c, service.VerificationScopeAdminUserDelete, service.AdminUserContext{UserID: originUser.Id})
	if authorization == nil {
		return
	}
	revokedAccessTokens, err := model.HardDeleteUserById(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, originUser.Id, "user.delete", map[string]any{
		"username":              originUser.Username,
		"id":                    originUser.Id,
		"verification_method":   authorization.Method,
		"revoked_access_tokens": revokedAccessTokens,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

// maxTokenRate 是 token 费率（计费倍率）的上限，同时约束折扣分子/分母各自的取值，防止异常放大。
const maxTokenRate = 100

// ceilTokenRate 把费率向上取整到 2 位小数（分），保证计费倍率只增不减，避免因截断/四舍五入而少收（扩损）。
// 先按 1e-9 容差把浮点噪声吸附到最近整数，避免 1.16 这类本就是两位小数的值因 1.16*100=116.000…1 被误进位成 1.17。
func ceilTokenRate(rate float64) float64 {
	scaled := rate * 100
	if rounded := math.Round(scaled); math.Abs(scaled-rounded) < 1e-9 {
		scaled = rounded
	}
	return math.Ceil(scaled) / 100
}

// resolveTokenRateFromDiscounts 由客户期望折扣（分母）与渠道采购折扣（分子）计算 token 费率。
// 费率 = 渠道采购折扣 / 客户期望折扣；结果向上取整到 2 位小数。
// 两者皆为 0 表示清除费率（返回 0）；其余情况要求两者均为有限正数、各自不超上限，且费率落在 (0, maxTokenRate]。
func resolveTokenRateFromDiscounts(expected, purchase float64) (float64, bool) {
	for _, v := range []float64{expected, purchase} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > maxTokenRate {
			return 0, false
		}
	}
	if expected == 0 && purchase == 0 {
		return 0, true // 清除费率
	}
	if expected == 0 || purchase == 0 {
		return 0, false // 单边为 0：分母（客户期望折扣）为 0 无意义，分子为 0 会把费率清零
	}
	rate := ceilTokenRate(purchase / expected)
	if rate <= 0 || rate > maxTokenRate {
		return 0, false
	}
	return rate, true
}

// UpdateUserTokenRate 管理员设置用户 token 消耗费率（接收客户期望折扣/渠道采购折扣，服务端算 rate=采购折扣/期望折扣；两者皆 0 表示清除恢复默认 1.0 倍）。
// Only admin user can do this.
func UpdateUserTokenRate(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	var req struct {
		ExpectedDiscount float64 `json:"expected_discount"`
		PurchaseDiscount float64 `json:"purchase_discount"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	rate, ok := resolveTokenRateFromDiscounts(req.ExpectedDiscount, req.PurchaseDiscount)
	if !ok {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserNotExists)
		return
	}
	myRole := c.GetInt("role")
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionHigherLevel)
		return
	}
	if err := model.UpdateUserTokenRate(id, rate, req.ExpectedDiscount, req.PurchaseDiscount); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAuditFor(c, id, "user.token_rate", map[string]interface{}{
		"token_rate":        rate,
		"expected_discount": req.ExpectedDiscount,
		"purchase_discount": req.PurchaseDiscount,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
}

// GetUserModelDiscounts 返回指定用户的按模型折扣（仅管理员）。
func GetUserModelDiscounts(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserNotExists)
		return
	}
	if !canManageTargetRole(c.GetInt("role"), user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionHigherLevel)
		return
	}

	discounts := model.FilterDiscountsToOnlineModels(common.ParseModelDiscounts(user.ModelDiscounts))
	templateId, err := model.GetUserDiscountTemplateId(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"discounts": discounts, "template_id": templateId})
}

// UpdateUserModelDiscounts 保存指定用户的按模型折扣（仅管理员）。
// 提交空对象视为清空折扣（恢复原价）。折扣仅影响钱包扣费，不影响订阅抵扣与充值赠送。
func UpdateUserModelDiscounts(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	var req struct {
		Discounts  map[string]float64 `json:"discounts"`
		TemplateId int                `json:"template_id"`
	}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorI18n(c, i18n.MsgInvalidParams)
		return
	}
	normalized, err := common.NormalizeModelDiscounts(req.Discounts)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	user, err := model.GetUserById(id, false)
	if err != nil {
		common.ApiErrorI18n(c, i18n.MsgUserNotExists)
		return
	}
	if !canManageTargetRole(c.GetInt("role"), user.Role) {
		common.ApiErrorI18n(c, i18n.MsgUserNoPermissionHigherLevel)
		return
	}

	// 空配置落库为空串而非 "{}"，与历史“无折扣”数据一致。
	discountsJSON := ""
	if len(normalized) > 0 {
		payload, err := common.Marshal(normalized)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		discountsJSON = string(payload)
	}
	// 套用未改动的模板以模板当前折扣为准并建立关联；否则按提交值保存并解除全部关联。
	effective := normalized
	linkTemplateId := 0
	if req.TemplateId > 0 {
		template, err := model.GetDiscountTemplateById(req.TemplateId)
		if err != nil {
			common.ApiErrorMsg(c, "折扣模板不存在")
			return
		}
		discountsJSON = template.Discounts
		effective = common.ParseModelDiscounts(template.Discounts)
		linkTemplateId = req.TemplateId
	}
	if err := model.SetUserModelDiscountsWithTemplate(id, discountsJSON, linkTemplateId); err != nil {
		common.ApiError(c, err)
		return
	}

	recordManageAuditFor(c, id, "user.model_discounts", map[string]interface{}{
		"discounts":   effective,
		"template_id": linkTemplateId,
	})
	common.ApiSuccessI18n(c, i18n.MsgUpdateSuccess, gin.H{"discounts": effective, "template_id": linkTemplateId})
}

func DeleteSelf(c *gin.Context) {
	setAuthNoStore(c)
	succeeded := false
	var revokedAccessTokens int64
	defer func() {
		params := map[string]any{"success": succeeded}
		if succeeded {
			params["revoked_access_tokens"] = revokedAccessTokens
		}
		recordUserSecurityAudit(c, c.GetInt("id"), "user.account_delete", params)
	}()
	if middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeAccountDelete}) == nil {
		return
	}
	identity, _ := middleware.GetStepUpIdentity(c)
	var err error
	if revokedAccessTokens, err = model.DeleteUserForSession(identity); err != nil {
		if errors.Is(err, model.ErrCannotDeleteRootUser) {
			common.ApiErrorT(c, "Cannot delete super administrator account")
			return
		}
		writeSecurityOperationError(c, err)
		return
	}
	succeeded = true
	service.ClearRefreshCookie(c)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    gin.H{},
	})
}

func CreateUser(c *gin.Context) {
	var user model.User
	err := common.DecodeJson(c.Request.Body, &user)
	user.Username = strings.TrimSpace(user.Username)
	if err != nil || user.Username == "" || user.Password == "" {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if err := common.Validate.Struct(&user); err != nil {
		common.ApiErrorT(c, "Invalid input {{error}}", map[string]any{"error": err.Error()})
		return
	}
	if !common.IsValidateRole(user.Role) {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if user.DisplayName == "" {
		user.DisplayName = user.Username
	}
	myRole := c.GetInt("role")
	if user.Role >= myRole {
		common.ApiErrorT(c, "Cannot create users with permission level equal to or higher than yourself")
		return
	}
	auditParams := map[string]any{"role": user.Role}
	// Creating an administrator grants privilege just like promoting one.
	if user.Role >= common.RoleAdminUser {
		authorization := requireAdminUserProof(c, service.VerificationScopeAdminUserCreate, service.AdminUserCreateContext{Role: user.Role})
		if authorization == nil {
			return
		}
		auditParams["verification_method"] = authorization.Method
	}
	// Even for admin users, we cannot fully trust them!
	cleanUser := model.User{
		Username:    user.Username,
		Password:    user.Password,
		DisplayName: user.DisplayName,
		Role:        user.Role, // 保持管理员设置的角色
	}
	authzTouched := false
	if err := model.DB.Transaction(func(tx *gorm.DB) error {
		if err := cleanUser.InsertWithTx(tx, 0); err != nil {
			return err
		}
		touched, err := updateAdminPermissionsForUserInTx(c, tx, cleanUser.Id, cleanUser.Role, user.AdminPermissions)
		authzTouched = touched
		return err
	}); err != nil {
		common.ApiError(c, err)
		return
	}
	if authzTouched {
		if err := authz.ReloadPolicyAndBroadcast(); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	cleanUser.FinishInsert(0)

	auditParams["username"] = cleanUser.Username
	recordManageAuditFor(c, cleanUser.Id, "user.create", auditParams)
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
	})
	return
}

func updateAdminPermissionsForUserInTx(c *gin.Context, tx *gorm.DB, userID int, userRole int, permissions map[string]map[string]bool) (bool, error) {
	if permissions == nil {
		if userRole < common.RoleAdminUser && c.GetInt("role") == common.RoleRootUser {
			return true, authz.ClearUserAuthorizationInTx(tx, userID)
		}
		return false, nil
	}
	if c.GetInt("role") != common.RoleRootUser {
		return false, fmt.Errorf("only root can update admin permissions")
	}
	if userRole < common.RoleAdminUser {
		return true, authz.ClearUserAuthorizationInTx(tx, userID)
	}
	return true, authz.SetUserPermissionsInTx(tx, userID, permissions)
}

type ManageRequest struct {
	Id     int    `json:"id"`
	Action string `json:"action"`
	Value  int64  `json:"value"`
	Mode   string `json:"mode"`
	// Mark 是调额时当场选择的资金性质：offline_recharge / offline_refund，
	// 空串 = 测试额度。随审计日志落库，账单中心可事后更正。
	Mark string `json:"mark"`
}

// normalizeQuotaAdjustMark 校验调额模式与资金性质是否自洽：线下充值只能是调增、
// 线下退款只能是调减，覆盖模式不参与外部资金定性。返回空串表示按测试额度记账。
func normalizeQuotaAdjustMark(mode, mark string) (string, error) {
	if mark == "" {
		return "", nil
	}
	switch mode {
	case "add":
		if mark == model.QuotaAdjustMarkOfflineRecharge {
			return mark, nil
		}
	case "subtract":
		if mark == model.QuotaAdjustMarkOfflineRefund {
			return mark, nil
		}
	}
	return "", errors.New("funding mark does not match the adjust mode")
}

// ManageUser Only admin user can do this
func ManageUser(c *gin.Context) {
	var req ManageRequest
	err := common.DecodeJson(c.Request.Body, &req)

	if err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	if req.Action == "add_quota" {
		manageUserQuota(c, req)
		return
	}
	user := model.User{
		Id: req.Id,
	}
	// Fill attributes
	model.DB.Unscoped().Where(&user).First(&user)
	if user.Id == 0 {
		common.ApiErrorT(c, "User does not exist")
		return
	}
	myRole := c.GetInt("role")
	if !canManageTargetRole(myRole, user.Role) {
		common.ApiErrorT(c, "No permission to update users of same or higher permission level")
		return
	}
	// 用户管理员（运营）仅允许启用/禁用/删除；调额、升/降角色等一律拒绝。
	if myRole < common.RoleAdminUser {
		switch req.Action {
		case "enable", "disable", "delete":
		default:
			common.ApiErrorI18n(c, i18n.MsgAuthInsufficientPrivilege)
			return
		}
	}
	switch req.Action {
	case "disable":
		user.Status = common.UserStatusDisabled
		if user.Role == common.RoleRootUser {
			common.ApiErrorT(c, "Cannot disable super administrator user")
			return
		}
	case "enable":
		user.Status = common.UserStatusEnabled
	case "delete":
		if user.Role == common.RoleRootUser {
			common.ApiErrorT(c, "Cannot delete super administrator account")
			return
		}
		authorization := requireAdminUserProof(c, service.VerificationScopeAdminUserDelete, service.AdminUserContext{UserID: user.Id})
		if authorization == nil {
			return
		}
		revokedAccessTokens, err := user.Delete()
		if err != nil {
			common.ApiError(c, err)
			return
		}
		// 删除用户后，强制清理 Redis 中所有该用户令牌的缓存，
		// 避免已缓存的令牌在 TTL 过期前仍能通过 TokenAuth 校验。
		if err := model.InvalidateUserTokensCache(user.Id); err != nil {
			common.SysLog(common.LogText("failed to invalidate tokens cache for user %d: %s", user.Id, err.Error()))
		}
		recordManageAuditFor(c, user.Id, "user.manage", map[string]any{
			"action":                req.Action,
			"username":              user.Username,
			"id":                    user.Id,
			"verification_method":   authorization.Method,
			"revoked_access_tokens": revokedAccessTokens,
		})
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
		})
		return
	case "promote":
		if myRole != common.RoleRootUser {
			common.ApiErrorT(c, "Regular administrators cannot promote other users to administrator")
			return
		}
		if user.Role >= common.RoleAdminUser {
			common.ApiErrorT(c, "This user is already an administrator")
			return
		}
		user.Role = common.RoleAdminUser
	case "demote":
		if user.Role == common.RoleRootUser {
			common.ApiErrorT(c, "Cannot demote super administrator user")
			return
		}
		if user.Role == common.RoleCommonUser {
			common.ApiErrorT(c, "This user is already a common user")
			return
		}
		user.Role = common.RoleCommonUser
	default:
		common.ApiErrorT(c, "Invalid parameters")
		return
	}

	authorization := requireAdminUserProof(c, service.VerificationScopeAdminUserManage, service.AdminUserManageContext{UserID: user.Id, Action: req.Action})
	if authorization == nil {
		return
	}
	if req.Action == "demote" {
		if err := model.DB.Transaction(func(tx *gorm.DB) error {
			if err := user.UpdateWithTx(tx, false); err != nil {
				return err
			}
			return authz.ClearUserAuthorizationInTx(tx, user.Id)
		}); err != nil {
			common.ApiError(c, err)
			return
		}
		if err := authz.ReloadPolicyAndBroadcast(); err != nil {
			common.ApiError(c, err)
			return
		}
		if err := model.PublishUserAuthCache(user.Id); err != nil {
			common.ApiError(c, err)
			return
		}
		if _, err := model.RevokeAllUserSessions(user.Id, "admin_demote"); err != nil {
			common.ApiError(c, err)
			return
		}
	} else {
		if err := user.Update(false); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	// Update/UpdateWithTx has already published the new user hash and revoked
	// browser sessions exactly once. Only PAT/relay token caches still need an
	// explicit invalidation; deleting the user hash here would discard the
	// freshly published auth-version floor.
	if err := model.InvalidateUserTokensCache(user.Id); err != nil {
		common.SysLog(common.LogText("failed to invalidate tokens cache for user %d: %s", user.Id, err.Error()))
	}
	recordManageAuditFor(c, user.Id, "user.manage", map[string]any{
		"action":              req.Action,
		"username":            user.Username,
		"id":                  user.Id,
		"verification_method": authorization.Method,
	})
	clearUser := model.User{
		Role:   user.Role,
		Status: user.Status,
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    clearUser,
	})
	return
}

type topUpRequest struct {
	Key string `json:"key"`
}

var topUpLocks sync.Map
var topUpCreateLock sync.Mutex

type topUpTryLock struct {
	ch chan struct{}
}

func newTopUpTryLock() *topUpTryLock {
	return &topUpTryLock{ch: make(chan struct{}, 1)}
}

func (l *topUpTryLock) TryLock() bool {
	select {
	case l.ch <- struct{}{}:
		return true
	default:
		return false
	}
}

func (l *topUpTryLock) Unlock() {
	select {
	case <-l.ch:
	default:
	}
}

func getTopUpLock(userID int) *topUpTryLock {
	if v, ok := topUpLocks.Load(userID); ok {
		return v.(*topUpTryLock)
	}
	topUpCreateLock.Lock()
	defer topUpCreateLock.Unlock()
	if v, ok := topUpLocks.Load(userID); ok {
		return v.(*topUpTryLock)
	}
	l := newTopUpTryLock()
	topUpLocks.Store(userID, l)
	return l
}

func TopUp(c *gin.Context) {
	if !operation_setting.IsPaymentComplianceConfirmed() {
		common.ApiErrorT(c, "Payment, redemption, subscription, and invitation reward features are disabled. The administrator must confirm compliance terms before enabling them.")
		return
	}

	id := c.GetInt("id")
	// 企业钱包守卫：禁用个人账户时兑换码不得入个人钱包（子账号永远拦截）
	if denyKey := checkOrgPersonalWalletPermission(id); denyKey != "" {
		common.ApiErrorI18n(c, denyKey)
		return
	}
	lock := getTopUpLock(id)
	if !lock.TryLock() {
		common.ApiErrorT(c, "Top-up is processing, please try again later")
		return
	}
	defer lock.Unlock()
	req := topUpRequest{}
	err := c.ShouldBindJSON(&req)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	quota, err := model.Redeem(req.Key, id)
	if err != nil {
		// 不向用户暴露兑换失败的细分原因，避免攻击者根据错误类型判断兑换码状态。
		common.ApiErrorT(c, "Redemption failed, please try again later")
		logger.LogError(c, common.LogText("failed to redeem key %s for user %d: %s", req.Key, id, err.Error()))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    quota,
	})
}

type UpdateUserSettingRequest struct {
	QuotaWarningType                 string  `json:"notify_type"`
	QuotaWarningThreshold            float64 `json:"quota_warning_threshold"`
	QuotaWarningEnabled              *bool   `json:"quota_warning_enabled,omitempty"`
	WebhookUrl                       string  `json:"webhook_url,omitempty"`
	WebhookSecret                    string  `json:"webhook_secret,omitempty"`
	NotificationEmail                string  `json:"notification_email,omitempty"`
	BarkUrl                          string  `json:"bark_url,omitempty"`
	GotifyUrl                        string  `json:"gotify_url,omitempty"`
	GotifyToken                      string  `json:"gotify_token,omitempty"`
	GotifyPriority                   int     `json:"gotify_priority,omitempty"`
	UpstreamModelUpdateNotifyEnabled *bool   `json:"upstream_model_update_notify_enabled,omitempty"`
	ChannelNotifyEnabled             *bool   `json:"channel_notify_enabled,omitempty"`
	AcceptUnsetModelRatioModel       bool    `json:"accept_unset_model_ratio_model"`
	RecordIpLog                      bool    `json:"record_ip_log"`
}

func UpdateUserSetting(c *gin.Context) {
	var req UpdateUserSettingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}

	// 验证预警类型
	if req.QuotaWarningType != dto.NotifyTypeEmail && req.QuotaWarningType != dto.NotifyTypeWebhook && req.QuotaWarningType != dto.NotifyTypeBark && req.QuotaWarningType != dto.NotifyTypeGotify {
		common.ApiErrorT(c, "Invalid warning type")
		return
	}

	// 验证预警阈值，0 表示使用系统默认阈值
	if req.QuotaWarningThreshold < 0 {
		common.ApiErrorT(c, "Reminder threshold cannot be negative")
		return
	}

	// 如果是webhook类型,验证webhook地址
	if req.QuotaWarningType == dto.NotifyTypeWebhook {
		if req.WebhookUrl == "" {
			common.ApiErrorT(c, "Webhook URL cannot be empty")
			return
		}
		// 验证URL格式
		if _, err := url.ParseRequestURI(req.WebhookUrl); err != nil {
			common.ApiErrorT(c, "Invalid Webhook URL")
			return
		}
	}

	// 如果是邮件类型，验证邮箱地址
	if req.QuotaWarningType == dto.NotifyTypeEmail && req.NotificationEmail != "" {
		// 验证邮箱格式
		if !strings.Contains(req.NotificationEmail, "@") {
			common.ApiErrorT(c, "Invalid email address")
			return
		}
	}

	// 如果是Bark类型，验证Bark URL
	if req.QuotaWarningType == dto.NotifyTypeBark {
		if req.BarkUrl == "" {
			common.ApiErrorT(c, "Bark push URL cannot be empty")
			return
		}
		// 验证URL格式
		if _, err := url.ParseRequestURI(req.BarkUrl); err != nil {
			common.ApiErrorT(c, "Invalid Bark push URL")
			return
		}
		// 检查是否是HTTP或HTTPS
		if !strings.HasPrefix(req.BarkUrl, "https://") && !strings.HasPrefix(req.BarkUrl, "http://") {
			common.ApiErrorT(c, "URL must start with http:// or https://")
			return
		}
	}

	// 如果是Gotify类型，验证Gotify URL和Token
	if req.QuotaWarningType == dto.NotifyTypeGotify {
		if req.GotifyUrl == "" {
			common.ApiErrorT(c, "Gotify server URL cannot be empty")
			return
		}
		if req.GotifyToken == "" {
			common.ApiErrorT(c, "Gotify token cannot be empty")
			return
		}
		// 验证URL格式
		if _, err := url.ParseRequestURI(req.GotifyUrl); err != nil {
			common.ApiErrorT(c, "Invalid Gotify server URL")
			return
		}
		// 检查是否是HTTP或HTTPS
		if !strings.HasPrefix(req.GotifyUrl, "https://") && !strings.HasPrefix(req.GotifyUrl, "http://") {
			common.ApiErrorT(c, "URL must start with http:// or https://")
			return
		}
	}

	userId := c.GetInt("id")
	user, err := model.GetUserById(userId, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// 从已保存的设置出发，语言、侧边栏、扣费策略等不由此表单管理的字段保持不变；
	// 请求未携带的开关也保持原值
	settings := user.GetSetting()
	settings.NotifyType = req.QuotaWarningType
	settings.QuotaWarningThreshold = req.QuotaWarningThreshold
	settings.AcceptUnsetRatioModel = req.AcceptUnsetModelRatioModel
	settings.RecordIpLog = req.RecordIpLog
	if req.QuotaWarningEnabled != nil {
		settings.QuotaWarningEnabled = req.QuotaWarningEnabled
	}
	if user.Role >= common.RoleAdminUser {
		if req.UpstreamModelUpdateNotifyEnabled != nil {
			settings.UpstreamModelUpdateNotifyEnabled = *req.UpstreamModelUpdateNotifyEnabled
		}
		if req.ChannelNotifyEnabled != nil {
			settings.ChannelNotifyEnabled = req.ChannelNotifyEnabled
		}
	}

	// 只保留所选通知方式的配置，其他方式的配置清空
	settings.WebhookUrl, settings.WebhookSecret = "", ""
	settings.NotificationEmail = ""
	settings.BarkUrl = ""
	settings.GotifyUrl, settings.GotifyToken, settings.GotifyPriority = "", "", 0
	switch req.QuotaWarningType {
	case dto.NotifyTypeWebhook:
		settings.WebhookUrl = req.WebhookUrl
		settings.WebhookSecret = req.WebhookSecret
	case dto.NotifyTypeEmail:
		settings.NotificationEmail = req.NotificationEmail
	case dto.NotifyTypeBark:
		settings.BarkUrl = req.BarkUrl
	case dto.NotifyTypeGotify:
		settings.GotifyUrl = req.GotifyUrl
		settings.GotifyToken = req.GotifyToken
		// Gotify优先级范围0-10，超出范围则使用默认值5
		if req.GotifyPriority < 0 || req.GotifyPriority > 10 {
			settings.GotifyPriority = 5
		} else {
			settings.GotifyPriority = req.GotifyPriority
		}
	}

	// 更新用户设置
	if err := model.UpdateUserSetting(user.Id, settings); err != nil {
		common.ApiErrorT(c, "Update failed")
		return
	}

	common.ApiSuccessT(c, "Settings updated", nil)
}
