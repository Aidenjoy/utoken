package model

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const smtpOption = "CreativeSMTPV1"

var (
	ErrSMTPConfig = errors.New("请检查 SMTP 服务器、端口、发件地址及账号授权码")
	ErrSMTPSecret = errors.New("请先为本站配置固定的 CRYPTO_SECRET 或 SESSION_SECRET")
	smtpHost      = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)
)

// SMTPSettings 是超管可读的邮件配置，始终与发信授权码分开传递。
type SMTPSettings struct {
	Revision                         int64
	Server, From, Account, PublicURL string
	Port                             int
	SSL, ForceLogin                  bool
	Source                           string
	HasPassword, Configured          bool
}

// SMTPChange 只接收超管确认的修改，密码留空仅可沿用同一中继、加密模式和账号的凭据。
type SMTPChange struct {
	SMTPSettings
	Password, RequestID    string
	Confirm, ClearPassword bool
}

// smtpRecord 仅用于加密保存配置，禁止直接作为接口响应或审计快照。
type smtpRecord struct {
	SMTPSettings
	Password string
}

// ReadSMTP 每次从本站库读取同一份配置快照，不缓存明文密码，也不连接原站数据库。
func ReadSMTP(ctx context.Context) (SMTPSettings, string, error) {
	if DB == nil {
		return SMTPSettings{}, "", ErrDatabase
	}
	return readSMTP(DB.WithContext(ctx))
}

// readSMTP 优先使用超管保存的加密配置，其次是部署环境，最后兼容本站库已有的原站 SMTP 选项。
// 不跨来源拼接服务器和口令，避免错误地把一套凭据发给另一台服务器。
func readSMTP(tx *gorm.DB) (SMTPSettings, string, error) {
	var rows []Option
	keys := []string{smtpOption, "SMTPServer", "SMTPPort", "SMTPFrom", "SMTPAccount", "SMTPToken",
		"SMTPSSLEnabled", "SMTPStartTLSEnabled", "SMTPForceAuthLogin"}
	if err := tx.Session(&gorm.Session{Logger: logger.Discard}).Where(commonKeyCol+" IN ?", keys).Find(&rows).Error; err != nil {
		return SMTPSettings{}, "", err
	}
	options := make(map[string]string, len(rows))
	for _, row := range rows {
		options[row.Key] = row.Value
	}
	var password string
	cfg := SMTPSettings{Port: 587, Source: "none"}
	switch sealed, exists := options[smtpOption]; {
	case exists:
		plain, err := decryptModelKey(sealed)
		var saved smtpRecord
		if err != nil || common.UnmarshalJsonStr(plain, &saved) != nil || saved.Revision < 1 {
			return SMTPSettings{}, "", ErrDatabase
		}
		cfg, password = saved.SMTPSettings, saved.Password
		cfg.Source = "database"
	case os.Getenv("CANVAS_SMTP_ADDR") != "" || os.Getenv("CANVAS_SMTP_FROM") != "" ||
		os.Getenv("CANVAS_SMTP_USER") != "" || os.Getenv("CANVAS_SMTP_PASSWORD") != "":
		cfg.Source = "environment"
		host, port, _ := net.SplitHostPort(os.Getenv("CANVAS_SMTP_ADDR"))
		cfg.Server, cfg.From = host, os.Getenv("CANVAS_SMTP_FROM")
		if value, err := strconv.Atoi(port); err == nil {
			cfg.Port = value
		} else {
			cfg.Port = -1
		}
		cfg.Account, password = os.Getenv("CANVAS_SMTP_USER"), os.Getenv("CANVAS_SMTP_PASSWORD")
		cfg.SSL = common.GetEnvOrDefaultBool("CANVAS_SMTP_SSL", cfg.Port == 465)
		cfg.ForceLogin = common.GetEnvOrDefaultBool("CANVAS_SMTP_FORCE_LOGIN", false)
	case options["SMTPServer"] != "":
		cfg.Source = "legacy"
		cfg.Server, cfg.From = options["SMTPServer"], options["SMTPFrom"]
		cfg.Account, password = options["SMTPAccount"], options["SMTPToken"]
		if port := options["SMTPPort"]; port != "" {
			cfg.Port, _ = strconv.Atoi(port)
		}
		cfg.SSL = options["SMTPSSLEnabled"] == "true" || cfg.Port == 465 && options["SMTPStartTLSEnabled"] != "true"
		cfg.ForceLogin = options["SMTPForceAuthLogin"] == "true"
	}
	if cfg.Source != "database" {
		cfg.PublicURL = os.Getenv("CANVAS_PUBLIC_URL")
	}
	cfg.prepare(password)
	// 重置站点异常不影响注册发信，也不把含用户信息或查询串的部署地址回显给前端。
	if !cfg.ValidResetURL() {
		cfg.PublicURL = ""
	}
	return cfg, password, nil
}

