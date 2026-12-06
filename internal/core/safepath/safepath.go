// Package safepath guards archive extraction against path traversal.
package safepath

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Join resolves an archive entry name inside base and rejects entries that
// escape it (for example "../../etc/passwd").
func Join(base, name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("empty archive path")
	}
	if filepath.IsAbs(name) || strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) || filepath.VolumeName(name) != "" {
		return "", fmt.Errorf("archive path %q is absolute", name)
	}
	target := filepath.Join(base, filepath.FromSlash(name))
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return "", err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("archive path %q escapes %s", name, base)
	}
	return target, nil
}
