//go:build windows

package procreg

import "github.com/shirou/gopsutil/v4/process"

// killTree ends pr and its descendants. Windows has no process groups, so the
// children are walked explicitly.
func killTree(pr *process.Process) error {
	killDescendants(pr)
	return pr.Kill()
}

// terminateProcess ends pr's tree: TerminateProcess is not graceful anyway,
// and a wrapper's JVM child must not survive its parent.
func terminateProcess(pr *process.Process) error {
	return killTree(pr)
}
