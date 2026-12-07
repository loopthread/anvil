package services

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"codeberg.org/loopthread/anvil/internal/core/config"
	"codeberg.org/loopthread/anvil/internal/core/settings"
	"codeberg.org/loopthread/anvil/internal/state"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// SettingsService exposes the global configuration to the frontend.
type SettingsService struct{}

func (s *SettingsService) Get() settings.Settings {
	return state.Settings
}

// Save persists the settings and applies them immediately.
func (s *SettingsService) Save(next settings.Settings) (settings.Settings, error) {
	return state.SaveSettings(next)
}

// DataDirInfo describes the data directory in use and the one configured for
// the next start.
type DataDirInfo struct {
	Current         string
	Saved           string // "" when the OS default is used
	Default         string
	RestartRequired bool
}

// DataDirInfo reports the current and next-start data directories.
func (s *SettingsService) DataDirInfo() (DataDirInfo, error) {
	def, err := config.DefaultDataDir()
	if err != nil {
		return DataDirInfo{}, err
	}
	saved := config.SavedDataDir()
	next := saved
	if next == "" {
		next = def
	}
	return DataDirInfo{
		Current:         state.Paths.DataDir,
		Saved:           saved,
		Default:         def,
		RestartRequired: !samePath(next, state.Paths.DataDir),
	}, nil
}

func samePath(a, b string) bool {
	fa, errA := os.Stat(a)
	fb, errB := os.Stat(b)
	if errA == nil && errB == nil {
		return os.SameFile(fa, fb)
	}
	return filepath.Clean(a) == filepath.Clean(b)
}

// SetDataDir remembers dir for the next start. An empty dir restores the
// default. The directory is created and write-checked first.
func (s *SettingsService) SetDataDir(dir string) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return config.SaveDataDir("")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return err
	}
	probe, err := os.CreateTemp(abs, ".anvil-write-*")
	if err != nil {
		return fmt.Errorf("directory is not writable: %w", err)
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)

	if def, err := config.DefaultDataDir(); err == nil && filepath.Clean(def) == filepath.Clean(abs) {
		return config.SaveDataDir("")
	}
	return config.SaveDataDir(abs)
}

// PickDataDir opens the native folder picker and returns the chosen directory
// ("" when the user cancels).
func (s *SettingsService) PickDataDir() (string, error) {
	app := application.Get()
	if app == nil {
		return "", fmt.Errorf("folder picker is not available")
	}
	return app.Dialog.OpenFile().
		CanChooseFiles(false).
		CanChooseDirectories(true).
		CanCreateDirectories(true).
		SetTitle("Choose Anvil data directory").
		PromptForSingleSelection()
}

// EnvCurseForgeKey reports whether CURSEFORGE_API_KEY is set in the
// environment (used as a fallback when no key is saved).
func (s *SettingsService) EnvCurseForgeKey() bool {
	return os.Getenv("CURSEFORGE_API_KEY") != ""
}
