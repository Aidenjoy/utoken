// cmd/utoken-bind 由运维显式把一个既有的本地历史用户绑定到原站用户 ID。
//
// 登录已改为由原中转站校验，平台按原站用户 ID 关联本地业务用户。
// 自动登录只会为「尚未绑定」的原站账号新建本地用户，绝不按用户名认领历史账号，
// 因此历史用户必须由运维在本工具中一次性完成绑定，之后重复登录始终命同一本地用户，
// 历史创作数据归属保持不变。
//
// 用法：
//
//	go run ./cmd/utoken-bind -local-user 3 -utoken-user 42 -utoken-username alice
//	go run ./cmd/utoken-bind -local-user 3 -utoken-user 42 -show   # 只查看，不写入
//
// 本地用户可传 ID 或用户名；原站用户 ID 取自原站 /api/user/self 或管理后台。
package main

import (
	"flag"
	"fmt"
	"os"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

func main() {
	local := flag.String("local-user", "", "本地用户 ID 或用户名（必填）")
	utokenID := flag.Int64("utoken-user", 0, "原站用户 ID（必填）")
	utokenName := flag.String("utoken-username", "", "原站用户名（可选，仅作记录）")
	show := flag.Bool("show", false, "只显示当前绑定关系，不写入")
	flag.Parse()

	if *local == "" {
		fail("必须提供 -local-user")
	}
	if !*show && *utokenID <= 0 {
		fail("必须提供大于 0 的 -utoken-user")
	}

	// 本工具不启动服务，故不调用 common.InitEnv()（它会校验 SESSION_SECRET 等运行期配置），
	// 但必须与服务端保持同一套数据库选择逻辑：SQL_DSN 由 model.InitDB 直接读取，
	// SQLite 路径则需在此显式采纳 SQLITE_PATH，否则会误连工作目录下的默认 creative.db。
	if p := os.Getenv("SQLITE_PATH"); p != "" {
		common.SQLitePath = p
	}

	if err := model.InitDB(); err != nil {
		fail("初始化数据库失败: " + err.Error())
	}

	localID, err := resolveLocalUserID(*local)
	if err != nil {
		fail(err.Error())
	}

	if *show {
		binding, err := model.GetUtokenBindingByLocalUserID(localID)
		if err != nil {
			fmt.Printf("本地用户 %d 尚未绑定任何原站账号\n", localID)
			return
		}
		fmt.Printf("本地用户 %d 已绑定原站用户 %d（%s）\n", localID, binding.UtokenUserID, binding.UtokenUsername)
		return
	}

	binding, err := model.BindLocalUserToUtoken(localID, *utokenID, *utokenName)
	if err != nil {
		fail("绑定失败: " + err.Error())
	}
	fmt.Printf("绑定成功：本地用户 %d ↔ 原站用户 %d\n", binding.LocalUserID, binding.UtokenUserID)
}

func resolveLocalUserID(value string) (int, error) {
	if id, err := strconv.Atoi(value); err == nil {
		user, err := model.GetUserById(id, false)
		if err != nil {
			return 0, fmt.Errorf("本地用户 %d 不存在", id)
		}
		return user.Id, nil
	}
	user, err := model.GetUserByUsername(value)
	if err != nil {
		return 0, fmt.Errorf("本地用户 %q 不存在", value)
	}
	return user.Id, nil
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}
