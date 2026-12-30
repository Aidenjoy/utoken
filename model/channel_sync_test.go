package model

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/pkg/modelclient"
	"github.com/stretchr/testify/require"
)

func TestChannelSyncLifecycle(t *testing.T) {
	t.Setenv("CREATIVE_MODEL_ALLOWED_HOSTS", "127.0.0.1")
	original := DB
	DB = DB.Begin()
	defer func() { DB.Rollback(); DB = original }()
	require.NoError(t, DB.AutoMigrate(&OperationAudit{}))
	replies := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		select {
		case body := <-replies:
			fmt.Fprint(w, body)
		default:
			http.Error(w, "unexpected request", 500)
		}
	}))
	defer server.Close()
	source, err := initialChannel()
	require.NoError(t, err)
	source.Enabled = true
	source.BaseURL = server.URL
	source.setKey("test-channel-key")
	source.Revision = 1
	source.ModelMapping = map[string]string{"gpt-4o": "gpt-4", "legacy": "gpt-3.5-turbo"}
	source.Catalogs[modelclient.CategoryText] = ChannelCatalog{Models: []string{"gpt-3.5-turbo", "gpt-4"}}
	require.NoError(t, source.publish(DB))
	const full = `{"data":[{"id":"gpt-4o","supported_endpoint_types":["openai"]},{"id":"gpt-4","supported_endpoint_types":["openai"]}]}`
	var modelID int
	for _, step := range []struct {
		body     string
		enabled  bool
		revision int
	}{
		{full, true, 2},
		{full, true, 2},
		{`{}`, true, 2},
		{`{"success":false,"data":[]}`, true, 2},
		{`{"data":[]}`, false, 3},
		{full, true, 4},
	} {
		replies <- step.body
		syncChannelCatalogs(t.Context(), source)
		source, err = readChannel(DB)
		require.NoError(t, err)
		require.EqualValues(t, step.revision, source.Revision)
		require.Empty(t, source.ModelMapping)
		require.Empty(t, source.target(modelclient.CategoryText, "gpt-3.5-turbo"))
		require.Positive(t, source.Catalogs[modelclient.CategoryText].SyncedAt)
		var row ChannelModel
		require.NoError(t, DB.Where("name = ?", "gpt-4o").First(&row).Error)
		if modelID == 0 {
			modelID = row.ID
		}
		require.Equal(t, modelID, row.ID)
		require.Equal(t, step.enabled, row.Enabled)
		require.Equal(t, step.enabled, source.target(modelclient.CategoryText, "gpt-4o") != "")
	}
}
