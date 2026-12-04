package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// releaseFileError translates registry failures into the HTTP status and UToken error envelope.
func releaseFileError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	message := "Unable to read or save release files"
	switch {
	case errors.Is(err, service.ErrInvalidReleaseFile):
		status, message = http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, service.ErrReleasePlatformOccupied):
		status, message = http.StatusConflict, err.Error()
	case errors.Is(err, service.ErrReleaseFileNotFound):
		status, message = http.StatusNotFound, err.Error()
	default:
		common.SysError("release file registry: " + err.Error())
	}
	c.JSON(status, gin.H{"success": false, "message": message})
}

// ListReleaseFiles returns a filtered page of active administration records.
func ListReleaseFiles(c *gin.Context) {
	platform, q := c.Query("platform"), c.Query("q")
	limit, limitErr := strconv.Atoi(c.DefaultQuery("limit", "50"))
	offset, offsetErr := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if limitErr != nil || offsetErr != nil || limit < 1 || limit > 100 || offset < 0 ||
		(platform != "" && !service.IsReleasePlatform(platform)) || utf8.RuneCountInString(q) > 200 {
		releaseFileError(c, service.ErrInvalidReleaseFile)
		return
	}
	rows, err := service.ReadReleaseFiles(c.Request.Context())
	if err != nil {
		releaseFileError(c, err)
		return
	}
	items := service.FilterReleaseFiles(rows, platform, q, false)
	start := min(offset, len(items))
	common.ApiSuccess(c, dto.ReleaseFilePage{Items: items[start:min(start+limit, len(items))], Total: len(items)})
}

// SaveReleaseFile persists a new registration or edits the specified registration.
func SaveReleaseFile(c *gin.Context) {
	var input dto.ReleaseFileInput
	if err := c.ShouldBindJSON(&input); err != nil {
		releaseFileError(c, service.ErrInvalidReleaseFile)
		return
	}
	id := c.Param("id")
	row, err := service.SaveReleaseFile(c.Request.Context(), id, input)
	if err != nil {
		releaseFileError(c, err)
		return
	}
	if id == "" {
		c.JSON(http.StatusCreated, gin.H{"success": true, "message": "", "data": row})
		return
	}
	common.ApiSuccess(c, row)
}

// DeleteReleaseFile soft-deletes a registration.
func DeleteReleaseFile(c *gin.Context) {
	if err := service.DeleteReleaseFile(c.Request.Context(), c.Param("id")); err != nil {
		releaseFileError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// LatestReleaseFiles returns published packages using YunControl-compatible field names.
func LatestReleaseFiles(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	platform, releaseType := c.Query("platform"), c.Query("type")
	if platform != "" && releaseType != "" && platform != releaseType {
		releaseFileError(c, service.ErrInvalidReleaseFile)
		return
	}
	if platform == "" {
		platform = releaseType
	}
	if platform != "" && !service.IsReleasePlatform(platform) {
		releaseFileError(c, service.ErrInvalidReleaseFile)
		return
	}
	rows, err := service.ReadReleaseFiles(c.Request.Context())
	if err != nil {
		releaseFileError(c, err)
		return
	}
	items := []dto.PublishedReleaseFile{}
	for _, row := range service.FilterReleaseFiles(rows, platform, "", true) {
		items = append(items, dto.PublishedReleaseFile{
			Type: row.Platform, Platform: row.Platform, Version: row.Version,
			DownloadURL: row.DownloadURL, FileName: row.FileName, Notes: row.Notes, PublishedAt: row.PublishedAt,
		})
	}
	c.JSON(http.StatusOK, dto.PublishedReleaseList{Items: items})
}

// CheckReleaseFile compares the client version with the current published package.
func CheckReleaseFile(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	platform, current := c.Query("platform"), strings.TrimSpace(c.Query("currentVersion"))
	if !service.IsReleasePlatform(platform) {
		releaseFileError(c, service.ErrInvalidReleaseFile)
		return
	}
	if current != "" {
		if _, err := service.CompareReleaseVersions(current, current); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
			return
		}
	}
	result := dto.ReleaseVersionCheck{Platform: platform, CurrentVersion: current}
	rows, err := service.ReadReleaseFiles(c.Request.Context())
	if err != nil {
		releaseFileError(c, err)
		return
	}
	for _, row := range service.FilterReleaseFiles(rows, platform, "", true) {
		result.LatestVersion = &row.Version
		result.DownloadURL = &row.DownloadURL
		result.FileName, result.Notes, result.PublishedAt = row.FileName, row.Notes, row.PublishedAt
		result.UpdateAvailable = true
		if current != "" {
			order, err := service.CompareReleaseVersions(row.Version, current)
			if err != nil {
				releaseFileError(c, err)
				return
			}
			result.UpdateAvailable = order > 0
		}
	}
	c.JSON(http.StatusOK, result)
}
