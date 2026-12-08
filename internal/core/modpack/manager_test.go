package modpack

import (
	"archive/zip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/loopthread/anvil/internal/core/config"
	"github.com/loopthread/anvil/internal/core/events"
	"github.com/loopthread/anvil/internal/core/instance"
	"github.com/loopthread/anvil/internal/core/procreg"
	"github.com/loopthread/anvil/internal/core/progress"
	"github.com/loopthread/anvil/internal/core/serverproc"
	"github.com/loopthread/anvil/internal/core/store"
)

type packFixture struct {
	paths     config.Paths
	instances *instance.Manager
	manager   *Manager
	id        string
}

func newPackFixture(t *testing.T) *packFixture {
	t.Helper()
	paths, err := config.NewPaths(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(paths.DB)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ev := events.New()
	prog := progress.NewManager(ev)
	proc := serverproc.NewManager(ev, procreg.New(paths.Run), paths.Logs)
	inst := instance.NewManager(paths, db, nil, proc, prog)
	id := "pack-test"
	if err := inst.Repo().Create(instance.Instance{
		ID: id, Name: "Pack Test", MCVersion: "1.20.1", Loader: instance.LoaderFabric,
		LoaderVersion: "0.15.0", ModpackID: "proj", ModpackVersion: "v1",
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	return &packFixture{
		paths:     paths,
		instances: inst,
		manager:   NewManager(paths, db, inst, nil, prog),
		id:        id,
	}
}

func (f *packFixture) writeServerFile(t *testing.T, rel, content string) {
	t.Helper()
	path := filepath.Join(f.paths.Instances, f.id, "server", filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestExport(t *testing.T) {
	f := newPackFixture(t)
	f.writeServerFile(t, "config/foo.toml", "config")
	f.writeServerFile(t, "mods/a.jar", "jar")
	f.writeServerFile(t, "world/level.dat", "world")

	out := filepath.Join(t.TempDir(), "export.mrpack")
	path, err := f.manager.Export(context.Background(), f.id, out)
	if err != nil {
		t.Fatal(err)
	}
	if path != out {
		t.Fatalf("path = %q, want %q", path, out)
	}
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	entries := map[string]string{}
	for _, zf := range r.File {
		rc, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, zf.UncompressedSize64)
		n, _ := rc.Read(buf)
		rc.Close()
		entries[zf.Name] = string(buf[:n])
	}
	if entries["overrides/config/foo.toml"] != "config" || entries["overrides/mods/a.jar"] != "jar" {
		t.Fatalf("overrides missing: %v", entries)
	}
	if _, ok := entries["overrides/world/level.dat"]; ok {
		t.Fatal("the world should not be part of a modpack export")
	}
	var index struct {
		FormatVersion int               `json:"formatVersion"`
		VersionID     string            `json:"versionId"`
		Name          string            `json:"name"`
		Dependencies  map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal([]byte(entries["modrinth.index.json"]), &index); err != nil {
		t.Fatal(err)
	}
	if index.FormatVersion != 1 || index.VersionID != "v1" || index.Name != "Pack Test" {
		t.Fatalf("index = %+v", index)
	}
	if index.Dependencies["minecraft"] != "1.20.1" || index.Dependencies["fabric-loader"] != "0.15.0" {
		t.Fatalf("dependencies = %v", index.Dependencies)
	}
}

func TestExportDefaultPath(t *testing.T) {
	f := newPackFixture(t)
	f.writeServerFile(t, "mods/a.jar", "jar")
	path, err := f.manager.Export(context.Background(), f.id, "")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(f.paths.Cache, "exports", f.id+".mrpack")
	if path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestExportNoFiles(t *testing.T) {
	f := newPackFixture(t)
	path, err := f.manager.Export(context.Background(), f.id, filepath.Join(t.TempDir(), "empty.mrpack"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestModStoreRoundTrip(t *testing.T) {
	f := newPackFixture(t)
	mods := []InstalledMod{
		{InstanceID: f.id, Provider: ProviderModrinth, ProjectID: "p1", FileID: "f1", FileName: "a.jar", SHA1: "aa", SHA512: "bb", Size: 10},
		{InstanceID: f.id, Provider: ProviderModrinth, ProjectID: "p2", FileID: "f2", FileName: "b.jar", Size: 20},
	}
	if err := f.manager.ModStore.Record(f.id, mods); err != nil {
		t.Fatal(err)
	}
	got, err := f.manager.ModStore.List(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ProjectID != "p1" || got[0].SHA512 != "bb" || got[1].FileName != "b.jar" {
		t.Fatalf("listed = %+v", got)
	}
	// Recording replaces the instance's mods.
	if err := f.manager.ModStore.Record(f.id, mods[:1]); err != nil {
		t.Fatal(err)
	}
	got, err = f.manager.ModStore.List(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].FileID != "f1" {
		t.Fatalf("listed after replace = %+v", got)
	}
}
