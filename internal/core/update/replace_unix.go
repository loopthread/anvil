//go:build !windows

package update

import (
	"io"
	"os"
	"path/filepath"
)

// swapBinary replaces exe with the file at src. On Unix a running executable
// can be atomically renamed over: the new file is written next to the old
// one (same filesystem) and renamed into place, so the running process
// keeps its inode and crashes never leave a truncated binary behind.
func swapBinary(exe, src string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0o755
	}
	mode |= 0o700 // owner must be able to execute it

	tmp, err := os.CreateTemp(filepath.Dir(exe), ".anvil-update-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op once renamed

	in, err := os.Open(src)
	if err != nil {
		tmp.Close()
		return err
	}
	_, copyErr := io.Copy(tmp, in)
	in.Close()
	if copyErr != nil {
		tmp.Close()
		return copyErr
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, exe)
}
