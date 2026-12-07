package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/adrg/xdg"
)

func TestSavedDataDir(t *testing.T) {
	path := locationFileAt(t.TempDir())
	if got := savedDataDirAt(path); got != "" {
		t.Fatalf("got %q, want empty", got)
	}
	dir := filepath.Join(t.TempDir(), "anvil-data")
	if err := saveDataDirAt(path, dir); err != nil {
		t.Fatal(err)
	}
	if got := savedDataDirAt(path); got != dir {
		t.Fatalf("got %q, want %q", got, dir)
	}
	if err := saveDataDirAt(path, ""); err != nil {
		t.Fatal(err)
	}
	if got := savedDataDirAt(path); got != "" {
		t.Fatalf("got %q, want empty after reset", got)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("location file still exists after reset: %v", err)
	}
}

func TestSavedDataDirEscapes(t *testing.T) {
	path := locationFileAt(t.TempDir())
	dir := `C:\Users\me\Anvil "data"`
	if err := saveDataDirAt(path, dir); err != nil {
		t.Fatal(err)
	}
	if got := savedDataDirAt(path); got != dir {
		t.Fatalf("got %q, want %q", got, dir)
	}
}

func TestResolveDataDirPrecedence(t *testing.T) {
	oldCfg, hadCfg := os.LookupEnv("XDG_CONFIG_HOME")
	oldData, hadData := os.LookupEnv("XDG_DATA_HOME")
	oldAnvil, hadAnvil := os.LookupEnv("ANVIL_DATA_DIR")
	restore := func(key, val string, had bool) {
		if had {
			_ = os.Setenv(key, val)
		} else {
			_ = os.Unsetenv(key)
		}
	}
	t.Cleanup(func() {
		restore("XDG_CONFIG_HOME", oldCfg, hadCfg)
		restore("XDG_DATA_HOME", oldData, hadData)
		restore("ANVIL_DATA_DIR", oldAnvil, hadAnvil)
		xdg.Reload()
	})
	_ = os.Setenv("XDG_CONFIG_HOME", t.TempDir())
	_ = os.Setenv("XDG_DATA_HOME", t.TempDir())
	_ = os.Unsetenv("ANVIL_DATA_DIR")
	xdg.Reload()

	def, err := DefaultDataDir()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := ResolveDataDir(""); err != nil || got != def {
		t.Fatalf("got %q, want default %q (%v)", got, def, err)
	}

	custom := filepath.Join(t.TempDir(), "custom")
	if err := SaveDataDir(custom); err != nil {
		t.Fatal(err)
	}
	if got, _ := ResolveDataDir(""); got != custom {
		t.Fatalf("saved location: got %q, want %q", got, custom)
	}

	envDir := filepath.Join(t.TempDir(), "env")
	_ = os.Setenv("ANVIL_DATA_DIR", envDir)
	if got, _ := ResolveDataDir(""); got != envDir {
		t.Fatalf("env: got %q, want %q", got, envDir)
	}

	flagDir := filepath.Join(t.TempDir(), "flag")
	if got, _ := ResolveDataDir(flagDir); got != flagDir {
		t.Fatalf("flag: got %q, want %q", got, flagDir)
	}
}
