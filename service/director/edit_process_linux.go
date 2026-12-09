package director

import (
	"os/exec"
	"syscall"
)

// bindEditProcessLifetime stops the encoder even if the Go process is killed.
func bindEditProcessLifetime(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
}
