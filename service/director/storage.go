package director

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/google/uuid"
)

// ===== 云导演：存储（优先 TOS 对象存储，未配置时回退本地磁盘） =====

// directorBatchID TOS 对象键的批次段：同一项目的产出物归档到同一文件夹
// （对象键布局 {date}/{userId}_{batchId}/{filename}）
func directorBatchID(projectID int) string {
	if projectID > 0 {
		return fmt.Sprintf("director%d", projectID)
	}
	return "director"
}

// storeBytesToTOS 将字节流上传到 TOS，返回可公开访问的 URL；
// 未配置 TOS 时回退本地磁盘存储（与画布生成、用户上传共用 /api/local-file 访问）
func storeBytesToTOS(data []byte, filename string, userID, projectID int) (string, error) {
	if len(data) == 0 {
		return "", fmt.Errorf("空文件内容")
	}
	return storeDirectorFile(bytes.NewReader(data), int64(len(data)), filename, userID, projectID)
}

// storeDirectorFile 远程转存、本地生成和纯上传共用实际文件大小，在任何写入前取得用户额度。
func storeDirectorFile(reader io.Reader, size int64, filename string, userID, projectID int) (string, error) {
	return model.StoreCanvasFile(userID, size, func() (string, error) {
		if _, ok := common.GetTOSUploadConfig(); !ok {
			return common.SaveUploadLocalReader(reader, filename, userID)
		}
		link, _, err := common.UploadReaderToTOS(reader, filename, userID, directorBatchID(projectID))
		return link, err
	})
}

// storeRemoteFileToTOS 下载远程文件并转存到 TOS（防止临时链接过期）；
// 未配置 TOS 时同样回退本地磁盘存储
func storeRemoteFileToTOS(remoteURL, filename string, userID, projectID int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()
	client := service.GetSSRFProtectedHTTPClient()
	if client == nil {
		return "", fmt.Errorf("素材下载服务未初始化")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, remoteURL, nil)
	if err != nil {
		return "", fmt.Errorf("素材地址无效")
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("下载远程文件失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载远程文件失败: HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength == 0 {
		return "", fmt.Errorf("空文件内容")
	}
	if !model.CanvasBillingEnabled() {
		return storeDirectorFile(resp.Body, resp.ContentLength, filename, userID, projectID)
	}
	// 不信任上游 Content-Length。流式计量实际字节，写临时文件避免大视频常驻内存。
	if resp.ContentLength > 0 {
		if err := model.CheckCanvasStorage(userID, resp.ContentLength); err != nil {
			return "", err
		}
	}
	tmp, err := os.CreateTemp("", "canvas-remote-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	buf := make([]byte, 128<<10)
	var size int64
	var checked int64
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			size += int64(n)
			if size-checked >= 32<<20 {
				if err := model.CheckCanvasStorage(userID, size); err != nil {
					return "", err
				}
				checked = size
			}
			if _, err := tmp.Write(buf[:n]); err != nil {
				return "", err
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return "", readErr
		}
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	return storeDirectorFile(tmp, size, filename, userID, projectID)
}

// storeHeaderToTOS 将用户上传的文件转存到 TOS，返回可公开访问的 URL；
// 未配置 TOS 时回退本地磁盘存储（与画布上传共用 /api/local-file 访问）
func storeHeaderToTOS(header *multipart.FileHeader, userID, projectID int) (string, error) {
	f, err := header.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	// 统一登记后旧素材仍可能在其他分镜或工程中被引用。同日同名上传不能覆盖旧文件。
	filename := uuid.NewString() + strings.ToLower(filepath.Ext(header.Filename))
	return storeDirectorFile(f, header.Size, filename, userID, projectID)
}

// episodeInfo 由分集 ID 查集号与所属项目 ID
func episodeInfo(episodeID int) (episodeNumber int, projectID int) {
	if episodeID == 0 {
		return 0, 0
	}
	if e, err := model.GetDirectorEpisodeByID(episodeID); err == nil {
		return e.EpisodeNumber, e.ProjectID
	}
	return 0, 0
}

// localUploadURLPrefix 是本地回退存储的站内访问前缀。
const localUploadURLPrefix = "/api/local-file/"

// localUploadMIME 按扩展名给出 data URL 所需的 MIME 类型。
var localUploadMIME = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".webp": "image/webp", ".gif": "image/gif", ".bmp": "image/bmp",
	".mp4": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm",
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".m4a": "audio/mp4",
}

// maxLocalReferenceBytes 限制内联为 data URL 的本地文件大小，避免外部请求体失控。
const maxLocalReferenceBytes = 20 << 20

// toDataURL 把图片地址转换为外部 AI 服务可直接消费的地址。
// TOS 地址与 data URL 原样返回；未配置 TOS 时的本地回退文件读取后内联为 data URL。
func toDataURL(imageURL string, userID int) (string, error) {
	if strings.HasPrefix(imageURL, "http://") || strings.HasPrefix(imageURL, "https://") || strings.HasPrefix(imageURL, "data:") {
		return imageURL, nil
	}
	if !strings.HasPrefix(imageURL, localUploadURLPrefix) {
		return "", fmt.Errorf("图片地址无法直接访问：请确保图片为可公开访问的 URL")
	}
	name := strings.TrimPrefix(imageURL, localUploadURLPrefix)
	path, owner, ok := common.LocalUploadPath(name)
	if !ok || userID <= 0 || owner != userID {
		return "", fmt.Errorf("本地文件地址无效")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("读取本地文件失败: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxLocalReferenceBytes+1))
	if err != nil {
		return "", fmt.Errorf("读取本地文件失败: %w", err)
	}
	if len(data) > maxLocalReferenceBytes {
		return "", fmt.Errorf("本地文件超过 %d MB，无法作为参考图内联", maxLocalReferenceBytes>>20)
	}
	mimeType := localUploadMIME[strings.ToLower(filepath.Ext(path))]
	if mimeType == "" {
		return "", fmt.Errorf("不支持的本地文件类型: %s", filepath.Ext(path))
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}
