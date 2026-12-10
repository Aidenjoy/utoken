package director

import (
	"encoding/base64"
	"fmt"
	"github.com/QuantumNous/new-api/service"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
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
	if _, ok := common.GetTOSUploadConfig(); !ok {
		return common.SaveUploadLocal(data, filename, userID)
	}
	url, _, err := common.UploadBytesToTOS(data, filename, userID, directorBatchID(projectID))
	return url, err
}

// storeRemoteFileToTOS 下载远程文件并转存到 TOS（防止临时链接过期）；
// 未配置 TOS 时同样回退本地磁盘存储
func storeRemoteFileToTOS(remoteURL, filename string, userID, projectID int) (string, error) {
	client := service.GetSSRFProtectedHTTPClient()
	resp, err := client.Get(remoteURL)
	if err != nil {
		return "", fmt.Errorf("下载远程文件失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载远程文件失败: HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength == 0 {
		return "", fmt.Errorf("空文件内容")
	}
	if _, ok := common.GetTOSUploadConfig(); !ok {
		return common.SaveUploadLocalReader(resp.Body, filename, userID)
	}
	url, _, err := common.UploadReaderToTOS(resp.Body, filename, userID, directorBatchID(projectID))
	return url, err
}

// storeHeaderToTOS 将用户上传的文件转存到 TOS，返回可公开访问的 URL；
// 未配置 TOS 时回退本地磁盘存储（与画布上传共用 /api/local-file 访问）
func storeHeaderToTOS(header *multipart.FileHeader, userID, projectID int) (string, error) {
	f, err := header.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, ok := common.GetTOSUploadConfig(); !ok {
		return common.SaveUploadLocalReader(f, header.Filename, userID)
	}
	url, _, err := common.UploadReaderToTOS(f, header.Filename, userID, directorBatchID(projectID))
	return url, err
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
func toDataURL(imageURL string) (string, error) {
	if strings.HasPrefix(imageURL, "http://") || strings.HasPrefix(imageURL, "https://") || strings.HasPrefix(imageURL, "data:") {
		return imageURL, nil
	}
	if !strings.HasPrefix(imageURL, localUploadURLPrefix) {
		return "", fmt.Errorf("图片地址无法直接访问：请确保图片为可公开访问的 URL")
	}
	name := strings.TrimPrefix(imageURL, localUploadURLPrefix)
	path, _, ok := common.LocalUploadPath(name)
	if !ok {
		return "", fmt.Errorf("本地文件地址无效")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("读取本地文件失败: %w", err)
	}
	if info.Size() > maxLocalReferenceBytes {
		return "", fmt.Errorf("本地文件超过 %d MB，无法作为参考图内联", maxLocalReferenceBytes>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("读取本地文件失败: %w", err)
	}
	mimeType := localUploadMIME[strings.ToLower(filepath.Ext(path))]
	if mimeType == "" {
		return "", fmt.Errorf("不支持的本地文件类型: %s", filepath.Ext(path))
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

// SaveWorkbenchImage stores a generated image under the account that paid for it.
func SaveWorkbenchImage(remoteURL, encoded, filename string, userID int) (string, error) {
	if encoded != "" {
		data, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return "", err
		}
		return storeBytesToTOS(data, filename, userID, 0)
	}
	return storeRemoteFileToTOS(remoteURL, filename, userID, 0)
}
