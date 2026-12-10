// Package fsutil has small filesystem helpers shared by the core packages.
package fsutil

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CopyFile copies src to dest, creating dest.
func CopyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(dest)
		return err
	}
	return out.Close()
}

// UniquePath returns dir/name, or a " (n)" variant that does not exist yet.
// The counter goes before a compound ".jar[.disabled]" extension.
func UniquePath(dir, name string) string {
	ext := ""
	base := name
	if strings.HasSuffix(base, ".jar.disabled") {
		ext = ".jar.disabled"
		base = strings.TrimSuffix(base, ext)
	} else {
		ext = filepath.Ext(base)
		base = strings.TrimSuffix(base, ext)
	}
	for i := 2; ; i++ {
		candidate := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
}

// SafeName rejects paths: only a plain file name is allowed. Both separators
// are rejected on every OS so a name accepted here stays valid if the data
// directory is used from another platform.
func SafeName(name string) (string, error) {
	if name == "" || name == "." || name == ".." ||
		strings.ContainsAny(name, `/\`) || filepath.Base(name) != name {
		return "", fmt.Errorf("invalid file name %q", name)
	}
	return name, nil
}

// Sweep removes entries of dir whose modification time is older than maxAge.
// It is meant for caches Anvil owns (downloaded archives, browser uploads):
// a file that is still in use has a fresh mtime, so an age threshold cannot
// race a live download or upload. Best effort — it returns how many entries
// it removed and leaves anything it cannot inspect alone.
func Sweep(dir string, maxAge time.Duration) (removed int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || info.ModTime().After(cutoff) {
			continue
		}
		if os.RemoveAll(filepath.Join(dir, e.Name())) == nil {
			removed++
		}
	}
	return removed
}

// WriteFileAtomic writes data to path through a temporary file in the same
// directory, so a crash cannot leave a half-written file behind.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
