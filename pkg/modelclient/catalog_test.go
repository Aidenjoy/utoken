package modelclient

import "testing"

func TestCategorizeByNameMatchesOriginalHints(t *testing.T) {
	cases := map[string]string{
		"doubao-seedream-5-0":  CategoryImage,
		"dall-e-3":             CategoryImage,
		"gpt-image-1":          CategoryImage,
		"flux-1-schnell":       CategoryImage,
		"doubao-seedance-1-0":  CategoryVideo,
		"sora-1":               CategoryVideo,
		"hunyuanvideo":         CategoryVideo,
		"wan-2.1":              CategoryVideo,
		"gpt-4o":               CategoryText,
		"doubao-1-5-pro":       CategoryText,
		"tts-1":                CategoryAudio,
		"whisper-1":            CategoryAudio,
		"elevenlabs-turbo":     CategoryAudio,
	}
	for name, want := range cases {
		if got := CategorizeByName(name); got != want {
			t.Errorf("CategorizeByName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestCategorizeByNamePrefersVideoOverImage(t *testing.T) {
	// 同时带两类线索的名字必须保持视频归类，与原 yunb 口径一致。
	if got := CategorizeByName("hunyuanvideo"); got != CategoryVideo {
		t.Fatalf("hunyuanvideo = %q, want %q", got, CategoryVideo)
	}
}

func TestCategorizePrefersUpstreamType(t *testing.T) {
	// 上游明确类型优先于名称线索：名字像图片但上游声明为文本时以上游为准。
	info := &ModelInfo{ID: "custom-model", Type: CategoryText}
	category, source := Categorize("seedream-custom", info)
	if category != CategoryText || source != CategorySourceInfo {
		t.Fatalf("got (%q, %q), want (%q, %q)", category, source, CategoryText, CategorySourceInfo)
	}
}

func TestCategorizeIgnoresInputModalities(t *testing.T) {
	// 支持图片输入的语言模型不是图片生成模型：分类只看 type，不看输入模态。
	info := &ModelInfo{
		ID:              "gpt-4o",
		Type:            CategoryText,
		InputModalities: []string{CategoryText, CategoryImage},
	}
	category, source := Categorize("gpt-4o", info)
	if category != CategoryText || source != CategorySourceInfo {
		t.Fatalf("got (%q, %q), want (%q, %q)", category, source, CategoryText, CategorySourceInfo)
	}
}

func TestCategorizeFallsBackToName(t *testing.T) {
	category, source := Categorize("doubao-seedream-5-0", nil)
	if category != CategoryImage || source != CategorySourceName {
		t.Fatalf("got (%q, %q), want (%q, %q)", category, source, CategoryImage, CategorySourceName)
	}
}

func TestCategorizeFallsBackWhenUpstreamTypeInvalid(t *testing.T) {
	// 上游返回未知 type 时不能强行归类，必须回退到名称线索。
	info := &ModelInfo{ID: "doubao-seedream-5-0", Type: "multimodal"}
	category, source := Categorize("doubao-seedream-5-0", info)
	if category != CategoryImage || source != CategorySourceName {
		t.Fatalf("got (%q, %q), want (%q, %q)", category, source, CategoryImage, CategorySourceName)
	}
}

func TestNormalizeCategory(t *testing.T) {
	for raw, want := range map[string]string{
		"text": CategoryText, "IMAGE": CategoryImage, " Video ": CategoryVideo,
		"audio": CategoryAudio, "unknown": "", "": "",
	} {
		if got := NormalizeCategory(raw); got != want {
			t.Errorf("NormalizeCategory(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestEndpointAvoidsDoubleV1(t *testing.T) {
	target, err := endpoint("https://api.example.com/v1", "/v1/models")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if target != "https://api.example.com/v1/models" {
		t.Fatalf("got %q, want https://api.example.com/v1/models", target)
	}

	target, err = endpoint("https://api.example.com/v1/", "/v1/models")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if target != "https://api.example.com/v1/models" {
		t.Fatalf("trailing slash: got %q", target)
	}

	target, err = endpoint("https://api.example.com", "/v1/models")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if target != "https://api.example.com/v1/models" {
		t.Fatalf("no /v1 base: got %q", target)
	}
}
