//go:build unix

package daemon

import (
	"os/exec"
	"syscall"
)

// ownSession keeps ctrl-c and a closing terminal from reaching cmd.
func ownSession(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
