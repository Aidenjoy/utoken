// Package creative holds the page policy used by the web server and SPA.
package creative

import (
	_ "embed"
	"regexp"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

//go:embed pages.json
var pageConfig []byte

var home, patterns = loadPages()

func loadPages() (string, []*regexp.Regexp) {
	var config struct {
		Home      string   `json:"home"`
		Workspace []string `json:"workspace"`
		Access    []string `json:"access"`
	}
	if err := common.Unmarshal(pageConfig, &config); err != nil {
		panic(err)
	}
	patterns := make([]*regexp.Regexp, 0, len(config.Workspace)+len(config.Access))
	for _, pattern := range append(config.Workspace, config.Access...) {
		patterns = append(patterns, regexp.MustCompile("^("+pattern+")$"))
	}
	return config.Home, patterns
}

// Home returns the shared default page for creative mode.
func Home() string {
	return home
}

// AllowsPage reports whether a URL pathname can open in creative mode.
func AllowsPage(pathname string) bool {
	pathname = strings.TrimSuffix(pathname, "/")
	for _, pattern := range patterns {
		if pattern.MatchString(pathname) {
			return true
		}
	}
	return false
}
