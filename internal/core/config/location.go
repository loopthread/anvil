package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/adrg/xdg"
)

// LocationFile is the bootstrap config that remembers a custom data
// directory. It lives in the OS config directory, independent of the data
// directory it points at.
func LocationFile() string {
	base := xdg.ConfigHome
	if base == "" {
		base = xdg.DataHome
	}
	return locationFileAt(base)
}

func locationFileAt(base string) string {
	return filepath.Join(base, "anvil", "location.toml")
}

// SavedDataDir returns the configured data directory, or "" when the default
// should be used.
func SavedDataDir() string {
	return savedDataDirAt(LocationFile())
}

func savedDataDirAt(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, raw, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "data_dir" {
			continue
		}
		v, err := strconv.Unquote(strings.TrimSpace(raw))
		if err != nil {
			return ""
		}
		return v
	}
	return ""
}

// SaveDataDir remembers dir for the next start. An empty dir removes the
// override and restores the OS default.
func SaveDataDir(dir string) error {
	return saveDataDirAt(LocationFile(), dir)
}

func saveDataDirAt(path, dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content := fmt.Sprintf("# Anvil data directory. Delete this file to use the default.\ndata_dir = %q\n", dir)
	return os.WriteFile(path, []byte(content), 0o644)
}
