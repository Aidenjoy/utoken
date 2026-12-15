package controller

import (
	"bytes"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// CommunityRead 只通过认证上下文确认访问者，媒体支持 Range，不使用共享缓存。
func CommunityRead(resource string, admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, uid := c.Request.Context(), c.GetInt("id")
		c.Header("Cache-Control", "private, no-store")
		var f model.CommunityQuery
		if c.ShouldBindQuery(&f) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		switch resource {
		case "source", "media", "cover", "avatar":
			var data []byte
			var mime string
			var err error
			if resource == "source" {
				if f.ID <= 0 {
					c.Status(http.StatusNotFound)
					return
				}
				m, e := service.PreparePublication(ctx, uid, f, "")
				data, mime, err = m.Data, m.Mime, e
			} else {
				data, mime, err = model.CommunityBytes(ctx, uid, admin, resource, c.Param("id"))
			}
			if err != nil {
				c.Status(http.StatusNotFound)
				return
			}
			c.Header("X-Content-Type-Options", "nosniff")
			c.Header("Cross-Origin-Resource-Policy", "same-origin")
			c.Header("Content-Type", mime)
			http.ServeContent(c.Writer, c.Request, "publication", time.Time{}, bytes.NewReader(data))
		default:
			v, err := model.CommunityRead(ctx, uid, admin, resource, f)
			billingResponse(c, v, err)
		}
	}
}

// CommunityWrite 禁止调用者提供媒体路径、用户凭据或操作角色。
func CommunityWrite(action string, admin bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in model.CommunityChange
		limit := int64(128 << 10)
		if action == "save" || action == "profile" {
			limit = 3 << 20
		}
		if common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, limit), &in) != nil {
			common.ApiError(c, model.ErrOperation)
			return
		}
		actor := &model.User{Id: c.GetInt("id"), Role: c.GetInt("role")}
		ctx := c.Request.Context()
		// 投稿和互动复用用户/IP 风控，撤回、删除、申诉等保护性操作不受营销黑名单影响。
		switch action {
		case "save", "submit", "profile", "like", "savepoint", "follow", "comment", "report":
			if !admin {
				if err := model.CheckRisk(ctx, actor.Id, c.ClientIP()); err != nil {
					operationResponse(c, nil, err)
					return
				}
			}
		}
		var media model.PublicationMedia
		if action == "save" || action == "profile" {
			var f model.CommunityQuery
			cover := in.Cover
			if action == "profile" {
				cover = in.Avatar
			} else if in.ID == 0 {
				f = model.CommunityQuery{ID: in.SourceID, Source: in.Source, Index: in.Index}
			}
			var err error
			media, err = service.PreparePublication(ctx, actor.Id, f, cover)
			if err != nil {
				common.ApiError(c, model.ErrOperation)
				return
			}
		}
		v, err := model.ChangeCommunity(ctx, actor, action, in, admin, media)
		billingResponse(c, v, err)
	}
}
