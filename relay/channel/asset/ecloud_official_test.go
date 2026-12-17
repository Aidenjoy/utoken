package asset

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ecloudConfig() ChannelConfig {
	return ChannelConfig{
		Settings: dto.ChannelOtherSettings{
			AssetUploadProtocol: dto.AssetUploadProtocolEcloud,
			AssetAK:             "testid",
			AssetSK:             "testsecret",
			AssetGroupID:        "group-20260731170706-sbjbr",
		},
	}
}

// resetEcloudClock 将时钟状态重置为生产默认（北京墙钟基准、零漂移）。
func resetEcloudClock() {
	ecloudBaseOffset.Store(ecloudBeijingOffset)
	ecloudClockDrift.Store(0)
}

func newEcloudProtocolForTest(endpoint string) *EcloudOfficialProtocol {
	resetEcloudClock()
	return &EcloudOfficialProtocol{
		cfg:      ecloudConfig(),
		endpoint: endpoint,
		now:      func() time.Time { return fixedTime },
	}
}

// TestEcloudTimestampDefaultsToBeijingWallClock 默认按北京时间墙钟渲染 Timestamp：
// 真实 AK/SK 实测北京墙钟恒通过、真 UTC 恒被 INVALID_PARAMETER 拒绝；
// 官方 Python/Java/Postman 示例亦均以本地时间 + 字面 Z 生成。
func TestEcloudTimestampDefaultsToBeijingWallClock(t *testing.T) {
	t.Cleanup(resetEcloudClock)
	resetEcloudClock()
	got := ecloudTimestamp(fixedTime)
	assert.Equal(t, fixedTime.UTC().Add(8*time.Hour).Format(ecloudTimestampLayout), got.Format(ecloudTimestampLayout))
}

// TestSignEcloudRequestMatchesOfficialExample 用移动云《通用签名机制》文档中的
// 官方示例（AK=testid/SK=testsecret，GET /api/keypair）校验签名算法实现。
func TestSignEcloudRequestMatchesOfficialExample(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "https://ecloud.10086.cn/api/keypair", nil)
	require.NoError(t, err)
	signEcloudRequest(req, ecloudSignParams{
		AK:    "testid",
		SK:    "testsecret",
		Path:  "/api/keypair",
		Now:   time.Date(2017, 1, 11, 15, 15, 11, 0, time.UTC),
		Nonce: "9d81ffbeaaf7477390db5df577bb3299",
	})

	q := req.URL.Query()
	assert.Equal(t, "2976158792407a581305786b2a82c56d9b007362", q.Get("Signature"))
	assert.Equal(t, "testid", q.Get("AccessKey"))
	assert.Equal(t, "2017-01-11T15%3A15%3A11Z", url.QueryEscape(q.Get("Timestamp")))
	assert.Equal(t, "HmacSHA1", q.Get("SignatureMethod"))
	assert.Equal(t, "V2.0", q.Get("SignatureVersion"))
	// 实际 URL 也用全转义的规范串（%3A 冒号）——已用真实 AK/SK 实测通过的形态，
	// 网关先 URL 解码再校验；q.Get 会自动解码还原
	assert.Contains(t, req.URL.RawQuery, "Timestamp=2017-01-11T15%3A15%3A11Z")
}

