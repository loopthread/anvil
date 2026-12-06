package services

import "codeberg.org/loopthread/anvil/internal/state"

// ProgressService exposes control over running operations to the frontend.
type ProgressService struct{}

// Cancel asks a running operation to stop. The operation winds down and
// reports a canceled state through its progress events.
func (s *ProgressService) Cancel(taskID string) error {
	return state.Progress.Cancel(taskID)
}
