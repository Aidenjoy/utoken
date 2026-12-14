package dto

// ReleaseFileInput contains the editable download metadata for one platform.
type ReleaseFileInput struct {
	Platform    string `json:"platform" binding:"required"`
	Version     string `json:"version" binding:"required"`
	DownloadURL string `json:"downloadUrl" binding:"required"`
	FileName    string `json:"fileName"`
	Notes       string `json:"notes"`
	Published   bool   `json:"published"`
}

// ReleaseFile is an installation package registration in the admin catalog.
type ReleaseFile struct {
	ReleaseFileInput
	ID          string  `json:"id"`
	PublishedAt *string `json:"publishedAt"`
	Deleted     bool    `json:"deleted,omitempty"`
}

// PublishedReleaseFile is the public download metadata for a published platform.
type PublishedReleaseFile struct {
	Type        string  `json:"type"`
	Platform    string  `json:"platform"`
	Version     string  `json:"version"`
	DownloadURL string  `json:"downloadUrl"`
	FileName    string  `json:"fileName"`
	Notes       string  `json:"notes"`
	PublishedAt *string `json:"publishedAt"`
}

// ReleaseFilePage is the filtered administration list and its total.
type ReleaseFilePage struct {
	Items []ReleaseFile `json:"items"`
	Total int           `json:"total"`
}

// PublishedReleaseList is the download catalog consumed by unauthenticated clients.
type PublishedReleaseList struct {
	Items []PublishedReleaseFile `json:"items"`
}

// ReleaseVersionCheck reports whether the registered package is newer.
type ReleaseVersionCheck struct {
	Platform        string  `json:"platform"`
	CurrentVersion  string  `json:"currentVersion"`
	LatestVersion   *string `json:"latestVersion"`
	UpdateAvailable bool    `json:"updateAvailable"`
	DownloadURL     *string `json:"downloadUrl"`
	FileName        string  `json:"fileName"`
	Notes           string  `json:"notes"`
	PublishedAt     *string `json:"publishedAt"`
}
