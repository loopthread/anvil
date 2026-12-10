package fsutil

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCopyFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	dest := filepath.Join(dir, "sub", "dest.txt")
	if err := os.WriteFile(src, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := CopyFile(src, dest); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "hello" {
		t.Fatalf("dest = %q, %v", got, err)
	}

	// Overwrites an existing destination.
	if err := os.WriteFile(src, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := CopyFile(src, dest); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "new" {
		t.Fatalf("dest = %q after overwrite", got)
	}

	if err := CopyFile(filepath.Join(dir, "missing"), dest); err == nil {
		t.Fatal("expected an error for a missing source")
	}
}

func TestUniquePath(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.jar", "a (2).jar", "b.jar.disabled"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := UniquePath(dir, "a.jar"), filepath.Join(dir, "a (3).jar"); got != want {
		t.Errorf("UniquePath(a.jar) = %q, want %q", got, want)
	}
	if got, want := UniquePath(dir, "b.jar.disabled"), filepath.Join(dir, "b (2).jar.disabled"); got != want {
		t.Errorf("UniquePath(b.jar.disabled) = %q, want %q", got, want)
	}
	if got, want := UniquePath(dir, "c.jar"), filepath.Join(dir, "c (2).jar"); got != want {
		t.Errorf("UniquePath(c.jar) = %q, want %q", got, want)
	}
}

func TestSafeName(t *testing.T) {
	for _, name := range []string{"a.jar", "mod-1.0.jar.disabled", "a b.jar"} {
		if got, err := SafeName(name); err != nil || got != name {
			t.Errorf("SafeName(%q) = %q, %v", name, got, err)
		}
	}
	for _, name := range []string{"", ".", "..", "a/b.jar", `a\b.jar`, "../x"} {
		if _, err := SafeName(name); err == nil {
			t.Errorf("SafeName(%q) should fail", name)
		}
	}
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := WriteFileAtomic(path, []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(path, []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "second" {
		t.Fatalf("content = %q, %v", got, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.toml" {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func TestSweepRemovesOnlyOldEntries(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-2 * time.Hour)

	for _, name := range []string{"old.bin", "new.bin"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"old-dir", "new-dir"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name, "f"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"old.bin", "old-dir"} {
		if err := os.Chtimes(filepath.Join(dir, name), old, old); err != nil {
			t.Fatal(err)
		}
	}

	if removed := Sweep(dir, time.Hour); removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	for _, name := range []string{"old.bin", "old-dir"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s should have been removed", name)
		}
	}
	for _, name := range []string{"new.bin", "new-dir"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s should have been kept: %v", name, err)
		}
	}
}

func TestSweepMissingDirIsQuiet(t *testing.T) {
	if removed := Sweep(filepath.Join(t.TempDir(), "nope"), time.Hour); removed != 0 {
		t.Fatalf("removed = %d, want 0", removed)
	}
}
