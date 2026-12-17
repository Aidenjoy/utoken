package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
	"gorm.io/gorm"
)

const ArkVersion = "2024-01-01"

var ErrArkUnconfigured = errors.New("desktop Ark asset channel is unavailable")
var ErrArkUpstream = errors.New("Ark upstream request failed")

// Ark channel IDs are server-managed. They never alias positive, user-editable
// creative_model_services IDs, including IDs supplied by the caller.
func ArkChannelID() int {
	id := common.GetEnvOrDefault("DESKTOP_ARK_ASSET_CHANNEL_ID", 0)
	if id <= 0 || id > 2147483647 {
		return 0
	}
	return -id
}

// ArkRegion 使用方舟账号实际区域，签名和下游响应保持一致。
func ArkRegion() string { return common.GetEnvOrDefaultString("DESKTOP_ARK_REGION", "cn-beijing") }

// ArkVideoServiceAllowed 校验允许复用官方素材的视频服务及凭证快照。
func ArkVideoServiceAllowed(cfg modelclient.Config) bool {
	if cfg.ServiceID <= 0 || cfg.CredentialVersion <= 0 || ArkChannelID() >= 0 {
		return false
	}
	binding := fmt.Sprintf("%d:%d", cfg.ServiceID, cfg.CredentialVersion)
	for _, entry := range strings.Split(os.Getenv("DESKTOP_ARK_VIDEO_SERVICE_BINDINGS"), ",") {
		if strings.TrimSpace(entry) == binding {
			return true
		}
	}
	return false
}

// ArkPayload 是在完成归属校验后构造的官方服务请求，不直接转发客户端原始 JSON。
type ArkPayload struct {
	ID          string `json:"Id,omitempty"`
	Name        string `json:"Name,omitempty"`
	GroupID     string `json:"GroupId,omitempty"`
	GroupType   string `json:"GroupType,omitempty"`
	Description string `json:"Description,omitempty"`
	AssetType   string `json:"AssetType,omitempty"`
	URL         string `json:"URL,omitempty"`
	ProjectName string `json:"ProjectName"`
}

// ArkResult 只解码创建与审核必需的字段，不在业务对象里留存上游原始响应。
type ArkResult struct {
	ID         string `json:"Id"`
	Status     string `json:"Status"`
	URL        string `json:"URL"`
	PreviewURL string `json:"PreviewURL"`
	Error      *struct {
		Code string `json:"Code"`
	} `json:"Error"`
}

