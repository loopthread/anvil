package procreg

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/process"
)

// TestHelperProcess is not a real test: it is re-executed as a child process
// by the tests below when ANVIL_PROCREG_HELPER is set. When
// ANVIL_PROCREG_GRANDCHILD_PID is set it first spawns a grandchild and writes
// its pid there, so Kill's tree handling can be tested.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("ANVIL_PROCREG_HELPER") != "1" {
		return
	}
	if pidFile := os.Getenv("ANVIL_PROCREG_GRANDCHILD_PID"); pidFile != "" {
		child := exec.Command(os.Args[0], "-test.run=TestHelperProcess")
		child.Env = envWithout(os.Environ(), "ANVIL_PROCREG_GRANDCHILD_PID")
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		_ = os.WriteFile(pidFile, []byte(strconv.Itoa(child.Process.Pid)), 0o644)
	}
	time.Sleep(60 * time.Second)
	os.Exit(0)
}

// envWithout returns env with the given keys removed (case-insensitive, since
// Windows environment variables are).
func envWithout(env []string, keys ...string) []string {
	var out []string
	for _, kv := range env {
		keep := true
		for _, key := range keys {
			if len(kv) > len(key) && kv[len(key)] == '=' && strings.EqualFold(kv[:len(key)], key) {
				keep = false
				break
			}
		}
		if keep {
			out = append(out, kv)
		}
	}
	return out
}

func processAlive(pid int) bool {
	pr, err := process.NewProcess(int32(pid))
	if err != nil {
		return false
	}
	running, err := pr.IsRunning()
	return err == nil && running
}

func TestKillEndsDescendants(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	cmd := exec.Command(os.Args[0], "-test.run=TestHelperProcess")
	cmd.Env = append(os.Environ(), "ANVIL_PROCREG_HELPER=1", "ANVIL_PROCREG_GRANDCHILD_PID="+pidFile)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	var grandchild int
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(pidFile); err == nil {
			grandchild, _ = strconv.Atoi(string(b))
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if grandchild <= 0 {
		t.Fatal("helper did not report a grandchild pid")
	}
	t.Cleanup(func() {
		if pr, err := process.NewProcess(int32(grandchild)); err == nil {
			_ = pr.Kill()
		}
	})

	if err := Kill(cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(grandchild) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("grandchild survived Kill")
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

func TestRegisterRefusesAnotherLiveProcess(t *testing.T) {
	r := New(t.TempDir())
	first := startHelper(t)
	second := startHelper(t)
	if err := r.Register(Entry{InstanceID: "shared", PID: first.Process.Pid, PIDStartMS: PidStartMS(first.Process.Pid)}); err != nil {
		t.Fatal(err)
	}
	err := r.Register(Entry{InstanceID: "shared", PID: second.Process.Pid, PIDStartMS: PidStartMS(second.Process.Pid)})
	if err == nil {
		t.Fatal("expected a conflict error")
	}
	got, ok := r.Get("shared")
	if !ok || got.PID != first.Process.Pid {
		t.Fatalf("entry = %+v, %v; the first process must keep the claim", got, ok)
	}
}

func TestRegisterReplacesStaleEntry(t *testing.T) {
	r := New(t.TempDir())
	if err := r.Register(Entry{InstanceID: "x", PID: 1 << 30}); err != nil {
		t.Fatal(err)
	}
	cmd := startHelper(t)
	if err := r.Register(Entry{InstanceID: "x", PID: cmd.Process.Pid, PIDStartMS: PidStartMS(cmd.Process.Pid)}); err != nil {
		t.Fatalf("stale entry was not replaced: %v", err)
	}
	got, ok := r.Get("x")
	if !ok || got.PID != cmd.Process.Pid {
		t.Fatalf("entry = %+v, %v", got, ok)
	}
	// Re-registering the same process (a restart of its registry file) works.
	if err := r.Register(Entry{InstanceID: "x", PID: cmd.Process.Pid, PIDStartMS: PidStartMS(cmd.Process.Pid)}); err != nil {
		t.Fatalf("same-process re-register failed: %v", err)
	}
}

func TestRemoveIf(t *testing.T) {
	r := New(t.TempDir())
	cmd := startHelper(t)
	if err := r.Register(Entry{InstanceID: "x", PID: cmd.Process.Pid, PIDStartMS: PidStartMS(cmd.Process.Pid)}); err != nil {
		t.Fatal(err)
	}
	if err := r.RemoveIf("x", cmd.Process.Pid+1); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Get("x"); !ok {
		t.Fatal("entry was removed for a different pid")
	}
	if err := r.RemoveIf("x", cmd.Process.Pid); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Get("x"); ok {
		t.Fatal("entry still present")
	}
	if err := r.RemoveIf("x", cmd.Process.Pid); err != nil {
		t.Fatalf("removing a missing entry should be a no-op: %v", err)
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
