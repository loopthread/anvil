//go:build !windows

package serverproc

import (
	"os/exec"
	"syscall"
)

// setProcessGroup puts the server in its own process group, so a forced stop
// can end the whole tree (Forge's sh wrapper and the JVM it starts) without
// signalling the Anvil process itself.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
