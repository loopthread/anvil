package services

import (
	"os"

	"codeberg.org/loopthread/anvil/internal/core/settings"
	"codeberg.org/loopthread/anvil/internal/state"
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

// DataDir is where Anvil keeps instances, Java runtimes and backups.
func (s *SettingsService) DataDir() string {
	return state.Paths.DataDir
}

// EnvCurseForgeKey reports whether CURSEFORGE_API_KEY is set in the
// environment (used as a fallback when no key is saved).
func (s *SettingsService) EnvCurseForgeKey() bool {
	return os.Getenv("CURSEFORGE_API_KEY") != ""
}
