package state

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitLoadsAndSavesSettings(t *testing.T) {
	dir := t.TempDir()
	content := "default_port = 25570\ndefault_memory_mb = 4096\ncheck_java_updates = false\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if DB != nil {
			_ = DB.Close()
		}
	})
	if Settings.DefaultPort != 25570 || Settings.DefaultMemoryMB != 4096 || Settings.CheckJavaUpdates {
		t.Fatalf("unexpected settings: %+v", Settings)
	}

	Settings.CurseForgeAPIKey = "test-key"
	if _, err := SaveSettings(Settings); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(Paths.Config)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "curseforge_api_key") || !strings.Contains(string(b), "test-key") {
		t.Fatalf("saved config does not contain the key: %s", b)
	}
}
