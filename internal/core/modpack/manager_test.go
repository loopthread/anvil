package modpack

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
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
	inst := instance.NewManager(paths, db, nil, proc, prog, nil)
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

type fakeProvider struct {
	versions   []Version
	installErr error
	installed  []string
}

func (p *fakeProvider) ID() ProviderKind { return ProviderModrinth }

func (p *fakeProvider) Search(context.Context, SearchFilters) ([]Project, error) { return nil, nil }

func (p *fakeProvider) GetVersions(context.Context, string, string, instance.LoaderKind) ([]Version, error) {
	return p.versions, nil
}

func (p *fakeProvider) Install(_ context.Context, serverDir string, v Version, _ *progress.Task) error {
	p.installed = append(p.installed, v.ID)
	if p.installErr != nil {
		return p.installErr
	}
	if err := os.MkdirAll(filepath.Join(serverDir, "mods"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(serverDir, "mods", v.ID+".jar"), []byte(v.ID), 0o644)
}

func (p *fakeProvider) CheckUpdate(_ context.Context, in instance.Instance) (Version, bool, error) {
	if len(p.versions) == 0 {
		return Version{}, false, nil
	}
	return p.versions[0], p.versions[0].ID != in.ModpackVersion, nil
}

func (f *packFixture) useProvider(p Provider) {
	f.manager.Providers = map[ProviderKind]Provider{ProviderModrinth: p}
}

func (f *packFixture) getInstance(t *testing.T) instance.Instance {
	t.Helper()
	in, err := f.instances.Get(f.id)
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestSyncReplacesMods(t *testing.T) {
	f := newPackFixture(t)
	f.writeServerFile(t, "mods/old.jar", "old")
	fp := &fakeProvider{versions: []Version{{ID: "v2", Name: "Two", MCVersion: "1.20.1", Loader: instance.LoaderFabric}}}
	f.useProvider(fp)
	if err := f.manager.Sync(context.Background(), f.id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.paths.Instances, f.id, "server", "mods", "old.jar")); !os.IsNotExist(err) {
		t.Error("old mod still present after sync")
	}
	if _, err := os.Stat(filepath.Join(f.paths.Instances, f.id, "server", "mods", "v2.jar")); err != nil {
		t.Errorf("new mod missing: %v", err)
	}
	if got := f.getInstance(t).ModpackVersion; got != "v2" {
		t.Fatalf("ModpackVersion = %q, want v2", got)
	}
}

func TestSyncKeepsModsWhenInstallFails(t *testing.T) {
	f := newPackFixture(t)
	f.writeServerFile(t, "mods/old.jar", "old")
	fp := &fakeProvider{
		versions:   []Version{{ID: "v2", Name: "Two", MCVersion: "1.20.1", Loader: instance.LoaderFabric}},
		installErr: errors.New("download failed"),
	}
	f.useProvider(fp)
	if err := f.manager.Sync(context.Background(), f.id); err == nil {
		t.Fatal("expected the install error")
	}
	if _, err := os.Stat(filepath.Join(f.paths.Instances, f.id, "server", "mods", "old.jar")); err != nil {
		t.Fatalf("previous mods were lost: %v", err)
	}
	if got := f.getInstance(t).ModpackVersion; got != "v1" {
		t.Fatalf("ModpackVersion = %q, want the unchanged v1", got)
	}
}

func TestInstallModsRecoversStrandedStash(t *testing.T) {
	serverDir := t.TempDir()
	stash := filepath.Join(serverDir, "mods.old")
	if err := os.MkdirAll(stash, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stash, "keep.jar"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash: the mods dir was recreated empty, the stash survived.
	if err := os.MkdirAll(filepath.Join(serverDir, "mods"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := installMods(serverDir, func() error { return errors.New("install failed") }); err == nil {
		t.Fatal("expected the install error")
	}
	if _, err := os.Stat(filepath.Join(serverDir, "mods", "keep.jar")); err != nil {
		t.Fatalf("stranded mods were lost: %v", err)
	}
}

func TestUpdateInstallsNewVersion(t *testing.T) {
	f := newPackFixture(t)
	f.writeServerFile(t, "mods/old.jar", "old")
	fp := &fakeProvider{versions: []Version{{ID: "v2", Name: "Two", MCVersion: "1.20.1", Loader: instance.LoaderFabric}}}
	f.useProvider(fp)
	v, updated, err := f.manager.Update(context.Background(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	if !updated || v.ID != "v2" {
		t.Fatalf("update = %+v, %v", v, updated)
	}
	if _, err := os.Stat(filepath.Join(f.paths.Instances, f.id, "server", "mods", "v2.jar")); err != nil {
		t.Errorf("new mod missing: %v", err)
	}
	if got := f.getInstance(t).ModpackVersion; got != "v2" {
		t.Fatalf("ModpackVersion = %q, want v2", got)
	}
}

func TestUpdateRefusesMinecraftChange(t *testing.T) {
	f := newPackFixture(t)
	f.writeServerFile(t, "mods/old.jar", "old")
	fp := &fakeProvider{versions: []Version{{ID: "v2", Name: "Two", MCVersion: "1.21.1", Loader: instance.LoaderFabric}}}
	f.useProvider(fp)
	if _, _, err := f.manager.Update(context.Background(), f.id); err == nil {
		t.Fatal("expected an error when the modpack targets another Minecraft version")
	}
	if _, err := os.Stat(filepath.Join(f.paths.Instances, f.id, "server", "mods", "old.jar")); err != nil {
		t.Fatalf("mods were touched: %v", err)
	}
}

func TestUpdateAlreadyCurrent(t *testing.T) {
	f := newPackFixture(t)
	fp := &fakeProvider{versions: []Version{{ID: "v1", Name: "One"}}}
	f.useProvider(fp)
	v, updated, err := f.manager.Update(context.Background(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	if updated || v.ID != "v1" {
		t.Fatalf("update = %+v, %v", v, updated)
	}
	if len(fp.installed) != 0 {
		t.Fatalf("installed %v although already current", fp.installed)
	}
}
