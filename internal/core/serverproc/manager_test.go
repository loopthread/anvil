package serverproc

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/loopthread/anvil/internal/core/procreg"
)

// TestHelperProcess is re-executed as a child process by TestStopExternal.
func TestHelperProcess(t *testing.T) {
	if os.Getenv("ANVIL_PROCREG_HELPER") != "1" {
		return
	}
	time.Sleep(60 * time.Second)
	os.Exit(0)
}

// TestServerHelperProcess is re-executed as a fake Minecraft server by the
// Start/Stop tests: it echoes stdin to stdout and exits on "stop".
func TestServerHelperProcess(t *testing.T) {
	if os.Getenv("ANVIL_SERVER_HELPER") != "1" {
		return
	}
	fmt.Println("helper started")
	fmt.Fprintln(os.Stderr, "helper stderr")
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := scanner.Text()
		fmt.Println("echo: " + line)
		if line == "stop" {
			os.Exit(0)
		}
	}
	os.Exit(3)
}

func helperSpec(id, workDir string) StartSpec {
	return StartSpec{
		InstanceID: id,
		WorkDir:    workDir,
		Command:    []string{os.Args[0], "-test.run=TestServerHelperProcess"},
	}
}

func waitForLog(t *testing.T, m *Manager, id, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, line := range m.Logs(id, 100) {
			if strings.Contains(line, want) {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("log %q not seen; logs: %#v", want, m.Logs(id, 100))
}

func TestStartSendStopLocalProcess(t *testing.T) {
	t.Setenv("ANVIL_SERVER_HELPER", "1")
	logDir := t.TempDir()
	reg := procreg.New(t.TempDir())
	m := NewManager(nil, reg, logDir)

	if err := m.Start(context.Background(), helperSpec("local", t.TempDir())); err != nil {
		t.Fatal(err)
	}
	waitForLog(t, m, "local", "helper started")
	waitForLog(t, m, "local", "helper stderr")
	if !m.IsRunning("local") {
		t.Fatal("IsRunning = false after Start")
	}
	if _, live := reg.Get("local"); !live {
		t.Fatal("process was not registered")
	}
	if err := m.Start(context.Background(), helperSpec("local", t.TempDir())); err == nil {
		t.Fatal("starting an already running instance should fail")
	}
	if err := m.SendCommand("local", "hello"); err != nil {
		t.Fatal(err)
	}
	waitForLog(t, m, "local", "echo: hello")

	done := make(chan error, 1)
	go func() { done <- m.Stop("local") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("Stop did not finish")
	}
	if m.IsRunning("local") {
		t.Fatal("still running after Stop")
	}
	if _, live := reg.Get("local"); live {
		t.Fatal("registry entry was not removed")
	}
	st := m.Status("local")
	if !st.HasExited || st.ExitCode != 0 {
		t.Fatalf("Status = %+v", st)
	}
	logData, err := os.ReadFile(filepath.Join(logDir, "local.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logData), "echo: hello") {
		t.Fatalf("persisted log misses output:\n%s", logData)
	}
}

func TestStartFailureLeavesNoEntry(t *testing.T) {
	m := NewManager(nil, nil, t.TempDir())
	err := m.Start(context.Background(), StartSpec{
		InstanceID: "bad",
		WorkDir:    t.TempDir(),
		Command:    []string{filepath.Join(t.TempDir(), "does-not-exist")},
	})
	if err == nil {
		t.Fatal("Start with a missing executable should fail")
	}
	if st := m.Status("bad"); st.Running || st.HasExited {
		t.Fatalf("Status after failed Start = %+v", st)
	}
	if logs := m.Logs("bad", 10); len(logs) != 0 {
		t.Fatalf("Logs after failed Start = %#v", logs)
	}
}

func TestStartRotatesLargeLog(t *testing.T) {
	t.Setenv("ANVIL_SERVER_HELPER", "1")
	logDir := t.TempDir()
	path := filepath.Join(logDir, "rotate.log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(maxLogFileSize + 1); err != nil {
		t.Fatal(err)
	}
	f.Close()
	// A leftover rotation target must not block the rename on Windows.
	if err := os.WriteFile(path+".1", []byte("old rotation"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := NewManager(nil, nil, logDir)
	if err := m.Start(context.Background(), helperSpec("rotate", t.TempDir())); err != nil {
		t.Fatal(err)
	}
	waitForLog(t, m, "rotate", "helper started")
	if err := m.Stop("rotate"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > maxLogFileSize {
		t.Fatalf("log was not rotated: %d bytes", fi.Size())
	}
	rotated, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rotated), "old rotation") {
		t.Fatal("previous rotation target was not replaced")
	}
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

func TestLineSink(t *testing.T) {
	m := NewManager(nil, nil, "")
	p := &managed{logs: newRing(100)}
	s := &lineSink{m: m, p: p}
	if _, err := s.Write([]byte("first\r\nsec")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Write([]byte("ond\nthird")); err != nil {
		t.Fatal(err)
	}
	s.Flush()
	got := p.logs.last(0)
	want := []string{"first", "second", "third"}
	if len(got) != len(want) {
		t.Fatalf("lines = %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("line %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestLineSinkPrefixAndLongLine(t *testing.T) {
	m := NewManager(nil, nil, "")
	p := &managed{logs: newRing(100)}
	s := &lineSink{m: m, p: p, prefix: "[ERR] "}
	big := strings.Repeat("x", maxLineBytes+10)
	if _, err := s.Write([]byte(big)); err != nil {
		t.Fatal(err)
	}
	got := p.logs.last(0)
	if len(got) != 1 || !strings.HasPrefix(got[0], "[ERR] ") {
		t.Fatalf("lines = %d, first = %q", len(got), got)
	}
	if len(got[0]) != len("[ERR] ")+len(big) {
		t.Fatalf("long line length = %d, want %d", len(got[0]), len("[ERR] ")+len(big))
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

func TestLogRotatesWhileServerRuns(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "live.log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(nil, nil, dir)
	p := &managed{logs: newRing(10), logPath: path, logFile: f}

	line := strings.Repeat("x", 1024)
	for i := 0; i < 6000; i++ {
		m.logLine(p, line)
	}
	p.closeLog()

	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() >= maxLogFileSize {
		t.Fatalf("the live log was not rotated at %d bytes", fi.Size())
	}
	rotated, err := os.Stat(path + ".1")
	if err != nil {
		t.Fatalf("no rotated log: %v", err)
	}
	if rotated.Size() == 0 {
		t.Fatal("the rotated log is empty")
	}
	if fi.Size() == 0 {
		t.Fatal("logging stopped after the rotation")
	}
}

func TestWriteCrashLogKeepsEveryReportAndPrunes(t *testing.T) {
	dir := t.TempDir()
	p := &managed{logs: newRing(5)}
	p.logs.add("boom")
	// Two crashes in the same second must not overwrite each other.
	p.writeCrashLog(dir)
	p.writeCrashLog(dir)

	count := func() int {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), "crash-") && strings.HasSuffix(e.Name(), ".log") {
				n++
			}
		}
		return n
	}
	if got := count(); got != 2 {
		t.Fatalf("crash reports = %d, want 2", got)
	}

	// Fill past the cap with older reports and prune.
	old := time.Now().Add(-24 * time.Hour)
	for i := 0; i < maxCrashLogs+5; i++ {
		name := fmt.Sprintf("crash-20200101-0000%02d.log", i)
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		at := old.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	// An unrelated file must survive.
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	pruneCrashLogs(dir, maxCrashLogs)
	if got := count(); got != maxCrashLogs {
		t.Fatalf("crash reports after prune = %d, want %d", got, maxCrashLogs)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Fatal("prune removed an unrelated file")
	}
}
