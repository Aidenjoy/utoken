package controller

import (
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"
	"unicode"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// Parse before FormFile so large files spill to disk after 1 MiB. The request
// limit covers the entire multipart body, including chunked uploads.
func readAssetUpload(c *gin.Context) (multipart.File, *multipart.FileHeader) {
	maxMB := constant.MaxRequestBodyMB
	if maxMB <= 0 {
		maxMB = 128
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, int64(maxMB)<<20)
	if err := c.Request.ParseMultipartForm(1 << 20); err != nil {
		if common.IsRequestBodyTooLargeError(err) {
			sourceAssetJSONError(c, http.StatusRequestEntityTooLarge, "invalid_request", "file upload too large")
		} else {
			sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "invalid multipart form")
		}
		return nil, nil
	}
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		_ = c.Request.MultipartForm.RemoveAll()
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "file is required")
		return nil, nil
	}
	if header.Size == 0 || !validAssetPathPart(header.Filename) {
		_ = file.Close()
		_ = c.Request.MultipartForm.RemoveAll()
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "invalid filename or empty file")
		return nil, nil
	}
	return file, header
}

// validAssetPathPart 限制批次和文件名为单个 TOS 路径段。
func validAssetPathPart(s string) bool {
	return s != "" && s != "." && s != ".." && len(s) <= 255 &&
		!strings.ContainsAny(s, "/\\?#%") && strings.IndexFunc(s, unicode.IsControl) < 0
}

// PlaygroundFileUpload 上传普通文件，拒绝使用 access token。
func PlaygroundFileUpload(c *gin.Context) {
	if c.GetBool("use_access_token") {
		sourceAssetJSONError(c, http.StatusForbidden, "access_denied", "暂不支持使用 access token")
		return
	}
	if _, ok := common.GetTOSUploadConfig(); !ok {
		sourceAssetJSONError(c, http.StatusInternalServerError, "tos_not_configured", "TOS not configured, file upload unavailable")
		return
	}
	batchID := c.Query("batch_id")
	if batchID != "" && !validAssetPathPart(batchID) {
		sourceAssetJSONError(c, http.StatusBadRequest, "invalid_request", "invalid batch_id")
		return
	}
	file, header := readAssetUpload(c)
	if file == nil {
		return
	}
	defer c.Request.MultipartForm.RemoveAll()
	defer file.Close()
	userID := c.GetInt("id")
	var key string
	publicURL, err := model.StoreCanvasFile(userID, header.Size, func() (string, error) {
		link, objectKey, e := common.UploadReaderToTOS(file, header.Filename, userID, batchID)
		key = objectKey
		return link, e
	})
	if errors.Is(err, model.ErrCanvasStorageFull) || errors.Is(err, model.ErrCanvasStorageUnknown) {
		sourceAssetJSONError(c, http.StatusConflict, "storage_limit", err.Error())
		return
	}
	if err != nil {
		common.SysError(fmt.Sprintf("[PlaygroundFileUpload] TOS upload failed (user=%d, error=%T)", userID, err))
		sourceAssetJSONError(c, http.StatusInternalServerError, "internal_error", "failed to upload file to TOS")
		return
	}
	c.JSON(http.StatusOK, gin.H{"id": key, "content_url": publicURL})
}
