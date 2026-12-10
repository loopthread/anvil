package serverproc

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/loopthread/anvil/internal/core/events"
	"github.com/loopthread/anvil/internal/core/procreg"

	"github.com/shirou/gopsutil/v4/process"
)

// maxLogFileSize is the size at which a server log file is rotated on start.
const maxLogFileSize = 5 << 20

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
	logPath   string
	logFile   *os.File
	logSize   int64
	logMu     sync.Mutex
	mu        sync.Mutex
}

type Manager struct {
	mu        sync.Mutex
	processes map[string]*managed
	events    *events.Bus
	registry  *procreg.Registry
	logDir    string
}

// NewManager creates a process manager. registry and logDir may be nil/empty,
// in which case process state is only visible to this process.
func NewManager(ev *events.Bus, registry *procreg.Registry, logDir string) *Manager {
	return &Manager{
		processes: map[string]*managed{},
		events:    ev,
		registry:  registry,
		logDir:    logDir,
	}
}

func (m *Manager) Start(ctx context.Context, spec StartSpec) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.processes[spec.InstanceID]; ok {
		p.mu.Lock()
		exited := p.exited
		p.mu.Unlock()
		if !exited {
			return fmt.Errorf("instance %s already running", spec.InstanceID)
		}
	}
	if m.registry != nil && m.registry.IsRunning(spec.InstanceID) {
		return fmt.Errorf("instance %s is already running in another Anvil process", spec.InstanceID)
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
	setProcAttrs(cmd)

	stdin, err := cmd.StdinPipe()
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
	stdoutSink := &lineSink{m: m, p: p}
	stderrSink := &lineSink{m: m, p: p, prefix: "[ERR] "}
	cmd.Stdout = stdoutSink
	cmd.Stderr = stderrSink
	if m.logDir != "" {
		p.logPath = filepath.Join(m.logDir, safeFile(spec.InstanceID)+".log")
		if fi, err := os.Stat(p.logPath); err == nil && fi.Size() > maxLogFileSize {
			_ = os.Rename(p.logPath, p.logPath+".1")
		}
		if f, err := os.OpenFile(p.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); err == nil {
			p.logFile = f
			if fi, statErr := f.Stat(); statErr == nil {
				p.logSize = fi.Size()
			}
		}
	}
	m.processes[spec.InstanceID] = p

	if err := cmd.Start(); err != nil {
		cancel()
		p.mu.Lock()
		p.exited = true
		p.mu.Unlock()
		p.closeLog()
		delete(m.processes, spec.InstanceID)
		return err
	}

	// Register the process so other Anvil processes can see and stop it.
	if m.registry != nil {
		entry := procreg.Entry{
			InstanceID: spec.InstanceID,
			PID:        cmd.Process.Pid,
			StartedAt:  p.startedAt,
			PIDStartMS: procreg.PidStartMS(cmd.Process.Pid),
			LogFile:    p.logPath,
		}
		if err := m.registry.Register(entry); err != nil {
			cancel()
			_ = procreg.Kill(cmd.Process.Pid)
			_ = cmd.Wait() // reap the killed child
			p.mu.Lock()
			p.exited = true
			p.mu.Unlock()
			p.closeLog()
			delete(m.processes, spec.InstanceID)
			return fmt.Errorf("register server process: %w", err)
		}
	}

	// Log lines are written through lineSink: os/exec drains the pipes before
	// Wait returns, so no output of a crashing server is lost.
	go func() {
		err := cmd.Wait()
		stdoutSink.Flush()
		stderrSink.Flush()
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
		exitCode := p.exitCode
		p.mu.Unlock()
		p.closeLog()
		if m.registry != nil {
			_ = m.registry.RemoveIf(spec.InstanceID, cmd.Process.Pid)
		}
		if m.events != nil {
			m.events.Publish("instance.exit."+spec.InstanceID, map[string]any{"code": exitCode})
		}
		// write crash report on abnormal exit
		if exitCode != 0 {
			p.writeCrashLog(spec.WorkDir)
		}
		// auto restart
		if spec.AutoRestart && exitCode != 0 {
			time.Sleep(5 * time.Second)
			_ = m.Start(context.Background(), spec)
		}
	}()

	return nil
}

func (m *Manager) logLine(p *managed, line string) {
	p.logs.add(line)
	p.logMu.Lock()
	if p.logFile != nil {
		if n, err := p.logFile.WriteString(line + "\n"); err == nil {
			p.logSize += int64(n)
			if p.logSize >= maxLogFileSize {
				p.rotateLogLocked()
			}
		}
	}
	p.logMu.Unlock()
	if m.events != nil {
		m.events.Publish("instance.log."+p.spec.InstanceID, line)
	}
}

