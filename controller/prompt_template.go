package controller

import (
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// GetPromptTemplates 兼容原始分页别名并按本地角色返回提示词列表。
func GetPromptTemplates(c *gin.Context) {
	p, _ := strconv.Atoi(c.Query("p"))
	size := 0
	for _, key := range []string{"page_size", "ps", "size"} {
		if v, err := strconv.Atoi(c.Query(key)); err == nil && v > 0 {
			size = min(100, v)
			break
		}
	}
	if size == 0 {
		size = 10
	}
	if p > int(^uint(0)>>1)/size {
		common.ApiErrorMsg(c, "分页参数无效")
		return
	}
	page := &common.PageInfo{Page: max(1, p), PageSize: size}
	visibility := strings.TrimSpace(c.Query("visibility"))
	if c.Query("scope") == "public" && c.GetInt("role") == common.RoleRootUser {
		visibility = "public"
	}
	templates, err := model.GetVisiblePromptTemplates(c.Request.Context(), c.GetInt("id"), strings.TrimSpace(c.Query("keyword")), strings.TrimSpace(c.Query("tag")), visibility, page)
	if err != nil {
		common.ApiErrorMsg(c, "提示词列表查询失败")
		return
	}
	items := make([]gin.H, 0, len(templates))
	for _, t := range templates {
		items = append(items, gin.H{
			"id": t.ID, "user_id": t.UserID, "org_id": 0, "title": t.Title, "content": t.Content, "description": t.Description,
			"tags": t.Tags, "visibility": t.Visibility, "use_count": t.UseCount, "created_at": t.CreateTime.Unix(), "updated_at": t.UpdateTime.Unix(),
		})
	}
	page.SetItems(items)
	common.ApiSuccess(c, page)
}
