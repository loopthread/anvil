package serverproc

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"codeberg.org/loopthread/anvil/internal/core/events"

	"github.com/shirou/gopsutil/v4/process"
)

type ProcessInfo struct {
	InstanceID string
	PID        int
	Running    bool
	StartedAt  time.Time
	ExitCode   int
	HasExited  bool
}

type StartSpec struct {
	InstanceID  string
	WorkDir     string
	Command     []string // full command; if empty use JavaPath+Args
	JavaPath    string
	Args        []string
	AutoRestart bool
	RCONPort    int
	RCONPass    string
}

type managed struct {
	spec      StartSpec
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	cancel    context.CancelFunc
	startedAt time.Time
	exited    bool
	exitCode  int
	logs      *ringBuffer
	mu        sync.Mutex
}

type Manager struct {
	mu        sync.Mutex
	processes map[string]*managed
	events    *events.Bus
}

func NewManager(ev *events.Bus) *Manager {
	return &Manager{processes: map[string]*managed{}, events: ev}
}

func (m *Manager) Start(ctx context.Context, spec StartSpec) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.processes[spec.InstanceID]; ok && !p.exited {
		return fmt.Errorf("instance %s already running", spec.InstanceID)
	}

	runCtx, cancel := context.WithCancel(ctx)
	var cmd *exec.Cmd
	if len(spec.Command) > 0 {
		cmd = exec.CommandContext(runCtx, spec.Command[0], spec.Command[1:]...)
	} else {
		args := append([]string{}, spec.Args...)
		cmd = exec.CommandContext(runCtx, spec.JavaPath, args...)
	}
	cmd.Dir = spec.WorkDir

	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return err
	}

	p := &managed{
		spec:      spec,
		cmd:       cmd,
		stdin:     stdin,
		cancel:    cancel,
		startedAt: time.Now(),
		logs:      newRing(2000),
	}
	m.processes[spec.InstanceID] = p

	if err := cmd.Start(); err != nil {
		cancel()
		p.exited = true
		return err
	}

	// stream logs
	go func() {
		sc := bufio.NewScanner(io.TeeReader(stdout, p.logs))
		sc.Buffer(make([]byte, 1024*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			p.logs.add(line)
			if m.events != nil {
				m.events.Publish("instance.log."+spec.InstanceID, line)
			}
		}
	}()
	go func() {
		sc := bufio.NewScanner(io.TeeReader(stderr, p.logs))
		sc.Buffer(make([]byte, 1024*1024), 1024*1024)
		for sc.Scan() {
			line := "[ERR] " + sc.Text()
			p.logs.add(line)
			if m.events != nil {
				m.events.Publish("instance.log."+spec.InstanceID, line)
			}
		}
	}()

	go func() {
		err := cmd.Wait()
		p.mu.Lock()
		p.exited = true
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				p.exitCode = ee.ExitCode()
			} else {
				p.exitCode = -1
			}
		} else {
			p.exitCode = 0
		}
		p.mu.Unlock()
		if m.events != nil {
			m.events.Publish("instance.exit."+spec.InstanceID, map[string]any{"code": p.exitCode})
		}
		// write crash report on abnormal exit
		if p.exitCode != 0 {
			ts := time.Now().UTC().Format("20060102-150405")
			crashPath := filepath.Join(spec.WorkDir, "crash-"+ts+".log")
			lines := p.logs.last(200)
			var b strings.Builder
			for _, l := range lines {
				b.WriteString(l)
				b.WriteString("\n")
			}
			_ = os.WriteFile(crashPath, []byte(b.String()), 0o644)
		}
		// auto restart
		if spec.AutoRestart && p.exitCode != 0 {
			time.Sleep(5 * time.Second)
			_ = m.Start(context.Background(), spec)
		}
	}()

	return nil
}

func (m *Manager) Stop(id string) error {
	m.mu.Lock()
	p, ok := m.processes[id]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("instance %s not running", id)
	}
	// try graceful
	_, _ = p.stdin.Write([]byte("stop\n"))
	time.Sleep(2 * time.Second)
	p.cancel()
	// wait up to 30s
	for i := 0; i < 30; i++ {
		p.mu.Lock()
		exited := p.exited
		p.mu.Unlock()
		if exited {
			return nil
		}
		time.Sleep(time.Second)
	}
	if p.cmd.Process != nil {
		p.cmd.Process.Kill()
	}
	return nil
}

func (m *Manager) IsRunning(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.processes[id]
	if !ok {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.exited
}

func (m *Manager) SendCommand(id, cmd string) error {
	m.mu.Lock()
	p, ok := m.processes[id]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("instance %s not running", id)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.exited {
		return fmt.Errorf("instance %s not running", id)
	}
	_, err := p.stdin.Write([]byte(cmd + "\n"))
	return err
}

func (m *Manager) Logs(id string, n int) []string {
	m.mu.Lock()
	p, ok := m.processes[id]
	m.mu.Unlock()
	if !ok {
		return nil
	}
	return p.logs.last(n)
}

func (m *Manager) Status(id string) ProcessInfo {
	m.mu.Lock()
	p, ok := m.processes[id]
	m.mu.Unlock()
	info := ProcessInfo{InstanceID: id, Running: false}
	if !ok {
		return info
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	info.Running = !p.exited
	info.StartedAt = p.startedAt
	info.ExitCode = p.exitCode
	info.HasExited = p.exited
	if p.cmd.Process != nil {
		info.PID = p.cmd.Process.Pid
	}
	return info
}

func (m *Manager) Stats(id string) map[string]any {
	info := m.Status(id)
	out := map[string]any{"running": info.Running, "pid": info.PID}
	if info.Running && info.PID > 0 {
		if pr, err := process.NewProcess(int32(info.PID)); err == nil {
			if mem, err := pr.MemoryInfo(); err == nil {
				out["rss_bytes"] = mem.RSS
			}
			if cpu, err := pr.CPUPercent(); err == nil {
				out["cpu_percent"] = cpu
			}
		}
	}
	return out
}

// ringBuffer stores last N lines.
type ringBuffer struct {
	mu    sync.Mutex
	lines []string
	cap   int
}

func newRing(n int) *ringBuffer { return &ringBuffer{cap: n} }

func (r *ringBuffer) add(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, line)
	if len(r.lines) > r.cap {
		r.lines = r.lines[len(r.lines)-r.cap:]
	}
}

func (r *ringBuffer) Write(p []byte) (int, error) {
	r.add(string(p))
	return len(p), nil
}

func (r *ringBuffer) last(n int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n <= 0 || n > len(r.lines) {
		n = len(r.lines)
	}
	out := make([]string, n)
	copy(out, r.lines[len(r.lines)-n:])
	return out
}
