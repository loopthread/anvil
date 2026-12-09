package backup

import (
	"archive/zip"
	"context"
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

type fixture struct {
	paths     config.Paths
	instances *instance.Manager
	manager   *Manager
	id        string
	serverDir string
}

func newFixture(t *testing.T) *fixture {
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
	id := "test-server"
	if err := inst.Repo().Create(instance.Instance{
		ID: id, Name: "Test Server", MCVersion: "1.20.1", Loader: instance.LoaderVanilla,
		Port: 25565, RCONPort: 25575, MemoryMB: 1024,
		CreatedAt: time.Now().UTC(), UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	serverDir := filepath.Join(paths.Instances, id, "server")
	f := &fixture{paths: paths, instances: inst, id: id, serverDir: serverDir, manager: NewManager(paths, inst, proc, ev, prog)}
	f.write(t, "world/level.dat", "world data")
	f.write(t, "world/region/r.0.0.mca", "region data")
	f.write(t, "server.properties", "level-name=world\n")
	f.write(t, "logs/latest.log", "noisy log")
	f.write(t, "world/session.lock", "lock")
	f.write(t, "mods/unrelated.jar", "not backed up")
	return f
}

func (f *fixture) write(t *testing.T, rel, content string) {
	t.Helper()
	path := filepath.Join(f.serverDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func zipEntries(t *testing.T, path string) map[string]string {
	t.Helper()
	r, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	out := map[string]string{}
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, f.UncompressedSize64)
		n, _ := rc.Read(buf)
		rc.Close()
		out[f.Name] = string(buf[:n])
	}
	return out
}

func TestCreateAndList(t *testing.T) {
	f := newFixture(t)
	bk, err := f.manager.Create(context.Background(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	if bk.InstanceID != f.id || bk.Size == 0 {
		t.Fatalf("backup = %+v", bk)
	}
	entries := zipEntries(t, bk.Path)
	if entries["world/level.dat"] != "world data" {
		t.Errorf("world/level.dat = %q", entries["world/level.dat"])
	}
	if entries["server.properties"] != "level-name=world\n" {
		t.Errorf("server.properties = %q", entries["server.properties"])
	}
	for _, excluded := range []string{"logs/latest.log", "world/session.lock", "mods/unrelated.jar"} {
		if _, ok := entries[excluded]; ok {
			t.Errorf("%s should not be backed up", excluded)
		}
	}

	list, err := f.manager.List(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != bk.ID {
		t.Fatalf("list = %+v", list)
	}
}

func TestCreateIncludesCustomLevelName(t *testing.T) {
	f := newFixture(t)
	f.write(t, "server.properties", "level-name=survival\n")
	f.write(t, "survival/level.dat", "custom world")
	f.write(t, "survival_nether/level.dat", "custom nether")
	f.write(t, "survival_the_end/level.dat", "custom end")
	f.write(t, "adventure/level.dat", "unrelated directory")

	bk, err := f.manager.Create(context.Background(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	entries := zipEntries(t, bk.Path)
	for rel, want := range map[string]string{
		"survival/level.dat":         "custom world",
		"survival_nether/level.dat":  "custom nether",
		"survival_the_end/level.dat": "custom end",
		"world/level.dat":            "world data",
	} {
		if entries[rel] != want {
			t.Errorf("%s = %q, want %q", rel, entries[rel], want)
		}
	}
	if _, ok := entries["adventure/level.dat"]; ok {
		t.Error("a directory that is not a world should not be backed up")
	}
}

func TestCreateNamesAreUnique(t *testing.T) {
	f := newFixture(t)
	first, err := f.manager.Create(context.Background(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.manager.Create(context.Background(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID {
		t.Fatalf("two backups share the name %q", first.ID)
	}
	list, err := f.manager.List(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("list = %d backups, want 2", len(list))
	}
}

func TestRestore(t *testing.T) {
	f := newFixture(t)
	bk, err := f.manager.Create(context.Background(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	f.write(t, "world/level.dat", "corrupted")
	f.write(t, "world/extra.dat", "created after the backup")
	if err := f.manager.Restore(context.Background(), f.id, bk.Path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(f.serverDir, "world", "level.dat"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "world data" {
		t.Fatalf("level.dat = %q, want the backup content", data)
	}
	if _, err := os.Stat(filepath.Join(f.serverDir, "world", "extra.dat")); !os.IsNotExist(err) {
		t.Fatal("a file created after the backup survived the restore")
	}
}

func TestRemoveBackedUpPathsRejectsEscapes(t *testing.T) {
	zipPath := filepath.Join(t.TempDir(), "evil.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create("../outside.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("evil")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := removeBackedUpPaths(zipPath, t.TempDir()); err == nil {
		t.Fatal("an entry escaping the root should be rejected")
	}
}

func TestListMissingDir(t *testing.T) {
	f := newFixture(t)
	list, err := f.manager.List(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("list = %+v, want none", list)
	}
}

func TestDelete(t *testing.T) {
	f := newFixture(t)
	bk, err := f.manager.Create(context.Background(), f.id)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.manager.Delete(bk.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bk.Path); !os.IsNotExist(err) {
		t.Fatal("backup file still exists")
	}
}

func TestDeleteOutsideBackups(t *testing.T) {
	f := newFixture(t)
	outside := filepath.Join(t.TempDir(), "keep.txt")
	if err := os.WriteFile(outside, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := f.manager.Delete(outside); err == nil {
		t.Fatal("expected an error for a file outside the backups directory")
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("file outside the backups directory was deleted")
	}
}

func TestRunScheduledRespectsInterval(t *testing.T) {
	f := newFixture(t)
	if err := f.instances.SetBackupInterval(f.id, 1); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	f.manager.runScheduled(ctx)
	list, err := f.manager.List(f.id)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("first run created %d backups, want 1", len(list))
	}
	// A fresh backup is younger than the interval: nothing to do.
	f.manager.runScheduled(ctx)
	list, _ = f.manager.List(f.id)
	if len(list) != 1 {
		t.Fatalf("second run created a backup too early: %d", len(list))
	}
	// Age the backup past the interval and run again.
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(list[0].Path, old, old); err != nil {
		t.Fatal(err)
	}
	f.manager.runScheduled(ctx)
	list, _ = f.manager.List(f.id)
	if len(list) != 2 {
		t.Fatalf("aged backup did not trigger a new one: %d", len(list))
	}
}

func TestRunScheduledSkipsDisabled(t *testing.T) {
	f := newFixture(t)
	f.manager.runScheduled(context.Background())
	list, _ := f.manager.List(f.id)
	if len(list) != 0 {
		t.Fatalf("backup created for an instance without an interval: %d", len(list))
	}
}
