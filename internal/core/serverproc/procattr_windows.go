//go:build windows

package serverproc

import "os/exec"

// setProcessGroup is a no-op on Windows: forced stops walk the process tree
// instead (see procreg.Kill).
func setProcessGroup(cmd *exec.Cmd) {}
