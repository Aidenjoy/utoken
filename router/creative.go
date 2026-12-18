package router

import (
	"net/http"

	"github.com/QuantumNous/new-api/web/default/creative"
	"github.com/gin-gonic/gin"
)

// handleCreativePage redirects the entry point or ends requests for disabled pages.
func handleCreativePage(c *gin.Context) bool {
	if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
		switch c.Request.URL.Path {
		case "/":
			return false
		case "/index.html", "/console", "/console/":
			target := creative.Home()
			if c.Request.URL.Path == "/index.html" {
				target = "/"
			}
			if query := c.Request.URL.RawQuery; query != "" {
				target += "?" + query
			}
			c.Header("Cache-Control", "no-store")
			c.Redirect(http.StatusFound, target)
			return true
		default:
			if creative.AllowsPage(c.Request.URL.Path) {
				return false
			}
		}
	}
	c.Header("Cache-Control", "no-store")
	c.String(http.StatusNotFound, http.StatusText(http.StatusNotFound))
	return true
}
