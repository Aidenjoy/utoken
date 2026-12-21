package asset

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var fixedTime = time.Date(2026, 7, 16, 11, 13, 38, 0, time.UTC)

func officialConfig(endpoint string) ChannelConfig {
	return ChannelConfig{
		Settings: dto.ChannelOtherSettings{
			AssetUploadProtocol: dto.AssetUploadProtocolArkOfficial,
			AssetAK:             "AKLT-test",
			AssetSK:             "sk-test-secret",
			AssetGroupID:        "group-123",
			AssetProjectName:    "test-project",
		},
	}
}

func newOfficialProtocolForTest(endpoint string) *ArkOfficialProtocol {
	return &ArkOfficialProtocol{
		cfg:      officialConfig(endpoint),
		endpoint: endpoint,
		now:      func() time.Time { return fixedTime },
		// 退避压到毫秒级，避免测试真的等待 300ms/800ms/2s
		retryDelays: []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond},
	}
}

func TestArkOfficialUpload(t *testing.T) {
	var gotQueryAction, gotQueryVersion, gotAuth, gotBody, gotXDate, gotSha256 string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQueryAction = r.URL.Query().Get("Action")
		gotQueryVersion = r.URL.Query().Get("Version")
		gotAuth = r.Header.Get("Authorization")
		gotXDate = r.Header.Get("X-Date")
		gotSha256 = r.Header.Get("X-Content-Sha256")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		_, _ = w.Write([]byte(`{"ResponseMetadata":{"RequestId":"req-1"},"Result":{"Id":"asset-20260224200602-qn7wr"}}`))
	}))
	defer srv.Close()

	p := newOfficialProtocolForTest(srv.URL)
	res, err := p.Upload(UploadRequest{URL: "https://example.com/face.jpg", AssetType: model.AssetTypeImage, Name: "my-asset"})
	require.NoError(t, err)
	assert.Equal(t, "asset-20260224200602-qn7wr", res.AssetID)
	assert.Equal(t, "group-123", res.GroupID)
	assert.Equal(t, "test-project", res.ProjectName)

	assert.Equal(t, "CreateAsset", gotQueryAction)
	assert.Equal(t, "2024-01-01", gotQueryVersion)
	assert.Contains(t, gotBody, `"GroupId":"group-123"`)
	assert.Contains(t, gotBody, `"URL":"https://example.com/face.jpg"`)
	assert.Contains(t, gotBody, `"AssetType":"Image"`)
	// 上游火山要求 Name 必填，请求体必须透传
	assert.Contains(t, gotBody, `"Name":"my-asset"`)
	assert.Contains(t, gotBody, `"ProjectName":"test-project"`)

	assert.Equal(t, "20260716T111338Z", gotXDate)
	// body 哈希必须与请求体一致
	sum := sha256.Sum256([]byte(gotBody))
	assert.Equal(t, hex.EncodeToString(sum[:]), gotSha256)

	// 独立重算完整签名（含规范头块真实值），防止签名头块被空值化
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	canonicalHeaders := "content-type:application/json\n" +
		"host:" + u.Host + "\n" +
		"x-content-sha256:" + gotSha256 + "\n" +
		"x-date:" + gotXDate + "\n"
	canonicalRequest := strings.Join([]string{
		"POST", "/", "Action=CreateAsset&Version=2024-01-01",
		canonicalHeaders, "content-type;host;x-content-sha256;x-date", gotSha256,
	}, "\n")
	stringToSign := strings.Join([]string{
		"HMAC-SHA256", gotXDate, "20260716/cn-beijing/ark/request",
		hexSha256([]byte(canonicalRequest)),
	}, "\n")
	wantSig := hexHmacSha256(deriveSigningKey("sk-test-secret", "20260716", "cn-beijing", "ark"), []byte(stringToSign))
	assert.Contains(t, gotAuth, "Signature="+wantSig)

	// Authorization 格式 + Credential scope
	re := regexp.MustCompile(`^HMAC-SHA256 Credential=AKLT-test/20260716/cn-beijing/ark/request, ` +
		`SignedHeaders=content-type;host;x-content-sha256;x-date, Signature=[0-9a-f]{64}$`)
	assert.Regexp(t, re, gotAuth)
}

