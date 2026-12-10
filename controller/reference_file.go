package controller

import (
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"net/http"
)

func PlaygroundFileUpload(c *gin.Context) {
	useAccessToken := c.GetBool("use_access_token")
	if useAccessToken {
		c.JSON(http.StatusForbidden, gin.H{
			"error": gin.H{
				"message": "暂不支持使用 access token",
				"type":    "access_denied",
			},
		})
		return
	}

	// Uploads always go to the project TOS. If TOS is not fully configured, fail fast
	// with an explicit error instead of silently forwarding to the channel, so all
	// uploads stay on one auditable path.
	if _, ok := common.GetTOSUploadConfig(); !ok {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message": "TOS not configured, file upload unavailable; set TOS_ACCESS_KEY/TOS_SECRET_KEY/TOS_BUCKET",
				"type":    "tos_not_configured",
			},
		})
		return
	}

	// Get uploaded file from multipart form
	file, fileHeader, err := c.Request.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": gin.H{
				"message": "failed to read file: " + err.Error(),
				"type":    "invalid_request",
			},
		})
		return
	}
	defer file.Close()

	userId := c.GetInt("id")
	model := c.Query("model")
	batchID := c.Query("batch_id")
	publicURL, objectKey, err := common.UploadReaderToTOS(file, fileHeader.Filename, userId, batchID)
	if err != nil {
		common.SysError(fmt.Sprintf("[PlaygroundFileUpload] TOS upload failed (user=%d, model=%s, batch=%s): %v", userId, model, batchID, err))
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": gin.H{
				"message": "failed to upload file to TOS: " + err.Error(),
				"type":    "internal_error",
			},
		})
		return
	}
	common.SysLog(fmt.Sprintf("[PlaygroundFileUpload] User %d uploaded file (model=%s, batch=%s): %s -> %s", userId, model, batchID, objectKey, publicURL))
	c.JSON(http.StatusOK, gin.H{
		"id":          objectKey,
		"content_url": publicURL,
	})
}
