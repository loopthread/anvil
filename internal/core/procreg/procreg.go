// Package procreg keeps a small on-disk registry of running server processes
// so separate Anvil processes (CLI and GUI) can see, attach to and stop each
// other's servers.
package procreg

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// Entry describes one running server process.
type Entry struct {
	InstanceID string    `json:"instance_id"`
	PID        int       `json:"pid"`
	StartedAt  time.Time `json:"started_at"`
	// PIDStartMS is the process creation time in Unix milliseconds. It guards
	// against PID reuse after a crash left a stale entry behind.
	PIDStartMS int64  `json:"pid_start_ms,omitempty"`
	LogFile    string `json:"log_file,omitempty"`
}

// Registry stores one JSON file per running instance under Dir.
type Registry struct {
	Dir string
	mu  sync.Mutex
}

func New(dir string) *Registry { return &Registry{Dir: dir} }

func safeName(id string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, id)
}

func (r *Registry) path(instanceID string) string {
	return filepath.Join(r.Dir, safeName(instanceID)+".json")
}

// PidStartMS returns a process's creation time in Unix milliseconds, or 0 when
// it cannot be determined.
func PidStartMS(pid int) int64 {
	pr, err := process.NewProcess(int32(pid))
	if err != nil {
		return 0
	}
	created, err := pr.CreateTime()
	if err != nil {
		return 0
	}
	return created
}

// Alive reports whether the process described by the entry still runs. When a
// start time was recorded it must match the current process, so a recycled PID
// is not mistaken for the old server.
func (e Entry) Alive() bool {
	if e.PID <= 0 {
		return false
	}
	pr, err := process.NewProcess(int32(e.PID))
	if err != nil {
		return false
	}
	running, err := pr.IsRunning()
	if err != nil || !running {
		return false
	}
	// A terminated child that its parent has not reaped yet is a zombie, not
	// a running server.
	if status, err := pr.Status(); err == nil {
		for _, s := range status {
			if s == process.Zombie {
				return false
			}
		}
	}
	if e.PIDStartMS > 0 {
		if created, err := pr.CreateTime(); err == nil {
			diff := created - e.PIDStartMS
			if diff < -2000 || diff > 2000 {
				return false
			}
		}
	}
	return true
}

// Register records a running process. It refuses to replace another live
// process for the same instance, so two Anvil processes cannot both claim one
// server; a stale entry left by a crash is replaced.
func (r *Registry) Register(e Entry) error {
	if e.InstanceID == "" || e.PID <= 0 {
		return fmt.Errorf("invalid process entry")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return err
	}
	path := r.path(e.InstanceID)
	for attempt := 0; attempt < 2; attempt++ {
		// O_EXCL makes the claim atomic across processes.
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			_, werr := f.Write(data)
			cerr := f.Close()
			if werr != nil {
				_ = os.Remove(path)
				return werr
			}
			if cerr != nil {
				_ = os.Remove(path)
				return cerr
			}
			return nil
		}
		if !os.IsExist(err) {
			return err
		}
		// The entry exists: replace it only when it is stale or belongs to
		// the same process.
		if existing, ok := r.getLocked(e.InstanceID); ok && existing.PID != e.PID {
			return fmt.Errorf("instance %s is already running (pid %d)", e.InstanceID, existing.PID)
		}
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return fmt.Errorf("could not register process for %s", e.InstanceID)
}

// Remove deletes an instance's registry entry.
func (r *Registry) Remove(instanceID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := os.Remove(r.path(instanceID))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// RemoveIf deletes the entry for instanceID only when it still describes pid.
// A process that has exited must not remove its successor's entry.
func (r *Registry) RemoveIf(instanceID string, pid int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	path := r.path(instanceID)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var e Entry
	if err := json.Unmarshal(data, &e); err != nil || e.PID != pid {
		return nil
	}
	err = os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// Get returns the live entry for an instance. Stale or corrupt entries are
// deleted and reported as absent.
func (r *Registry) Get(instanceID string) (Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.getLocked(instanceID)
}

// getLocked is Get with r.mu already held.
func (r *Registry) getLocked(instanceID string) (Entry, bool) {
	path := r.path(instanceID)
	data, err := os.ReadFile(path)
	if err != nil {
		return Entry{}, false
	}
	var e Entry
	if err := json.Unmarshal(data, &e); err != nil || e.InstanceID != instanceID || !e.Alive() {
		_ = os.Remove(path)
		return Entry{}, false
	}
	return e, true
}

// List returns every live entry, cleaning up stale files along the way.
func (r *Registry) List() []Entry {
	entries, err := os.ReadDir(r.Dir)
	if err != nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Entry
	for _, de := range entries {
		name := de.Name()
		if de.IsDir() || !strings.HasSuffix(name, ".json") || strings.HasPrefix(name, ".") {
			continue
		}
		// Read the entry directly: the file name is a sanitised form of the
		// instance id and does not always match it exactly.
		path := filepath.Join(r.Dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var e Entry
		if err := json.Unmarshal(data, &e); err != nil || !e.Alive() {
			_ = os.Remove(path)
			continue
		}
		out = append(out, e)
	}
	return out
}

// IsRunning reports whether an instance has a live registered process.
func (r *Registry) IsRunning(instanceID string) bool {
	_, ok := r.Get(instanceID)
	return ok
}

// WaitGone polls until the entry is no longer alive or the timeout expires.
func (e Entry) WaitGone(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if !e.Alive() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// Terminate asks a process to shut down (SIGTERM on Unix, TerminateProcess on
// Windows).
func Terminate(pid int) error {
	pr, err := process.NewProcess(int32(pid))
	if err != nil {
		return err
	}
	return terminateProcess(pr)
}

// Kill forcibly ends a process and its descendants. Servers started through a
// wrapper (Forge's run script under cmd.exe or sh) have the JVM as a child, so
// killing only the recorded PID would leave the server running.
func Kill(pid int) error {
	pr, err := process.NewProcess(int32(pid))
	if err != nil {
		return err
	}
	return killTree(pr)
}

func killDescendants(pr *process.Process) {
	children, err := pr.Children()
	if err != nil {
		return
	}
	for _, child := range children {
		killDescendants(child)
		_ = child.Kill()
	}
}
