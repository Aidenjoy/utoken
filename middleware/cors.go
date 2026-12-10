package middleware

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

func Version() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Creative-Version", common.Version)
		c.Next()
	}
}
