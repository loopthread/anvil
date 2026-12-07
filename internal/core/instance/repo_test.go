package instance

import (
	"path/filepath"
	"testing"

	"codeberg.org/loopthread/anvil/internal/core/store"
)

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
