// Command operation-root 由可信主机运维为已核实的本站用户一次性授予超级管理员。
package main

import (
	"flag"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"log"
	"os"
)

// main 只从明确配置的目标库核对本站账号，不接受 HTTP 调用。
func main() {
	id := flag.Int("local-user", 0, "本地用户 ID")
	username := flag.String("username", "", "经独立核实的本站用户名")
	flag.Parse()
	if *id <= 0 || *username == "" || (os.Getenv("SQL_DSN") == "" && os.Getenv("SQLITE_PATH") == "") {
		log.Fatal("必须提供本站用户 ID、用户名 和明确数据库配置")
	}
	if path := os.Getenv("SQLITE_PATH"); path != "" {
		common.SQLitePath = path
	}
	if err := model.InitDB(); err != nil {
		log.Fatal(err)
	}
	defer model.CloseDB()
	if err := model.BootstrapOperationRoot(*id, *username); err != nil {
		log.Fatal(err)
	}
	log.Printf("已初始化本地超级管理员 id=%d", *id)
}
