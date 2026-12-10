package router

import (
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"testing"
)

func TestCreativeAssetEndpointsAreRegistered(t *testing.T) {
	app := gin.New()
	setCreativeRouter(app)
	endpoints := map[string]bool{}
	for _, route := range app.Routes() {
		endpoints[route.Method+" "+route.Path] = true
	}
	for _, route := range []string{
		"GET /pg/source-assets", "POST /pg/source-assets/upload", "GET /pg/source-assets/:id",
		"DELETE /pg/source-assets/:id", "POST /pg/source-assets/sync", "GET /pg/source-assets/sync/status",
		"POST /pg/source-assets/ensure", "GET /pg/assets/providers", "GET /pg/assets", "POST /pg/assets/upload",
		"GET /pg/assets/:id", "DELETE /pg/assets/:id", "POST /pg/files/upload",
	} {
		assert.True(t, endpoints[route], route)
	}
	assert.False(t, endpoints["POST /api/desktop-auth/ark/action"])
	assert.False(t, endpoints["POST /"])
	assert.False(t, endpoints["POST /v1/video/generations"])
}
