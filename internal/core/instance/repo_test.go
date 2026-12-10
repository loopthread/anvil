package instance

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/loopthread/anvil/internal/core/store"
)

func TestRepositoryBackupIntervalAndDelete(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := NewRepository(db)

	for _, in := range []Instance{
		{ID: "b", Name: "Beta", MCVersion: "1.20.1", Loader: LoaderVanilla},
		{ID: "a", Name: "Alpha", MCVersion: "1.20.1", Loader: LoaderVanilla},
	} {
		if err := repo.Create(in); err != nil {
			t.Fatal(err)
		}
	}
	list, err := repo.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "a" || list[1].ID != "b" {
		t.Fatalf("List is not sorted by name: %+v", list)
	}
	if err := repo.SetBackupInterval("a", 6); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get("a")
	if err != nil {
		t.Fatal(err)
	}
	if got.BackupIntervalHours != 6 {
		t.Fatalf("BackupIntervalHours = %d, want 6", got.BackupIntervalHours)
	}
	if err := repo.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Get("a"); err == nil {
		t.Fatal("deleted instance is still readable")
	}
}

func TestRepositoryEULARoundTrip(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := NewRepository(db)

	for _, in := range []Instance{
		{ID: "none", Name: "None", MCVersion: "1.20.1", Loader: LoaderVanilla},
		{ID: "done", Name: "Done", MCVersion: "1.20.1", Loader: LoaderVanilla},
	} {
		if err := repo.Create(in); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.Get("none")
	if err != nil {
		t.Fatal(err)
	}
	if !got.EULAAcceptedAt.IsZero() {
		t.Fatalf("a new instance must not be EULA-accepted: %s", got.EULAAcceptedAt)
	}

	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	if err := repo.AcceptEULA("done", at); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get("done")
	if err != nil {
		t.Fatal(err)
	}
	if !got.EULAAcceptedAt.Equal(at) {
		t.Fatalf("EULAAcceptedAt = %s, want %s", got.EULAAcceptedAt, at)
	}
	if list, err := repo.List(); err != nil {
		t.Fatal(err)
	} else if len(list) != 2 || list[0].ID != "done" || !list[0].EULAAcceptedAt.Equal(at) {
		t.Fatalf("List did not carry the acceptance: %+v", list)
	}
}

func TestRepositoryModpackRoundTrip(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := NewRepository(db)

	in := Instance{
		ID:                 "test",
		Name:               "Test",
		MCVersion:          "1.20.1",
		Loader:             LoaderFabric,
		LoaderVersion:      "0.15.0",
		ModpackID:          "proj",
		ModpackVersion:     "v1",
		ModpackName:        "Example Pack",
		ModpackVersionName: "1.0.0",
	}
	if err := repo.Create(in); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get("test")
	if err != nil {
		t.Fatal(err)
	}
	if got.ModpackName != "Example Pack" || got.ModpackVersionName != "1.0.0" || got.ModpackVersion != "v1" {
		t.Fatalf("unexpected instance: %+v", got)
	}

	if err := repo.UpdateModpack("test", "proj", "v2", "Example Pack", "2.0.0"); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get("test")
	if err != nil {
		t.Fatal(err)
	}
	if got.ModpackVersion != "v2" || got.ModpackVersionName != "2.0.0" {
		t.Fatalf("modpack update not persisted: %+v", got)
	}

	list, err := repo.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ModpackName != "Example Pack" {
		t.Fatalf("unexpected list: %+v", list)
	}
}

func TestRepositoryRCONRoundTrip(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	repo := NewRepository(db)

	if err := repo.Create(Instance{
		ID: "off", Name: "Off", MCVersion: "1.20.1", Loader: LoaderVanilla,
		RCONEnabled: false,
	}); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get("off")
	if err != nil {
		t.Fatal(err)
	}
	if got.RCONEnabled {
		t.Fatal("rcon_enabled=false did not round-trip")
	}
	if err := repo.SetRCONEnabled("off", true); err != nil {
		t.Fatal(err)
	}
	got, err = repo.Get("off")
	if err != nil {
		t.Fatal(err)
	}
	if !got.RCONEnabled {
		t.Fatal("SetRCONEnabled did not persist")
	}
	if list, err := repo.List(); err != nil {
		t.Fatal(err)
	} else if len(list) != 1 || !list[0].RCONEnabled {
		t.Fatalf("List did not carry rcon_enabled: %+v", list)
	}
}
