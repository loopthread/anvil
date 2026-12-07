package services

import (
	"fmt"

	"codeberg.org/loopthread/anvil/internal/core/mods"
	"codeberg.org/loopthread/anvil/internal/state"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// ModsService manages the mod files of an instance.
type ModsService struct{}

// List returns the instance's mods, identified through Modrinth when possible.
func (s *ModsService) List(instanceID string) ([]mods.Entry, error) {
	return state.Mods.List(instanceID)
}

// SetEnabled toggles a mod by renaming it between .jar and .jar.disabled.
func (s *ModsService) SetEnabled(instanceID, file string, enabled bool) error {
	return state.Mods.SetEnabled(instanceID, file, enabled)
}

// Remove deletes a mod file.
func (s *ModsService) Remove(instanceID, file string) error {
	return state.Mods.Remove(instanceID, file)
}

// Add copies mod jars into the instance.
func (s *ModsService) Add(instanceID string, paths []string) ([]string, error) {
	return state.Mods.Add(instanceID, paths)
}

// PickFiles opens the native file picker for mod jars.
func (s *ModsService) PickFiles() ([]string, error) {
	app := application.Get()
	if app == nil {
		return nil, fmt.Errorf("file picker is not available")
	}
	return app.Dialog.OpenFile().
		CanChooseFiles(true).
		CanChooseDirectories(false).
		AddFilter("Mod jars (*.jar)", "*.jar").
		SetTitle("Add mod jars").
		PromptForMultipleSelection()
}
