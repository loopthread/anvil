package safepath

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestJoinAcceptsInsideBase(t *testing.T) {
	base := t.TempDir()
	got, err := Join(base, "world/region/r.0.0.mca")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(base, "world", "region", "r.0.0.mca")
	if got != want {
		t.Fatalf("Join = %q, want %q", got, want)
	}
}

func TestJoinRejectsEscapes(t *testing.T) {
	base := t.TempDir()
	for _, name := range []string{
		"../evil.txt",
		"a/../../evil.txt",
		"..",
		"/etc/passwd",
		"",
	} {
		if got, err := Join(base, name); err == nil {
			t.Errorf("Join(%q) = %q, want error", name, got)
		}
	}
}

func TestJoinAllowsDotDotInside(t *testing.T) {
	base := t.TempDir()
	got, err := Join(base, "a/../b.txt")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, base) {
		t.Fatalf("Join escaped base: %q", got)
	}
}
