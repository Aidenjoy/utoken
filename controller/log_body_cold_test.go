package controller

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestValidateColdStorageConfigRequest 锁定冷库配置 API 的入参契约：必填项、
// 端口范围、长度上限与首尾空白清理。
func TestValidateColdStorageConfigRequest(t *testing.T) {
	valid := func() *coldStorageConfigRequest {
		return &coldStorageConfigRequest{
			Enabled:      true,
			Host:         "db.example.com",
			Port:         3306,
			Username:     "cold_user",
			Password:     "pw",
			DatabaseName: "cold_db",
		}
	}

	req := valid()
	require.NoError(t, validateColdStorageConfigRequest(req))

	req = valid()
	req.Host = "  db.example.com  "
	req.Username = " cold_user "
	req.DatabaseName = " cold_db "
	require.NoError(t, validateColdStorageConfigRequest(req))
	assert.Equal(t, "db.example.com", req.Host)
	assert.Equal(t, "cold_user", req.Username)
	assert.Equal(t, "cold_db", req.DatabaseName)

	cases := []struct {
		name   string
		mutate func(*coldStorageConfigRequest)
	}{
		{"missing host", func(r *coldStorageConfigRequest) { r.Host = " " }},
		{"host too long", func(r *coldStorageConfigRequest) { r.Host = strings.Repeat("h", 256) }},
		{"port zero", func(r *coldStorageConfigRequest) { r.Port = 0 }},
		{"port too large", func(r *coldStorageConfigRequest) { r.Port = 65536 }},
		{"missing username", func(r *coldStorageConfigRequest) { r.Username = "" }},
		{"username too long", func(r *coldStorageConfigRequest) { r.Username = strings.Repeat("u", 129) }},
		{"missing database", func(r *coldStorageConfigRequest) { r.DatabaseName = "" }},
		{"database too long", func(r *coldStorageConfigRequest) { r.DatabaseName = strings.Repeat("d", 129) }},
		{"password too long", func(r *coldStorageConfigRequest) { r.Password = strings.Repeat("p", 257) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := valid()
			tc.mutate(req)
			assert.Error(t, validateColdStorageConfigRequest(req))
		})
	}
}
