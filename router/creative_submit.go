package router

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Capture the small JSON submission receipt, never model output or a stream.
type submissionWriter struct {
	gin.ResponseWriter
	body bytes.Buffer
}

func (w *submissionWriter) Write(data []byte) (int, error) {
	w.body.Write(data)
	return w.ResponseWriter.Write(data)
}

type submissionReceipt struct {
	Digest string
	Status int
	Body   []byte
}

// creativeSubmit runs after UserAuth. A client retry can recover the original
// generation ID. If the first process dies, keep its reservation until expiry:
// the upstream may already have accepted a billable operation.
func creativeSubmit(c *gin.Context) {
	switch c.FullPath() {
	case "/api/canvas/generate", "/api/director/character/image", "/api/director/scene/image", "/api/director/prop/image", "/api/director/storyboard/image", "/api/director/storyboard/video", "/api/director/edit/render":
	default:
		return
	}
	key := c.GetHeader("Idempotency-Key")
	if key == "" {
		return
	}
	id, err := uuid.Parse(key)
	if err != nil {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20))
	if err != nil {
		c.AbortWithStatus(http.StatusRequestEntityTooLarge)
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	ctx := c.Request.Context()
	cacheKey := "creative:submit:" + strconv.Itoa(c.GetInt("id")) + ":" + id.String()
	digest := fmt.Sprintf("%x", sha256.Sum256(append([]byte(c.Request.URL.RequestURI()+"\n"), body...)))
	receipt := submissionReceipt{Digest: digest}
	pending, err := common.Marshal(receipt)
	if err != nil {
		c.AbortWithStatus(500)
		return
	}
	first, err := common.RDB.SetNX(ctx, cacheKey, pending, 24*time.Hour).Result()
	if err != nil {
		c.AbortWithStatus(503)
		return
	}
	if !first {
		saved, err := common.RDB.Get(ctx, cacheKey).Bytes()
		if err != nil || common.Unmarshal(saved, &receipt) != nil {
			c.AbortWithStatus(503)
			return
		}
		if receipt.Digest != digest || receipt.Status == 0 {
			c.AbortWithStatus(http.StatusConflict)
			return
		}
		c.Data(receipt.Status, "application/json; charset=utf-8", receipt.Body)
		c.Abort()
		return
	}
	writer := &submissionWriter{ResponseWriter: c.Writer}
	c.Writer = writer
	c.Next()
	receipt.Status = writer.Status()
	receipt.Body = writer.body.Bytes()
	payload, err := common.Marshal(receipt)
	if err == nil {
		// Complete even when the browser disconnected before receiving the receipt.
		saveCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		err = common.RDB.Eval(saveCtx, `if redis.call('get',KEYS[1])==ARGV[1] then return redis.call('set',KEYS[1],ARGV[2],'EX',86400) end return 0`, []string{cacheKey}, pending, payload).Err()
	}
	if err != nil {
		common.SysError(fmt.Sprintf("creative submission receipt user=%d request=%s: %v", c.GetInt("id"), id, err))
	}
}
