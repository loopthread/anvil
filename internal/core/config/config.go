package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/adrg/xdg"
)

// AppName is the canonical application name used for data directories.
const AppName = "Anvil"

// Paths holds resolved filesystem locations for Anvil data.
type Paths struct {
	DataDir   string
	Config    string // config.toml
	DB        string // anvil.db
	Instances string
	Java      string
	Cache     string
	Backups   string
}

// ResolveDataDir determines the data directory using the precedence:
// 1. explicit flag value, 2. ANVIL_DATA_DIR env, 3. OS default.
func ResolveDataDir(flagValue string) (string, error) {
	if v := strings.TrimSpace(flagValue); v != "" {
		return filepath.Abs(v)
	}
	if v := strings.TrimSpace(os.Getenv("ANVIL_DATA_DIR")); v != "" {
		return filepath.Abs(v)
	}
	base := xdg.DataHome
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(base, "anvil"), nil
}

// NewPaths builds a Paths struct from a data directory, creating subdirs.
func NewPaths(dataDir string) (Paths, error) {
	p := Paths{
		DataDir:   dataDir,
		Config:    filepath.Join(dataDir, "config.toml"),
		DB:        filepath.Join(dataDir, "anvil.db"),
		Instances: filepath.Join(dataDir, "instances"),
		Java:      filepath.Join(dataDir, "java"),
		Cache:     filepath.Join(dataDir, "cache"),
		Backups:   filepath.Join(dataDir, "backups"),
	}
	for _, d := range []string{p.DataDir, p.Instances, p.Java, p.Cache, p.Backups, filepath.Join(p.Cache, "downloads"), filepath.Join(p.Cache, "modpacks")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return Paths{}, fmt.Errorf("create data dir %s: %w", d, err)
		}
	}
	return p, nil
}
