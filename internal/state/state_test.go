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

	Settings.DefaultMCVersion = "1.21.1"
	if _, err := SaveSettings(Settings); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(Paths.Config)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "default_mc_version") || !strings.Contains(string(b), "1.21.1") {
		t.Fatalf("saved config does not contain the setting: %s", b)
	}
}

func TestInitReplacesPreviousState(t *testing.T) {
	dir := t.TempDir()
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if DB != nil {
			_ = DB.Close()
		}
	})
	oldDB, oldCancel := DB, schedulerCancel
	if err := Init(dir); err != nil {
		t.Fatal(err)
	}
	if err := oldDB.Ping(); err == nil {
		t.Fatal("the previous database handle is still open")
	}
	oldCancel() // cancelling an already stopped scheduler must be safe
}
