package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

// LocalUploadFile serves an uploaded file to its authenticated owner.
func LocalUploadFile(c *gin.Context) {
	path, owner, ok := common.LocalUploadPath(c.Param("name"))
	if !ok || owner != c.GetInt("id") {
		c.Status(http.StatusNotFound)
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Security-Policy", "sandbox")
	c.File(path)
}