func TestEcloudUpload(t *testing.T) {
	var gotMethod, gotPath, gotContentType, gotBody string
	var gotQuery url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotContentType = r.Header.Get("Content-Type")
		gotQuery = r.URL.Query()
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = w.Write([]byte(`{"requestId":"req-1","state":"OK","errorCode":"","errorMessage":"","body":"asset-20260731170718-dbnvv"}`))
	}))
	defer srv.Close()

	p := newEcloudProtocolForTest(srv.URL)
	res, err := p.Upload(UploadRequest{URL: "https://example.com/test.mp4", AssetType: model.AssetTypeVideo, Name: "产品介绍视频"})
	require.NoError(t, err)
	assert.Equal(t, "asset-20260731170718-dbnvv", res.AssetID)
	assert.Equal(t, "group-20260731170706-sbjbr", res.GroupID)

	assert.Equal(t, http.MethodPost, gotMethod)
	assert.Equal(t, "/api/openapi-maas/exp/aicc/v2/asset", gotPath)
	assert.Equal(t, "application/json", gotContentType)
	assert.Contains(t, gotBody, `"groupId":"group-20260731170706-sbjbr"`)
	assert.Contains(t, gotBody, `"assetName":"产品介绍视频"`)
	assert.Contains(t, gotBody, `"assetUrl":"https://example.com/test.mp4"`)
	assert.Contains(t, gotBody, `"assetType":"Video"`)

	// 签名公共参数齐全，且 Signature 可被独立重算
	for _, name := range []string{"Version", "AccessKey", "Timestamp", "SignatureMethod", "SignatureVersion", "SignatureNonce", "Signature"} {
		assert.NotEmpty(t, gotQuery.Get(name), "missing query param %s", name)
	}
	assert.Equal(t, fixedTime.UTC().Add(8*time.Hour).Format("2006-01-02T15:04:05Z"), gotQuery.Get("Timestamp"))
	signed := map[string]string{}
	for k, v := range gotQuery {
		if k != "Signature" && len(v) > 0 {
			signed[k] = v[0]
		}
	}
	stringToSign := strings.Join([]string{
		http.MethodPost,
		canonicalEscape("/api/openapi-maas/exp/aicc/v2/asset"),
		hexSha256([]byte(canonicalQuery(signed))),
	}, "\n")
	mac := hmac.New(sha1.New, []byte("BC_SIGNATURE&testsecret"))
	mac.Write([]byte(stringToSign))
	assert.Equal(t, hex.EncodeToString(mac.Sum(nil)), gotQuery.Get("Signature"))
}

func TestEcloudUploadTruncatesLongName(t *testing.T) {
	var gotName string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			AssetName string `json:"assetName"`
		}
		b, _ := io.ReadAll(r.Body)
		require.NoError(t, common.Unmarshal(b, &body))
		gotName = body.AssetName
		_, _ = w.Write([]byte(`{"state":"OK","body":"asset-1"}`))
	}))
	defer srv.Close()

	p := newEcloudProtocolForTest(srv.URL)
	_, err := p.Upload(UploadRequest{
		URL:       "https://example.com/test.mp4",
		AssetType: model.AssetTypeVideo,
		Name:      strings.Repeat("名", 100),
	})
	require.NoError(t, err)
	// 上游限制素材名称最长 64 个字符（按字符而非字节）
	assert.Equal(t, strings.Repeat("名", 64), gotName)
}

func TestEcloudUploadErrorEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"requestId":"req-2","state":"ERROR","errorCode":"GROUP_NOT_FOUND","errorMessage":"asset group not exist"}`))
	}))
	defer srv.Close()

	p := newEcloudProtocolForTest(srv.URL)
	_, err := p.Upload(UploadRequest{URL: "https://example.com/a.jpg", AssetType: model.AssetTypeImage, Name: "a"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GROUP_NOT_FOUND")
	assert.Contains(t, err.Error(), "asset group not exist")
}

func TestEcloudUploadAutoCreatesGroup(t *testing.T) {
	var groupBody, assetBody struct {
		path string
		body string
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/api/openapi-maas/exp/aicc/v2/asset-group":
			groupBody.path = r.URL.Path
			groupBody.body = string(b)
			_, _ = w.Write([]byte(`{"state":"OK","body":{"groupId":"group-auto-1","groupType":"AIGC","groupName":"new-api-assets"}}`))
		case "/api/openapi-maas/exp/aicc/v2/asset":
			assetBody.path = r.URL.Path
			assetBody.body = string(b)
			_, _ = w.Write([]byte(`{"state":"OK","body":"asset-1"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	cfg := ecloudConfig()
	cfg.Settings.AssetGroupID = ""
	p := &EcloudOfficialProtocol{cfg: cfg, endpoint: srv.URL, now: func() time.Time { return fixedTime }}
	res, err := p.Upload(UploadRequest{URL: "https://example.com/a.jpg", AssetType: model.AssetTypeImage, Name: "a"})
	require.NoError(t, err)
	assert.Equal(t, "asset-1", res.AssetID)
	assert.Equal(t, "group-auto-1", res.GroupID)
	assert.Equal(t, "group-auto-1", res.CreatedGroupID)

	// 先建组（AIGC 类型 + 默认组名），再用新建的组注册素材
	assert.Equal(t, "/api/openapi-maas/exp/aicc/v2/asset-group", groupBody.path)
	assert.Contains(t, groupBody.body, `"groupType":"AIGC"`)
	assert.Contains(t, groupBody.body, `"groupName":"new-api-assets"`)
	assert.Equal(t, "/api/openapi-maas/exp/aicc/v2/asset", assetBody.path)
	assert.Contains(t, assetBody.body, `"groupId":"group-auto-1"`)
}