// rotateLogLocked moves the current log aside and starts a fresh one, keeping
// a single previous generation. Rotation happens while the server runs: a
// server that stays up for weeks must not grow its log without bound.
func (p *managed) rotateLogLocked() {
	if p.logFile == nil || p.logPath == "" {
		return
	}
	_ = p.logFile.Close()
	p.logFile = nil
	prev := p.logPath + ".1"
	// A leftover target would block the rename on Windows.
	_ = os.Remove(prev)
	if err := os.Rename(p.logPath, prev); err != nil {
		// Could not rotate: keep appending rather than lose the output.
		if f, openErr := os.OpenFile(p.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); openErr == nil {
			p.logFile = f
		}
		return
	}
	f, err := os.OpenFile(p.logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	p.logFile = f
	p.logSize = 0
}

// lineSink turns a byte stream into log lines. os/exec drains it before Wait
// returns, so unlike a StdoutPipe scanner it cannot lose the tail of the
// output when the process exits.
type lineSink struct {
	m      *Manager
	p      *managed
	prefix string

	mu  sync.Mutex
	buf []byte
}

// maxLineBytes bounds a line without a newline; it is logged in chunks
// instead of growing the buffer without limit.
const maxLineBytes = 1024 * 1024

func (s *lineSink) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.buf = append(s.buf, b...)
	s.flushLocked(false)
	return len(b), nil
}

// Flush logs a trailing line that was not terminated by a newline.
func (s *lineSink) Flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flushLocked(true)
}

func (s *lineSink) flushLocked(final bool) {
	for {
		i := bytes.IndexByte(s.buf, '\n')
		if i < 0 {
			break
		}
		s.m.logLine(s.p, s.prefix+strings.TrimSuffix(string(s.buf[:i]), "\r"))
		s.buf = s.buf[i+1:]
	}
	if len(s.buf) == 0 {
		s.buf = nil
		return
	}
	if len(s.buf) >= maxLineBytes || final {
		s.m.logLine(s.p, s.prefix+string(s.buf))
		s.buf = nil
	}
}

func (p *managed) closeLog() {
	p.logMu.Lock()
	defer p.logMu.Unlock()
	if p.logFile != nil {
		_ = p.logFile.Close()
		p.logFile = nil
	}
}

// maxCrashLogs bounds the crash reports Anvil keeps per instance. A server
// that crashes in a restart loop would otherwise fill the disk with them.
const maxCrashLogs = 10

// writeCrashLog saves the tail of the console output of a server that exited
// abnormally, then prunes older reports.
func (p *managed) writeCrashLog(dir string) {
	lines := p.logs.last(200)
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l)
		b.WriteString("\n")
	}
	ts := time.Now().UTC().Format("20060102-150405")
	for i := 1; i <= 20; i++ {
		name := "crash-" + ts + ".log"
		if i > 1 {
			name = fmt.Sprintf("crash-%s-%d.log", ts, i)
		}
		path := filepath.Join(dir, name)
		// O_EXCL keeps two crashes in the same second from overwriting
		// each other's report.
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			if os.IsExist(err) {
				continue
			}
			return
		}
		_, _ = f.WriteString(b.String())
		_ = f.Close()
		break
	}
	pruneCrashLogs(dir, maxCrashLogs)
}

// pruneCrashLogs deletes the oldest crash reports in dir beyond keep.
func pruneCrashLogs(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type report struct {
		path string
		mod  time.Time
	}
	var reports []report
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "crash-") || !strings.HasSuffix(name, ".log") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		reports = append(reports, report{path: filepath.Join(dir, name), mod: info.ModTime()})
	}
	if len(reports) <= keep {
		return
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].mod.Before(reports[j].mod) })
	for _, old := range reports[:len(reports)-keep] {
		_ = os.Remove(old.path)
	}
}

