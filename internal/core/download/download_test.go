package download

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/loopthread/anvil/internal/core/events"
	"github.com/loopthread/anvil/internal/core/progress"
)

func TestToFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "5")
		_, _ = io.WriteString(w, "hello")
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "nested", "file.txt")
	bus := events.New()
	ch := bus.Subscribe(progress.Topic, 64)
	m := progress.NewManager(bus)
	task := m.Start(context.Background(), progress.KindServerInstall, "Download", "")
	task.Stage("Downloading server jar")
	if err := ToFile(context.Background(), srv.Client(), srv.URL, dest, nil, task); err != nil {
		t.Fatal(err)
	}
	task.Finish("")

	b, err := os.ReadFile(dest)
	if err != nil || string(b) != "hello" {
		t.Fatalf("content = %q, %v", b, err)
	}
	if _, err := os.Stat(dest + ".part"); !os.IsNotExist(err) {
		t.Fatal("partial file was left behind")
	}
	var last progress.Event
	for len(ch) > 0 {
		ev := <-ch
		if p, ok := ev.Data.(progress.Event); ok {
			last = p
		}
	}
	if last.Total != 5 || last.Current != 5 {
		t.Fatalf("progress = %d/%d, want 5/5", last.Current, last.Total)
	}
}

func TestToFileCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "hello")
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dest := filepath.Join(t.TempDir(), "file.txt")
	if err := ToFile(ctx, srv.Client(), srv.URL, dest, nil, nil); err == nil {
		t.Fatal("expected cancellation error")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("destination should not exist after cancellation")
	}
}

func TestToFileVerified(t *testing.T) {
	const body = "verified content"
	sum := sha256.Sum256([]byte(body))
	want := hex.EncodeToString(sum[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, body)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "file.txt")
	if err := ToFileVerified(context.Background(), srv.Client(), srv.URL, dest, nil, nil, "sha256", strings.ToUpper(want)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != body {
		t.Fatalf("content = %q, %v", got, err)
	}
}

func TestToFileVerifiedMismatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "actual")
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "file.txt")
	err := ToFileVerified(context.Background(), srv.Client(), srv.URL, dest, nil, nil, "sha1", strings.Repeat("0", 40))
	if err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("err = %v, want checksum mismatch", err)
	}
	for _, p := range []string{dest, dest + ".part"} {
		if _, statErr := os.Stat(p); !os.IsNotExist(statErr) {
			t.Errorf("%s should not exist after a failed verification", p)
		}
	}
}

func TestToFileVerifiedUnknownAlgorithm(t *testing.T) {
	dest := filepath.Join(t.TempDir(), "file.txt")
	if err := ToFileVerified(context.Background(), nil, "http://127.0.0.1:1/x", dest, nil, nil, "crc32", "1234"); err == nil {
		t.Fatal("expected an unsupported algorithm error")
	}
}
