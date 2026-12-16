package modelclient

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestModelQueryReuse 顺序查询共享连接时，每次仍需使用本请求的凭证。
func TestModelQueryReuse(t *testing.T) {
	t.Setenv("CREATIVE_MODEL_ALLOWED_HOSTS", "127.0.0.1")
	type observation struct{ remote, auth string }
	seen := make(chan observation, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- observation{r.RemoteAddr, r.Header.Get("Authorization")}
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer server.Close()
	for _, key := range []string{"first", "second"} {
		_, err := ListModels(t.Context(), Config{BaseURL: server.URL, APIKey: key})
		require.NoError(t, err)
	}
	a, b := <-seen, <-seen
	assert.Equal(t, "Bearer first", a.auth)
	assert.Equal(t, "Bearer second", b.auth)
	assert.Equal(t, a.remote, b.remote, "sequential catalog GETs should reuse one connection")
}
