package instance

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/loopthread/anvil/internal/core/jarcache"
)

// The installer must always end up in the instance, even on a cache hit: it
// writes its working files next to itself.
func TestInstallerJarLandsInServerDir(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("installer bytes"))
	}))
	defer srv.Close()

	cache := jarcache.New(t.TempDir(), func() int64 { return 1 << 20 })
	serverDir := t.TempDir()

	first, err := installerJar(context.Background(), cache, "test-installer-1", serverDir, "installer.jar", srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(first) != serverDir {
		t.Fatalf("installer path = %q, want a file inside %q", first, serverDir)
	}
	if data, err := os.ReadFile(first); err != nil || string(data) != "installer bytes" {
		t.Fatalf("installer content = %q (%v)", data, err)
	}

	// The caller deletes the per-instance copy after running it; the next
	// instance must be served from the cache without another download.
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	second, err := installerJar(context.Background(), cache, "test-installer-1", serverDir, "installer.jar", srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(second) != serverDir {
		t.Fatalf("second installer path = %q", second)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("download ran %d times, want 1 (cache miss on the second call)", got)
	}
}

func TestInstallerJarWithoutCacheDownloadsEveryTime(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte("installer bytes"))
	}))
	defer srv.Close()

	serverDir := t.TempDir()
	for i := 0; i < 2; i++ {
		path, err := installerJar(context.Background(), nil, "k", serverDir, "installer.jar", srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(path, serverDir) {
			t.Fatalf("installer path = %q", path)
		}
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("download ran %d times, want 2", got)
	}
}

func TestRandomString(t *testing.T) {
	const allowed = "abcdefghijklmnopqrstuvwxyz0123456789"
	seen := map[string]bool{}
	for i := 0; i < 20; i++ {
		got, err := randomString(32)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 32 {
			t.Fatalf("length = %d, want 32", len(got))
		}
		for _, r := range got {
			if !strings.ContainsRune(allowed, r) {
				t.Fatalf("randomString returned %q, which is outside %q", got, allowed)
			}
		}
		if seen[got] {
			t.Fatalf("randomString repeated %q", got)
		}
		seen[got] = true
	}
	if got, err := randomString(0); err != nil || got != "" {
		t.Fatalf("randomString(0) = %q, %v; want empty", got, err)
	}
}
