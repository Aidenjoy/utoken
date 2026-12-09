package common

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

const (
	AppModeCreative = "creative"
	AppModeFull     = "full"
)

// AppMode returns the process mode. The creative branch exposes the full site
// only when explicitly configured to do so.
func AppMode() string {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_MODE")), AppModeFull) {
		return AppModeFull
	}
	return AppModeCreative
}

// CreativeRuntime is set once at startup, before any database or background work.
var CreativeRuntime bool
var UTokenOrigin, CreativeOrigin string

// InitCreativeOrigins validates both deployment origins before opening shared storage.
func InitCreativeOrigins() error {
	for name, target := range map[string]*string{"UTOKEN_BASE_URL": &UTokenOrigin, "CREATIVE_BASE_URL": &CreativeOrigin} {
		u, err := url.Parse(os.Getenv(name))
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") ||
			(u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()))) {
			return fmt.Errorf("%s requires an HTTPS origin (HTTP allowed on loopback)", name)
		}
		*target = u.Scheme + "://" + u.Host
	}
	if CreativeOrigin == UTokenOrigin || os.Getenv("SESSION_SECRET") == "" || os.Getenv("REDIS_CONN_STRING") == "" {
		return fmt.Errorf("creative requires distinct origins, shared SESSION_SECRET and REDIS_CONN_STRING")
	}
	return nil
}

// IsCreativeAccountEndpoint rejects using the configured account server as a
// relay target. Paths and explicit default ports do not change that boundary.
func IsCreativeAccountEndpoint(raw string) bool {
	if !CreativeRuntime || raw == "" {
		return false
	}
	target, err := url.Parse(raw)
	if err != nil {
		return false
	}
	account, err := url.Parse(UTokenOrigin)
	if err != nil || account.Hostname() == "" {
		return false
	}
	return strings.EqualFold(strings.TrimSuffix(target.Hostname(), "."), strings.TrimSuffix(account.Hostname(), ".")) && effectivePort(target) == effectivePort(account)
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}
