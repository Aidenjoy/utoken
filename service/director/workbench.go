package director

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"
)

var workbenchArchives singleflight.Group

// ArchiveWorkbenchImages 只归档模型真实返回的图片，不向远端下载用户可控地址，不改写原响应。
func ArchiveWorkbenchImages(uid int, module, task, modelName string, raw []byte) ([]int, error) {
	if model.SharedCreativeDB() || !model.WorkbenchModule(module) {
		return nil, nil
	}
	// 重复返回的内联图片只落盘一次。原凭证模型调用和返回协议保持不变。
	value, err, _ := workbenchArchives.Do(fmt.Sprintf("%d/%s/%s", uid, module, task), func() (any, error) {
		return archiveWorkbenchResults(uid, module, task, modelName, raw)
	})
	if err != nil {
		return nil, err
	}
	return value.([]int), nil
}

// archiveWorkbenchResults 同一任务每个输出槽位独立，已登记的内联结果直接复用原件。
func archiveWorkbenchResults(uid int, module, task, modelName string, raw []byte) ([]int, error) {
	var result struct {
		Data []struct {
			URL    string `json:"url"`
			Base64 string `json:"b64_json"`
		} `json:"data"`
	}
	if err := common.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	if len(result.Data) == 0 {
		return nil, nil
	}
	// 步骤1。先验证整组图片并确定本次实际新增字节，避免超限时只写入前半组。
	images := make([]model.WorkbenchImage, len(result.Data))
	payloads := make([][]byte, len(images))
	var incoming int64
	for i, item := range result.Data {
		link := item.URL
		if item.Base64 != "" && link == "" || strings.HasPrefix(link, "data:image/") {
			origin := model.WorkbenchOrigin(module, "generate")
			origin.Key = fmt.Sprintf("%s:%d", task, i)
			saved, err := model.RegisteredSource(uid, "director", origin)
			if err != nil {
				return nil, err
			}
			if saved != nil {
				images[i] = model.WorkbenchImage{URL: saved.SourceURL, FileSize: saved.FileSize}
				continue
			}
			encoded := item.Base64
			if link != "" {
				_, encoded, _ = strings.Cut(link, ";base64,")
			}
			b, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil || len(b) == 0 {
				return nil, errors.New("图片数据无效")
			}
			ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif", "image/bmp": ".bmp"}[http.DetectContentType(b)]
			if ext == "" {
				return nil, errors.New("不支持的图片格式")
			}
			images[i].FileSize = int64(len(b))
			incoming += images[i].FileSize
			payloads[i] = b
			link = fmt.Sprintf("workbench-%s-%d%s", uuid.NewString(), i, ext)
		} else if u, err := url.Parse(link); err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
			return nil, errors.New("图片地址无效")
		}
		images[i].URL = link
	}
	// 步骤2。预检后落盘，不跨文件 I/O 持有数据库锁。登记事务复查剩余空间。
	if err := model.CheckCanvasStorage(uid, incoming); err != nil {
		return nil, err
	}
	for i, b := range payloads {
		if b == nil {
			continue
		}
		link, err := storeBytesToTOS(b, images[i].URL, uid, 0)
		if err != nil {
			return nil, err
		}
		images[i].URL = link
	}
	return model.RegisterWorkbenchResults(uid, module, task, modelName, images)
}