func TestArkOfficialSignatureDeterministic(t *testing.T) {
	// 固定输入下签名必须稳定可复现：用独立实现重算 string-to-sign 与签名比对。
	var gotAuths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuths = append(gotAuths, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"ResponseMetadata":{},"Result":{"Id":"asset-x"}}`))
	}))
	defer srv.Close()

	p := newOfficialProtocolForTest(srv.URL)
	for i := 0; i < 2; i++ {
		_, err := p.Upload(UploadRequest{URL: "https://example.com/a.jpg", AssetType: model.AssetTypeImage})
		require.NoError(t, err)
	}
	require.Len(t, gotAuths, 2)
	assert.Equal(t, gotAuths[0], gotAuths[1], "相同输入签名必须一致")

	// 独立重算：固定 host/body/时间下推导签名密钥与 string-to-sign 必须与实现一致
	sk := "sk-test-secret"
	kDate := hmacSha256Test([]byte(sk), []byte("20260716"))
	kRegion := hmacSha256Test(kDate, []byte("cn-beijing"))
	kService := hmacSha256Test(kRegion, []byte("ark"))
	kSigning := hmacSha256Test(kService, []byte("request"))
	assert.Equal(t, deriveSigningKey(sk, "20260716", "cn-beijing", "ark"), kSigning)

	// SK 变化必须导致签名变化
	p2 := newOfficialProtocolForTest(srv.URL)
	p2.cfg.Settings.AssetSK = "another-secret"
	_, err := p2.Upload(UploadRequest{URL: "https://example.com/a.jpg", AssetType: model.AssetTypeImage})
	require.NoError(t, err)
	require.Len(t, gotAuths, 3)
	assert.NotEqual(t, gotAuths[0], gotAuths[2])
}

func hmacSha256Test(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

func TestArkOfficialQueryAndError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "GetAsset", r.URL.Query().Get("Action"))
		b, _ := io.ReadAll(r.Body)
		assert.Contains(t, string(b), `"Id":"asset-x"`)
		// 项目隔离：GetAsset 必须带渠道 ProjectName，否则非 default 项目素材 403
		assert.Contains(t, string(b), `"ProjectName":"test-project"`)
		_, _ = w.Write([]byte(`{"ResponseMetadata":{},"Result":{"Status":"Active","URL":"https://cdn.example.com/p.jpg"}}`))
	}))
	defer srv.Close()

	p := newOfficialProtocolForTest(srv.URL)
	res, err := p.Query("asset-x")
	require.NoError(t, err)
	assert.Equal(t, model.AssetStatusActive, res.Status)
	assert.Equal(t, "https://cdn.example.com/p.jpg", res.PreviewURL)

	// 上游返回 Error 时应报错
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ResponseMetadata":{"Error":{"CodeN":1001,"Code":"InvalidAsset","Message":"asset not found"}},"Result":null}`))
	}))
	defer errSrv.Close()

	p2 := newOfficialProtocolForTest(errSrv.URL)
	_, err = p2.Query("asset-x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "InvalidAsset")
	assert.Contains(t, err.Error(), "asset not found")
}

