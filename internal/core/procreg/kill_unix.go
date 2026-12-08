//go:build !windows

package procreg

import (
	"syscall"

	"github.com/shirou/gopsutil/v4/process"
)

// killTree ends pr and its descendants. Servers run in their own process
// group (see serverproc), so when pr leads that group the kernel can end the
// whole tree at once; otherwise the children are walked explicitly.
func killTree(pr *process.Process) error {
	pid := int(pr.Pid)
	if pgid, err := syscall.Getpgid(pid); err == nil && pgid == pid {
		if err := syscall.Kill(-pid, syscall.SIGKILL); err == nil {
			return nil
		}
	}
	killDescendants(pr)
	return pr.Kill()
}

// terminateProcess asks the whole server group to shut down when pr leads one,
// so a wrapper script and the JVM both receive SIGTERM.
func terminateProcess(pr *process.Process) error {
	pid := int(pr.Pid)
	if pgid, err := syscall.Getpgid(pid); err == nil && pgid == pid {
		if err := syscall.Kill(-pid, syscall.SIGTERM); err == nil {
			return nil
		}
	}
	return pr.Terminate()
}
