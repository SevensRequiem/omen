//go:build !unix

package daemon

import "os/exec"

func ownSession(*exec.Cmd) {}
