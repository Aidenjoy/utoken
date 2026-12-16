package director

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPrivateReferenceOwnership 只有已认证的文件所有者能把本地素材内联到模型请求。
func TestPrivateReferenceOwnership(t *testing.T) {
	t.Chdir(t.TempDir())
	path, err := common.SaveUploadLocal([]byte("img"), "photo.png", 18)
	require.NoError(t, err)
	own, err := toDataURL(path, 18)
	require.NoError(t, err)
	assert.Equal(t, "data:image/png;base64,aW1n", own)
	for _, uid := range []int{0, 17} {
		data, err := toDataURL(path, uid)
		require.Error(t, err)
		assert.Empty(t, data)
	}
}
