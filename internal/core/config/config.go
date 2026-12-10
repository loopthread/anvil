package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/adrg/xdg"
)

// Paths holds resolved filesystem locations for Anvil data.
type Paths struct {
	DataDir   string
	Config    string // config.toml
	DB        string // anvil.db
	Instances string
	Java      string
	Cache     string
	Jars      string // downloaded server jars and installers (content-addressed)
	Backups   string
	Run       string // process registry entries
	Logs      string // persisted server console output
}

// ResolveDataDir determines the data directory using the precedence:
// 1. explicit flag value, 2. ANVIL_DATA_DIR env, 3. saved location setting,
// 4. OS default.
func ResolveDataDir(flagValue string) (string, error) {
	if v := strings.TrimSpace(flagValue); v != "" {
		return filepath.Abs(v)
	}
	if v := strings.TrimSpace(os.Getenv("ANVIL_DATA_DIR")); v != "" {
		return filepath.Abs(v)
	}
	if v := SavedDataDir(); v != "" {
		return filepath.Abs(v)
	}
	return DefaultDataDir()
}

// DefaultDataDir is the OS user data directory for Anvil.
func DefaultDataDir() (string, error) {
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
		Jars:      filepath.Join(dataDir, "cache", "jars"),
		Backups:   filepath.Join(dataDir, "backups"),
		Run:       filepath.Join(dataDir, "run"),
		Logs:      filepath.Join(dataDir, "logs"),
	}
	// The data dir holds RCON passwords, the database and world backups, so
	// keep it private: 0700 makes everything below it unreachable for other
	// local users.
	for _, d := range []string{p.DataDir, p.Instances, p.Java, p.Cache, p.Jars, p.Backups, p.Run, p.Logs, filepath.Join(p.Cache, "downloads"), filepath.Join(p.Cache, "modpacks")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return Paths{}, fmt.Errorf("create data dir %s: %w", d, err)
		}
	}
	// Tighten existing installs that were created world-readable.
	if err := os.Chmod(p.DataDir, 0o700); err != nil {
		return Paths{}, fmt.Errorf("secure data dir %s: %w", p.DataDir, err)
	}
	return p, nil
}
