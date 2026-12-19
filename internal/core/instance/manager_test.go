package instance

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/loopthread/anvil/internal/core/config"
	"github.com/loopthread/anvil/internal/core/serverproc"
	"github.com/loopthread/anvil/internal/core/store"
)

func newManagerFixture(t *testing.T) (*Manager, string) {
	t.Helper()
	paths, err := config.NewPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(paths.DB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	m := &Manager{Paths: paths, DB: db}
	if err := m.Repo().Create(Instance{
		ID: "test", Name: "Test", MCVersion: "1.20.1", Loader: LoaderVanilla,
		Port: 25565, RCONPort: 25575, RCONPassword: "secret", RCONEnabled: true,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	serverDir := filepath.Join(paths.Instances, "test", "server")
	if err := os.MkdirAll(serverDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return m, serverDir
}

// TestInstanceServerHelperProcess is re-executed as a fake server by
// TestSendCommandPrefersStdinForLocalServer: it echoes stdin to stdout.
func TestInstanceServerHelperProcess(t *testing.T) {
	if os.Getenv("ANVIL_INSTANCE_HELPER") != "1" {
		return
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		line := scanner.Text()
		fmt.Println("echo: " + line)
		if line == "stop" {
			os.Exit(0)
		}
	}
	os.Exit(0)
}

func TestSendCommandPrefersStdinForLocalServer(t *testing.T) {
	t.Setenv("ANVIL_INSTANCE_HELPER", "1")
	m, _ := newManagerFixture(t)
	m.Proc = serverproc.NewManager(nil, nil, t.TempDir())

	// Stand-in for the server's RCON listener: a connection means the command
	// was sent over RCON instead of the local process stdin.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	accepted := make(chan struct{}, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		accepted <- struct{}{}
		c.Close()
	}()
	if err := m.Repo().Create(Instance{
		ID: "console", Name: "Console", MCVersion: "1.20.1", Loader: LoaderVanilla,
		Port: 25566, RCONPort: ln.Addr().(*net.TCPAddr).Port, RCONPassword: "secret",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	if err := m.Proc.Start(context.Background(), serverproc.StartSpec{
		InstanceID: "console",
		WorkDir:    t.TempDir(),
		Command:    []string{os.Args[0], "-test.run=TestInstanceServerHelperProcess"},
	}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Proc.Stop("console") }()

	if err := m.SendCommand("console", "hello"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		found := false
		for _, l := range m.Proc.Logs("console", 100) {
			if strings.Contains(l, "echo: hello") {
				found = true
				break
			}
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("command did not reach stdin; logs: %v", m.Proc.Logs("console", 100))
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case <-accepted:
		t.Fatal("SendCommand used RCON instead of the local process stdin")
	case <-time.After(100 * time.Millisecond):
	}
}

func TestRequireServerFile(t *testing.T) {
	dir := t.TempDir()
	if err := requireServerFile(dir, "server.jar"); err == nil {
		t.Fatal("expected an error for a missing file")
	}
	if err := os.WriteFile(filepath.Join(dir, "server.jar"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := requireServerFile(dir, "server.jar"); err != nil {
		t.Fatal(err)
	}
}

func TestTailText(t *testing.T) {
	if got := tailText("short\n", 10); got != "short" {
		t.Fatalf("tailText(short) = %q", got)
	}
	long := strings.Repeat("a", 20) + "END"
	got := tailText(long, 6)
	if !strings.HasSuffix(got, "aaEND") || !strings.HasPrefix(got, "…") {
		t.Fatalf("tailText(long) = %q", got)
	}
}

func TestRuntimeScript(t *testing.T) {
	dir := t.TempDir()
	if got := runtimeScript(dir); got != "" {
		t.Fatalf("runtimeScript on an empty dir = %q", got)
	}
	bat := filepath.Join(dir, "run.bat")
	sh := filepath.Join(dir, "run.sh")
	if err := os.WriteFile(sh, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := runtimeScript(dir); got != sh {
		t.Fatalf("runtimeScript = %q, want run.sh", got)
	}
	if err := os.WriteFile(bat, []byte("@echo off\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	want := sh
	if runtime.GOOS == "windows" {
		want = bat
	}
	if got := runtimeScript(dir); got != want {
		t.Fatalf("runtimeScript = %q, want %q", got, want)
	}
}

func TestServerPropertiesRoundTrip(t *testing.T) {
	m, serverDir := newManagerFixture(t)
	path := filepath.Join(serverDir, "server.properties")
	if err := os.WriteFile(path, []byte("difficulty=hard\nserver-port=25565\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	doc, err := m.ReadServerProperties("test")
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := doc.Get("difficulty"); !ok || v != "hard" {
		t.Fatalf("difficulty = %q, %v", v, ok)
	}
	doc.Set("difficulty", "peaceful")
	doc.Set("level-name", "world")
	if err := m.SaveServerProperties("test", doc); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "difficulty=peaceful") || !strings.Contains(string(data), "level-name=world") {
		t.Fatalf("saved file = %q", data)
	}
	if _, err := os.Stat(filepath.Join(m.Paths.Backups, "config", "test", "server.properties.bak")); err != nil {
		t.Errorf("previous version was not backed up: %v", err)
	}
}

func TestServerPropertiesManagedKeysAreReadOnly(t *testing.T) {
	m, serverDir := newManagerFixture(t)
	path := filepath.Join(serverDir, "server.properties")
	original := "server-port=25565\nmotd=x\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := m.ReadServerProperties("test")
	if err != nil {
		t.Fatal(err)
	}
	doc.Set("server-port", "1234")
	if err := m.SaveServerProperties("test", doc); err == nil {
		t.Fatal("editing a managed key should fail")
	}
	data, _ := os.ReadFile(path)
	if string(data) != original {
		t.Fatalf("file changed despite the rejected edit: %q", data)
	}

	doc, _ = m.ReadServerProperties("test")
	doc.Set("rcon.password", "hacked")
	if err := m.SaveServerProperties("test", doc); err == nil {
		t.Fatal("adding a managed key should fail")
	}
}

func TestServerPropertiesMissingFile(t *testing.T) {
	m, _ := newManagerFixture(t)
	doc, err := m.ReadServerProperties("test")
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Lines) != 0 {
		t.Fatalf("doc = %+v, want empty", doc)
	}
	doc.Set("difficulty", "hard")
	if err := m.SaveServerProperties("test", doc); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.Paths.Instances, "test", "server", "server.properties")); err != nil {
		t.Fatal(err)
	}
}

func TestCrashReports(t *testing.T) {
	m, serverDir := newManagerFixture(t)
	write := func(name, content string) string {
		t.Helper()
		path := filepath.Join(serverDir, name)
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	first := write("crash-20260101-120000.log", "first")
	second := write("crash-20260102-120000.log", "second")
	write("latest.log", "not a crash report")

	reports, err := m.CrashReports("test")
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 2 || reports[0] != first || reports[1] != second {
		t.Fatalf("reports = %v", reports)
	}
	content, err := m.CrashReportContent("test", second)
	if err != nil || content != "second" {
		t.Fatalf("content = %q, %v", content, err)
	}
	// Arbitrary paths outside the report list must be rejected.
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CrashReportContent("test", outside); err == nil {
		t.Fatal("reading an arbitrary path should fail")
	}
}

func TestCreateRejectsPortConflicts(t *testing.T) {
	m, _ := newManagerFixture(t)
	// The fixture uses game port 25565 and RCON 25575.
	for _, port := range []int{25565, 25555, 25575} {
		if _, err := m.CreateWith(context.Background(), CreateRequest{Name: "dup", MCVersion: "1.20.1", Port: port}, nil); err == nil {
			t.Errorf("port %d should conflict with the fixture instance", port)
		}
	}
	if err := m.checkPortConflict(25566, 25576); err != nil {
		t.Errorf("free ports were rejected: %v", err)
	}
}

func TestServerFileAccess(t *testing.T) {
	m, serverDir := newManagerFixture(t)
	if err := os.MkdirAll(filepath.Join(serverDir, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(serverDir, "config", "a.toml"), []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, err := m.ListServerFiles("test", "config")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Path != "config/a.toml" {
		t.Fatalf("entries = %+v", entries)
	}
	content, err := m.ReadServerFile("test", "config/a.toml")
	if err != nil || content.Text != "x = 1\n" {
		t.Fatalf("content = %+v, %v", content, err)
	}
	if err := m.WriteServerFile("test", "config/a.toml", "x = 2\n"); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(filepath.Join(m.Paths.Backups, "config", "test", "files", "config", "a.toml.bak"))
	if err != nil || string(backup) != "x = 1\n" {
		t.Fatalf("backup = %q, %v", backup, err)
	}
	if err := m.WriteServerFile("test", "../escape.txt", "no"); err == nil {
		t.Fatal("writing outside the server directory should fail")
	}
}

func TestWriteServerPropertiesKeepsManagedKeys(t *testing.T) {
	m, serverDir := newManagerFixture(t)
	original := "motd=Original\nserver-port=25565\nrcon.port=25575\nrcon.password=secret\nenable-rcon=true\nlevel-name=world\n"
	if err := os.WriteFile(filepath.Join(serverDir, "server.properties"), []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	edited := "motd=edited\nserver-port=1234\nrcon.port=1\nrcon.password=hacked\nenable-rcon=false\nlevel-name=survival\n"
	if err := m.WriteServerFile("test", "server.properties", edited); err != nil {
		t.Fatal(err)
	}
	doc, err := m.ReadServerProperties("test")
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"server-port":   "25565",
		"rcon.port":     "25575",
		"rcon.password": "secret",
		"enable-rcon":   "true",
		"motd":          "Test",
	} {
		if got, _ := doc.Get(key); got != want {
			t.Errorf("%s = %q, want the managed value %q", key, got, want)
		}
	}
	if got, _ := doc.Get("level-name"); got != "survival" {
		t.Errorf("level-name = %q, want the unmanaged edit to survive", got)
	}
}

func TestRCONCanBeDisabled(t *testing.T) {
	m, serverDir := newManagerFixture(t)

	if _, err := m.SetRCONEnabled("test", false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.RCONCommand("test", "list"); !errors.Is(err, ErrRCONDisabled) {
		t.Fatalf("RCONCommand error = %v, want ErrRCONDisabled", err)
	}
	if _, err := m.Players("test"); !errors.Is(err, ErrRCONDisabled) {
		t.Fatalf("Players error = %v, want ErrRCONDisabled", err)
	}
	props, err := os.ReadFile(filepath.Join(serverDir, "server.properties"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(props), "enable-rcon=false") {
		t.Fatalf("server.properties was not updated:\n%s", props)
	}

	// Re-enabling flips both the record and the managed key back.
	if _, err := m.SetRCONEnabled("test", true); err != nil {
		t.Fatal(err)
	}
	in, err := m.Get("test")
	if err != nil {
		t.Fatal(err)
	}
	if !in.RCONEnabled {
		t.Fatal("the instance record still says RCON is disabled")
	}
	props, err = os.ReadFile(filepath.Join(serverDir, "server.properties"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(props), "enable-rcon=true") {
		t.Fatalf("server.properties still disables RCON:\n%s", props)
	}
}

func TestBackupSettingsClampNegativeValues(t *testing.T) {
	m, _ := newManagerFixture(t)
	if err := m.SetBackupInterval("test", -3); err != nil {
		t.Fatal(err)
	}
	if err := m.SetBackupKeep("test", -2); err != nil {
		t.Fatal(err)
	}
	in, err := m.Get("test")
	if err != nil {
		t.Fatal(err)
	}
	if in.BackupIntervalHours != 0 {
		t.Fatalf("BackupIntervalHours = %d, want 0", in.BackupIntervalHours)
	}
	if in.BackupKeep != 0 {
		t.Fatalf("BackupKeep = %d, want 0", in.BackupKeep)
	}
}
