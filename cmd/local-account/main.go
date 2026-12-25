// Command local-account 供可信运维核验归属后，将单个历史用户原地转换为本站账号。
package main

import (
	"flag"
	"io"
	"log"
	"os"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
)

// main 必须逐户指定旧身份及新用户名，只从管道或文件接收新口令，禁止命令行传密。
func main() {
	id := flag.Int("local-user", 0, "核实过归属的用户 ID")
	current := flag.String("username", "", "当前数据库用户名，须完全匹配")
	next := flag.String("new-username", "", "转换后的本站用户名")
	flag.Parse()
	if *id <= 0 || *current == "" || *next == "" || (os.Getenv("SQL_DSN") == "" && os.Getenv("SQLITE_PATH") == "") {
		log.Fatal("必须提供目标数据库、用户 ID、旧用户名及新用户名")
	}
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice != 0 {
		log.Fatal("请通过受保护的标准输入传入新密码")
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 75))
	password := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if err != nil || strings.ContainsAny(password, "\r\n") || !service.ValidLocalCredentials(*next, password) {
		log.Fatal("本站用户名或密码不符合要求")
	}
	if path := os.Getenv("SQLITE_PATH"); path != "" {
		common.SQLitePath = path
	}
	if err := model.InitDB(); err != nil {
		log.Fatal("目标数据库不可用")
	}
	defer model.CloseDB()
	if err := model.ConvertLegacyAccount(*id, *current, *next, password); err != nil {
		log.Fatal("转换失败，请核对用户身份、状态、用户名占用情况及审计表")
	}
	log.Printf("已转换本站账号 id=%d", *id)
}
