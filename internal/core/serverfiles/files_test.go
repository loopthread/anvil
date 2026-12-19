package serverfiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "config", "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(rel, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(rel)), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("server.properties", "motd=hi\n")
	write("config/mods/a.toml", "x = 1\n")
	return root
}

func TestList(t *testing.T) {
	root := setupRoot(t)
	entries, err := List(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2: %+v", len(entries), entries)
	}
	// Directories sort before files.
	if entries[0].Name != "config" || !entries[0].IsDir || entries[0].Path != "config" {
		t.Errorf("first entry = %+v, want config dir", entries[0])
	}
	if entries[1].Name != "server.properties" || entries[1].IsDir {
		t.Errorf("second entry = %+v", entries[1])
	}

	nested, err := List(root, "config/mods")
	if err != nil {
		t.Fatal(err)
	}
	if len(nested) != 1 || nested[0].Path != "config/mods/a.toml" {
		t.Errorf("nested = %+v", nested)
	}
}

func TestRead(t *testing.T) {
	root := setupRoot(t)
	content, err := Read(root, "server.properties", 1024)
	if err != nil {
		t.Fatal(err)
	}
	if content.Text != "motd=hi\n" || content.Binary || content.Truncated || content.Size != 8 {
		t.Errorf("content = %+v", content)
	}

	if err := os.WriteFile(filepath.Join(root, "blob.bin"), []byte("abc\x00def"), 0o644); err != nil {
		t.Fatal(err)
	}
	binary, err := Read(root, "blob.bin", 1024)
	if err != nil {
		t.Fatal(err)
	}
	if !binary.Binary || binary.Text != "" {
		t.Errorf("binary = %+v", binary)
	}

	if err := os.WriteFile(filepath.Join(root, "long.txt"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	truncated, err := Read(root, "long.txt", 4)
	if err != nil {
		t.Fatal(err)
	}
	if !truncated.Truncated || truncated.Text != "0123" || truncated.Size != 10 {
		t.Errorf("truncated = %+v", truncated)
	}

	if _, err := Read(root, "config", 1024); err == nil {
		t.Errorf("reading a directory should fail")
	}
}

func TestPathsCannotEscape(t *testing.T) {
	root := setupRoot(t)
	outside := t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("top secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(root, secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Read(root, rel, 1024); err == nil {
		t.Errorf("relative escape was allowed")
	}
	if _, err := Read(root, secret, 1024); err == nil {
		t.Errorf("absolute path was allowed")
	}
	if _, err := List(root, filepath.ToSlash(filepath.Join("..", filepath.Base(outside)))); err == nil {
		t.Errorf("directory escape was allowed")
	}
	if err := Write(root, rel, "owned", ""); err == nil {
		t.Errorf("write escape was allowed")
	}
}

func TestSymlinkEscapeIsRejected(t *testing.T) {
	root := setupRoot(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("top secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	entries, err := List(root, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name == "link" {
			t.Errorf("symlink listed: %+v", entry)
		}
	}
	if _, err := Read(root, "link/secret.txt", 1024); err == nil {
		t.Errorf("symlink escape was allowed")
	}
}

func TestWrite(t *testing.T) {
	root := setupRoot(t)
	backupDir := t.TempDir()
	if err := Write(root, "server.properties", "motd=new\n", backupDir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "server.properties"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "motd=new\n" {
		t.Errorf("file = %q", data)
	}
	backup, err := os.ReadFile(filepath.Join(backupDir, "server.properties.bak"))
	if err != nil {
		t.Fatal(err)
	}
	if string(backup) != "motd=hi\n" {
		t.Errorf("backup = %q", backup)
	}

	if err := Write(root, "config/mods/b.toml", "y = 2\n", backupDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "config", "mods", "b.toml")); err != nil {
		t.Errorf("new file not written: %v", err)
	}
	if err := Write(root, "config", "nope", backupDir); err == nil {
		t.Errorf("writing a directory should fail")
	}
	if err := Write(root, "missing/file.txt", "nope", backupDir); err == nil {
		t.Errorf("writing into a missing directory should fail")
	}
	if err := Write(root, "server.properties", strings.Repeat("a", MaxWriteBytes+1), backupDir); err == nil {
		t.Errorf("oversized write should fail")
	}
	if err := Write(root, "exact.txt", strings.Repeat("a", MaxWriteBytes), backupDir); err != nil {
		t.Errorf("a write at MaxWriteBytes should succeed: %v", err)
	}
}

func TestWriteLimitCoversReadLimit(t *testing.T) {
	if MaxWriteBytes < MaxReadBytes {
		t.Fatalf("MaxWriteBytes = %d, smaller than MaxReadBytes = %d; an editable file could not be saved", MaxWriteBytes, MaxReadBytes)
	}
}