// TestArkOfficialQueryTerminalErrorMarksFailed 验证终端性上游错误（HTTP 200 信封
// 携带 C400xxx 内容校验错误，如帧率不合规）被转成 failed 结果并透出上游原文，
// 而不是无限期停留在 pending；可重试错误（C500xxx / 限流）仍返回 error 保持轮询。
func TestArkOfficialQueryTerminalErrorMarksFailed(t *testing.T) {
	tests := []struct {
		name       string
		envelope   string
		wantFailed bool
		wantErrMsg string
		wantErrSub string
	}{
		{
			name:       "frame rate rejected (C400999) is terminal",
			envelope:   `{"ResponseMetadata":{"Error":{"CodeN":400999,"Code":"C400999","Message":"Frame rate must be between 23.8 FPS and 60 FPS."}},"Result":null}`,
			wantFailed: true,
			wantErrMsg: "Frame rate must be between 23.8 FPS and 60 FPS.",
		},
		{
			name:       "server error (C500001) is retryable",
			envelope:   `{"ResponseMetadata":{"Error":{"CodeN":500001,"Code":"C500001","Message":"internal service error"}},"Result":null}`,
			wantFailed: false,
			wantErrSub: "C500001",
		},
		{
			name:       "rate limit (C429001) is retryable",
			envelope:   `{"ResponseMetadata":{"Error":{"CodeN":429001,"Code":"C429001","Message":"rate limit exceeded"}},"Result":null}`,
			wantFailed: false,
			wantErrSub: "C429001",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(tt.envelope))
			}))
			defer srv.Close()

			p := newOfficialProtocolForTest(srv.URL)
			res, err := p.Query("asset-x")
			if tt.wantFailed {
				require.NoError(t, err)
				assert.Equal(t, model.AssetStatusFailed, res.Status)
				assert.Equal(t, tt.wantErrMsg, res.ErrorMsg)
				return
			}
			require.Error(t, err)
			assert.Nil(t, res)
			assert.Contains(t, err.Error(), tt.wantErrSub)
		})
	}
}

func TestArkOfficialMissingGroupIDAutoCreatesDefaultGroup(t *testing.T) {
	var actions []string
	bodies := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		action := r.URL.Query().Get("Action")
		actions = append(actions, action)
		b, _ := io.ReadAll(r.Body)
		bodies[action] = string(b)
		switch action {
		case "CreateAssetGroup":
			_, _ = w.Write([]byte(`{"ResponseMetadata":{},"Result":{"Id":"group-auto-1"}}`))
		case "CreateAsset":
			_, _ = w.Write([]byte(`{"ResponseMetadata":{},"Result":{"Id":"asset-1"}}`))
		default:
			t.Errorf("unexpected action %q", action)
		}
	}))
	defer srv.Close()

	p := newOfficialProtocolForTest(srv.URL)
	p.cfg.Settings.AssetGroupID = ""
	res, err := p.Upload(UploadRequest{URL: "https://example.com/a.jpg", AssetType: model.AssetTypeImage})
	require.NoError(t, err)

	// 必须先建组再建素材，且素材落入自动创建的组
	require.Equal(t, []string{"CreateAssetGroup", "CreateAsset"}, actions)
	assert.Contains(t, bodies["CreateAssetGroup"], `"Name":"new-api-assets"`)
	assert.Contains(t, bodies["CreateAsset"], `"GroupId":"group-auto-1"`)
	assert.Equal(t, "group-auto-1", res.GroupID)
	assert.Equal(t, "group-auto-1", res.CreatedGroupID)

	// 填了字面量 "default" 同样视同未配置，走自动建组
	p2 := newOfficialProtocolForTest(srv.URL)
	p2.cfg.Settings.AssetGroupID = "default"
	res2, err2 := p2.Upload(UploadRequest{URL: "https://example.com/b.jpg", AssetType: model.AssetTypeImage})
	require.NoError(t, err2)
	assert.Equal(t, "group-auto-1", res2.GroupID)
	assert.Equal(t, "group-auto-1", res2.CreatedGroupID)
}

func TestCanonicalQueryAndEscape(t *testing.T) {
	tests := []struct {
		in, want string
	}{
		{"abc-XYZ_0.~", "abc-XYZ_0.~"},
		{"a b", "a%20b"},
		{"a/b?c=d&e", "a%2Fb%3Fc%3Dd%26e"},
		{"中文", "%E4%B8%AD%E6%96%87"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, canonicalEscape(tt.in), "input=%q", tt.in)
	}

	q := map[string]string{"Version": "2024-01-01", "Action": "CreateAsset"}
	assert.Equal(t, "Action=CreateAsset&Version=2024-01-01", canonicalQuery(q))
}

