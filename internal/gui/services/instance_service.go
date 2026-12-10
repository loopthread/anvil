package services

import (
	"context"

	"github.com/loopthread/anvil/internal/core/instance"
	"github.com/loopthread/anvil/internal/state"
)

// InstanceService exposes instance operations to the Wails frontend.
type InstanceService struct{}

func (s *InstanceService) ListInstances() ([]instance.Instance, error) {
	return state.Inst.List()
}

// MCVersions returns Minecraft versions from Mojang's manifest, newest first.
func (s *InstanceService) MCVersions() ([]instance.MCVersion, error) {
	return instance.ListMCVersions(context.Background())
}

func (s *InstanceService) CreateInstance(req instance.CreateRequest) (instance.Instance, error) {
	return state.Inst.Create(context.Background(), req)
}

func (s *InstanceService) StartInstance(id string) error {
	return state.Inst.Start(context.Background(), id)
}

func (s *InstanceService) StopInstance(id string) error {
	return state.Inst.Stop(id)
}

func (s *InstanceService) RestartInstance(id string) error {
	return state.Inst.Restart(context.Background(), id)
}

func (s *InstanceService) DeleteInstance(id string, deleteFiles bool) error {
	return state.Inst.Delete(id, deleteFiles)
}

// AcceptEULA records that the operator accepted the Minecraft EULA for an
// instance. The server may not start until it does.
func (s *InstanceService) AcceptEULA(id string) error {
	_, err := state.Inst.AcceptEULA(id)
	return err
}

// SetRCONEnabled turns the instance's RCON console on or off. The change is
// written to server.properties and applies on the next server start.
func (s *InstanceService) SetRCONEnabled(id string, enabled bool) error {
	_, err := state.Inst.SetRCONEnabled(id, enabled)
	return err
}

func (s *InstanceService) SendCommand(id, cmd string) error {
	return state.Inst.SendCommand(id, cmd)
}

func (s *InstanceService) Logs(id string, n int) []string {
	return state.Inst.Logs(id, n)
}

func (s *InstanceService) Status(id string) map[string]any {
	st := state.Inst.Status(id)
	return map[string]any{
		"instance_id": st.InstanceID,
		"running":     st.Running,
		"pid":         st.PID,
		"started_at":  st.StartedAt,
		"exit_code":   st.ExitCode,
		"has_exited":  st.HasExited,
	}
}

func (s *InstanceService) Players(id string) (instance.PlayerList, error) {
	return state.Inst.Players(id)
}

func (s *InstanceService) RCONCommand(id, cmd string) (string, error) {
	return state.Inst.RCONCommand(id, cmd)
}

func (s *InstanceService) Kick(id, player, reason string) error {
	return state.Inst.Kick(id, player, reason)
}

func (s *InstanceService) Ban(id, player, reason string) error {
	return state.Inst.Ban(id, player, reason)
}

func (s *InstanceService) Pardon(id, player string) error {
	return state.Inst.Pardon(id, player)
}

func (s *InstanceService) Op(id, player string) error {
	return state.Inst.Op(id, player)
}

func (s *InstanceService) Deop(id, player string) error {
	return state.Inst.Deop(id, player)
}

func (s *InstanceService) WhitelistAdd(id, player string) error {
	return state.Inst.WhitelistAdd(id, player)
}

func (s *InstanceService) WhitelistRemove(id, player string) error {
	return state.Inst.WhitelistRemove(id, player)
}

func (s *InstanceService) WhitelistList(id string) (string, error) {
	return state.Inst.WhitelistList(id)
}

func (s *InstanceService) WhitelistOn(id string) error {
	return state.Inst.WhitelistOn(id)
}

func (s *InstanceService) WhitelistOff(id string) error {
	return state.Inst.WhitelistOff(id)
}

func (s *InstanceService) SaveAll(id string) error {
	return state.Inst.SaveAll(id)
}

func (s *InstanceService) Say(id, msg string) error {
	return state.Inst.Say(id, msg)
}

func (s *InstanceService) LogsFiltered(id, query string, n int) []string {
	return state.Inst.LogsFiltered(id, query, n)
}

func (s *InstanceService) Stats(id string) map[string]any {
	return state.Inst.Stats(id)
}

func (s *InstanceService) CrashReports(id string) ([]string, error) {
	return state.Inst.CrashReports(id)
}

func (s *InstanceService) CrashReportContent(id, path string) (string, error) {
	return state.Inst.CrashReportContent(id, path)
}
