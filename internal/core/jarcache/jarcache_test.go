package jarcache

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fetchFunc returns a download function that counts its calls and writes body.
func fetchFunc(calls *atomic.Int32, body string) func(string) error {
	return func(dest string) error {
		calls.Add(1)
		return os.WriteFile(dest, []byte(body), 0o644)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCopyIntoDownloadsOnce(t *testing.T) {
	cache := New(t.TempDir(), nil)
	var calls atomic.Int32
	fetch := fetchFunc(&calls, "jar bytes")
	dest := t.TempDir()

	first := filepath.Join(dest, "a.jar")
	if err := cache.CopyInto("vanilla-1.21.1-abc", first, fetch); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, first); got != "jar bytes" {
		t.Fatalf("first copy = %q", got)
	}

	second := filepath.Join(dest, "b.jar")
	if err := cache.CopyInto("vanilla-1.21.1-abc", second, fetch); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, second); got != "jar bytes" {
		t.Fatalf("second copy = %q", got)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("download ran %d times, want 1", n)
	}
}

// Copies must be independent: editing or deleting an installed jar may not
// touch the cached object or another instance's copy.
func TestCopiesAreIndependent(t *testing.T) {
	cache := New(t.TempDir(), nil)
	var calls atomic.Int32
	fetch := fetchFunc(&calls, "shared")
	dir := t.TempDir()

	a := filepath.Join(dir, "a.jar")
	if err := cache.CopyInto("k", a, fetch); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a, []byte("modified"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}

	b := filepath.Join(dir, "b.jar")
	if err := cache.CopyInto("k", b, fetch); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, b); got != "shared" {
		t.Fatalf("cached content changed: %q", got)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("download ran %d times, want 1", n)
	}
}

func TestCorruptedObjectIsRedownloaded(t *testing.T) {
	cache := New(t.TempDir(), nil)
	var calls atomic.Int32
	fetch := fetchFunc(&calls, "good bytes")

	dest := filepath.Join(t.TempDir(), "server.jar")
	if err := cache.CopyInto("k", dest, fetch); err != nil {
		t.Fatal(err)
	}

	// Every object is a file directly under objects/.
	entries, err := os.ReadDir(cache.objectsDir())
	if err != nil || len(entries) != 1 {
		t.Fatalf("objects = %v (%v)", entries, err)
	}
	object := filepath.Join(cache.objectsDir(), entries[0].Name())
	if err := os.WriteFile(object, []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := cache.CopyInto("k", dest, fetch); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dest); got != "good bytes" {
		t.Fatalf("dest = %q after redownload", got)
	}
	if n := calls.Load(); n != 2 {
		t.Fatalf("download ran %d times, want 2", n)
	}
}

// A key file is data on disk; it must not be able to point outside objects/.
func TestTamperedKeyIsIgnored(t *testing.T) {
	dir := t.TempDir()
	cache := New(dir, nil)
	var calls atomic.Int32
	fetch := fetchFunc(&calls, "fresh")

	outside := filepath.Join(dir, "outside.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cache.keysDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache.keyPath("k"), []byte(`{"sha256":"../../outside.txt","size":6}`), 0o600); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(t.TempDir(), "out.jar")
	if err := cache.CopyInto("k", dest, fetch); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dest); got != "fresh" {
		t.Fatalf("dest = %q, want a fresh download", got)
	}
}

func TestFailureLeavesNoKey(t *testing.T) {
	cache := New(t.TempDir(), nil)
	fail := func(string) error { return os.ErrDeadlineExceeded }
	dest := filepath.Join(t.TempDir(), "out.jar")
	if err := cache.CopyInto("k", dest, fail); err == nil {
		t.Fatal("a failed download should return an error")
	}
	if _, err := os.Stat(cache.keyPath("k")); !os.IsNotExist(err) {
		t.Fatal("a failed download recorded a key")
	}
}

func TestPruneEvictsLeastRecentlyUsed(t *testing.T) {
	cache := New(t.TempDir(), func() int64 { return 100 })
	var calls atomic.Int32

	// Two 80-byte objects cannot both fit in a 100-byte budget.
	mk := func(body string) func(string) error {
		return func(dest string) error {
			calls.Add(1)
			return os.WriteFile(dest, []byte(body), 0o644)
		}
	}
	dest := t.TempDir()
	if err := cache.CopyInto("old", filepath.Join(dest, "old.jar"), mk(strings.Repeat("a", 80))); err != nil {
		t.Fatal(err)
	}
	// Age the first object so the second is unambiguously newer.
	objects, err := os.ReadDir(cache.objectsDir())
	if err != nil || len(objects) != 1 {
		t.Fatalf("objects = %v (%v)", objects, err)
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(cache.objectsDir(), objects[0].Name()), old, old); err != nil {
		t.Fatal(err)
	}
	if err := cache.CopyInto("new", filepath.Join(dest, "new.jar"), mk(strings.Repeat("b", 80))); err != nil {
		t.Fatal(err)
	}

	objects, err = os.ReadDir(cache.objectsDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) != 1 {
		t.Fatalf("objects after prune = %d, want 1", len(objects))
	}
	// The evicted key must be gone too, so a later use re-downloads instead of
	// pointing at a deleted object.
	if _, err := os.Stat(cache.keyPath("old")); !os.IsNotExist(err) {
		t.Fatal("the key of an evicted object survived the prune")
	}
	if _, err := os.Stat(cache.keyPath("new")); err != nil {
		t.Fatalf("the newest key was dropped: %v", err)
	}

	// A cache hit on the survivor still works.
	before := calls.Load()
	if err := cache.CopyInto("new", filepath.Join(dest, "again.jar"), mk("x")); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != before {
		t.Fatal("the surviving object was not reused")
	}
}

func TestKeyNameIsPortable(t *testing.T) {
	cases := map[string]string{
		"vanilla-1.21.1-abcdef": "vanilla-1.21.1-abcdef",
		"Forge-47.2.0 (1.21.1)": "forge-47.2.0--1.21.1",
		"../escape/attempt":     "escape-attempt",
		"":                      "jar",
	}
	for in, want := range cases {
		if got := keyName(in); got != want {
			t.Errorf("keyName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOversizedDownloadStillInstalls(t *testing.T) {
	cache := New(t.TempDir(), func() int64 { return 100 })
	var calls atomic.Int32
	body := strings.Repeat("x", 200)
	dest := filepath.Join(t.TempDir(), "server.jar")
	if err := cache.CopyInto("big", dest, fetchFunc(&calls, body)); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dest); got != body {
		t.Fatalf("installed file length = %d, want %d", len(got), len(body))
	}
	// The object is evicted after the copy so the cache stays within budget.
	objects, err := os.ReadDir(cache.objectsDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) != 0 {
		t.Fatalf("objects after prune = %d, want 0", len(objects))
	}
	if _, err := os.Stat(cache.keyPath("big")); !os.IsNotExist(err) {
		t.Fatal("the key of the evicted oversized object survived the prune")
	}
}
