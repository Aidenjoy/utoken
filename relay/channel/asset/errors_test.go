package asset

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
)

type timeoutNetError struct{}

func (timeoutNetError) Error() string   { return "i/o timeout" }
func (timeoutNetError) Timeout() bool   { return true }
func (timeoutNetError) Temporary() bool { return true }

func TestUpstreamErrorTransientAndRetryable(t *testing.T) {
	tests := []struct {
		name          string
		err           *UpstreamError
		wantTransient bool
		wantRetryable bool
	}{
		{
			name:          "http 503 is transient and retryable",
			err:           &UpstreamError{Protocol: "ark_official", Action: "CreateAssetGroup", Status: http.StatusServiceUnavailable, Message: `{"Code":"ServiceUnavailable"}`},
			wantTransient: true,
			wantRetryable: true,
		},
		{
			name:          "http 429 is transient and retryable",
			err:           &UpstreamError{Status: http.StatusTooManyRequests, Message: "slow down"},
			wantTransient: true,
			wantRetryable: true,
		},
		{
			name:          "ark throttling code on http 200 is retryable",
			err:           &UpstreamError{Code: "C429001", Message: "rate limit exceeded"},
			wantTransient: true,
			wantRetryable: true,
		},
		{
			// 上游 500 可能已经受理，写操作重试会在上游重复创建素材，因此只判瞬时、不重试
			name:          "http 500 is transient but not retried",
			err:           &UpstreamError{Status: http.StatusInternalServerError, Message: "internal service error"},
			wantTransient: true,
			wantRetryable: false,
		},
		{
			name:          "gateway recorded upstream 503 on the asset",
			err:           &UpstreamError{Code: "UpstreamError", Message: `ark_official CreateAssetGroup failed [http 503]: {"Code":"ServiceUnavailable","Message":"Service temporarily unavailable."}`},
			wantTransient: true,
			wantRetryable: false,
		},
		{
			name:          "content rejection is terminal and never retried",
			err:           &UpstreamError{Code: "C400999", Message: "Frame rate must be between 23.8 FPS and 60 FPS."},
			wantTransient: false,
			wantRetryable: false,
		},
		{
			name:          "http 400 is terminal",
			err:           &UpstreamError{Status: http.StatusBadRequest, Message: "invalid url"},
			wantTransient: false,
			wantRetryable: false,
		},
		{
			// 鉴权失败是配置问题：既不是素材内容问题，也不该让下游以为是可重试的抖动
			name:          "auth failure is neither transient nor retryable",
			err:           &UpstreamError{Status: http.StatusUnauthorized, Message: "invalid ak/sk"},
			wantTransient: false,
			wantRetryable: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.wantTransient, tt.err.Transient())
			assert.Equal(t, tt.wantRetryable, tt.err.Retryable())
			assert.Equal(t, tt.wantTransient, IsTransientUpstreamFailure(tt.err))
		})
	}
}

func TestIsTransientAssetError(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		message string
		want    bool
	}{
		{
			name:    "gateway wrapped upstream 503",
			code:    "UpstreamError",
			message: `ark_official CreateAssetGroup failed [http 503]: {"Code":"ServiceUnavailable","Message":"Service temporarily unavailable."}`,
			want:    true,
		},
		{name: "ark server error code", code: "C500001", message: "internal service error", want: true},
		{name: "throttling", code: "Throttling", message: "rate limit exceeded", want: true},
		{name: "content rejection", code: "InvalidParameter.HeightTooSmall", message: "Height must be between 300px and 6000px.", want: false},
		{name: "asset level download failure", code: "", message: "download timeout", want: false},
		{name: "empty", code: "", message: "", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, IsTransientAssetError(tt.code, tt.message))
		})
	}
}

