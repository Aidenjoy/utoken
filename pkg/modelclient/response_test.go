package modelclient

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBoundedModelResponse 在合法 JSON 后有多余内容时也不得将前缀当成完整成功响应。
func TestBoundedModelResponse(t *testing.T) {
	data, err := readModelResponse(strings.NewReader("{}"), 2)
	require.NoError(t, err)
	assert.Equal(t, []byte("{}"), data)
	data, err = readModelResponse(strings.NewReader("{}x"), 2)
	require.Error(t, err)
	assert.Nil(t, data)
}
