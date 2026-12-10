package settings

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultsWhenMissing(t *testing.T) {
	s, err := Load(filepath.Join(t.TempDir(), "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if s.DefaultPort != 25565 || s.DefaultMemoryMB != 2048 || s.DefaultLoader != "vanilla" || !s.CheckJavaUpdates {
		t.Fatalf("unexpected defaults: %+v", s)
	}
	if !s.CheckAppUpdates || s.UpdateChannel != "stable" {
		t.Fatalf("unexpected update defaults: %+v", s)
	}
	if s.JarCacheMB != DefaultJarCacheMB {
		t.Fatalf("JarCacheMB = %d, want the default %d", s.JarCacheMB, DefaultJarCacheMB)
	}
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	want := Settings{
		DefaultPort:      25570,
		DefaultMemoryMB:  4096,
		DefaultLoader:    "fabric",
		DefaultMCVersion: `1.21.1 "quoted"`,
		JarCacheMB:       512,
		CheckJavaUpdates: false,
		CheckAppUpdates:  false,
		UpdateChannel:    "unstable",
	}
	if err := want.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != want.Normalize() {
		t.Fatalf("got %+v, want %+v", got, want.Normalize())
	}
}

func TestNormalize(t *testing.T) {
	s := Settings{DefaultPort: 0, DefaultMemoryMB: 1, DefaultLoader: "quilt"}.Normalize()
	if s.DefaultPort != 25565 || s.DefaultMemoryMB != 2048 || s.DefaultLoader != "quilt" {
		t.Fatalf("unexpected normalized settings: %+v", s)
	}
	s = Settings{DefaultLoader: "bedrock"}.Normalize()
	if s.DefaultLoader != "vanilla" {
		t.Fatalf("invalid loader should fall back to vanilla: %+v", s)
	}
	if s = (Settings{UpdateChannel: "BETA"}).Normalize(); s.UpdateChannel != "stable" {
		t.Fatalf("invalid channel should fall back to stable: %+v", s)
	}
	if s = (Settings{UpdateChannel: " Unstable "}).Normalize(); s.UpdateChannel != "unstable" {
		t.Fatalf("channel should normalize case/space: %+v", s)
	}
}

func TestLoadIgnoresUnknownAndComments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	content := "# a comment\nunknown_key = 5\ndefault_port = 25570 # inline comment\ndefault_memory_mb = 3072\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.DefaultPort != 25570 || s.DefaultMemoryMB != 3072 {
		t.Fatalf("unexpected settings: %+v", s)
	}
}

func TestLoadKeepsDefaultForMalformedBool(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("check_java_updates = maybe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !s.CheckJavaUpdates {
		t.Fatal("malformed boolean should keep the default")
	}
}
