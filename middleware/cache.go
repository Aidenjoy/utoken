package middleware

import (
	"regexp"

	"github.com/gin-gonic/gin"
)

var versionedWebAsset = regexp.MustCompile(`^/static/.+\.[0-9a-f]{8,}\.[a-z0-9]+$`)

// Cache 为内容哈希随版本变化的构建资源设置长期缓存，保留其他文件的原有缓存策略。
func Cache() func(c *gin.Context) {
	return func(c *gin.Context) {
		if c.Request.RequestURI == "/" {
			c.Header("Cache-Control", "no-cache")
		} else if versionedWebAsset.MatchString(c.Request.URL.Path) {
			c.Header("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			c.Header("Cache-Control", "max-age=604800") // one week
		}
		c.Header("Cache-Version", "b688f2fb5be447c25e5aa3bd063087a83db32a288bf6a4f35f2d8db310e40b14")
		c.Next()
	}
}
