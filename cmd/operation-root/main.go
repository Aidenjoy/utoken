// Command operation-root 由可信主机运维为已登录的绑定用户一次性授予超级管理员。
package main

import (
	"flag"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"log"
	"os"
)

// main 只从明确配置的目标库读取绑定，不接受 HTTP 调用。
func main() {
	id := flag.Int("local-user", 0, "本地用户 ID")
	upstream := flag.Int64("utoken-user", 0, "经独立核实的原站 ID")
	flag.Parse()
	if *id <= 0 || *upstream <= 0 || (os.Getenv("SQL_DSN") == "" && os.Getenv("SQLITE_PATH") == "") {
		log.Fatal("必须提供双 ID 和明确数据库配置")
	}
	if path := os.Getenv("SQLITE_PATH"); path != "" {
		common.SQLitePath = path
	}
	if err := model.InitDB(); err != nil {
		log.Fatal(err)
	}
	defer model.CloseDB()
	if err := model.BootstrapOperationRoot(*id, *upstream); err != nil {
		log.Fatal(err)
	}
	log.Printf("已初始化本地超级管理员 id=%d", *id)
}
