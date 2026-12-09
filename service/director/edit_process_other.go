//go:build !linux

package director

import "os/exec"

// bindEditProcessLifetime is Linux-specific. Other hosts use CommandContext's timeout.
func bindEditProcessLifetime(cmd *exec.Cmd) {}