func TestNormalizeAssetEndpoint(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    string
		wantErr string
	}{
		{name: "empty keeps the official default", in: "", want: ""},
		{name: "blank keeps the official default", in: "   \n", want: ""},
		{name: "custom gateway is kept", in: "https://aigw.bce.baidu.com/volc", want: "https://aigw.bce.baidu.com/volc"},
		// 路径前缀既参与路由也参与签名，尾斜杠不能被吃掉
		{name: "path and trailing slash are preserved", in: "https://gw.example.com/seedance25/openapi/", want: "https://gw.example.com/seedance25/openapi/"},
		// 运维通常直接复制对接方 curl 里的完整 URL，query 必须剥掉，
		// 否则这一次的 Action 会被固化到后续所有请求上
		{name: "query copied from curl is stripped", in: "https://aigw.bce.baidu.com/volc?Action=CreateAssetGroup&Version=2024-01-01", want: "https://aigw.bce.baidu.com/volc"},
		{name: "fragment is stripped", in: "https://gw.example.com/volc#top", want: "https://gw.example.com/volc"},
		{name: "surrounding whitespace is trimmed", in: "  https://gw.example.com/volc\n", want: "https://gw.example.com/volc"},
		{name: "http is allowed for local gateways", in: "http://127.0.0.1:8080/volc", want: "http://127.0.0.1:8080/volc"},
		{name: "missing scheme", in: "aigw.bce.baidu.com/volc", wantErr: "invalid asset endpoint"},
		{name: "missing host", in: "https:///volc", wantErr: "invalid asset endpoint"},
		{name: "unsupported scheme", in: "ftp://gw.example.com/volc", wantErr: "invalid asset endpoint"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := normalizeAssetEndpoint(tt.in)
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestNewProtocolUsesConfiguredAssetEndpoint(t *testing.T) {
	var gotPath, gotAction, gotVersion, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAction = r.URL.Query().Get("Action")
		gotVersion = r.URL.Query().Get("Version")
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"ResponseMetadata":{},"Result":{"Id":"asset-baidu-1"}}`))
	}))
	defer srv.Close()

	cfg := officialConfig("")
	// 直接从对接方 curl 复制的完整 URL：带 query 也必须能用
	cfg.Settings.AssetEndpoint = srv.URL + "/volc?Action=CreateAssetGroup&Version=2024-01-01"
	proto, err := NewProtocol(cfg)
	require.NoError(t, err)
	ark, ok := proto.(*ArkOfficialProtocol)
	require.True(t, ok)
	assert.Equal(t, srv.URL+"/volc", ark.endpoint)

	res, err := ark.Upload(UploadRequest{URL: "https://example.com/a.jpg", AssetType: model.AssetTypeImage, Name: "a"})
	require.NoError(t, err)
	assert.Equal(t, "asset-baidu-1", res.AssetID)

	assert.Equal(t, "/volc", gotPath)
	// Action/Version 由代码按接口写入，不受配置里剥掉的 query 影响
	assert.Equal(t, "CreateAsset", gotAction)
	assert.Equal(t, "2024-01-01", gotVersion)
	// 换网关不改鉴权模型：未选 bearer 时仍是 AK/SK 的 V4 签名
	assert.Contains(t, gotAuth, "Credential=AKLT-test/")
}

func TestNewProtocolKeepsOfficialEndpointWhenUnset(t *testing.T) {
	proto, err := NewProtocol(officialConfig(""))
	require.NoError(t, err)
	// endpoint 留空即回退官方默认地址，与接入自定义网关前的行为一致
	assert.Equal(t, "", proto.(*ArkOfficialProtocol).endpoint)
}

func TestNewProtocolRejectsInvalidAssetEndpoint(t *testing.T) {
	cfg := officialConfig("")
	cfg.Settings.AssetEndpoint = "aigw.bce.baidu.com/volc"
	_, err := NewProtocol(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid asset endpoint")
}

func TestNewProtocolFixedGatewaysIgnoreAssetEndpoint(t *testing.T) {
	// tokenbit / 星枢无极的网关是各自固定服务，asset_endpoint 不得把它们挪走
	tests := []struct {
		protocol string
		want     string
	}{
		{dto.AssetUploadProtocolBitOfficial, bitOfficialDefaultEndpoint},
		{dto.AssetUploadProtocolXswjOfficial, xswjOfficialEndpoint},
	}
	for _, tt := range tests {
		t.Run(tt.protocol, func(t *testing.T) {
			cfg := officialConfig("")
			cfg.Settings.AssetUploadProtocol = tt.protocol
			cfg.Settings.AssetEndpoint = "https://gw.example.com/volc"
			proto, err := NewProtocol(cfg)
			require.NoError(t, err)
			assert.Equal(t, tt.want, proto.(*ArkOfficialProtocol).endpoint)
		})
	}
}

// TestArkOfficialBearerAuthMode 验证 bearer 鉴权模式（百度智能云 aigw 的 /volc
// 路由只认 API Key）：发 Authorization: Bearer <渠道密钥>，不带 V4 签名的
// X-Date / X-Content-Sha256，也不把 AK/SK 泄到请求里。
func TestArkOfficialBearerAuthMode(t *testing.T) {
	tests := []struct {
		name     string
		apiKey   string
		wantAuth string
	}{
		{name: "single key", apiKey: "sk-channel-key", wantAuth: "Bearer sk-channel-key"},
		// 渠道密钥字段允许多 key 池，整串发出去必然 401，只能取第一条
		{name: "newline separated key pool", apiKey: "sk-first\nsk-second\nsk-third", wantAuth: "Bearer sk-first"},
		{name: "comma separated key pool", apiKey: "sk-first,sk-second", wantAuth: "Bearer sk-first"},
		{name: "surrounding whitespace", apiKey: "  sk-channel-key \n", wantAuth: "Bearer sk-channel-key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var gotAuth, gotXDate, gotSha256 string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotAuth = r.Header.Get("Authorization")
				gotXDate = r.Header.Get("X-Date")
				gotSha256 = r.Header.Get("X-Content-Sha256")
				_, _ = w.Write([]byte(`{"ResponseMetadata":{},"Result":{"Id":"asset-bearer-1"}}`))
			}))
			defer srv.Close()

			p := newOfficialProtocolForTest(srv.URL)
			p.cfg.ApiKey = tt.apiKey
			p.cfg.Settings.AssetAuthMode = dto.AssetAuthModeBearer
			// bearer 模式下 AK/SK 不参与请求，置空以证明确实没用到
			p.cfg.Settings.AssetAK = ""
			p.cfg.Settings.AssetSK = ""

			res, err := p.Upload(UploadRequest{URL: "https://example.com/a.jpg", AssetType: model.AssetTypeImage, Name: "a"})
			require.NoError(t, err)
			assert.Equal(t, "asset-bearer-1", res.AssetID)

			assert.Equal(t, tt.wantAuth, gotAuth)
			assert.Empty(t, gotXDate, "bearer 模式不应发签名头")
			assert.Empty(t, gotSha256, "bearer 模式不应发签名头")
		})
	}
}

// TestNewProtocolBearerAuthValidation 验证 bearer 模式改用渠道密钥做必填校验：
// 没有 AK/SK 也能构造（否则会拦住只发 API Key 的网关），但没渠道密钥必须报错。
func TestNewProtocolBearerAuthValidation(t *testing.T) {
	cfg := officialConfig("")
	cfg.Settings.AssetAuthMode = dto.AssetAuthModeBearer
	cfg.Settings.AssetAK = ""
	cfg.Settings.AssetSK = ""
	cfg.ApiKey = ""
	_, err := NewProtocol(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires a channel api key")

	cfg.ApiKey = "sk-channel-key"
	proto, err := NewProtocol(cfg)
	require.NoError(t, err)
	assert.NotNil(t, proto)

	// v4 模式（默认）仍要求 AK/SK，行为与接入鉴权开关前一致
	cfg.Settings.AssetAuthMode = ""
	_, err = NewProtocol(cfg)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "requires asset_ak and asset_sk")
}

func TestAssetAuthModeOrDefault(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty falls back to v4", in: "", want: dto.AssetAuthModeV4},
		{name: "explicit v4", in: "v4", want: dto.AssetAuthModeV4},
		{name: "bearer", in: "bearer", want: dto.AssetAuthModeBearer},
		{name: "bearer with whitespace", in: "  bearer \n", want: dto.AssetAuthModeBearer},
		// 无法识别的取值必须回落签名而不是 bearer：后者会把 SK 当明文令牌发出去
		{name: "unknown falls back to v4", in: "Bearer", want: dto.AssetAuthModeV4},
		{name: "garbage falls back to v4", in: "oauth2", want: dto.AssetAuthModeV4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := dto.ChannelOtherSettings{AssetAuthMode: tt.in}
			assert.Equal(t, tt.want, s.AssetAuthModeOrDefault())
		})
	}
	var nilSettings *dto.ChannelOtherSettings
	assert.Equal(t, dto.AssetAuthModeV4, nilSettings.AssetAuthModeOrDefault())
}

// TestArkOfficialQueryAssetLevelError 验证素材级失败原因（Result.Error）被透出。
// 这与信封层 ResponseMetadata.Error 是两条路径：后者 HTTP 200 也会让 call() 报错，
// 前者是 HTTP 200 + Status=Failed，不透出的话用户只看到“失败”而不知道原因。
func TestArkOfficialQueryAssetLevelError(t *testing.T) {
	tests := []struct {
		name       string
		result     string
		wantStatus string
		wantErrMsg string
	}{
		{
			// 百度网关对图片高宽有 300–6000px 约束，小图会进这个终态
			name:       "failed with message",
			result:     `{"Status":"Failed","Error":{"Code":"InvalidParameter.HeightTooSmall","Message":"Height must be between 300px and 6000px."}}`,
			wantStatus: model.AssetStatusFailed,
			wantErrMsg: "Height must be between 300px and 6000px.",
		},
		{
			name:       "failed with code only",
			result:     `{"Status":"Failed","Error":{"Code":"InvalidParameter.HeightTooSmall","Message":""}}`,
			wantStatus: model.AssetStatusFailed,
			wantErrMsg: "InvalidParameter.HeightTooSmall",
		},
		{
			// 上游在成功时也带空 Error 对象，不得当成失败原因写进日志
			name:       "active with empty error object",
			result:     `{"Status":"Active","URL":"","Error":{"Code":"","Message":""}}`,
			wantStatus: model.AssetStatusActive,
			wantErrMsg: "",
		},
		{
			name:       "processing without error field",
			result:     `{"Status":"Processing"}`,
			wantStatus: model.AssetStatusPending,
			wantErrMsg: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"ResponseMetadata":{},"Result":` + tt.result + `}`))
			}))
			defer srv.Close()

			p := newOfficialProtocolForTest(srv.URL)
			res, err := p.Query("asset-x")
			require.NoError(t, err)
			assert.Equal(t, tt.wantStatus, res.Status)
			assert.Equal(t, tt.wantErrMsg, res.ErrorMsg)
		})
	}
}

