package service

import (
	"encoding/json"
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"regexp"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/model"
)

var sourceAssetURI = regexp.MustCompile(`asset://(yun-[0-9]+|asset-[0-9]{14}-sm[0-9]{3})\b`)

// ResolveSourceAssetURLs fills source references for direct model services using
// the original TOS URL. A missing or foreign reference aborts the request.
func ResolveSourceAssetURLs(input any, userID int) (json.RawMessage, error) {
	body, err := common.Marshal(input)
	if err != nil {
		return nil, err
	}
	var resolveErr error
	resolved := sourceAssetURI.ReplaceAllFunc(body, func(uri []byte) []byte {
		if resolveErr != nil {
			return uri
		}
		ref := strings.TrimPrefix(string(uri), "asset://")
		var asset *model.SourceAsset
		var err error
		if id, legacy := strings.CutPrefix(ref, "yun-"); legacy {
			var numeric int64
			numeric, err = strconv.ParseInt(id, 10, 64)
			if err == nil {
				asset, err = model.GetSourceAssetById(numeric)
			}
		} else {
			asset, err = model.GetSourceAssetByRefId(ref)
		}
		if err != nil || asset == nil || asset.UserID != userID || asset.SourceURL == "" {
			resolveErr = fmt.Errorf("源素材不存在或不可用")
			return uri
		}
		encoded, err := common.Marshal(asset.SourceURL)
		if err != nil {
			resolveErr = err
			return uri
		}
		return encoded[1 : len(encoded)-1]
	})
	return resolved, resolveErr
}
