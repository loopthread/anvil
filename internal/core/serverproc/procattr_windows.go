//go:build windows

package serverproc

import (
	"os/exec"
	"syscall"
)

// createNoWindow stops Windows from allocating a console for the server.
const createNoWindow = 0x08000000

// setProcAttrs hides the server's console window: Anvil's GUI has no console
// of its own, so cmd.exe (Forge/NeoForge run scripts) or java would otherwise
// open one. Forced stops walk the process tree instead of using process
// groups (see procreg.Kill).
func setProcAttrs(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
}