// TestArkOfficialRetriesTransientWriteFailure 上游限流/503 必须由平台内部重试，
// 不能把限流原样回给下游——否则客户永远创建不成功。
func TestArkOfficialRetriesTransientWriteFailure(t *testing.T) {
	tests := []struct {
		name   string
		status int
	}{
		{name: "service unavailable", status: http.StatusServiceUnavailable},
		{name: "rate limited", status: http.StatusTooManyRequests},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var attempts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				if attempts.Load() < 3 {
					w.WriteHeader(tt.status)
					_, _ = w.Write([]byte(`{"ResponseMetadata":{"Error":{"Code":"ServiceUnavailable","Message":"Service temporarily unavailable."}}}`))
					return
				}
				_, _ = w.Write([]byte(`{"ResponseMetadata":{},"Result":{"Id":"asset-after-retry"}}`))
			}))
			defer srv.Close()

			p := newOfficialProtocolForTest(srv.URL)
			res, err := p.Upload(UploadRequest{URL: "https://example.com/a.jpg", AssetType: model.AssetTypeImage, Name: "a"})
			require.NoError(t, err)
			assert.Equal(t, "asset-after-retry", res.AssetID)
			assert.Equal(t, int32(3), attempts.Load())
		})
	}
}

// TestArkOfficialWriteRetryStops 内容类拒绝不重试；瞬时故障重试到退避耗尽后仍要报错，
// 且必须能被识别为瞬时故障（控制层据此对外回 503 而不是把上游原文当失败原因）。
func TestArkOfficialWriteRetryStops(t *testing.T) {
	tests := []struct {
		name          string
		status        int
		wantAttempts  int
		wantTransient bool
	}{
		{name: "content rejection is not retried", status: http.StatusBadRequest, wantAttempts: 1},
		{
			name:          "transient failure exhausts retries",
			status:        http.StatusServiceUnavailable,
			wantAttempts:  4,
			wantTransient: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var attempts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(`{"ResponseMetadata":{"Error":{"Code":"X","Message":"upstream detail"}}}`))
			}))
			defer srv.Close()

			p := newOfficialProtocolForTest(srv.URL)
			_, err := p.Upload(UploadRequest{URL: "https://example.com/a.jpg", AssetType: model.AssetTypeImage, Name: "a"})
			require.Error(t, err)
			assert.Equal(t, int32(tt.wantAttempts), attempts.Load())
			assert.Equal(t, tt.wantTransient, IsTransientUpstreamFailure(err))
		})
	}
}

