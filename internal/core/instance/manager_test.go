package instance

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/loopthread/anvil/internal/core/config"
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
		Port: 25565, RCONPort: 25575, RCONPassword: "secret",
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
