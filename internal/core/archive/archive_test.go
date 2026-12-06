package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"testing"

	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/progress"
)

func makeZip(t *testing.T, entries map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(content))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestExtractZipProgress(t *testing.T) {
	src := makeZip(t, map[string]string{
		"dir/hello.txt": "hello world",
		"root.txt":      "abc",
	})
	dest := t.TempDir()
	bus := events.New()
	ch := bus.Subscribe(progress.Topic, 128)
	m := progress.NewManager(bus)
	task := m.Start(context.Background(), progress.KindJavaInstall, "Extracting", "")
	if err := ExtractZip(context.Background(), src, dest, "Extracting runtime", task); err != nil {
		t.Fatal(err)
	}
	task.Finish("")

	if b, err := os.ReadFile(filepath.Join(dest, "dir", "hello.txt")); err != nil || string(b) != "hello world" {
		t.Fatalf("hello.txt = %q, %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "root.txt")); err != nil || string(b) != "abc" {
		t.Fatalf("root.txt = %q, %v", b, err)
	}
	var last progress.Event
	for len(ch) > 0 {
		ev := <-ch
		if p, ok := ev.Data.(progress.Event); ok {
			last = p
		}
	}
	if last.Total != 14 { // "hello world" + "abc"
		t.Fatalf("total = %d, want 14", last.Total)
	}
}

func TestExtractZipRejectsTraversal(t *testing.T) {
	src := makeZip(t, map[string]string{"../evil.txt": "nope"})
	dest := t.TempDir()
	if err := ExtractZip(context.Background(), src, dest, "", nil); err == nil {
		t.Fatal("expected a path traversal error")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "evil.txt")); err == nil {
		t.Fatal("traversal wrote outside the destination")
	}
}

func TestExtractTarGz(t *testing.T) {
	src := filepath.Join(t.TempDir(), "test.tar.gz")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	content := []byte("tar content")
	if err := tw.WriteHeader(&tar.Header{Name: "sub/file.txt", Mode: 0o644, Size: int64(len(content))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()
	if err := ExtractTarGz(context.Background(), src, dest, "", nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dest, "sub", "file.txt")); err != nil || string(b) != "tar content" {
		t.Fatalf("file.txt = %q, %v", b, err)
	}
}

func TestExtractHonoursCancellation(t *testing.T) {
	src := makeZip(t, map[string]string{"a.txt": "a"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ExtractZip(ctx, src, t.TempDir(), "", nil); err == nil {
		t.Fatal("expected cancellation error")
	}
}
