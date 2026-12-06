package services

import (
	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/state"
)

// InstanceService exposes instance operations to the Wails frontend.
type InstanceService struct{}

func (s *InstanceService) ListInstances() ([]instance.Instance, error) {
	return state.Inst.List()
}

func (s *InstanceService) CreateInstance(req instance.CreateRequest) (instance.Instance, error) {
	return state.Inst.Create(nilContext(), req)
}

func (s *InstanceService) StartInstance(id string) error {
	return state.Inst.Start(nilContext(), id)
}

func (s *InstanceService) StopInstance(id string) error {
	return state.Inst.Stop(id)
}

func (s *InstanceService) RestartInstance(id string) error {
	return state.Inst.Restart(nilContext(), id)
}

func (s *InstanceService) DeleteInstance(id string, deleteFiles bool) error {
	return state.Inst.Delete(id, deleteFiles)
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

func (s *InstanceService) Stats(id string) map[string]any {
	return state.Inst.Stats(id)
}