func TestEcloudAssetManagement(t *testing.T) {
	type requestRecord struct {
		method string
		path   string
		body   string
	}
	var requests []requestRecord
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		requests = append(requests, requestRecord{method: r.Method, path: r.URL.Path, body: string(body)})
		switch {
		case r.Method == http.MethodPost && r.URL.Path == ecloudAssetGroupPath:
			_, _ = w.Write([]byte(`{"state":"OK","body":{"groupId":"group-live"}}`))
		case r.Method == http.MethodPost && r.URL.Path == ecloudAssetPath:
			_, _ = w.Write([]byte(`{"state":"OK","body":"asset-live"}`))
		default:
			_, _ = w.Write([]byte(`{"state":"OK","body":null}`))
		}
	}))
	defer srv.Close()

	p := newEcloudProtocolForTest(srv.URL)
	groupID, err := p.CreateAssetGroup("group-name", "group-description", "AIGC", "project-x")
	require.NoError(t, err)
	assert.Equal(t, "group-live", groupID)
	created, err := p.CreateAssetInGroup(groupID, "https://example.com/a.jpg", model.AssetTypeImage, "asset-name", "project-x")
	require.NoError(t, err)
	assert.Equal(t, "asset-live", created.AssetID)
	assert.Equal(t, "group-live", created.GroupID)
	assert.Equal(t, "project-x", created.ProjectName)
	require.NoError(t, p.UpdateAsset(created.AssetID, "asset-renamed", "project-x"))
	require.NoError(t, p.UpdateAssetGroup(groupID, "group-renamed", "description-renamed", "project-x"))
	require.NoError(t, p.DeleteAsset(created.AssetID, "project-x"))
	require.NoError(t, p.DeleteAssetGroup(groupID, "project-x"))

	require.Len(t, requests, 6)
	gotRequests := make([]string, 0, len(requests))
	for _, req := range requests {
		gotRequests = append(gotRequests, req.method+" "+req.path)
	}
	assert.Equal(t, []string{
		"POST " + ecloudAssetGroupPath,
		"POST " + ecloudAssetPath,
		"PUT " + ecloudAssetPath + "/asset-live",
		"PUT " + ecloudAssetGroupPath + "/group-live",
		"DELETE " + ecloudAssetPath + "/asset-live",
		"DELETE " + ecloudAssetGroupPath + "/group-live",
	}, gotRequests)
	assert.Empty(t, requests[4].body)
	assert.Empty(t, requests[5].body)
	assert.JSONEq(t, `{"groupType":"AIGC","groupName":"group-name","description":"group-description"}`, requests[0].body)
	assert.JSONEq(t, `{"groupId":"group-live","assetName":"asset-name","assetUrl":"https://example.com/a.jpg","assetType":"Image"}`, requests[1].body)
	assert.JSONEq(t, `{"assetName":"asset-renamed"}`, requests[2].body)
	assert.JSONEq(t, `{"groupName":"group-renamed","description":"description-renamed"}`, requests[3].body)
}

func TestNewEcloudProtocolSupportsAssetManagement(t *testing.T) {
	proto, err := NewProtocol(ecloudConfig())
	require.NoError(t, err)
	require.Implements(t, (*AssetManagement)(nil), proto)
}

