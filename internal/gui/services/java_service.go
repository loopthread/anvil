package services

import (
	"context"

	"codeberg.org/loopthread/anvil/internal/core/java"
	"codeberg.org/loopthread/anvil/internal/state"
)

// JavaService exposes Java runtime management to the Wails frontend.
type JavaService struct{}

func (s *JavaService) List() ([]java.Runtime, error) {
	return state.Java.List()
}

func (s *JavaService) Install(major int) (java.Runtime, error) {
	return state.Java.Ensure(context.Background(), major)
}

func (s *JavaService) Remove(id string) error {
	return state.Java.Remove(id)
}
