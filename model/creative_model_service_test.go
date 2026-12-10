package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createTestModelService(t *testing.T, userID int, name, baseURL, apiKey string) *CreativeModelService {
	t.Helper()
	service := &CreativeModelService{Name: name, BaseURL: baseURL}
	require.NoError(t, CreateCreativeModelService(userID, service, apiKey))
	t.Cleanup(func() {
		DB.Unscoped().Where("user_id = ?", userID).Delete(&CreativeModelService{})
		DB.Unscoped().Where("service_id = ?", service.ID).Delete(&CreativeModelCredential{})
	})
	return service
}

func TestCreativeModelServiceLifecycle(t *testing.T) {
	common.CryptoSecret = "creative-test-secret"
	const userID = 9201
	service := createTestModelService(t, userID, "primary", "https://api.example.com", "sk-original-key-1234")

	assert.Equal(t, 1, service.Version)
	assert.Equal(t, "sk-o****1234", service.APIKeyHint)
	// 密文与明文都不得出现在任何返回给前端的 JSON 中
	serialized, err := common.Marshal(service)
	require.NoError(t, err)
	assert.NotContains(t, string(serialized), "encryptedKey")
	assert.NotContains(t, string(serialized), "sk-original-key-1234")
	assert.NotContains(t, string(serialized), service.EncryptedKey)

	// 归属隔离：其他用户既不能读取也不能删除
	_, err = GetCreativeModelService(userID+1, service.ID)
	require.Error(t, err)
	require.Error(t, DeleteCreativeModelService(userID+1, service.ID))

	// 更新密钥生成新凭证版本，旧版本仍可用于历史任务
	textModel := "gpt-test"
	updated, err := UpdateCreativeModelService(userID, service.ID, &CreativeModelServiceUpdate{
		Name: "primary", BaseURL: "https://api.example.com", TextModel: &textModel,
	}, "sk-rotated-key-5678")
	require.NoError(t, err)
	assert.Equal(t, 2, updated.Version)
	assert.Equal(t, "sk-r****5678", updated.APIKeyHint)
	assert.Equal(t, "gpt-test", updated.TextModel)

	// 只改名称与地址时，未提交的能力模型保留原值
	renamed, err := UpdateCreativeModelService(userID, service.ID, &CreativeModelServiceUpdate{
		Name: "renamed", BaseURL: "https://api.example.com",
	}, "")
	require.NoError(t, err)
	assert.Equal(t, 2, renamed.Version, "地址与密钥都未变化，不应生成新凭证版本")
	assert.Equal(t, "gpt-test", renamed.TextModel, "未提交的能力模型必须保留原值")

	old, err := ResolveCreativeModelSnapshot(userID, service.ID, 1, "video-model")
	require.NoError(t, err)
	assert.Equal(t, "sk-original-key-1234", old.APIKey)
	assert.Equal(t, "video-model", old.Model)

	current, err := ResolveCreativeModelSnapshot(userID, service.ID, 2, "video-model")
	require.NoError(t, err)
	assert.Equal(t, "sk-rotated-key-5678", current.APIKey)

	// 删除服务后所有凭证版本失效，历史任务明确报错而不是静默使用废弃凭证
	require.NoError(t, DeleteCreativeModelService(userID, service.ID))
	_, err = ResolveCreativeModelSnapshot(userID, service.ID, 1, "video-model")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "无法继续查询")
}

func TestCreativeModelServiceRejectsUnsafeBaseURL(t *testing.T) {
	common.CryptoSecret = "creative-test-secret"
	const userID = 9202
	for _, baseURL := range []string{
		"http://169.254.169.254/latest/meta-data",
		"https://metadata.google.internal",
		"http://api.example.com",
		"https://127.0.0.1:8080",
		"https://user:pass@api.example.com",
		"ftp://api.example.com",
		"api.example.com",
	} {
		err := CreateCreativeModelService(userID, &CreativeModelService{Name: "unsafe", BaseURL: baseURL}, "sk-key")
		require.Error(t, err, baseURL)
	}
}

func TestResolveCreativeModelUsesBoundService(t *testing.T) {
	common.CryptoSecret = "creative-test-secret"
	const userID = 9203
	text := createTestModelService(t, userID, "text-svc", "https://text.example.com", "sk-text-key-0001")
	video := createTestModelService(t, userID, "video-svc", "https://video.example.com", "sk-video-key-0002")

	require.NoError(t, UpsertDirectorModelSettings(userID, &DirectorModelSettings{
		TextServiceID: text.ID, TextModel: "chat-model",
		VideoServiceID: video.ID,
	}))

	cfg, err := ResolveCreativeModel(userID, "text")
	require.NoError(t, err)
	assert.Equal(t, "https://text.example.com", cfg.BaseURL)
	assert.Equal(t, "sk-text-key-0001", cfg.APIKey)
	assert.Equal(t, "chat-model", cfg.Model)

	// 未选择模型时回退到服务自身的默认模型；未绑定能力时明确提示
	_, err = ResolveCreativeModel(userID, "video")
	require.Error(t, err)
	videoModel := "video-model"
	_, err = UpdateCreativeModelService(userID, video.ID, &CreativeModelServiceUpdate{
		Name: video.Name, BaseURL: video.BaseURL, VideoModel: &videoModel,
	}, "")
	require.NoError(t, err)
	cfg, err = ResolveCreativeModel(userID, "video")
	require.NoError(t, err)
	assert.Equal(t, "video-model", cfg.Model)
	assert.Equal(t, "sk-video-key-0002", cfg.APIKey)

	_, err = ResolveCreativeModel(userID, "image")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "图片模型")

	// 不能绑定其他用户的服务
	require.Error(t, UpsertDirectorModelSettings(userID+1, &DirectorModelSettings{TextServiceID: text.ID}))
}
