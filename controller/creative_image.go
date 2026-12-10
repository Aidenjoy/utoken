package controller

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/service/director"
	"github.com/gin-gonic/gin"
)

// CreativeImageGeneration submits a billable image request for the session user.
func CreativeImageGeneration(c *gin.Context) {
	storage, err := common.GetBodyStorage(c)
	var body []byte
	if err == nil {
		body, err = storage.Bytes()
	}
	if err == nil {
		var result []byte
		result, err = director.ModelRelay(c.Request.Context(), c.GetInt("id"), http.MethodPost, "/v1/images/generations", body)
		if err == nil {
			var images dto.ImageResponse
			if err = common.Unmarshal(result, &images); err == nil && len(images.Data) > 0 {
				output := make([]gin.H, 0, len(images.Data))
				for index, image := range images.Data {
					filename := fmt.Sprintf("workbench_%d_%d.png", time.Now().UnixNano(), index)
					var url string
					url, err = director.SaveWorkbenchImage(image.Url, image.B64Json, filename, c.GetInt("id"))
					if err != nil {
						common.SysError("creative image result storage: " + err.Error())
						break
					}
					output = append(output, gin.H{"url": url})
				}
				if err == nil {
					c.JSON(http.StatusOK, gin.H{"created": images.Created, "data": output})
					return
				}
			}
			err = &director.RelayError{Status: http.StatusBadGateway}
		}
	}
	var relayErr *director.RelayError
	if !errors.As(err, &relayErr) {
		relayErr = &director.RelayError{Status: http.StatusBadRequest}
	}
	detail := gin.H{"message": relayErr.Error()}
	if relayErr.Code != nil {
		detail["code"] = relayErr.Code
	}
	c.JSON(relayErr.Status, gin.H{"error": detail})
}
