package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
)

var (
	releaseVersionPattern      = regexp.MustCompile(`^[vV]?([0-9]+(?:\.[0-9]+)*)(?:-([0-9A-Za-z.-]+))?$`)
	ErrInvalidReleaseFile      = errors.New("invalid release file")
	ErrReleasePlatformOccupied = errors.New("platform already has a release")
	ErrReleaseFileNotFound     = errors.New("release file not found")
)

// IsReleasePlatform reports whether a platform can be registered or queried.
func IsReleasePlatform(value string) bool {
	switch value {
	case "desktop-macos-arm64", "desktop-macos-x64", "desktop-windows", "android", "ios",
		"yuncanvas-windows", "yuncanvas-macos-arm64", "yuncanvas-macos-x64":
		return true
	default:
		return false
	}
}

// CompareReleaseVersions compares numeric segments and then pre-release suffixes.
func CompareReleaseVersions(left, right string) (int, error) {
	a, b := releaseVersionPattern.FindStringSubmatch(left), releaseVersionPattern.FindStringSubmatch(right)
	if len(left) > 64 || len(right) > 64 || a == nil || b == nil {
		return 0, fmt.Errorf("%w: version must look like 1.2.3 or 1.2.3-beta.1", ErrInvalidReleaseFile)
	}
	x, y := strings.Split(a[1], "."), strings.Split(b[1], ".")
	for i := 0; i < max(len(x), len(y)); i++ {
		var n, m string
		if i < len(x) {
			n = strings.TrimLeft(x[i], "0")
		}
		if i < len(y) {
			m = strings.TrimLeft(y[i], "0")
		}
		if len(n) != len(m) {
			return len(n) - len(m), nil
		}
		if order := strings.Compare(n, m); order != 0 {
			return order, nil
		}
	}
	if a[2] == "" && b[2] != "" {
		return 1, nil
	}
	if a[2] != "" && b[2] == "" {
		return -1, nil
	}
	return strings.Compare(a[2], b[2]), nil
}

// SaveReleaseFile creates or updates the release for one platform.
func SaveReleaseFile(ctx context.Context, id string, input dto.ReleaseFileInput) (dto.ReleaseFile, error) {
	var saved dto.ReleaseFile
	input.Version = strings.TrimSpace(input.Version)
	input.DownloadURL = strings.TrimSpace(input.DownloadURL)
	input.FileName = strings.TrimSpace(input.FileName)
	if !IsReleasePlatform(input.Platform) {
		return saved, fmt.Errorf("%w: unknown platform", ErrInvalidReleaseFile)
	}
	if _, err := CompareReleaseVersions(input.Version, input.Version); err != nil {
		return saved, err
	}
	address, err := url.Parse(input.DownloadURL)
	if err != nil || address.Hostname() == "" || address.User != nil ||
		(address.Scheme != "http" && address.Scheme != "https") ||
		len(input.DownloadURL) > 4096 || strings.ContainsRune(input.DownloadURL, '\\') ||
		strings.IndexFunc(input.DownloadURL, unicode.IsSpace) >= 0 {
		return saved, fmt.Errorf("%w: downloadUrl must be an HTTP/HTTPS URL without credentials", ErrInvalidReleaseFile)
	}
	if utf8.RuneCountInString(input.FileName) > 255 || strings.ContainsAny(input.FileName, "/\\") ||
		strings.IndexFunc(input.FileName, unicode.IsControl) >= 0 || input.FileName == "." || input.FileName == ".." ||
		utf8.RuneCountInString(input.Notes) > 5000 {
		return saved, fmt.Errorf("%w: fileName or notes is invalid", ErrInvalidReleaseFile)
	}
	err = model.ChangeReleaseFiles(ctx, func(rows []dto.ReleaseFile) ([]dto.ReleaseFile, error) {
		index := -1
		for i, row := range rows {
			if row.Deleted {
				continue
			}
			if row.ID == id {
				index = i
			}
			if id == "" && row.Platform == input.Platform {
				return nil, fmt.Errorf("%w: %s already has %s", ErrReleasePlatformOccupied, row.Platform, row.Version)
			}
		}
		if id != "" && index < 0 {
			return nil, ErrReleaseFileNotFound
		}
		saved = dto.ReleaseFile{ID: id, ReleaseFileInput: input}
		if index >= 0 && rows[index].Platform != input.Platform {
			return nil, fmt.Errorf("%w: platform cannot be changed", ErrInvalidReleaseFile)
		}
		if input.Published {
			if index >= 0 && rows[index].Published && rows[index].Version == input.Version {
				saved.PublishedAt = rows[index].PublishedAt
			} else {
				now := time.Now().UTC().Format(time.RFC3339)
				saved.PublishedAt = &now
			}
		}
		if index >= 0 {
			rows[index] = saved
			return rows, nil
		}
		saved.ID = common.GetUUID()
		return append(rows, saved), nil
	})
	return saved, err
}

// DeleteReleaseFile marks the registration deleted and frees its platform.
func DeleteReleaseFile(ctx context.Context, id string) error {
	return model.ChangeReleaseFiles(ctx, func(rows []dto.ReleaseFile) ([]dto.ReleaseFile, error) {
		for i := range rows {
			if rows[i].ID == id && !rows[i].Deleted {
				rows[i].Deleted = true
				return rows, nil
			}
		}
		return nil, ErrReleaseFileNotFound
	})
}

// FilterReleaseFiles applies the platform and keyword filters before pagination.
func FilterReleaseFiles(rows []dto.ReleaseFile, platform, query string, publishedOnly bool) []dto.ReleaseFile {
	filtered := []dto.ReleaseFile{}
	query = strings.ToLower(strings.TrimSpace(query))
	for _, row := range rows {
		if row.Deleted || (publishedOnly && !row.Published) || (platform != "" && row.Platform != platform) {
			continue
		}
		content := strings.ToLower(strings.Join([]string{row.Platform, row.Version, row.FileName, row.Notes}, " "))
		if strings.Contains(content, query) {
			filtered = append(filtered, row)
		}
	}
	slices.SortFunc(filtered, func(a, b dto.ReleaseFile) int { return strings.Compare(a.Platform, b.Platform) })
	return filtered
}

// ReadReleaseFiles loads file registrations for administration and update checks.
func ReadReleaseFiles(ctx context.Context) ([]dto.ReleaseFile, error) {
	return model.ListReleaseFiles(ctx)
}
