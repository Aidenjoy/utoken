package modelclient

import (
	"net/url"
	"strings"
)

// CompatEndpoint excludes the retired business origin and the public ingress itself.
// Normal transport and DNS checks are still enforced by Do.
func CompatEndpoint(base string) bool {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.TrimRight(strings.ToLower(u.Hostname()), ".")
	return host != "token.uyaogui.com" && host != "canvas.uyaogui.com"
}
