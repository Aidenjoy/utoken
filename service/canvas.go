package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/modelclient"
)

// canvasUpload 固定表单字段和文件名，绝不转发客户端提供的 URL、请求头或计量参数。
func canvasUpload(ctx context.Context, cfg modelclient.Config, o model.ConsumeOrder, m model.CanvasMedia, key string, out any) error {
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	path := "/v1/images/edits"
	fields := map[string]string{"model": o.Model}
	files := map[string]string{}
	if o.Capability == "asr" {
		path = "/v1/audio/transcriptions"
		fields["response_format"] = "verbose_json"
		files["file"] = m.Audio
	} else {
		fields["size"] = o.Terms.Data.Spec
		fields["n"] = strconv.FormatInt(o.Quantity, 10)
		fields["prompt"] = o.Prompt
		fields["response_format"] = "url"
		files["image"] = m.Image
		if m.Mask != "" {
			files["mask"] = m.Mask
		}
	}
	for name, value := range fields {
		if err := form.WriteField(name, value); err != nil {
			return err
		}
	}
	for name, value := range files {
		kind, encoded, ok := strings.Cut(value, ",")
		ext := map[string]string{"data:image/png;base64": ".png", "data:image/jpeg;base64": ".jpg", "data:audio/wav;base64": ".wav"}[kind]
		if !ok || ext == "" {
			return model.ErrBilling
		}
		part, err := form.CreateFormFile(name, name+ext)
		if err != nil {
			return err
		}
		if _, err = io.Copy(part, base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded))); err != nil {
			return err
		}
	}
	if err := form.Close(); err != nil {
		return err
	}
	resp, err := modelclient.Do(ctx, cfg, http.MethodPost, path, body.Bytes(), form.FormDataContentType(), key)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 {
		return model.ErrBilling
	}
	return common.Unmarshal(raw, out)
}

// canvasContent 只认可上游响应中的实际 Token，用量缺失用负值标识并转交订单核账。
func canvasContent(ctx context.Context, cfg modelclient.Config, o model.ConsumeOrder, m model.CanvasMedia, key string) (string, int64, int64, error) {
	input, output := int64(-1), int64(-1)
	var text string
	switch o.Capability {
	case "text":
		req := map[string]any{"model": o.Model, "messages": []map[string]string{{"role": "user", "content": o.Prompt}}, "max_tokens": o.Quantity, "stream": false}
		var response struct {
			Choices []struct{ Message struct{ Content string } }
			Usage   struct {
				Input     *int64 `json:"prompt_tokens"`
				Output    *int64 `json:"completion_tokens"`
				InputAlt  *int64 `json:"input_tokens"`
				OutputAlt *int64 `json:"output_tokens"`
			}
		}
		if err := modelclient.PostJSON(ctx, cfg, "/v1/chat/completions", req, &response, key); err != nil {
			return "", input, output, err
		}
		if len(response.Choices) != 1 {
			return "", input, output, model.ErrBilling
		}
		text = response.Choices[0].Message.Content
		usage := response.Usage
		if usage.Input != nil && usage.Output != nil {
			input, output = *usage.Input, *usage.Output
			if usage.InputAlt != nil && *usage.InputAlt != input || usage.OutputAlt != nil && *usage.OutputAlt != output {
				input, output = -1, -1
			}
		} else if usage.Input == nil && usage.Output == nil && usage.InputAlt != nil && usage.OutputAlt != nil {
			input, output = *usage.InputAlt, *usage.OutputAlt
		}
	case "asr":
		var response struct{ Text string }
		if err := canvasUpload(ctx, cfg, o, m, key, &response); err != nil {
			return "", input, output, err
		}
		text = response.Text
	case "audio":
		payload, err := common.Marshal(map[string]string{"model": o.Model, "input": o.Prompt, "voice": o.Terms.Data.Spec, "response_format": "mp3"})
		if err != nil {
			return "", input, output, err
		}
		resp, err := modelclient.Do(ctx, cfg, http.MethodPost, "/v1/audio/speech", payload, "application/json", key)
		if err != nil {
			return "", input, output, err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
		if err != nil || len(b) < 10 || len(b) > 8<<20 || !(bytes.HasPrefix(b, []byte("ID3")) || b[0] == 0xff && b[1]&0xe0 == 0xe0) || bytes.Contains(b, []byte(cfg.APIKey)) {
			return "", input, output, model.ErrBilling
		}
		return base64.StdEncoding.EncodeToString(b), input, output, nil
	default:
		return "", input, output, model.ErrBilling
	}
	if strings.TrimSpace(text) == "" || strings.Contains(text, cfg.APIKey) {
		return "", input, output, model.ErrBilling
	}
	return text, input, output, nil
}
