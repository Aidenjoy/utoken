// Command compat-auth 只对已初始化的积分库执行授权摘要导入或撤销，不加载 .env，也不读取旧库。
package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// openTarget 只连接显式指定的目标库，SQLite 使用读写已有文件模式。禁止调用会自动建表或创建账户的 InitDB。
func openTarget(dsn string) (*gorm.DB, error) {
	var dialector gorm.Dialector
	switch {
	case strings.HasPrefix(dsn, "sqlite:"):
		path := strings.TrimPrefix(dsn, "sqlite:")
		st, err := os.Stat(path)
		if err != nil || !filepath.IsAbs(path) || !st.Mode().IsRegular() {
			return nil, errors.New("SQLite 必须指定已有数据库的绝对路径")
		}
		file := url.URL{Scheme: "file", Path: path, RawQuery: "mode=rw"}
		dialector = sqlite.Open(file.String())
	case strings.HasPrefix(dsn, "postgres://"), strings.HasPrefix(dsn, "postgresql://"):
		dialector = postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true})
	case dsn != "" && strings.Contains(dsn, "/"):
		if !strings.Contains(dsn, "parseTime=") {
			if strings.Contains(dsn, "?") {
				dsn += "&parseTime=true"
			} else {
				dsn += "?parseTime=true"
			}
		}
		dialector = mysql.Open(dsn)
	default:
		return nil, errors.New("必须明确提供 COMPAT_IMPORT_DSN")
	}
	db, err := gorm.Open(dialector, &gorm.Config{Logger: logger.Discard})
	if err != nil {
		return nil, errors.New("连接目标库失败")
	}
	return db, nil
}

// applyRow 处理一条固定列序的离线授权记录。API 权限必须逐项填写，无限制须用 * 明确授权。
func applyRow(mode string, fields []string) error {
	if mode == "revoke" {
		return model.RevokeCompatCredential(fields[0])
	}
	row := model.CompatCredential{Kind: fields[0], Digest: fields[2]}
	var err error
	row.UtokenUserID, err = strconv.ParseInt(fields[1], 10, 64)
	if err != nil {
		return err
	}
	row.ExpiresAt, err = strconv.ParseInt(fields[3], 10, 64)
	if err != nil {
		return err
	}
	if row.Kind != "api" {
		for _, field := range fields[4:] {
			if field != "" {
				return model.ErrInvalidCredentials
			}
		}
		return model.ImportCompatCredential(row)
	}
	for _, i := range []int{5, 6, 9, 10} {
		if strings.TrimSpace(fields[i]) == "" {
			return model.ErrInvalidCredentials
		}
	}
	tokenID, err := strconv.Atoi(fields[4])
	if err != nil || (fields[8] != "0" && fields[8] != "1") || (fields[11] != "0" && fields[11] != "1") {
		return model.ErrInvalidCredentials
	}
	row.TokenID = &tokenID
	if fields[5] != "legacy" {
		row.KeyType = fields[5]
	}
	if fields[6] != "*" {
		row.ModelLimits = fields[6]
	}
	row.VideoModel = fields[7]
	if fields[8] == "1" {
		row.IsVideo4K = 1
	}
	if fields[9] != "*" {
		row.AllowIPs = fields[9]
	}
	if fields[10] != "*" {
		row.ServiceCode = fields[10]
	}
	row.AllowPoints = fields[11] == "1"
	return model.ImportCompatCredential(row)
}

// run 先读取有限长度的 CSV，随后整批事务写入，避免等待输入时长时间占用数据库事务。
func run(mode string) error {
	expected := []string{"kind", "utoken_user_id", "digest", "expires_at", "token_id", "key_type", "model_limits", "video_model", "is_video_4k", "allow_ips", "service_id", "allow_points"}
	if mode == "revoke" {
		expected = []string{"digest"}
	} else if mode != "import" {
		return errors.New("用法：compat-auth import 或 compat-auth revoke，CSV 由标准输入读取")
	}
	input := &io.LimitedReader{R: os.Stdin, N: 16 << 20}
	reader := csv.NewReader(input)
	reader.FieldsPerRecord = len(expected)
	header, err := reader.Read()
	if err != nil || !slices.Equal(header, expected) {
		return errors.New("CSV 表头无效")
	}
	rows, err := reader.ReadAll()
	if err != nil || input.N == 0 || len(rows) == 0 || len(rows) > 10000 {
		return errors.New("CSV 结构有误或超过限制，需少于 16 MiB 且有 1 到 10000 条记录")
	}
	db, err := openTarget(os.Getenv("COMPAT_IMPORT_DSN"))
	if err != nil {
		return err
	}
	sql, err := db.DB()
	if err != nil {
		return errors.New("目标库连接不可用")
	}
	defer sql.Close()
	var failedRow int
	err = db.Transaction(func(tx *gorm.DB) error {
		// 独立命令不启动 HTTP 或后台协程，仅在当前事务中复用模型层的身份校验和写入逻辑。
		model.DB = tx
		defer func() { model.DB = nil }()
		for i, row := range rows {
			if err := applyRow(mode, row); err != nil {
				failedRow = i + 1
				return err
			}
		}
		return nil
	})
	if err != nil {
		if failedRow > 0 {
			return fmt.Errorf("第 %d 条记录处理失败，检查目标表、绑定、有效期、字段和重复授权", failedRow)
		}
		return errors.New("目标库事务失败，请核实写入状态")
	}
	fmt.Printf("已提交 %d 条授权变更\n", len(rows))
	return nil
}

// main 不接收命令行密钥或数据库连接串，错误信息不回显导入内容。
func main() {
	mode := ""
	if len(os.Args) == 2 {
		mode = os.Args[1]
	}
	if err := run(mode); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