// TestArkOfficialQueryDoesNotRetry 读路径不重试：GetAsset 失败本就降级为 pending，
// 重试只会拖慢列表/详情响应。
func TestArkOfficialQueryDoesNotRetry(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"ResponseMetadata":{"Error":{"Code":"ServiceUnavailable"}}}`))
	}))
	defer srv.Close()

	p := newOfficialProtocolForTest(srv.URL)
	_, err := p.Query("asset-x")
	require.Error(t, err)
	assert.Equal(t, int32(1), attempts.Load())
}

// TestArkOfficialQueryKeepsTransientAssetErrorPending 网关把上游 503 挂到素材记录上时，
// 素材必须保持 pending 且不写错误字段（等下一轮复查自愈）；只有内容类终态失败才落 failed。
func TestArkOfficialQueryKeepsTransientAssetErrorPending(t *testing.T) {
	tests := []struct {
		name        string
		result      string
		wantStatus  string
		wantErrCode string
		wantErrMsg  string
	}{
		{
			name:       "gateway recorded upstream 503 on the asset",
			result:     `{"Status":"Failed","Error":{"Code":"UpstreamError","Message":"ark_official CreateAssetGroup failed [http 503]: {\"Code\":\"ServiceUnavailable\",\"Message\":\"Service temporarily unavailable.\"}"}}`,
			wantStatus: model.AssetStatusPending,
		},
		{
			name:       "throttling recorded on the asset",
			result:     `{"Status":"Failed","Error":{"Code":"Throttling","Message":"rate limit exceeded"}}`,
			wantStatus: model.AssetStatusPending,
		},
		{
			name:        "content failure stays terminal",
			result:      `{"Status":"Failed","Error":{"Code":"InvalidParameter.HeightTooSmall","Message":"Height must be between 300px and 6000px."}}`,
			wantStatus:  model.AssetStatusFailed,
			wantErrCode: "InvalidParameter.HeightTooSmall",
			wantErrMsg:  "Height must be between 300px and 6000px.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"ResponseMetadata":{},"Result":` + tt.result + `}`))
			}))
			defer srv.Close()

			p := newOfficialProtocolForTest(srv.URL)
			res, err := p.Query("asset-x")
			require.NoError(t, err)
			assert.Equal(t, tt.wantStatus, res.Status)
			assert.Equal(t, tt.wantErrCode, res.ErrorCode)
			assert.Equal(t, tt.wantErrMsg, res.ErrorMsg)
		})
	}
}

func TestParseRetryAfter(t *testing.T) {
	tests := []struct {
		name   string
		header string
		want   time.Duration
	}{
		{name: "empty", header: "", want: 0},
		{name: "seconds", header: "1", want: time.Second},
		{name: "capped", header: "60", want: arkMaxRetryAfterDelay},
		{name: "zero", header: "0", want: 0},
		{name: "negative", header: "-5", want: 0},
		{name: "garbage", header: "soon", want: 0},
		{
			name:   "http date in the future is capped",
			header: time.Now().Add(time.Hour).UTC().Format(http.TimeFormat),
			want:   arkMaxRetryAfterDelay,
		},
		{
			name:   "http date in the past",
			header: time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat),
			want:   0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, parseRetryAfter(tt.header))
		})
	}
}
