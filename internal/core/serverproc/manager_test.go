package serverproc

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"codeberg.org/loopthread/anvil/internal/core/procreg"
)

// TestHelperProcess is re-executed as a child process by TestStopExternal.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("ANVIL_PROCREG_HELPER") != "1" {
		return
	}
	time.Sleep(60 * time.Second)
	os.Exit(0)
}

func TestStopExternalProcess(t *testing.T) {
	reg := procreg.New(t.TempDir())
	m := NewManager(nil, reg, t.TempDir())

	cmd := exec.Command(os.Args[0], "-test.run=TestHelperProcess")
	cmd.Env = append(os.Environ(), "ANVIL_PROCREG_HELPER=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()

	entry := procreg.Entry{
		InstanceID: "external",
		PID:        cmd.Process.Pid,
		StartedAt:  time.Now(),
		PIDStartMS: procreg.PidStartMS(cmd.Process.Pid),
	}
	if err := reg.Register(entry); err != nil {
		t.Fatal(err)
	}

	if !m.IsRunning("external") {
		t.Fatal("IsRunning = false for a registered process")
	}
	st := m.Status("external")
	if !st.Running || st.PID != cmd.Process.Pid {
		t.Fatalf("Status = %+v", st)
	}
	if stats := m.Stats("external"); stats["running"] != true {
		t.Fatalf("Stats = %+v", stats)
	}

	if err := m.Stop("external"); err != nil {
		t.Fatal(err)
	}
	if m.IsRunning("external") {
		t.Fatal("process still reported as running after Stop")
	}
}

func TestLogsFromPersistedFile(t *testing.T) {
	logDir := t.TempDir()
	m := NewManager(nil, nil, logDir)
	path := filepath.Join(logDir, "survival.log")
	content := "[00:00:01] [Server thread/INFO]: first\n[00:00:02] [Server thread/INFO]: second\n[00:00:03] [Server thread/INFO]: third\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	lines := m.Logs("survival", 2)
	if len(lines) != 2 || lines[0] != "[00:00:02] [Server thread/INFO]: second" || lines[1] != "[00:00:03] [Server thread/INFO]: third" {
		t.Fatalf("Logs = %#v", lines)
	}
}

func TestTailFileDropsPartialFirstLine(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "big.log")
	// A file larger than the tail window, with a long first line.
	line := make([]byte, 1024)
	for i := range line {
		line[i] = 'a'
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 700; i++ {
		if _, err := f.Write([]byte("line payload that fills the file\n")); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	got := tailFile(path, 3)
	if len(got) != 3 {
		t.Fatalf("tailFile returned %d lines: %#v", len(got), got)
	}
	for _, l := range got {
		if len(l) == 0 || l[0] == 'a' {
			t.Fatalf("tailFile kept a partial line: %q", l)
		}
	}
}
