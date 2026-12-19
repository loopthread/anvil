// Package progress reports the state of long-running operations.
//
// A Manager starts Tasks; each Task publishes structured progress events on
// the shared event bus (topic "progress"), so any frontend - the Wails GUI or
// the CLI renderer - can display them. Tasks carry a cancellable context:
// cancelling a task aborts the operation that owns it.
package progress

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/loopthread/anvil/internal/core/events"
)

// Kind identifies the operation a task belongs to. The frontend uses it to
// place progress in the right view.
type Kind string

const (
	KindInstanceCreate Kind = "instance-create"
	KindInstanceDelete Kind = "instance-delete"
	KindServerStop     Kind = "server-stop"
	KindJavaInstall    Kind = "java-install"
	KindJavaRemove     Kind = "java-remove"
	KindServerInstall  Kind = "server-install"
	KindModpackInstall Kind = "modpack-install"
	KindModpackUpdate  Kind = "modpack-update"
	KindModpackSync    Kind = "modpack-sync"
	KindModpackExport  Kind = "modpack-export"
	KindModpackImport  Kind = "modpack-import"
	KindBackupCreate   Kind = "backup-create"
	KindBackupRestore  Kind = "backup-restore"
	KindAppUpdate      Kind = "app-update"
)

// Phase is the lifecycle state of a task event.
type Phase string

const (
	PhaseStart    Phase = "start"
	PhaseProgress Phase = "progress"
	PhaseDone     Phase = "done"
	PhaseError    Phase = "error"
	PhaseCanceled Phase = "canceled"
)

// Units describe what Current/Total count.
const (
	UnitBytes = "bytes"
	UnitFiles = "files"
)

// Topic is the event bus topic every task event is published on.
const Topic = "progress"

// Event is the payload published for every task update.
type Event struct {
	TaskID     string `json:"taskId"`
	Kind       Kind   `json:"kind"`
	Phase      Phase  `json:"phase"`
	Title      string `json:"title"`
	Detail     string `json:"detail"`
	InstanceID string `json:"instanceId,omitempty"`
	Current    int64  `json:"current"`
	Total      int64  `json:"total"`
	Unit       string `json:"unit"`
	Step       int    `json:"step"`
	Steps      int    `json:"steps"`
	Cancelable bool   `json:"cancelable"`
	Canceling  bool   `json:"canceling"`
	Error      string `json:"error,omitempty"`
	At         int64  `json:"at"` // unix milliseconds
}

// emitInterval throttles byte-level updates so a fast download does not flood
// the event bus.
const emitInterval = 120 * time.Millisecond

// Manager owns the running tasks of one process.
type Manager struct {
	bus   *events.Bus
	mu    sync.Mutex
	tasks map[string]*Task
	seq   atomic.Uint64
}

// NewManager creates a task manager publishing on bus. bus may be nil, in
// which case tasks are still cancellable but emit nothing.
func NewManager(bus *events.Bus) *Manager {
	return &Manager{bus: bus, tasks: map[string]*Task{}}
}

// Start begins a task derived from parent. The task is cancelable by default.
// It is safe to call on a nil Manager; the returned task is then nil and all
// Task methods are no-ops.
func (m *Manager) Start(parent context.Context, kind Kind, title, instanceID string) *Task {
	if m == nil {
		return nil
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	t := &Task{
		mgr:        m,
		id:         fmt.Sprintf("%s-%d-%d", kind, time.Now().UnixMilli(), m.seq.Add(1)),
		kind:       kind,
		title:      title,
		instanceID: instanceID,
		ctx:        ctx,
		cancel:     cancel,
		cancelable: true,
	}
	m.mu.Lock()
	m.tasks[t.id] = t
	m.mu.Unlock()
	t.emit(PhaseStart, true)
	return t
}

// Cancel asks the task with the given id to stop. The operation owning the
// task observes it through the context returned by Task.Ctx and winds down.
func (m *Manager) Cancel(id string) error {
	if m == nil {
		return fmt.Errorf("progress is not available")
	}
	m.mu.Lock()
	t, ok := m.tasks[id]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("operation is no longer running")
	}
	if !t.requestCancel() {
		return fmt.Errorf("operation cannot be cancelled")
	}
	return nil
}

func (m *Manager) remove(id string) {
	m.mu.Lock()
	delete(m.tasks, id)
	m.mu.Unlock()
}

// Task is the handle an operation uses to report progress. All methods are
// safe to call on a nil Task, which happens when a caller does not care about
// progress.
type Task struct {
	mgr        *Manager
	id         string
	kind       Kind
	title      string
	instanceID string
	ctx        context.Context
	cancel     context.CancelFunc

	mu              sync.Mutex
	detail          string
	errText         string
	current         int64
	total           int64
	unit            string
	step            int
	steps           int
	cancelable      bool
	cancelRequested bool
	done            bool
	lastEmit        time.Time
	lastCurrent     int64
}

// ID returns the task id, or "" for a nil task.
func (t *Task) ID() string {
	if t == nil {
		return ""
	}
	return t.id
}

// Ctx returns the task's cancellable context, or fallback for a nil task.
// Operations should use it for all I/O so cancellation propagates.
func (t *Task) Ctx(fallback context.Context) context.Context {
	if t == nil {
		if fallback == nil {
			return context.Background()
		}
		return fallback
	}
	return t.ctx
}

// Cancelable controls whether frontends offer a cancel button.
func (t *Task) Cancelable(v bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.cancelable = v
	t.mu.Unlock()
	t.emit(PhaseProgress, true)
}

// SetInstanceID attaches the instance the operation belongs to. Useful when
// the instance is only created halfway through the task.
func (t *Task) SetInstanceID(id string) {
	if t == nil || id == "" {
		return
	}
	t.mu.Lock()
	t.instanceID = id
	t.mu.Unlock()
}

