package java

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/loopthread/anvil/internal/core/config"
)

func testManager(t *testing.T) *Manager {
	t.Helper()
	return NewManager(config.Paths{Java: t.TempDir()}, nil)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// makeRuntimeArchive builds a tar.gz shaped like a Temurin archive: a single
// top-level directory containing the Java home.
func makeRuntimeArchive(t *testing.T, root string, files map[string]string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "runtime.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for name, content := range files {
		full := filepath.ToSlash(filepath.Join(root, name))
		if err := tw.WriteHeader(&tar.Header{Name: full, Mode: 0o644, Size: int64(len(content))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			t.Fatal(err)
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

func TestListRuntimes(t *testing.T) {
	m := testManager(t)
	slot := filepath.Join(m.runtimesDir(), "temurin-21")
	if err := os.MkdirAll(slot, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(slot, metadata{
		ID: "temurin-21", Vendor: "temurin", Major: 21, Version: "21.0.13.1+2", Arch: "amd64", OS: "windows",
	}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(slot, "bin", binaryName()), "fake")

	// A directory without metadata is ignored.
	writeFile(t, filepath.Join(m.runtimesDir(), "stray", "bin", binaryName()), "fake")
	// Metadata without the java binary is ignored.
	broken := filepath.Join(m.runtimesDir(), "temurin-17")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeMetadata(broken, metadata{ID: "temurin-17", Vendor: "temurin", Major: 17}); err != nil {
		t.Fatal(err)
	}

	rts, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(rts) != 1 {
		t.Fatalf("got %d runtimes, want 1", len(rts))
	}
	rt := rts[0]
	if rt.ID != "temurin-21" || rt.Major != 21 || rt.Version != "21.0.13.1+2" || rt.Path != slot {
		t.Fatalf("unexpected runtime: %+v", rt)
	}
	if rt.Vendor != "temurin" {
		t.Fatalf("vendor = %q", rt.Vendor)
	}
}

func TestInstallArchiveCreatesSlot(t *testing.T) {
	m := testManager(t)
	arc := makeRuntimeArchive(t, "jdk-21.0.1-jre", map[string]string{
		"bin/" + binaryName(): "java",
		"lib/hello.txt":       "one",
	})
	rt, err := m.installArchive(context.Background(), arc, 21, "21.0.1", "checksum", "https://example.test/jre", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(m.runtimesDir(), "temurin-21")
	if rt.ID != "temurin-21" || rt.Path != want || rt.Version != "21.0.1" || rt.Major != 21 {
		t.Fatalf("unexpected runtime: %+v", rt)
	}
	if _, err := os.Stat(filepath.Join(want, "bin", binaryName())); err != nil {
		t.Fatalf("java binary not normalised to the slot root: %v", err)
	}
	md, err := readMetadata(want)
	if err != nil {
		t.Fatal(err)
	}
	if md.Version != "21.0.1" || md.SHA256 != "checksum" || md.Source != "https://example.test/jre" {
		t.Fatalf("unexpected metadata: %+v", md)
	}
	// The temporary extraction directory is cleaned up.
	entries, err := os.ReadDir(m.runtimesDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("runtimes dir has %d entries, want 1", len(entries))
	}
}

func TestInstallArchiveReplacesSlot(t *testing.T) {
	m := testManager(t)
	first := makeRuntimeArchive(t, "jdk-21.0.1-jre", map[string]string{
		"bin/" + binaryName(): "java",
		"lib/hello.txt":       "one",
	})
	if _, err := m.installArchive(context.Background(), first, 21, "21.0.1", "", "", nil); err != nil {
		t.Fatal(err)
	}
	second := makeRuntimeArchive(t, "jdk-21.0.2-jre", map[string]string{
		"bin/" + binaryName(): "java",
		"lib/hello.txt":       "two",
	})
	rt, err := m.installArchive(context.Background(), second, 21, "21.0.2", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if rt.Version != "21.0.2" {
		t.Fatalf("version = %q, want 21.0.2", rt.Version)
	}
	b, err := os.ReadFile(filepath.Join(rt.Path, "lib", "hello.txt"))
	if err != nil || string(b) != "two" {
		t.Fatalf("lib content = %q, %v (slot was not replaced)", b, err)
	}
	md, err := readMetadata(rt.Path)
	if err != nil || md.Version != "21.0.2" {
		t.Fatalf("metadata = %+v, %v", md, err)
	}
	entries, err := os.ReadDir(m.runtimesDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("runtimes dir has %d entries, want 1 (old slot should be gone)", len(entries))
	}
}

func TestSlotID(t *testing.T) {
	if got := SlotID(21); got != "temurin-21" {
		t.Fatalf("SlotID(21) = %q", got)
	}
}

func TestAcquireLockHonoursContext(t *testing.T) {
	m := testManager(t)
	release, err := m.acquireLock(context.Background(), 21, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := m.acquireLock(ctx, 21, nil); err == nil {
		t.Fatal("expected a context error while the lock is held")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("waited %v despite the context deadline", elapsed)
	}
	release()
	release, err = m.acquireLock(context.Background(), 21, nil)
	if err != nil {
		t.Fatalf("lock not available after release: %v", err)
	}
	release()
}

func TestCleanVersion(t *testing.T) {
	cases := map[string]string{
		"jdk-21.0.13.1+2": "21.0.13.1+2",
		"jdk8u462-b08":    "8u462-b08",
		"21.0.1":          "21.0.1",
	}
	for in, want := range cases {
		if got := cleanVersion(in); got != want {
			t.Errorf("cleanVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

// fakeAdoptium serves one release. When archive is empty it only answers the
// metadata request and fails any download.
func fakeAdoptium(t *testing.T, releaseName, archive string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "feature_releases") {
			link := "http://" + r.Host + "/runtime.tar.gz"
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"release_name": releaseName,
				"binaries": []map[string]any{{
					"package": map[string]any{"link": link, "checksum": "", "name": "runtime.tar.gz"},
				}},
			}})
			return
		}
		if archive == "" {
			http.Error(w, "unexpected download", http.StatusInternalServerError)
			return
		}
		http.ServeFile(w, r, archive)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestUpdateSkipsWhenCurrent(t *testing.T) {
	m := testManager(t)
	m.Paths.Cache = t.TempDir()
	installed := makeRuntimeArchive(t, "jdk-21.0.1-jre", map[string]string{"bin/" + binaryName(): "java"})
	if _, err := m.installArchive(context.Background(), installed, 21, "21.0.1", "", "", nil); err != nil {
		t.Fatal(err)
	}
	// No archive is served: the update must not try to download anything.
	m.apiBase = fakeAdoptium(t, "jdk-21.0.1", "").URL
	rt, updated, err := m.Update(context.Background(), 21)
	if err != nil {
		t.Fatal(err)
	}
	if updated {
		t.Fatal("update reported a change for the same release")
	}
	if rt.Version != "21.0.1" || rt.Major != 21 {
		t.Fatalf("unexpected runtime: %+v", rt)
	}
}

func TestUpdateInstallsNewerRelease(t *testing.T) {
	m := testManager(t)
	m.Paths.Cache = t.TempDir()
	installed := makeRuntimeArchive(t, "jdk-21.0.1-jre", map[string]string{
		"bin/" + binaryName(): "java",
		"lib/hello.txt":       "one",
	})
	if _, err := m.installArchive(context.Background(), installed, 21, "21.0.1", "", "", nil); err != nil {
		t.Fatal(err)
	}
	newer := makeRuntimeArchive(t, "jdk-21.0.2-jre", map[string]string{
		"bin/" + binaryName(): "java",
		"lib/hello.txt":       "two",
	})
	m.apiBase = fakeAdoptium(t, "jdk-21.0.2", newer).URL
	rt, updated, err := m.Update(context.Background(), 21)
	if err != nil {
		t.Fatal(err)
	}
	if !updated {
		t.Fatal("update did not report a change")
	}
	if rt.Version != "21.0.2" {
		t.Fatalf("version = %q, want 21.0.2", rt.Version)
	}
	b, err := os.ReadFile(filepath.Join(rt.Path, "lib", "hello.txt"))
	if err != nil || string(b) != "two" {
		t.Fatalf("lib content = %q, %v", b, err)
	}
}

func TestCheckUpdates(t *testing.T) {
	m := testManager(t)
	m.Paths.Cache = t.TempDir()
	installed := makeRuntimeArchive(t, "jdk-21.0.1-jre", map[string]string{"bin/" + binaryName(): "java"})
	if _, err := m.installArchive(context.Background(), installed, 21, "21.0.1", "", "", nil); err != nil {
		t.Fatal(err)
	}
	m.apiBase = fakeAdoptium(t, "jdk-21.0.2", "").URL
	updates, err := m.CheckUpdates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 {
		t.Fatalf("got %d updates, want 1", len(updates))
	}
	u := updates[0]
	if !u.Available || u.Latest != "21.0.2" || u.Current != "21.0.1" || u.Major != 21 || u.RuntimeID != "temurin-21" {
		t.Fatalf("unexpected update info: %+v", u)
	}

	// The second check must come from the cache: point the API at a dead URL.
	m.apiBase = "http://127.0.0.1:1"
	if _, err := m.CheckUpdates(context.Background()); err != nil {
		t.Fatalf("second check should use the cached release: %v", err)
	}
}

func TestCheckUpdatesNoneAvailable(t *testing.T) {
	m := testManager(t)
	m.Paths.Cache = t.TempDir()
	installed := makeRuntimeArchive(t, "jdk-21.0.2-jre", map[string]string{"bin/" + binaryName(): "java"})
	if _, err := m.installArchive(context.Background(), installed, 21, "21.0.2", "", "", nil); err != nil {
		t.Fatal(err)
	}
	m.apiBase = fakeAdoptium(t, "jdk-21.0.2", "").URL
	updates, err := m.CheckUpdates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 || updates[0].Available {
		t.Fatalf("unexpected update info: %+v", updates)
	}
}
