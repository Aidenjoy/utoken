package model

import (
	"bytes"
	"encoding/base64"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"
)

// ImageInput 为工作台每张订单持久化本地参考图，终态清空正文，保留业务关联。
type ImageInput struct {
	PointAudit
	ConsumeOrderID int64  `gorm:"uniqueIndex:uk_image_input_snapshot_consume_order_id"`
	Payload        []byte `json:"-"`
}

func (ImageInput) TableName() string { return "image_input_snapshot" }

// validateImages 拒绝外部地址、伪造类型及超大图片，平台凭证不会用来拉取用户 URL。
func (in ConsumeRequest) validateImages() error {
	if in.Business != "workbench" {
		if len(in.Images) > 0 || in.Size != "" {
			return ErrBilling
		}
		return nil
	}
	if len(in.Images) > 12 || in.Quantity != 1 {
		return ErrBilling
	}
	total := 0
	for i, raw := range in.Images {
		if i == len(in.Images)-1 && strings.HasPrefix(raw, "order://") {
			continue
		}
		total += len(raw)
		if total > 11<<20 {
			return ErrBilling
		}
		prefix, content, ok := strings.Cut(raw, ",")
		if !ok || prefix != "data:image/png;base64" && prefix != "data:image/jpeg;base64" {
			return ErrBilling
		}
		b, err := base64.StdEncoding.DecodeString(content)
		if err != nil {
			return ErrBilling
		}
		cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
		if err != nil || prefix != "data:image/"+format+";base64" || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 {
			return ErrBilling
		}
	}
	return nil
}
