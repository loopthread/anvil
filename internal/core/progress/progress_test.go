package progress

import (
	"context"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/loopthread/anvil/internal/core/events"
)

func drain(ch <-chan events.Event) []Event {
	var out []Event
	for {
		select {
		case ev := <-ch:
			if p, ok := ev.Data.(Event); ok {
				out = append(out, p)
			}
		default:
			return out
		}
	}
}

func TestTaskLifecycle(t *testing.T) {
	bus := events.New()
	ch := bus.Subscribe(Topic, 64)
	m := NewManager(bus)
	task := m.Start(context.Background(), KindJavaInstall, "Installing Java 21", "")
	if task.ID() == "" {
		t.Fatal("task has no id")
	}
	task.Stage("Downloading archive")
	task.StageProgress("Extracting", 5, 10, UnitBytes)
	task.Steps(2, 4)
	task.Finish("")

	got := drain(ch)
	if len(got) < 4 {
		t.Fatalf("expected several events, got %d", len(got))
	}
	if got[0].Phase != PhaseStart {
		t.Fatalf("first phase = %s, want start", got[0].Phase)
	}
	last := got[len(got)-1]
	if last.Phase != PhaseDone {
		t.Fatalf("last phase = %s, want done", last.Phase)
	}
	if last.Kind != KindJavaInstall || last.Title != "Installing Java 21" {
		t.Fatalf("unexpected task identity: %+v", last)
	}
	if last.Current != 5 || last.Total != 10 || last.Step != 2 || last.Steps != 4 {
		t.Fatalf("unexpected final payload: %+v", last)
	}
	if task.Ctx(context.Background()).Err() == nil {
		t.Fatal("cancelling should have cancelled the task context")
	}
	m.mu.Lock()
	running := len(m.tasks)
	m.mu.Unlock()
	if running != 0 {
		t.Fatal("finished task should leave the active set")
	}
}

func TestCancel(t *testing.T) {
	m := NewManager(nil)
	task := m.Start(context.Background(), KindBackupCreate, "Backing up", "inst-1")
	if err := m.Cancel(task.ID()); err != nil {
		t.Fatal(err)
	}
	select {
	case <-task.Ctx(context.Background()).Done():
	case <-time.After(time.Second):
		t.Fatal("cancel did not cancel the task context")
	}
	task.End(task.Ctx(context.Background()).Err())
	if err := m.Cancel(task.ID()); err == nil {
		t.Fatal("cancelling a finished task should fail")
	}
}

func TestCancelNotAllowed(t *testing.T) {
	m := NewManager(nil)
	task := m.Start(context.Background(), KindBackupRestore, "Restoring", "inst-1")
	task.Cancelable(false)
	if err := m.Cancel(task.ID()); err == nil {
		t.Fatal("cancelling a non-cancelable task should fail")
	}
	select {
	case <-task.Ctx(context.Background()).Done():
		t.Fatal("a non-cancelable task must not be cancelled")
	default:
	}
	task.Finish("")
}

func TestFailReportsCancellation(t *testing.T) {
	bus := events.New()
	ch := bus.Subscribe(Topic, 16)
	m := NewManager(bus)
	task := m.Start(context.Background(), KindModpackInstall, "Installing", "")
	task.Fail(context.Canceled)
	got := drain(ch)
	if len(got) == 0 {
		t.Fatal("no events")
	}
	last := got[len(got)-1]
	if last.Phase != PhaseCanceled {
		t.Fatalf("phase = %s, want canceled", last.Phase)
	}
	if last.Error != "" {
		t.Fatalf("cancellation should not carry an error, got %q", last.Error)
	}
}

func TestNilTask(t *testing.T) {
	var task *Task
	task.Stage("x")
	task.StageProgress("y", 1, 2, UnitBytes)
	task.Detail("z")
	task.Steps(1, 2)
	task.Progress(1, 2, UnitBytes)
	task.Add(1)
	task.Cancelable(false)
	task.SetInstanceID("id")
	task.Finish("")
	task.Fail(context.Canceled)
	task.End(nil)
	if task.ID() != "" {
		t.Fatal("nil task should have an empty id")
	}
	if task.Ctx(context.Background()) == nil {
		t.Fatal("nil task should fall back to the given context")
	}
}

func TestThrottling(t *testing.T) {
	bus := events.New()
	ch := bus.Subscribe(Topic, 2048)
	m := NewManager(bus)
	task := m.Start(context.Background(), KindModpackInstall, "Installing", "")
	task.StageProgress("Downloading", 0, 100000, UnitBytes)
	for i := 0; i < 500; i++ {
		task.Add(10) // stays below 1% between emits
	}
	task.Finish("")
	count := len(drain(ch))
	if count >= 100 {
		t.Fatalf("progress events were not throttled: %d events", count)
	}
	if count == 0 {
		t.Fatal("no events emitted")
	}
}

type endlessReader struct{}

func (endlessReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'x'
	}
	return len(p), nil
}

func TestWriterStopsOnCancel(t *testing.T) {
	m := NewManager(nil)
	task := m.Start(context.Background(), KindBackupCreate, "Backup", "")
	go func() {
		time.Sleep(20 * time.Millisecond)
		_ = m.Cancel(task.ID())
	}()
	if _, err := io.Copy(task.Writer(io.Discard), endlessReader{}); err == nil {
		t.Fatal("copy should abort after cancellation")
	}
}

func TestAddConcurrentUpdatesDoNotLoseProgress(t *testing.T) {
	bus := events.New()
	ch := bus.Subscribe(Topic, 4096)
	m := NewManager(bus)
	task := m.Start(context.Background(), KindJavaInstall, "Installing", "")
	task.StageProgress("Downloading", 0, 5000, UnitBytes)

	const workers, perWorker = 8, 500
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perWorker; j++ {
				task.Add(1)
			}
		}()
	}
	wg.Wait()
	task.Finish("")

	var last Event
	for _, ev := range drain(ch) {
		if ev.TaskID == task.ID() {
			last = ev
		}
	}
	if last.Phase != PhaseDone {
		t.Fatalf("last phase = %q, want done", last.Phase)
	}
	if want := int64(workers * perWorker); last.Current != want {
		t.Fatalf("final current = %d, want %d", last.Current, want)
	}
}
