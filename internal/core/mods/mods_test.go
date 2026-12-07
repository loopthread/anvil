package mods

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"testing"

	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/modpack"
	"codeberg.org/loopthread/anvil/internal/core/progress"
)

type stubProvider struct {
	identified modpack.IdentifiedFile
}

func (s *stubProvider) ID() modpack.ProviderKind { return modpack.ProviderModrinth }
func (s *stubProvider) Search(context.Context, modpack.SearchFilters) ([]modpack.Project, error) {
	return nil, nil
}
func (s *stubProvider) GetVersions(context.Context, string, string, instance.LoaderKind) ([]modpack.Version, error) {
	return nil, nil
}
func (s *stubProvider) Install(context.Context, string, modpack.Version, *progress.Task) error {
	return nil
}
func (s *stubProvider) CheckUpdate(context.Context, instance.Instance) (modpack.Version, bool, error) {
	return modpack.Version{}, false, nil
}
func (s *stubProvider) IdentifyFiles(_ context.Context, hashes []string) (map[string]modpack.IdentifiedFile, error) {
	out := map[string]modpack.IdentifiedFile{}
	for _, h := range hashes {
		out[h] = s.identified
	}
	return out, nil
}

func writeJar(t *testing.T, path, fabricJSON string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("fabric.mod.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte(fabricJSON)); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestListDir(t *testing.T) {
	dir := t.TempDir()
	writeJar(t, filepath.Join(dir, "alpha.jar"), `{"id":"alpha","name":"Alpha Mod","version":"1.0"}`)
	writeJar(t, filepath.Join(dir, "beta.jar.disabled"), `{"id":"beta","name":"Beta Mod","version":"2.0","environment":"client"}`)
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := NewManager(nil, map[modpack.ProviderKind]modpack.Provider{
		modpack.ProviderModrinth: &stubProvider{identified: modpack.IdentifiedFile{ProjectID: "proj", ProjectName: "Project"}},
	})
	entries, err := m.listDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2: %+v", len(entries), entries)
	}
	if entries[0].Name != "Alpha Mod" || !entries[0].Enabled {
		t.Fatalf("unexpected first entry: %+v", entries[0])
	}
	if entries[1].Name != "Beta Mod" || entries[1].Enabled || entries[1].Side != "client" {
		t.Fatalf("unexpected second entry: %+v", entries[1])
	}
	if entries[0].ProjectID != "proj" || entries[0].ProjectName != "Project" {
		t.Fatalf("mod was not identified: %+v", entries[0])
	}
}

func TestSetEnabled(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mod.jar")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := setEnabled(dir, "mod.jar", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".disabled"); err != nil {
		t.Fatalf("disabled file missing: %v", err)
	}
	if err := setEnabled(dir, "mod.jar.disabled", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("enabled file missing: %v", err)
	}
	if err := setEnabled(dir, "../evil.jar", false); err == nil {
		t.Fatal("expected path rejection")
	}
}

func TestAddMods(t *testing.T) {
	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "cool.jar")
	if err := os.WriteFile(src, []byte("jar"), 0o644); err != nil {
		t.Fatal(err)
	}
	dest := t.TempDir()
	added, err := addMods(dest, []string{src})
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 1 || added[0] != "cool.jar" {
		t.Fatalf("added = %v", added)
	}
	// A second copy is renamed instead of overwriting.
	added, err = addMods(dest, []string{src})
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 1 || added[0] != "cool (2).jar" {
		t.Fatalf("added = %v", added)
	}
	// Non-jar files are rejected.
	txt := filepath.Join(srcDir, "readme.txt")
	if err := os.WriteFile(txt, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := addMods(dest, []string{txt}); err == nil {
		t.Fatal("expected a non-jar error")
	}
}

func TestRemoveMod(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gone.jar")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := removeMod(dir, "gone.jar"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("file still exists: %v", err)
	}
}