func TestEcloudRetriesOnTimestampError(t *testing.T) {
	t.Cleanup(resetEcloudClock)
	resetEcloudClock()

	// 上游时钟比本地快 1 小时：首次请求被拒，用响应 Date 头刷新漂移后重试成功
	serverNow := fixedTime.Add(time.Hour)
	var timestamps []string
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", serverNow.UTC().Format(http.TimeFormat))
		timestamps = append(timestamps, r.URL.Query().Get("Timestamp"))
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errorMessage":"Invalid parameter Timestamp ","errorCode":"INVALID_PARAMETER","state":"ERROR","requestId":"req-x"}`))
			return
		}
		_, _ = w.Write([]byte(`{"state":"OK","body":"asset-1"}`))
	}))
	defer srv.Close()

	p := newEcloudProtocolForTest(srv.URL)
	res, err := p.Upload(UploadRequest{URL: "https://example.com/a.jpg", AssetType: model.AssetTypeImage, Name: "a"})
	require.NoError(t, err)
	assert.Equal(t, "asset-1", res.AssetID)
	require.Equal(t, 2, calls)
	assert.Equal(t, fixedTime.UTC().Add(8*time.Hour).Format(ecloudTimestampLayout), timestamps[0])
	// 重试时已按 Date 头刷新秒级漂移（+1h），时区基准（+8h）保持不变
	assert.Equal(t, serverNow.UTC().Add(8*time.Hour).Format(ecloudTimestampLayout), timestamps[1])
}

// TestEcloudRetriesOnTimestampErrorWithoutDateHeader 上游拒绝且无 Date 头时，
// 回退启发式：从北京墙钟（+8）切到真实 UTC 重试。
func TestEcloudRetriesOnTimestampErrorWithoutDateHeader(t *testing.T) {
	t.Cleanup(resetEcloudClock)
	resetEcloudClock()

	var timestamps []string
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header()["Date"] = nil // 抑制 net/http 自动添加的 Date 头
		timestamps = append(timestamps, r.URL.Query().Get("Timestamp"))
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errorMessage":"Invalid parameter Timestamp ","errorCode":"INVALID_PARAMETER","state":"ERROR","requestId":"req-x"}`))
			return
		}
		_, _ = w.Write([]byte(`{"state":"OK","body":"asset-1"}`))
	}))
	defer srv.Close()

	p := newEcloudProtocolForTest(srv.URL)
	res, err := p.Upload(UploadRequest{URL: "https://example.com/a.jpg", AssetType: model.AssetTypeImage, Name: "a"})
	require.NoError(t, err)
	assert.Equal(t, "asset-1", res.AssetID)
	require.Equal(t, 2, calls)
	assert.Equal(t, fixedTime.UTC().Add(8*time.Hour).Format(ecloudTimestampLayout), timestamps[0])
	assert.Equal(t, fixedTime.UTC().Format(ecloudTimestampLayout), timestamps[1])
}

func TestEcloudQuery(t *testing.T) {
	tests := []struct {
		name       string
		resp       string
		wantStatus string
		wantURL    string
		wantErr    string
	}{
		{
			name:       "active",
			resp:       `{"state":"OK","body":{"assetId":"asset-1","assetUrl":"https://cdn.example.com/preview.png","status":"ACTIVE"}}`,
			wantStatus: model.AssetStatusActive,
			wantURL:    "https://cdn.example.com/preview.png",
		},
		{
			name:       "processing",
			resp:       `{"state":"OK","body":{"assetId":"asset-1","status":"PROCESSING"}}`,
			wantStatus: model.AssetStatusPending,
		},
		{
			name:       "failed",
			resp:       `{"state":"OK","body":{"assetId":"asset-1","status":"FAILED","errorMessage":"download timeout"}}`,
			wantStatus: model.AssetStatusFailed,
			wantErr:    "download timeout",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotMethod, gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotMethod = r.Method
				gotPath = r.URL.Path
				_, _ = w.Write([]byte(tt.resp))
			}))
			defer srv.Close()

			p := newEcloudProtocolForTest(srv.URL)
			res, err := p.Query("asset-20260731170718-dbnvv")
			require.NoError(t, err)
			assert.Equal(t, http.MethodGet, gotMethod)
			assert.Equal(t, "/api/openapi-maas/exp/aicc/v2/asset/asset-20260731170718-dbnvv", gotPath)
			assert.Equal(t, tt.wantStatus, res.Status)
			assert.Equal(t, tt.wantURL, res.PreviewURL)
			assert.Equal(t, tt.wantErr, res.ErrorMsg)
		})
	}
}