// Stage starts a new step of the operation, resetting the measured progress.
func (t *Task) Stage(detail string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.detail = detail
	t.current, t.total, t.unit = 0, 0, ""
	t.step, t.steps = 0, 0
	t.mu.Unlock()
	t.emit(PhaseProgress, true)
}

// StageProgress starts a new step that already knows its total.
func (t *Task) StageProgress(detail string, current, total int64, unit string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.detail = detail
	t.current, t.total, t.unit = current, total, unit
	t.step, t.steps = 0, 0
	t.mu.Unlock()
	t.emit(PhaseProgress, true)
}

// Detail updates the human-readable line without resetting progress.
func (t *Task) Detail(detail string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.detail = detail
	t.mu.Unlock()
	t.emit(PhaseProgress, true)
}

// Steps records the position in a multi-item stage (for example the 3rd of 40
// mod downloads).
func (t *Task) Steps(step, steps int) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.step, t.steps = step, steps
	t.mu.Unlock()
	t.emit(PhaseProgress, false)
}

// Progress records measured progress of the current stage. A total <= 0 means
// the size is unknown (indeterminate).
func (t *Task) Progress(current, total int64, unit string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.current, t.total, t.unit = current, total, unit
	t.mu.Unlock()
	t.emit(PhaseProgress, false)
}

// Add advances the measured progress by n.
func (t *Task) Add(n int64) {
	if t == nil || n == 0 {
		return
	}
	t.mu.Lock()
	t.current += n
	t.mu.Unlock()
	// Emit from the locked current value instead of calling Progress with a
	// snapshot, so concurrent Adds cannot overwrite each other's updates.
	t.emit(PhaseProgress, false)
}

// Finish completes the task successfully.
func (t *Task) Finish(detail string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return
	}
	t.done = true
	if detail != "" {
		t.detail = detail
	}
	t.mu.Unlock()
	t.emit(PhaseDone, true)
	t.close()
}

// Fail completes the task with an error. A cancellation is reported as
// PhaseCanceled instead of an error.
func (t *Task) Fail(err error) {
	if t == nil || err == nil {
		return
	}
	phase := PhaseError
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		phase = PhaseCanceled
	}
	t.mu.Lock()
	if t.done {
		t.mu.Unlock()
		return
	}
	t.done = true
	t.errText = err.Error()
	if phase == PhaseCanceled {
		t.errText = ""
	}
	t.mu.Unlock()
	t.emit(phase, true)
	t.close()
}

// End finishes the task according to err: success for nil, canceled for a
// cancellation and error otherwise. Handy with defer.
func (t *Task) End(err error) {
	if t == nil {
		return
	}
	if err != nil {
		t.Fail(err)
		return
	}
	t.Finish("")
}

func (t *Task) requestCancel() bool {
	t.mu.Lock()
	if t.done || t.cancelRequested || !t.cancelable {
		t.mu.Unlock()
		return false
	}
	t.cancelRequested = true
	t.mu.Unlock()
	t.emit(PhaseProgress, true)
	t.cancel()
	return true
}

func (t *Task) close() {
	t.mu.Lock()
	t.done = true
	t.mu.Unlock()
	t.cancel()
	t.mgr.remove(t.id)
}

func (t *Task) emit(phase Phase, force bool) {
	if t == nil || t.mgr == nil {
		return
	}
	now := time.Now()
	t.mu.Lock()
	if t.done && phase == PhaseProgress {
		t.mu.Unlock()
		return
	}
	if !force {
		if !t.lastEmit.IsZero() && now.Sub(t.lastEmit) < emitInterval {
			// Always let the last update and whole percent steps through.
			pctAdvanced := t.total > 0 && t.current-t.lastCurrent >= t.total/100
			if t.total <= 0 || t.current < t.total {
				if !pctAdvanced {
					t.mu.Unlock()
					return
				}
			}
		}
	}
	if phase == PhaseDone || phase == PhaseError || phase == PhaseCanceled {
		t.done = true
	}
	ev := Event{
		TaskID:     t.id,
		Kind:       t.kind,
		Phase:      phase,
		Title:      t.title,
		Detail:     t.detail,
		InstanceID: t.instanceID,
		Current:    t.current,
		Total:      t.total,
		Unit:       t.unit,
		Step:       t.step,
		Steps:      t.steps,
		Cancelable: t.cancelable,
		Canceling:  t.cancelRequested,
		At:         now.UnixMilli(),
	}
	if phase == PhaseError || phase == PhaseCanceled {
		ev.Error = t.errText
	}
	t.lastEmit = now
	t.lastCurrent = t.current
	t.mu.Unlock()
	if t.mgr.bus != nil {
		t.mgr.bus.Publish(Topic, ev)
	}
}

// Writer wraps w so bytes written are reported to the task.
func (t *Task) Writer(w io.Writer) io.Writer {
	if t == nil {
		return w
	}
	return &countingWriter{w: w, task: t}
}

// Reader wraps r so bytes read are reported to the task.
func (t *Task) Reader(r io.Reader) io.Reader {
	if t == nil {
		return r
	}
	return &countingReader{r: r, task: t}
}

type countingWriter struct {
	w    io.Writer
	task *Task
}

func (c *countingWriter) Write(p []byte) (int, error) {
	if err := c.task.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.w.Write(p)
	if n > 0 {
		c.task.Add(int64(n))
	}
	return n, err
}

type countingReader struct {
	r    io.Reader
	task *Task
}

func (c *countingReader) Read(p []byte) (int, error) {
	if err := c.task.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.r.Read(p)
	if n > 0 {
		c.task.Add(int64(n))
	}
	return n, err
}
