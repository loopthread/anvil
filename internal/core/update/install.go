package update

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// installMethod reports whether the running binary may replace itself and,
// when it may not, how it is updated instead. The writable-directory probe
// is the generic fallback: packaged installs into system locations are
// usually unwritable anyway, and the explicit probes cover running as root
// or from a writable package location.
func (m *Manager) installMethod(exe string) (self bool, method, reason string) {
	if v := strings.TrimSpace(os.Getenv("ANVIL_NO_SELF_UPDATE")); v != "" && !strings.EqualFold(v, "false") && v != "0" {
		return false, "manual", "self-update is disabled by ANVIL_NO_SELF_UPDATE"
	}
	if m.dockerProbe != nil && m.dockerProbe() {
		return false, "docker", "running in a Docker container; pull the new image ghcr.io/loopthread/anvil instead"
	}
	if m.appImageProbe != nil && m.appImageProbe(exe) {
		return false, "package", "running from an AppImage; download the new AppImage from the release page"
	}
	if m.packagedProbe != nil {
		if how := m.packagedProbe(exe); how != "" {
			return false, "package", "installed via " + how + "; update it with that tool"
		}
	}
	dir := filepath.Dir(exe)
	probe, err := os.CreateTemp(dir, ".anvil-update-*")
	if err != nil {
		return false, "manual", fmt.Sprintf("install directory %s is not writable", dir)
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true, "self", ""
}

// inDocker detects container execution via the marker file Docker creates.
func inDocker() bool {
	_, err := os.Stat("/.dockerenv")
	return err == nil
}

// defaultAppImageProbe reports whether exe is running from an AppImage. The
// AppImage runtime sets APPIMAGE and APPDIR and runs the executable under
// APPDIR; requiring exe to be inside APPDIR avoids false positives from an
// inherited APPIMAGE/APPDIR environment (see Wails' updater appImageOr).
func defaultAppImageProbe(exe string) bool {
	abs, err := filepath.Abs(exe)
	if err != nil {
		abs = exe
	}
	img := strings.TrimSpace(os.Getenv("APPIMAGE"))
	mount := strings.TrimSpace(os.Getenv("APPDIR"))
	if img != "" && mount != "" {
		prefix := filepath.Clean(mount) + string(filepath.Separator)
		if strings.HasPrefix(abs, prefix) {
			return true
		}
	}
	// Fallback for runtimes/mount paths that expose only the mount layout.
	return strings.Contains(abs, string(filepath.Separator)+".mount_")
}

// defaultPackagedProbe recognises the packaged installs Anvil ships: an .app
// bundle on macOS, an NSIS install under Program Files (or per-user
// %LOCALAPPDATA%\Programs) on Windows, and a .deb/.rpm-owned binary on Linux.
func defaultPackagedProbe(exe string) string {
	abs, err := filepath.Abs(exe)
	if err != nil {
		abs = exe
	}
	switch runtime.GOOS {
	case "darwin":
		if strings.Contains(abs, ".app"+string(filepath.Separator)+"Contents"+string(filepath.Separator)+"MacOS"+string(filepath.Separator)) {
			return "a macOS .app bundle"
		}
	case "windows":
		lower := strings.ToLower(abs)
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LOCALAPPDATA"} {
			base := os.Getenv(env)
			if base == "" {
				continue
			}
			if strings.HasPrefix(lower, strings.ToLower(base)+string(filepath.Separator)) {
				return "the Windows installer"
			}
		}
	case "linux":
		for _, probe := range [][]string{
			{"dpkg-query", "-S", abs},
			{"rpm", "-qf", abs},
		} {
			path, err := exec.LookPath(probe[0])
			if err != nil {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			err = exec.CommandContext(ctx, path, probe[1:]...).Run()
			cancel()
			if err == nil {
				return "an OS package (.deb/.rpm)"
			}
		}
	}
	return ""
}

// findBinary locates the extracted executable inside an update archive. The
// release archives hold a single file at the root; the walk also tolerates
// a wrapping directory.
func findBinary(root, binName string) (string, error) {
	var found string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == binName {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("update archive contains no %s", binName)
	}
	return found, nil
}