var arkClient = &http.Client{
	Timeout:       20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Adapted from yunb relay/channel/asset/sign.go for fixed Ark POST requests.
// The signed host and request path are never taken from the incoming request.
func signArkRequest(req *http.Request, body []byte, ak, sk, region string) {
	timestamp := time.Now().UTC().Format("20060102T150405Z")
	digest := fmt.Sprintf("%x", sha256.Sum256(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Content-Sha256", digest)
	req.Header.Set("X-Date", timestamp)
	const headers = "content-type;host;x-content-sha256;x-date"
	canonical := strings.Join([]string{"POST", "/", req.URL.RawQuery, "content-type:application/json", "host:" + req.URL.Host,
		"x-content-sha256:" + digest, "x-date:" + timestamp, "", headers, digest}, "\n")
	scope := timestamp[:8] + "/" + region + "/ark/request"
	toSign := fmt.Sprintf("HMAC-SHA256\n%s\n%s\n%x", timestamp, scope, sha256.Sum256([]byte(canonical)))
	key := []byte(sk)
	for _, value := range []string{timestamp[:8], region, "ark", "request", toSign} {
		hash := hmac.New(sha256.New, key)
		hash.Write([]byte(value))
		key = hash.Sum(nil)
	}
	req.Header.Set("Authorization", fmt.Sprintf("HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s", ak, scope, headers, hex.EncodeToString(key)))
}

// CallArkAsset 只向明确配置的官方域名或本机模拟端发起受限签名请求。
func CallArkAsset(ctx context.Context, channel int, action string, payload ArkPayload) (*ArkResult, error) {
	ak, sk := os.Getenv("DESKTOP_ARK_ACCESS_KEY"), os.Getenv("DESKTOP_ARK_SECRET_KEY")
	if channel >= 0 || channel != ArkChannelID() || ak == "" || sk == "" {
		return nil, ErrArkUnconfigured
	}
	endpoint := strings.TrimSuffix(common.GetEnvOrDefaultString("DESKTOP_ARK_ENDPOINT", "https://open.volcengineapi.com"), "/")
	if endpoint != "https://open.volcengineapi.com" {
		// Non-official endpoints are restricted to an explicitly enabled loopback mock.
		u, err := url.Parse(endpoint)
		if err != nil || u.Scheme != "http" || u.User != nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || os.Getenv("CREATIVE_MODEL_ALLOW_LOOPBACK") != "true" {
			return nil, ErrArkUnconfigured
		}
	}
	body, err := common.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", endpoint+"/?Action="+url.QueryEscape(action)+"&Version="+ArkVersion, bytes.NewReader(body))
	if err != nil {
		return nil, ErrArkUnconfigured
	}
	signArkRequest(req, body, ak, sk, ArkRegion())
	resp, err := arkClient.Do(req)
	if err != nil {
		return nil, ErrArkUpstream
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrArkUpstream
	}
	response, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(response) > 1<<20 {
		return nil, ErrArkUpstream
	}
	var envelope struct {
		Meta *struct {
			Error *struct{} `json:"Error"`
		} `json:"ResponseMetadata"`
		Result *ArkResult `json:"Result"`
	}
	if common.Unmarshal(response, &envelope) != nil || envelope.Meta == nil || envelope.Meta.Error != nil {
		return nil, ErrArkUpstream
	}
	if envelope.Result == nil {
		envelope.Result = &ArkResult{}
	}
	r := envelope.Result
	if strings.HasPrefix(action, "Create") && (len(r.ID) > 191 || !upstreamAssetID.MatchString(r.ID)) {
		return nil, ErrArkUpstream
	}
	if payload.ID != "" && r.ID != "" && r.ID != payload.ID {
		return nil, ErrArkUpstream
	}
	return r, nil
}

// RefreshArkAsset 按本地绑定项目查询方舟素材并保存确定的审核结果。
func RefreshArkAsset(ctx context.Context, a *model.Asset) error {
	r, err := CallArkAsset(ctx, a.ChannelID, "GetAsset", ArkPayload{ID: a.AssetID, ProjectName: a.ProjectName})
	if err != nil {
		return err
	}
	status := model.AssetStatusPending
	switch strings.ToLower(r.Status) {
	case "active", "success", "succeeded", "completed":
		status = model.AssetStatusActive
	case "failed", "error", "expired":
		status = model.AssetStatusFailed
	}
	if r.PreviewURL == "" {
		r.PreviewURL = r.URL
	}
	code := ""
	if r.Error != nil && len(r.Error.Code) <= 191 {
		code = r.Error.Code
	}
	return model.CompleteAssetReview(a, status, r.PreviewURL, code, "")
}

// CreateArkGroup 申请真实组号并登记本地归属，不接受自报上游 ID。
func CreateArkGroup(ctx context.Context, owner, channel int, name, description, groupType, project string) (string, error) {
	payload := ArkPayload{Name: name, GroupType: groupType, ProjectName: project}
	if description != "" {
		payload.Description = description
	}
	result, err := CallArkAsset(ctx, channel, "CreateAssetGroup", payload)
	if err != nil {
		return "", err
	}
	group := model.AssetGroup{UserID: owner, ChannelID: channel, GroupID: result.ID, Name: name, Description: description, GroupType: groupType, ProjectName: project}
	return result.ID, model.InsertOwnedArkGroup(&group)
}

// When GroupId is omitted use the same per-user project default on retries.
func DefaultArkGroup(ctx context.Context, owner, channel int, project string) (string, error) {
	const name = "new-api-assets"
	if channel == 0 {
		return "", ErrArkUnconfigured
	}
	id, err := model.DefaultArkGroupID(owner, channel, name, project)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return CreateArkGroup(ctx, owner, channel, name, "", model.AssetGroupTypeDefault, project)
	}
	return id, err
}
