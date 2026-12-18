package common

import (
	"fmt"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// platformRoutingFields 是只对网关自身有意义的选路字段：group 用于分组选路，
// channel_id 用于体验页显式指定渠道。上游 API 不接受这两个参数，夹带上去既会
// 因多余参数被上游拒绝，也会把平台内部的分组与渠道信息泄露给上游。
var platformRoutingFields = []string{"group", "channel_id"}

// StripPlatformRoutingFields 删除请求体顶层的平台选路字段（group、channel_id）。
// 非 JSON 对象或字段不存在时原样返回 body；删除失败返回错误，调用方必须放弃转发，
// 而不是把未清洗的请求体发给上游。
func StripPlatformRoutingFields(body []byte) ([]byte, error) {
	if GetJsonType(body) != "object" {
		return body, nil
	}
	stripped := body
	for _, field := range platformRoutingFields {
		if !gjson.GetBytes(stripped, field).Exists() {
			continue
		}
		next, err := sjson.DeleteBytes(stripped, field)
		if err != nil {
			return nil, fmt.Errorf("strip %s from request body failed: %w", field, err)
		}
		stripped = next
	}
	return stripped, nil
}
