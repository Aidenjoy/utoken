//go:build darwin

package main

import (
	"fmt"
	"os"
	"syscall"
	"testing"
)

// 本机验收专用，勿提交。仅此工作目录的 macOS 启动进入隔离环境。
// 测试二进制由 launch.sh 构建，必须让 Go 测试框架接管，不能回到普通 main。
func init() {
	if testing.Testing() {
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	if cwd != "/Users/xinyang/2026/utoken_2" {
		return
	}
	fmt.Println("友画本地验收 · 忽略项目 .env · 仅允许模拟服务")
	if err := syscall.Exec("/bin/bash", []string{"bash", ".local-tests/accept3001/launch.sh"}, os.Environ()); err != nil {
		panic(err)
	}
}
