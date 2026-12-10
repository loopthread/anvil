package store

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func openTestDB(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "anvil.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db, path
}

func tableNames(t *testing.T, db *sql.DB) map[string]bool {
	t.Helper()
	rows, err := db.Query(`SELECT name FROM sqlite_master WHERE type='table'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	names := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return names
}

func TestOpenCreatesSchema(t *testing.T) {
	db, _ := openTestDB(t)
	names := tableNames(t, db)
	for _, want := range []string{"instances", "installed_mods", "java_runtimes", "modpacks", "download_cache"} {
		if !names[want] {
			t.Errorf("table %q missing", want)
		}
	}
}

func TestOpenIsIdempotent(t *testing.T) {
	db, path := openTestDB(t)
	if _, err := db.Exec(`INSERT INTO instances (id,name,mc_version,loader,created_at,updated_at) VALUES ('a','A','1.20.1','vanilla','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var name string
	if err := again.QueryRow(`SELECT name FROM instances WHERE id='a'`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "A" {
		t.Fatalf("name = %q", name)
	}
}

func TestOpenEnablesWALAndBusyTimeout(t *testing.T) {
	db, _ := openTestDB(t)
	var mode string
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(mode, "wal") {
		t.Fatalf("journal_mode = %q, want wal", mode)
	}
	var timeout int
	if err := db.QueryRow(`PRAGMA busy_timeout`).Scan(&timeout); err != nil {
		t.Fatal(err)
	}
	if timeout < 1000 {
		t.Fatalf("busy_timeout = %d, want at least 1s", timeout)
	}
}

// TestMigratesOldSchema simulates a database created by an older Anvil and
// checks that the column migrations bring it up to the current schema.
func TestMigratesOldSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE instances (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, mc_version TEXT NOT NULL,
		loader TEXT NOT NULL, loader_version TEXT NOT NULL DEFAULT '',
		java_id TEXT NOT NULL DEFAULT '', port INTEGER NOT NULL DEFAULT 25565,
		rcon_port INTEGER NOT NULL DEFAULT 25575,
		rcon_password TEXT NOT NULL DEFAULT '',
		memory_mb INTEGER NOT NULL DEFAULT 2048,
		created_at TEXT NOT NULL, updated_at TEXT NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query(`PRAGMA table_info(instances)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		cols[name] = true
	}
	for _, want := range []string{"modpack_id", "modpack_version", "modpack_name", "modpack_version_name", "backup_interval_hours", "backup_keep", "rcon_enabled", "eula_accepted_at"} {
		if !cols[want] {
			t.Errorf("column %q was not added", want)
		}
	}
}

// TestConcurrentWriters opens the same database twice (like the GUI and CLI)
// and checks that WAL plus the busy timeout let both write without errors.
func TestConcurrentWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shared.db")
	a, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	const writes = 25
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i, db := range []*sql.DB{a, b} {
		wg.Add(1)
		go func(i int, db *sql.DB) {
			defer wg.Done()
			for n := 0; n < writes; n++ {
				id := fmt.Sprintf("%d-%d", i, n)
				if _, err := db.Exec(`INSERT INTO instances (id,name,mc_version,loader,created_at,updated_at) VALUES (?,?,?,?,?,?)`,
					id, id, "1.20.1", "vanilla", "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z"); err != nil {
					errs <- err
					return
				}
			}
		}(i, db)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent write failed: %v", err)
	}
	var count int
	if err := a.QueryRow(`SELECT COUNT(*) FROM instances`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2*writes {
		t.Fatalf("count = %d, want %d", count, 2*writes)
	}
}
