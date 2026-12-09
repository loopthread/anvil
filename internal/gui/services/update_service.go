package services

import (
	"context"

	"github.com/loopthread/anvil/internal/core/update"
	"github.com/loopthread/anvil/internal/state"
)

// UpdateService exposes Anvil self-update checks to the frontend. Check is
// the startup path: it stays silent (cached snapshot) when automatic checks
// are off or this is a dev build. CheckNow always asks GitHub.
type UpdateService struct{}

// Check returns the update status for the configured channel. When
// automatic checks are disabled or this is a plain dev build it returns the
// cached snapshot without touching the network.
func (s *UpdateService) Check() (update.Status, error) {
	ctx := context.Background()
	if !state.Settings.CheckAppUpdates || state.Update.DevBuild() {
		st := state.Update.Snapshot(state.Settings.UpdateChannel)
		if st.DevBuild {
			st.Available = false // never prompt a local build to replace itself
		}
		return st, nil
	}
	return state.Update.Check(ctx, state.Settings.UpdateChannel, false)
}

// CheckNow forces a fresh check against GitHub on the configured channel.
func (s *UpdateService) CheckNow() (update.Status, error) {
	return state.Update.Check(context.Background(), state.Settings.UpdateChannel, true)
}

// Apply installs the available update when the binary may replace itself.
// Packaged installs return the status with an ErrNotSelfInstall message so
// the UI can link to the release instead. Restarting is left to the user.
func (s *UpdateService) Apply() (update.Status, error) {
	return state.Update.Apply(context.Background(), state.Settings.UpdateChannel)
}
