//go:build windows

package update

import (
	"io"
	"os"
	"path/filepath"
)

// swapBinary replaces exe with the file at src. Windows cannot overwrite a
// running executable, so the current binary is renamed aside first, the new
// one moved into place, and the old copy deleted (best effort: it is locked
// while we run, so a leftover .old file may only disappear at next update).
func swapBinary(exe, src string) error {
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".anvil-update-*.exe")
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
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	old := exe + ".old"
	_ = os.Remove(old) // clear a stale leftover from a previous update
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(tmpName, exe); err != nil {
		_ = os.Rename(old, exe) // put the running binary back
		return err
	}
	_ = os.Remove(old)
	return nil
}
