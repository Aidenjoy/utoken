package service

import (
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

// TestCanvasPartialImageMeter 按逐张终态计数。少返回的镜头既不能当作失败退款，也不能算作成功收费。
func TestCanvasPartialImageMeter(t *testing.T) {
	n, err := CanvasImageCount([]byte(`{"data":[{"url":"https://example.invalid/ok"},{"error":{"message":"failed"}},{"b64_json":"aW1n"}]}`), 3)
	require.NoError(t, err)
	assert.EqualValues(t, 2, n)
	n, err = CanvasImageCount([]byte(`{"data":[{"error":"failed"},{"error":"rejected"}]}`), 2)
	require.NoError(t, err)
	assert.Zero(t, n)
	for _, body := range []string{`{"data":[]}`, `{"data":[{}]}`, `{"data":[{"error":"failed","url":"unexpected"}]}`, `{"data":[{"url":"a"},{"url":"b"}]}`} {
		_, err = CanvasImageCount([]byte(body), 1)
		require.ErrorIs(t, err, model.ErrCanvasPending)
	}
	for _, body := range []string{`{"data":[{"url":"a"}]}`, `{"data":[{"error":"failed"}]}`} {
		_, err = CanvasImageCount([]byte(body), 2)
		require.ErrorIs(t, err, model.ErrCanvasPending)
	}
}

func TestCanvasMultimodalTokenMeter(t *testing.T) {
	u := CanvasTokenUsage([]byte(`{"choices":[{"message":{}}],"usage":{"input_tokens":1000,"output_tokens":200,"total_tokens":1200,"input_tokens_details":{"cached_tokens":10,"cache_write_tokens":20,"audio_tokens":30,"image_tokens":40},"output_tokens_details":{"audio_tokens":50}}}`), "text")
	require.NotNil(t, u)
	assert.Equal(t, model.CanvasUsage{Input: 900, Output: 150, CacheRead: 10, CacheWrite: 20, ImageInput: 40, AudioInput: 30, AudioOutput: 50}, *u)
	assert.Nil(t, CanvasTokenUsage([]byte(`{"usage":{"input_tokens":100,"output_tokens":100,"input_tokens_details":{"audio_tokens":90,"image_tokens":40}}}`), "image"))
}
