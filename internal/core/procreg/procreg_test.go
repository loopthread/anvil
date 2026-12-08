package procreg

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

// TestHelperProcess is not a real test: it is re-executed as a child process
// by the tests below when ANVIL_PROCREG_HELPER is set.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("ANVIL_PROCREG_HELPER") != "1" {
		return
	}
	time.Sleep(60 * time.Second)
	os.Exit(0)
}

func startHelper(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=TestHelperProcess")
	cmd.Env = append(os.Environ(), "ANVIL_PROCREG_HELPER=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	return cmd
}

func TestRegisterGetListRemove(t *testing.T) {
	r := New(t.TempDir())
	cmd := startHelper(t)
	pid := cmd.Process.Pid

	entry := Entry{
		InstanceID: "survival",
		PID:        pid,
		StartedAt:  time.Now().UTC().Truncate(time.Second),
		PIDStartMS: PidStartMS(pid),
		LogFile:    "/tmp/survival.log",
	}
	if err := r.Register(entry); err != nil {
		t.Fatal(err)
	}

	got, ok := r.Get("survival")
	if !ok {
		t.Fatal("expected live entry")
	}
	if got.PID != pid || got.LogFile != entry.LogFile {
		t.Fatalf("Get = %+v, want %+v", got, entry)
	}
	if list := r.List(); len(list) != 1 || list[0].InstanceID != "survival" {
		t.Fatalf("List = %+v", list)
	}
	if !r.IsRunning("survival") {
		t.Fatal("IsRunning = false, want true")
	}

	if err := r.Remove("survival"); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Get("survival"); ok {
		t.Fatal("entry still present after Remove")
	}
}

func TestStaleEntryIsCleaned(t *testing.T) {
	r := New(t.TempDir())
	cmd := startHelper(t)
	pid := cmd.Process.Pid

	// A start time far from the real one stands for a recycled PID.
	entry := Entry{
		InstanceID: "survival",
		PID:        pid,
		StartedAt:  time.Now(),
		PIDStartMS: PidStartMS(pid) + 60_000,
	}
	if err := r.Register(entry); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Get("survival"); ok {
		t.Fatal("expected stale entry to be rejected")
	}
	if _, err := os.Stat(r.path("survival")); !os.IsNotExist(err) {
		t.Fatal("stale registry file was not removed")
	}
}

func TestCorruptEntryIsCleaned(t *testing.T) {
	r := New(t.TempDir())
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.path("broken"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Get("broken"); ok {
		t.Fatal("corrupt entry should be reported absent")
	}
	if _, err := os.Stat(r.path("broken")); !os.IsNotExist(err) {
		t.Fatal("corrupt registry file was not removed")
	}
}

func TestWaitGone(t *testing.T) {
	cmd := startHelper(t)
	entry := Entry{InstanceID: "x", PID: cmd.Process.Pid, PIDStartMS: PidStartMS(cmd.Process.Pid)}
	if entry.WaitGone(0) {
		t.Fatal("WaitGone returned true for a live process")
	}
	_ = cmd.Process.Kill()
	_, _ = cmd.Process.Wait()
	if !entry.WaitGone(5 * time.Second) {
		t.Fatal("WaitGone did not notice the process exit")
	}
}

func TestListKeepsEntriesWhoseIDNeedsSanitizing(t *testing.T) {
	r := New(t.TempDir())
	cmd := startHelper(t)
	pid := cmd.Process.Pid
	const id = "survival server/2"
	if err := r.Register(Entry{InstanceID: id, PID: pid, StartedAt: time.Now(), PIDStartMS: PidStartMS(pid)}); err != nil {
		t.Fatal(err)
	}
	list := r.List()
	if len(list) != 1 {
		t.Fatalf("List = %+v, want one entry", list)
	}
	if list[0].InstanceID != id {
		t.Fatalf("InstanceID = %q, want %q", list[0].InstanceID, id)
	}
}

func TestListCleansStaleAndCorruptEntries(t *testing.T) {
	r := New(t.TempDir())
	if err := os.MkdirAll(r.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// A dead PID and a corrupt file.
	if err := os.WriteFile(r.path("dead"), []byte(`{"instance_id":"dead","pid":-1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.path("broken"), []byte("{oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	if list := r.List(); len(list) != 0 {
		t.Fatalf("List = %+v, want none", list)
	}
	entries, err := os.ReadDir(r.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("%d stale files left behind", len(entries))
	}
}
