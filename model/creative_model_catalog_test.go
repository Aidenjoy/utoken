package model

import (
	"testing"

	"github.com/QuantumNous/new-api/pkg/modelclient"
)

func seedService(t *testing.T, userID int, name, baseURL, apiKey string) *CreativeModelService {
	t.Helper()
	service := &CreativeModelService{Name: name, BaseURL: baseURL}
	if err := CreateCreativeModelService(userID, service, apiKey); err != nil {
		t.Fatalf("create service %s: %v", name, err)
	}
	return service
}

func TestUpsertCreativeModelCategoryOverride(t *testing.T) {
	service := seedService(t, 901, "svc-a", "https://a.example.com", "sk-a-key")

	if err := UpsertCreativeModelCategoryOverride(901, service.ID, "custom-model", "image"); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	overrides, err := ListCreativeModelOverrides(901)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(overrides) != 1 || overrides[0].Category != modelclient.CategoryImage {
		t.Fatalf("unexpected overrides: %+v", overrides)
	}

	// 再次纠正为另一分类应覆盖而不是新增
	if err := UpsertCreativeModelCategoryOverride(901, service.ID, "custom-model", "video"); err != nil {
		t.Fatalf("re-upsert: %v", err)
	}
	overrides, _ = ListCreativeModelOverrides(901)
	if len(overrides) != 1 || overrides[0].Category != modelclient.CategoryVideo {
		t.Fatalf("override not replaced: %+v", overrides)
	}

	// 传空串表示撤销纠正
	if err := UpsertCreativeModelCategoryOverride(901, service.ID, "custom-model", ""); err != nil {
		t.Fatalf("clear: %v", err)
	}
	overrides, _ = ListCreativeModelOverrides(901)
	if len(overrides) != 0 {
		t.Fatalf("override not cleared: %+v", overrides)
	}
}

func TestUpsertCreativeModelCategoryOverrideRejectsForeignService(t *testing.T) {
	service := seedService(t, 902, "svc-b", "https://b.example.com", "sk-b-key")
	// 另一个用户不能纠正该服务的模型分类
	if err := UpsertCreativeModelCategoryOverride(903, service.ID, "custom-model", "image"); err == nil {
		t.Fatal("expected cross-user override to be rejected")
	}
}

func TestUpsertCreativeModelCategoryOverrideRejectsInvalidCategory(t *testing.T) {
	service := seedService(t, 904, "svc-c", "https://c.example.com", "sk-c-key")
	if err := UpsertCreativeModelCategoryOverride(904, service.ID, "m", "multimodal"); err == nil {
		t.Fatal("expected invalid category to be rejected")
	}
}

func TestResolveCreativeModelForCallUsesExplicitService(t *testing.T) {
	serviceA := seedService(t, 910, "svc-a", "https://a.example.com", "sk-a-key")
	serviceB := seedService(t, 910, "svc-b", "https://b.example.com", "sk-b-key")

	// 同名模型存在于两个服务：必须按提交的 serviceId 解析凭证
	cfg, err := ResolveCreativeModelForCall(910, serviceB.ID, "doubao-seedream-5-0", "image")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if cfg.ServiceID != serviceB.ID || cfg.BaseURL != "https://b.example.com" {
		t.Fatalf("resolved wrong service: %+v", cfg)
	}
	if cfg.APIKey != "sk-b-key" {
		t.Fatalf("resolved wrong key: %q", cfg.APIKey)
	}
	if cfg.Model != "doubao-seedream-5-0" {
		t.Fatalf("resolved wrong model: %q", cfg.Model)
	}

	// 显式指定服务 A 时必须使用服务 A 的凭证
	cfg, err = ResolveCreativeModelForCall(910, serviceA.ID, "doubao-seedream-5-0", "image")
	if err != nil {
		t.Fatalf("resolve A: %v", err)
	}
	if cfg.ServiceID != serviceA.ID || cfg.APIKey != "sk-a-key" {
		t.Fatalf("resolved wrong service A credential: %+v", cfg)
	}
}

func TestResolveCreativeModelForCallRejectsForeignService(t *testing.T) {
	service := seedService(t, 920, "svc-a", "https://a.example.com", "sk-a-key")
	if _, err := ResolveCreativeModelForCall(921, service.ID, "m", "image"); err == nil {
		t.Fatal("expected cross-user service to be rejected")
	}
}

func TestResolveCreativeModelForCallAutoUsesSingleService(t *testing.T) {
	service := seedService(t, 930, "only", "https://only.example.com", "sk-only-key")
	// 只配置一个服务时无需选择服务，自动使用它
	cfg, err := ResolveCreativeModelForCall(930, 0, "seedream-x", "image")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if cfg.ServiceID != service.ID || cfg.APIKey != "sk-only-key" {
		t.Fatalf("did not auto-use the only service: %+v", cfg)
	}
}

func TestResolveCreativeModelForCallRequiresModel(t *testing.T) {
	service := seedService(t, 940, "svc", "https://svc.example.com", "sk-key")
	if _, err := ResolveCreativeModelForCall(940, service.ID, "", "image"); err == nil {
		t.Fatal("expected missing model to be rejected")
	}
}

func TestClearDirectorModelServiceBinding(t *testing.T) {
	serviceA := seedService(t, 950, "svc-a", "https://a.example.com", "sk-a-key")
	serviceB := seedService(t, 950, "svc-b", "https://b.example.com", "sk-b-key")

	settings := &DirectorModelSettings{
		UserID:        950,
		TextServiceID: serviceA.ID, TextModel: "gpt-4o",
		ImageServiceID: serviceA.ID, ImageModel: "seedream",
		VideoServiceID: serviceB.ID, VideoModel: "seedance",
		AudioServiceID: serviceA.ID, AudioModel: "tts-1",
	}
	if err := UpsertDirectorModelSettings(950, settings); err != nil {
		t.Fatalf("upsert settings: %v", err)
	}

	if err := ClearDirectorModelServiceBinding(950, serviceA.ID); err != nil {
		t.Fatalf("clear: %v", err)
	}
	after, err := GetDirectorModelSettings(950)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if after.TextServiceID != 0 || after.TextModel != "" {
		t.Fatalf("text binding not cleared: %+v", after)
	}
	if after.ImageServiceID != 0 || after.ImageModel != "" {
		t.Fatalf("image binding not cleared: %+v", after)
	}
	if after.AudioServiceID != 0 || after.AudioModel != "" {
		t.Fatalf("audio binding not cleared: %+v", after)
	}
	// 指向其他服务的绑定必须保持不变
	if after.VideoServiceID != serviceB.ID || after.VideoModel != "seedance" {
		t.Fatalf("unrelated binding was modified: %+v", after)
	}
}

func TestCountPendingVideoGenerationsByService(t *testing.T) {
	service := seedService(t, 960, "svc", "https://svc.example.com", "sk-key")
	for _, status := range []string{DirectorGenStatusPending, DirectorGenStatusProcessing, DirectorGenStatusSuccess} {
		generation := &DirectorVideoGeneration{
			UserID: 960, ModelServiceID: service.ID, Status: status,
		}
		if err := generation.Insert(); err != nil {
			t.Fatalf("insert generation: %v", err)
		}
	}
	count, err := CountPendingVideoGenerationsByService(960, service.ID)
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 2 {
		t.Fatalf("pending count = %d, want 2", count)
	}

	// 其他用户的服务任务不计入
	other, err := CountPendingVideoGenerationsByService(961, service.ID)
	if err != nil {
		t.Fatalf("count other: %v", err)
	}
	if other != 0 {
		t.Fatalf("cross-user count = %d, want 0", other)
	}
}
