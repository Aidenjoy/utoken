package router

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/director"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// configureCreativeRelay wires creative calls to the normal relay without a public route or a persisted token.
func configureCreativeRelay() {
	engine := gin.New()
	type userContextKey struct{}
	engine.Use(gin.Recovery(), func(c *gin.Context) {
		user, ok := c.Request.Context().Value(userContextKey{}).(*model.UserBase)
		if !ok {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Set(common.RequestIdKey, uuid.NewString())
		c.Set("creative_session_relay", true)
		user.WriteContext(c)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, user.Group)
		if err := middleware.SetupContextForToken(c, &model.Token{UserId: user.Id, Name: "creative", Group: user.Group}); err != nil {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
	}, middleware.RouteTag("relay"), middleware.BodyStorageCleanup(), middleware.SystemPerformanceCheck(), middleware.ModelRequestRateLimit(), middleware.Distribute())
	for path, format := range map[string]types.RelayFormat{
		"/v1/chat/completions":   types.RelayFormatOpenAI,
		"/v1/images/generations": types.RelayFormatOpenAIImage,
		"/v1/audio/speech":       types.RelayFormatOpenAIAudio,
	} {
		engine.POST(path, func(c *gin.Context) { controller.Relay(c, format) })
	}
	engine.POST("/v1/video/generations", controller.RelayTask)
	director.ModelRelay = func(ctx context.Context, userID int, method, path string, data []byte) ([]byte, error) {
		reject := func(status int) ([]byte, error) { return nil, &director.RelayError{Status: status} }
		if method == http.MethodGet && strings.HasPrefix(path, "/v1/video/generations/") {
			task, found, err := model.GetByTaskId(userID, strings.TrimPrefix(path, "/v1/video/generations/"))
			if err != nil || !found {
				return reject(http.StatusNotFound)
			}
			return common.Marshal(gin.H{"data": gin.H{"status": task.Status, "result_url": task.GetResultURL()}})
		}
		category := map[string]string{"/v1/chat/completions": "text", "/v1/images/generations": "image", "/v1/video/generations": "video", "/v1/audio/speech": "audio"}[path]
		var request struct {
			Model  string
			Stream bool
		}
		if method != http.MethodPost || category == "" || common.Unmarshal(data, &request) != nil || request.Stream {
			return reject(http.StatusBadRequest)
		}
		available, err := director.AvailableModels(userID, category)
		if err != nil || !slices.Contains(available, request.Model) {
			return reject(http.StatusForbidden)
		}
		user, err := model.GetUserCache(userID)
		if err != nil || user == nil || user.Status != common.UserStatusEnabled {
			return reject(http.StatusForbidden)
		}
		if category == "image" {
			resolved, resolveErr := service.ResolveSourceAssetURLs(json.RawMessage(data), userID)
			if resolveErr != nil {
				return reject(http.StatusBadRequest)
			}
			data = resolved
		}
		req, err := http.NewRequestWithContext(ctx, method, path, bytes.NewReader(data))
		if err != nil {
			return reject(http.StatusBadRequest)
		}
		req.Header.Set("Content-Type", "application/json")
		out := httptest.NewRecorder()
		engine.ServeHTTP(out, req.WithContext(context.WithValue(ctx, userContextKey{}, user)))
		if out.Code < 200 || out.Code >= 300 {
			relayErr := &director.RelayError{Status: out.Code}
			type errorDetail struct {
				Code    json.RawMessage `json:"code"`
				Message string          `json:"message"`
			}
			var response struct {
				errorDetail
				Error *errorDetail `json:"error"`
			}
			if common.Unmarshal(out.Body.Bytes(), &response) == nil {
				detail := response.errorDetail
				if response.Error != nil {
					detail = *response.Error
				}
				switch common.GetJsonType(detail.Code) {
				case "string":
					relayErr.Code = common.JsonRawMessageToString(detail.Code)
				case "number":
					relayErr.Code = detail.Code
				}
				relayErr.Message = director.MaskRelayErrorDetail(detail.Message)
			}
			return nil, relayErr
		}
		if category == "video" {
			taskID := out.Header().Get("X-Creative-Task")
			if taskID == "" {
				return nil, errors.New("网关未确认视频任务记录")
			}
			return common.Marshal(gin.H{"id": taskID})
		}
		return out.Body.Bytes(), nil
	}
}
