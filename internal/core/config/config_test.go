package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNewPathsCreatesLayout(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	p, err := NewPaths(dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.DataDir != dir {
		t.Fatalf("DataDir = %q", p.DataDir)
	}
	want := map[string]string{
		"Config":    filepath.Join(dir, "config.toml"),
		"DB":        filepath.Join(dir, "anvil.db"),
		"Instances": filepath.Join(dir, "instances"),
		"Java":      filepath.Join(dir, "java"),
		"Cache":     filepath.Join(dir, "cache"),
		"Jars":      filepath.Join(dir, "cache", "jars"),
		"Backups":   filepath.Join(dir, "backups"),
		"Run":       filepath.Join(dir, "run"),
		"Logs":      filepath.Join(dir, "logs"),
	}
	got := map[string]string{
		"Config":    p.Config,
		"DB":        p.DB,
		"Instances": p.Instances,
		"Java":      p.Java,
		"Cache":     p.Cache,
		"Jars":      p.Jars,
		"Backups":   p.Backups,
		"Run":       p.Run,
		"Logs":      p.Logs,
	}
	for name, wantPath := range want {
		if got[name] != wantPath {
			t.Errorf("%s = %q, want %q", name, got[name], wantPath)
		}
	}
	for _, d := range []string{p.DataDir, p.Instances, p.Java, p.Cache, p.Backups, p.Run, p.Logs, filepath.Join(p.Cache, "downloads"), filepath.Join(p.Cache, "modpacks"), p.Jars} {
		if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
			t.Errorf("%s was not created: %v", d, err)
		}
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(p.DataDir)
		if err != nil {
			t.Fatal(err)
		}
		if perm := fi.Mode().Perm(); perm&0o077 != 0 {
			t.Errorf("data dir mode = %o, want no group/other access", perm)
		}
	}
}

func TestNewPathsRejectsFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewPaths(file); err == nil {
		t.Fatal("expected an error when the data dir is a file")
	}
}

func TestResolveDataDirTrimsFlag(t *testing.T) {
	want := filepath.Join(t.TempDir(), "flag")
	got, err := ResolveDataDir("  " + want + "  ")
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
