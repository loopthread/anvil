package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeberg.org/loopthread/anvil/internal/core/events"
	"codeberg.org/loopthread/anvil/internal/core/progress"
)

func TestFormatBytes(t *testing.T) {
	cases := map[int64]string{
		0:       "0 B",
		999:     "999 B",
		1024:    "1.0 KB",
		1 << 20: "1.0 MB",
	}
	for in, want := range cases {
		if got := formatBytes(in); got != want {
			t.Errorf("formatBytes(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestRenderBar(t *testing.T) {
	bar := renderBar(progress.Event{Current: 50, Total: 100})
	if !strings.HasPrefix(bar, strings.Repeat("█", barWidth/2)) {
		t.Fatalf("bar = %q, want half filled", bar)
	}
	if n := len([]rune(bar)); n != barWidth {
		t.Fatalf("bar has %d cells, want %d", n, barWidth)
	}
}

func TestFinalLine(t *testing.T) {
	if got := finalLine(progress.Event{Phase: progress.PhaseDone, Title: "Install"}); got != "✓ Install" {
		t.Fatalf("done line = %q", got)
	}
	if got := finalLine(progress.Event{Phase: progress.PhaseCanceled, Title: "Install"}); !strings.Contains(got, "cancelled") {
		t.Fatalf("canceled line = %q", got)
	}
	if got := finalLine(progress.Event{Phase: progress.PhaseError, Title: "Install", Error: "boom"}); !strings.Contains(got, "boom") {
		t.Fatalf("error line = %q", got)
	}
}

func TestRenderProgressNonTTY(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	ch := make(chan events.Event, 8)
	stop := make(chan struct{})
	done := make(chan struct{})
	go renderProgress(f, ch, stop, done)
	ch <- events.Event{Data: progress.Event{TaskID: "1", Phase: progress.PhaseStart, Title: "Installing"}}
	ch <- events.Event{Data: progress.Event{TaskID: "1", Phase: progress.PhaseDone, Title: "Installing"}}
	// Stopping drains queued events so the final line is never lost.
	close(stop)
	<-done

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	if !strings.Contains(out, "→ Installing") || !strings.Contains(out, "✓ Installing") {
		t.Fatalf("output = %q", out)
	}
}
