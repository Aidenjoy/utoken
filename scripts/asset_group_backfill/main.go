// Command asset_group_backfill 一次性存量回填工具。
//
// 背景：官方兼容素材库 API 的 CreateAsset 在未传 GroupId 时，会让上游渠道按本次请求
// 自动新建一个素材组（见 relay/channel/asset/*.go 的 Upload）。修复前这个组只写进
// assets.group_id，从未在本地 asset_groups 登记，于是素材引用的组在 ListAssetGroups /
// GetAssetGroup 里查不到、DeleteAssetGroup 也无法级联清理（“幽灵组”）。
//
// 本工具扫描 assets 中「group_id 非空但本地 asset_groups 无对应行」的素材，按
// (user_id, channel_id, group_id) 聚合后补登记本地组，与在线修复的登记口径保持一致：
//
//   - 跳过渠道预置的 asset_group_id：那是被多个用户共用的管理员共享组，登记给单个用户
//     会让他能通过 DeleteAssetGroup 删掉其他用户共用的上游组。
//   - 只补登记、不删任何数据；重复执行天然幂等（补完即无孤儿）。
//
// 用法（与主程序同目录、同 .env / 环境变量）：
//
//	go run ./scripts/asset_group_backfill            # 只打印将要补登记的组，不落库
//	go run ./scripts/asset_group_backfill -apply     # 真正写入
//
// 组名统一用各协议自动建组时的默认名 new-api-assets（本地无法回查上游组名），
// 用户可随后通过官方 UpdateAssetGroup 改名。
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/joho/godotenv"
)

// backfillGroupName 与各素材协议自动建组时的默认组名保持一致。
const backfillGroupName = "new-api-assets"

// orphanGroup 一个待补登记的孤儿组：素材引用了它，但本地 asset_groups 没有对应行。
type orphanGroup struct {
	UserID      int
	ChannelID   int
	GroupID     string
	ProjectName string
	AssetCount  int64
}

func main() {
	apply := flag.Bool("apply", false, "真正写入 asset_groups（默认只做只读预览）")

	if err := godotenv.Load(".env"); err != nil && common.DebugEnabled {
		common.SysLog("no .env file found, using environment variables")
	}
	common.InitEnv()
	// 只连接、不迁移：存量回填不允许顺带改动表结构。
	common.IsMasterNode = false
	if err := model.InitDB(); err != nil {
		fail("init database failed: %v", err)
	}
	defer func() {
		if err := model.CloseDB(); err != nil {
			common.SysError(fmt.Sprintf("close database failed: %v", err))
		}
	}()

	orphans, err := findOrphanGroups()
	if err != nil {
		fail("scan orphan asset groups failed: %v", err)
	}
	if len(orphans) == 0 {
		fmt.Println("no orphan asset groups found, nothing to do")
		return
	}

	inserted, skipped := 0, 0
	for _, orphan := range orphans {
		if shared, reason := isChannelConfiguredGroup(orphan); shared {
			skipped++
			fmt.Printf("[skip] user=%d channel=%d group=%s assets=%d: %s\n",
				orphan.UserID, orphan.ChannelID, orphan.GroupID, orphan.AssetCount, reason)
			continue
		}
		fmt.Printf("[%s] user=%d channel=%d group=%s assets=%d project=%q\n",
			actionLabel(*apply), orphan.UserID, orphan.ChannelID, orphan.GroupID, orphan.AssetCount, orphan.ProjectName)
		if !*apply {
			continue
		}
		group := &model.AssetGroup{
			UserID:      orphan.UserID,
			ChannelID:   orphan.ChannelID,
			GroupID:     orphan.GroupID,
			Name:        backfillGroupName,
			GroupType:   model.AssetGroupTypeDefault,
			ProjectName: orphan.ProjectName,
		}
		if err := group.Insert(); err != nil {
			fail("insert asset group failed (user=%d, group=%s): %v", orphan.UserID, orphan.GroupID, err)
		}
		inserted++
	}

	if !*apply {
		fmt.Printf("dry run: %d group(s) would be registered, %d skipped; re-run with -apply to write\n",
			len(orphans)-skipped, skipped)
		return
	}
	fmt.Printf("done: %d group(s) registered, %d skipped\n", inserted, skipped)
}

// findOrphanGroups 聚合出所有被素材引用但本地未登记的组。
// NOT EXISTS 相关子查询在 SQLite / MySQL / PostgreSQL 上语义一致。
func findOrphanGroups() ([]orphanGroup, error) {
	var orphans []orphanGroup
	err := model.DB.Table("assets").
		Select("user_id, channel_id, group_id, MIN(project_name) AS project_name, COUNT(*) AS asset_count").
		Where("group_id <> ''").
		Where("NOT EXISTS (SELECT 1 FROM asset_groups g WHERE g.user_id = assets.user_id AND g.group_id = assets.group_id)").
		Group("user_id, channel_id, group_id").
		Order("user_id, channel_id, group_id").
		Scan(&orphans).Error
	return orphans, err
}

// isChannelConfiguredGroup 判断该组是否来自渠道预置的 asset_group_id（管理员共享组）。
// 渠道已删除时返回 false：组仍需登记，否则素材依旧查不到归属组。
func isChannelConfiguredGroup(orphan orphanGroup) (bool, string) {
	channel, err := model.GetChannelById(orphan.ChannelID, true)
	if err != nil {
		return false, ""
	}
	configured := strings.TrimSpace(channel.GetOtherSettings().AssetGroupID)
	if configured != "" && configured == orphan.GroupID {
		return true, "channel-configured shared group, must not be owned by a single user"
	}
	return false, ""
}

func actionLabel(apply bool) string {
	if apply {
		return "insert"
	}
	return "plan"
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	os.Exit(1)
}