func TestAssetQueryResult(t *testing.T) {
	tests := []struct {
		name        string
		status      string
		errCode     string
		errMsg      string
		wantStatus  string
		wantErrCode string
		wantErrMsg  string
	}{
		{
			name:       "active never carries an error",
			status:     "Active",
			errCode:    "UpstreamError",
			errMsg:     "Service temporarily unavailable.",
			wantStatus: model.AssetStatusActive,
		},
		{
			name:       "processing stays pending",
			status:     "Processing",
			wantStatus: model.AssetStatusPending,
		},
		{
			name:        "content failure is terminal and surfaces the reason",
			status:      "Failed",
			errCode:     "InvalidParameter.HeightTooSmall",
			errMsg:      "Height must be between 300px and 6000px.",
			wantStatus:  model.AssetStatusFailed,
			wantErrCode: "InvalidParameter.HeightTooSmall",
			wantErrMsg:  "Height must be between 300px and 6000px.",
		},
		{
			name:       "gateway recorded upstream 503 keeps the asset pending",
			status:     "Failed",
			errCode:    "UpstreamError",
			errMsg:     `ark_official CreateAssetGroup failed [http 503]: {"Code":"ServiceUnavailable"}`,
			wantStatus: model.AssetStatusPending,
		},
		{
			name:       "asset level download failure stays failed",
			status:     "Failed",
			errMsg:     "download timeout",
			wantStatus: model.AssetStatusFailed,
			wantErrMsg: "download timeout",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := assetQueryResult(tt.status, "https://cdn.example.com/p.jpg", tt.errCode, tt.errMsg)
			assert.Equal(t, tt.wantStatus, res.Status)
			assert.Equal(t, tt.wantErrCode, res.ErrorCode)
			assert.Equal(t, tt.wantErrMsg, res.ErrorMsg)
			assert.Equal(t, "https://cdn.example.com/p.jpg", res.PreviewURL)
		})
	}
}

func TestRetryableRequestError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "upstream 503", err: &UpstreamError{Status: http.StatusServiceUnavailable}, want: true},
		{name: "wrapped upstream 429", err: fmt.Errorf("auto-create default asset group failed: %w", &UpstreamError{Status: http.StatusTooManyRequests}), want: true},
		{name: "upstream 400", err: &UpstreamError{Status: http.StatusBadRequest}, want: false},
		{name: "connection refused", err: fmt.Errorf("asset request failed: %w", &net.OpError{Op: "dial", Err: errors.New("connection refused")}), want: true},
		{name: "timeout is not retried", err: fmt.Errorf("asset request failed: %w", timeoutNetError{}), want: false},
		{name: "deadline exceeded is not retried", err: fmt.Errorf("asset request failed: %w", context.DeadlineExceeded), want: false},
		{name: "parse failure is not retried", err: errors.New("parse CreateAsset response failed"), want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, retryableRequestError(tt.err))
		})
	}
}

func TestIsTransientUpstreamFailureTransportErrors(t *testing.T) {
	assert.True(t, IsTransientUpstreamFailure(fmt.Errorf("asset request failed: %w", &net.OpError{Op: "dial", Err: errors.New("connection refused")})))
	assert.True(t, IsTransientUpstreamFailure(fmt.Errorf("asset request failed: %w", timeoutNetError{})))
	assert.False(t, IsTransientUpstreamFailure(errors.New("parse CreateAsset response failed")))
	assert.False(t, IsTransientUpstreamFailure(nil))
}

// TestUpstreamErrorClientRejectionStatus 锁定「4xx 语义前移」的边界：只有参数/内容不合规与
// 请求体超长才原样回给下游，鉴权、未找到、限流与服务端故障仍由网关按 502/503 处理。
func TestUpstreamErrorClientRejectionStatus(t *testing.T) {
	tests := []struct {
		name string
		err  *UpstreamError
		want int
	}{
		{name: "http 400", err: &UpstreamError{Status: http.StatusBadRequest}, want: http.StatusBadRequest},
		{name: "http 422", err: &UpstreamError{Status: http.StatusUnprocessableEntity}, want: http.StatusUnprocessableEntity},
		{name: "http 413", err: &UpstreamError{Status: http.StatusRequestEntityTooLarge}, want: http.StatusRequestEntityTooLarge},
		{name: "ark C400 code on http 200", err: &UpstreamError{Code: "C400999"}, want: http.StatusBadRequest},
		{name: "auth failure stays a gateway error", err: &UpstreamError{Status: http.StatusUnauthorized}, want: 0},
		{name: "not found stays a gateway error", err: &UpstreamError{Status: http.StatusNotFound}, want: 0},
		{name: "throttling stays a gateway error", err: &UpstreamError{Status: http.StatusTooManyRequests}, want: 0},
		{name: "server error stays a gateway error", err: &UpstreamError{Status: http.StatusInternalServerError}, want: 0},
		{name: "network level error", err: &UpstreamError{}, want: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.err.ClientRejectionStatus())
		})
	}
}
