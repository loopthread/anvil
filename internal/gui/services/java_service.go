package services

import (
	"context"
	"fmt"

	"codeberg.org/loopthread/anvil/internal/core/java"
	"codeberg.org/loopthread/anvil/internal/state"
)

// JavaService exposes Java runtime management to the Wails frontend.
type JavaService struct{}

func (s *JavaService) List() ([]java.Runtime, error) {
	return state.Java.List()
}

// CheckUpdates reports which installed runtimes have a newer Temurin release.
func (s *JavaService) CheckUpdates() ([]java.UpdateInfo, error) {
	return state.Java.CheckUpdates(context.Background())
}

func (s *JavaService) Install(major int) (java.Runtime, error) {
	return state.Java.Ensure(context.Background(), major)
}

// Update replaces an installed runtime with the latest Temurin patch release.
// The boolean reports whether a newer release was actually installed.
func (s *JavaService) Update(major int) (java.Runtime, bool, error) {
	if err := runtimeInUse(java.SlotID(major)); err != nil {
		return java.Runtime{}, false, err
	}
	return state.Java.Update(context.Background(), major)
}

func (s *JavaService) Remove(id string) error {
	if err := runtimeInUse(id); err != nil {
		return err
	}
	return state.Java.Remove(id)
}

// runtimeInUse refuses operations on a runtime that a running server uses:
// removing or replacing it would break that server.
func runtimeInUse(id string) error {
	list, err := state.Inst.List()
	if err != nil {
		return err
	}
	for _, in := range list {
		if in.JavaID == id && state.Proc.IsRunning(in.ID) {
			return fmt.Errorf("runtime is in use by running instance %q", in.Name)
		}
	}
	return nil
}
