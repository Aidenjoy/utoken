package dto

// ModelsInfoItem /v1/modelsinfo 的列表项：在 OpenAI 模型对象基础上附加模态分类
// 与管理员配置的语言模型上下文窗口/最大输出 token 数（未配置时省略）。
type ModelsInfoItem struct {
	Id              string   `json:"id"`
	Object          string   `json:"object"`
	Created         int      `json:"created"`
	OwnedBy         string   `json:"owned_by"`
	Type            string   `json:"type"`
	InputModalities []string `json:"input_modalities,omitempty"`
	Input           []string `json:"input,omitempty"`
	ContextWindow   int      `json:"context_window,omitempty"`
	MaxOutputTokens int      `json:"max_output_tokens,omitempty"`
}
