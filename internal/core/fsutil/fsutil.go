// Package fsutil has small filesystem helpers shared by the core packages.
package fsutil

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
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

// SafeName rejects paths: only a plain file name is allowed.
func SafeName(name string) (string, error) {
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
		return "", fmt.Errorf("invalid file name %q", name)
	}
	return name, nil
}