// HasLocal reports whether this process owns a live handle for the instance.
func (m *Manager) HasLocal(id string) bool {
	m.mu.Lock()
	p, ok := m.processes[id]
	m.mu.Unlock()
	if !ok {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.exited
}

func (m *Manager) Stop(id string) error {
	m.mu.Lock()
	p, ok := m.processes[id]
	m.mu.Unlock()
	if ok {
		p.mu.Lock()
		exited := p.exited
		p.mu.Unlock()
		if !exited {
			return m.stopLocal(p)
		}
	}
	if m.registry != nil {
		if entry, live := m.registry.Get(id); live {
			return m.stopExternal(entry)
		}
	}
	return fmt.Errorf("instance %s not running", id)
}

func (m *Manager) stopLocal(p *managed) error {
	// Ask the server to shut down cleanly. When stdin is already gone there
	// is no point in waiting for a graceful exit.
	if _, err := p.stdin.Write([]byte("stop\n")); err == nil {
		if p.waitExit(30) {
			return nil
		}
	}
	// Graceful shutdown timed out: cancel the process context, then wait a bit.
	p.cancel()
	if p.waitExit(5) {
		return nil
	}
	if p.cmd.Process != nil {
		_ = procreg.Kill(p.cmd.Process.Pid)
	}
	return nil
}

// waitExit polls until the process has exited or the timeout expires.
func (p *managed) waitExit(seconds int) bool {
	for i := 0; i < seconds; i++ {
		time.Sleep(time.Second)
		p.mu.Lock()
		done := p.exited
		p.mu.Unlock()
		if done {
			return true
		}
	}
	return false
}

// stopExternal terminates a server owned by another Anvil process: polite
// signal first, then a forced kill.
func (m *Manager) stopExternal(entry procreg.Entry) error {
	if err := procreg.Terminate(entry.PID); err == nil {
		if entry.WaitGone(20 * time.Second) {
			_ = m.registry.RemoveIf(entry.InstanceID, entry.PID)
			return nil
		}
	}
	if !entry.Alive() {
		_ = m.registry.RemoveIf(entry.InstanceID, entry.PID)
		return nil
	}
	if err := procreg.Kill(entry.PID); err != nil && entry.Alive() {
		return fmt.Errorf("could not stop instance %s (pid %d): %w", entry.InstanceID, entry.PID, err)
	}
	entry.WaitGone(5 * time.Second)
	_ = m.registry.RemoveIf(entry.InstanceID, entry.PID)
	return nil
}

// WaitStopped waits until the instance is no longer running (locally or in
// another process).
func (m *Manager) WaitStopped(id string, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if !m.IsRunning(id) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func (m *Manager) IsRunning(id string) bool {
	m.mu.Lock()
	p, ok := m.processes[id]
	m.mu.Unlock()
	if ok {
		p.mu.Lock()
		running := !p.exited
		p.mu.Unlock()
		if running {
			return true
		}
	}
	if m.registry != nil {
		return m.registry.IsRunning(id)
	}
	return false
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

// LogFilePath returns the persisted console log for an instance, if any.
func (m *Manager) LogFilePath(id string) string {
	if m.registry != nil {
		if entry, live := m.registry.Get(id); live && entry.LogFile != "" {
			return entry.LogFile
		}
	}
	if m.logDir != "" {
		return filepath.Join(m.logDir, safeFile(id)+".log")
	}
	return ""
}

func (m *Manager) Logs(id string, n int) []string {
	m.mu.Lock()
	p, ok := m.processes[id]
	m.mu.Unlock()
	if ok {
		return p.logs.last(n)
	}
	// Fall back to the persisted log of a process owned elsewhere (or one
	// that has already exited).
	path := m.LogFilePath(id)
	if path == "" {
		return nil
	}
	return tailFile(path, n)
}

func (m *Manager) Status(id string) ProcessInfo {
	m.mu.Lock()
	p, ok := m.processes[id]
	m.mu.Unlock()
	var local *ProcessInfo
	if ok {
		p.mu.Lock()
		info := ProcessInfo{
			InstanceID: id,
			Running:    !p.exited,
			StartedAt:  p.startedAt,
			ExitCode:   p.exitCode,
			HasExited:  p.exited,
		}
		if p.cmd.Process != nil {
			info.PID = p.cmd.Process.Pid
		}
		p.mu.Unlock()
		if info.Running {
			return info
		}
		local = &info
	}
	info := ProcessInfo{InstanceID: id}
	if m.registry != nil {
		if entry, live := m.registry.Get(id); live {
			info.Running = true
			info.PID = entry.PID
			info.StartedAt = entry.StartedAt
			return info
		}
	}
	if local != nil {
		return *local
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

func safeFile(id string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, id)
}

// tailFile returns the last n lines of a text file without reading all of it.
func tailFile(path string, n int) []string {
	if n <= 0 {
		n = 200
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() == 0 {
		return nil
	}
	const maxRead = 512 * 1024
	size := fi.Size()
	readSize := size
	if readSize > maxRead {
		readSize = maxRead
	}
	buf := make([]byte, readSize)
	if _, err := f.ReadAt(buf, size-readSize); err != nil && err != io.EOF {
		return nil
	}
	text := strings.TrimRight(string(buf), "\n")
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if readSize < size && len(lines) > 1 {
		// The first line is likely cut off mid-way; drop it.
		lines = lines[1:]
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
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
