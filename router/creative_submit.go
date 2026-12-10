package router

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"sync"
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

// localReceipts keeps submission receipts in process memory when Redis is not
// configured, so a single-instance deployment still rejects blind resubmits.
// Receipts are lost on restart; the local task table remains the source of truth
// for submissions whose upstream outcome is unknown.
var localReceipts = struct {
	sync.Mutex
	entries map[string]localReceipt
}{entries: map[string]localReceipt{}}

type localReceipt struct {
	value    []byte
	expireAt time.Time
}

// reserveSubmission records the pending receipt and reports whether this request
// owns the key. A second caller with the same key reads it back via loadSubmission.
func reserveSubmission(ctx context.Context, key string, pending []byte, ttl time.Duration) (bool, error) {
	if common.RedisEnabled {
		return common.RDB.SetNX(ctx, key, pending, ttl).Result()
	}
	localReceipts.Lock()
	defer localReceipts.Unlock()
	now := time.Now()
	if entry, ok := localReceipts.entries[key]; ok && entry.expireAt.After(now) {
		return false, nil
	}
	localReceipts.entries[key] = localReceipt{value: pending, expireAt: now.Add(ttl)}
	return true, nil
}

func loadSubmission(ctx context.Context, key string) ([]byte, error) {
	if common.RedisEnabled {
		return common.RDB.Get(ctx, key).Bytes()
	}
	localReceipts.Lock()
	defer localReceipts.Unlock()
	entry, ok := localReceipts.entries[key]
	if !ok || !entry.expireAt.After(time.Now()) {
		return nil, errors.New("submission receipt not found")
	}
	return entry.value, nil
}

// completeSubmission replaces the pending receipt with the response receipt,
// but only while the pending value is still the one this request wrote.
func completeSubmission(ctx context.Context, key string, pending, payload []byte, ttl time.Duration) error {
	if common.RedisEnabled {
		return common.RDB.Eval(ctx, `if redis.call('get',KEYS[1])==ARGV[1] then return redis.call('set',KEYS[1],ARGV[2],'EX',86400) end return 0`, []string{key}, pending, payload).Err()
	}
	localReceipts.Lock()
	defer localReceipts.Unlock()
	entry, ok := localReceipts.entries[key]
	if !ok || !bytes.Equal(entry.value, pending) {
		return nil
	}
	localReceipts.entries[key] = localReceipt{value: payload, expireAt: time.Now().Add(ttl)}
	return nil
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
	first, err := reserveSubmission(ctx, cacheKey, pending, 24*time.Hour)
	if err != nil {
		c.AbortWithStatus(503)
		return
	}
	if !first {
		saved, err := loadSubmission(ctx, cacheKey)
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
		err = completeSubmission(saveCtx, cacheKey, pending, payload, 24*time.Hour)
	}
	if err != nil {
		common.SysError(fmt.Sprintf("creative submission receipt user=%d request=%s: %v", c.GetInt("id"), id, err))
	}
}