// prepare 统一旧配置的发件人回退规则和账号校验，派生状态一律由服务端重新计算。
func (s *SMTPSettings) prepare(password string) {
	s.Server = strings.TrimSpace(s.Server)
	s.From, s.Account = strings.TrimSpace(s.From), strings.TrimSpace(s.Account)
	if s.From == "" {
		s.From = s.Account
	}
	// 原站未填授权码时，账号可以仅作为默认发件人，免认证中继无需执行 AUTH。
	if s.Source == "legacy" && password == "" {
		s.Account, s.ForceLogin = "", false
	}
	s.PublicURL = strings.TrimSuffix(strings.TrimSpace(s.PublicURL), "/")
	s.HasPassword = password != ""
	ip := net.ParseIP(s.Server)
	// 隔离环境允许回环占位端口，未知邮箱重置仍按原约定静默返回，不会连接中继。
	validPort := s.Port > 0 && s.Port <= 65535 || s.Port == 0 && s.Source == "environment" && ip.IsLoopback()
	s.Configured = len(s.Server) <= 253 && (ip != nil || smtpHost.MatchString(s.Server)) &&
		validPort && ValidCanvasEmail(s.From) &&
		len(s.Account) <= 320 && !strings.ContainsAny(s.Account, "\r\n\x00") &&
		len(password) <= 2048 && !strings.ContainsAny(password, "\r\n\x00") &&
		(s.Account != "") == s.HasPassword && (!s.ForceLogin || s.HasPassword)
	if s.Source == "database" && (strings.EqualFold(s.Server, "localhost") || ip != nil && !(&common.SSRFProtection{}).IsIPAccessAllowed(ip)) {
		s.Configured = false
	}
}

// ValidResetURL 限制重置链接为可信站点根地址，仅允许隔离的本机邮件模拟器使用回环 HTTP。
func (s SMTPSettings) ValidResetURL() bool {
	u, err := url.Parse(s.PublicURL)
	if err != nil || len(s.PublicURL) > 512 || u.Hostname() == "" || u.User != nil || u.Path != "" ||
		strings.ContainsAny(s.PublicURL, "?#\\") {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && s.Source == "environment" &&
		net.ParseIP(s.Server).IsLoopback() && net.ParseIP(u.Hostname()).IsLoopback()
}

// SaveSMTP 在同一事务中复核超管和版本，保存加密配置并追加不含账号、密码或邮箱的审计记录。
func SaveSMTP(ctx context.Context, actor *User, in SMTPChange) (SMTPSettings, error) {
	if actor == nil || !in.Confirm || !validOperationRequest(in.RequestID, "") {
		return SMTPSettings{}, ErrOperation
	}
	if common.CryptoSecret == "" || os.Getenv("CRYPTO_SECRET") == "" && os.Getenv("SESSION_SECRET") == "" {
		return SMTPSettings{}, ErrSMTPSecret
	}
	err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 步骤1：核对当前版本，端点或账号有变时禁止把旧授权码转交给新中继。
		if err := operationActor(tx, actor, common.RoleRootUser); err != nil {
			return err
		}
		before, oldPassword, err := readSMTP(lockForUpdate(tx))
		if err != nil {
			return err
		}
		if in.Revision != before.Revision {
			return ErrRevision
		}
		if in.ClearPassword {
			if !before.HasPassword || in.Account != "" || in.Password != "" || in.ForceLogin {
				return ErrSMTPConfig
			}
		} else if in.Password == "" && before.HasPassword {
			if in.Server != before.Server || in.Port != before.Port || in.SSL != before.SSL || in.Account != before.Account {
				return ErrSMTPConfig
			}
			in.Password = oldPassword
		}
		in.Source = "database"
		in.prepare(in.Password)
		if !in.Configured || in.PublicURL != "" && !in.ValidResetURL() ||
			in.HasPassword && strings.Contains(in.RequestID, in.Password) {
			return ErrSMTPConfig
		}
		// 步骤2：按当前版本创建或替换整份密文，不改动原站选项。
		in.Revision++
		plain, err := common.Marshal(smtpRecord{in.SMTPSettings, in.Password})
		if err != nil {
			return err
		}
		sealed, err := encryptModelKey(string(plain))
		if err != nil {
			return err
		}
		row := Option{Key: smtpOption, Value: sealed}
		if before.Revision == 0 {
			err = tx.Create(&row).Error
		} else {
			err = tx.Model(&row).Update("value", sealed).Error
		}
		if err != nil {
			return err
		}
		// 步骤3：审计只标记配置版本、来源和凭据变更，绝不记录请求正文。
		after := struct {
			Revision        int64
			PreviousSource  string
			PasswordChanged bool
		}{in.Revision, before.Source, in.Password != oldPassword}
		return auditOperation(tx, actor, "smtp", smtpOption, "", in.RequestID, before.Revision, after)
	})
	if err != nil {
		return SMTPSettings{}, err
	}
	return in.SMTPSettings, nil
}
