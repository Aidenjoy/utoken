package common

import (
	"os"
	"strings"
)

// CreativeRuntime marks the standalone creative platform process.
// The former full relay-station mode (APP_MODE=full) has been removed:
// this binary only runs the creative business platform.
var CreativeRuntime = true

// CreativeOrigin is the public origin of this deployment, used for status display.
var CreativeOrigin = strings.TrimRight(strings.TrimSpace(os.Getenv("CREATIVE_BASE_URL")), "/")
