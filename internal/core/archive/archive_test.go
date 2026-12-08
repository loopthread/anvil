package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/loopthread/anvil/internal/core/events"
	"github.com/loopthread/anvil/internal/core/progress"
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

func TestCountZip(t *testing.T) {
	src := makeZip(t, map[string]string{"a.txt": "abcd", "dir/b.txt": "ef", "dir/": ""})
	files, bytes, err := CountZip(src)
	if err != nil {
		t.Fatal(err)
	}
	if files != 2 || bytes != 6 {
		t.Fatalf("CountZip = %d files, %d bytes; want 2, 6", files, bytes)
	}
}

func TestExtractTarGzPreservesMode(t *testing.T) {
	src := makeTarGz(t,
		[]*tar.Header{
			{Name: "bin/java", Mode: 0o755, Size: 1, Typeflag: tar.TypeReg},
			{Name: "conf/data.txt", Mode: 0o600, Size: 1, Typeflag: tar.TypeReg},
		},
		[][]byte{[]byte("x"), []byte("y")})
	dest := t.TempDir()
	if err := ExtractTarGz(context.Background(), src, dest, "", nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dest, "bin", "java"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("bin/java mode = %v, want executable", info.Mode().Perm())
	}
	info, err = os.Stat(filepath.Join(dest, "conf", "data.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("conf/data.txt mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestExtractTarGzDefaultsMode(t *testing.T) {
	src := makeTarGz(t,
		[]*tar.Header{{Name: "plain.txt", Mode: 0, Size: 1, Typeflag: tar.TypeReg}},
		[][]byte{[]byte("x")})
	dest := t.TempDir()
	if err := ExtractTarGz(context.Background(), src, dest, "", nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dest, "plain.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o400 == 0 {
		t.Fatalf("plain.txt mode = %v, want readable", info.Mode().Perm())
	}
}

func TestExtractZipPreservesMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "modes.zip")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	hdr := &zip.FileHeader{Name: "bin/java", Method: zip.Deflate}
	hdr.SetMode(0o755)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	dest := t.TempDir()
	if err := ExtractZip(context.Background(), path, dest, "", nil); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dest, "bin", "java"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 == 0 {
		t.Fatalf("bin/java mode = %v, want executable", info.Mode().Perm())
	}
}

func TestReadZipEntry(t *testing.T) {
	src := makeZip(t, map[string]string{"a.txt": "hello"})
	data, err := ReadZipEntry(src, "a.txt")
	if err != nil || string(data) != "hello" {
		t.Fatalf("ReadZipEntry = %q, %v", data, err)
	}
	if _, err := ReadZipEntry(src, "missing.txt"); err == nil {
		t.Fatal("expected an error for a missing entry")
	}
}

func TestExtractDispatchesZip(t *testing.T) {
	src := makeZip(t, map[string]string{"a.txt": "a"})
	dest := t.TempDir()
	if err := Extract(context.Background(), src, dest, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "a.txt")); err != nil {
		t.Fatal(err)
	}
}

func makeTarGz(t *testing.T, headers []*tar.Header, contents [][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for i, hdr := range headers {
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if contents[i] != nil {
			if _, err := tw.Write(contents[i]); err != nil {
				t.Fatal(err)
			}
		}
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
	return path
}

func TestExtractTarGzRejectsTraversal(t *testing.T) {
	src := makeTarGz(t,
		[]*tar.Header{{Name: "../evil.txt", Mode: 0o644, Size: 4, Typeflag: tar.TypeReg}},
		[][]byte{[]byte("nope")})
	dest := t.TempDir()
	if err := ExtractTarGz(context.Background(), src, dest, "", nil); err == nil {
		t.Fatal("expected a path traversal error")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dest), "evil.txt")); err == nil {
		t.Fatal("traversal wrote outside the destination")
	}
}

func TestExtractTarGzSkipsLinks(t *testing.T) {
	src := makeTarGz(t,
		[]*tar.Header{
			{Name: "link", Mode: 0o777, Typeflag: tar.TypeSymlink, Linkname: "target"},
			{Name: "dir/", Mode: 0o755, Typeflag: tar.TypeDir},
			{Name: "file.txt", Mode: 0o644, Size: 1, Typeflag: tar.TypeReg},
		},
		[][]byte{nil, nil, []byte("x")})
	dest := t.TempDir()
	if err := ExtractTarGz(context.Background(), src, dest, "", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "link")); !os.IsNotExist(err) {
		t.Fatalf("symlink entry was created: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(dest, "file.txt")); err != nil || string(data) != "x" {
		t.Fatalf("file.txt = %q, %v", data, err)
	}
}
