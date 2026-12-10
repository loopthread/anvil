package store

import (
	"database/sql"
	"fmt"
	"os"

	_ "modernc.org/sqlite"
)

// Open opens (or creates) the SQLite database at path and applies schema.
func Open(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// One connection per process is enough for a desktop app and keeps the
	// per-connection PRAGMAs below in effect for the process lifetime.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	// The data directory is shared by the GUI and CLI processes: WAL lets
	// readers proceed during a write, and the busy timeout waits for another
	// process's write lock instead of failing immediately with SQLITE_BUSY.
	for _, pragma := range []string{
		"PRAGMA busy_timeout = 5000",
		"PRAGMA synchronous = NORMAL",
		"PRAGMA foreign_keys = ON",
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}
	var journalMode string
	if err := db.QueryRow("PRAGMA journal_mode = WAL").Scan(&journalMode); err != nil {
		db.Close()
		return nil, fmt.Errorf("enable WAL: %w", err)
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	// The database stores RCON passwords: keep it owner-only. The data dir is
	// 0700 already, so a failure here is not worth refusing to open the DB.
	_ = os.Chmod(path, 0o600)
	return db, nil
}

func migrate(db *sql.DB) error {
	schema := `
CREATE TABLE IF NOT EXISTS instances (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	mc_version TEXT NOT NULL,
	loader TEXT NOT NULL,
	loader_version TEXT NOT NULL DEFAULT '',
	java_id TEXT NOT NULL DEFAULT '',
	port INTEGER NOT NULL DEFAULT 25565,
	rcon_port INTEGER NOT NULL DEFAULT 25575,
	rcon_password TEXT NOT NULL DEFAULT '',
	rcon_enabled INTEGER NOT NULL DEFAULT 1,
	memory_mb INTEGER NOT NULL DEFAULT 2048,
	modpack_id TEXT NOT NULL DEFAULT '',
	modpack_version TEXT NOT NULL DEFAULT '',
	modpack_name TEXT NOT NULL DEFAULT '',
	modpack_version_name TEXT NOT NULL DEFAULT '',
	backup_interval_hours INTEGER NOT NULL DEFAULT 0,
	backup_keep INTEGER NOT NULL DEFAULT 10,
	eula_accepted_at TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS installed_mods (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	instance_id TEXT NOT NULL,
	provider TEXT NOT NULL,
	project_id TEXT NOT NULL,
	file_id TEXT NOT NULL,
	file_name TEXT NOT NULL,
	sha1 TEXT NOT NULL DEFAULT '',
	sha512 TEXT NOT NULL DEFAULT '',
	size INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS java_runtimes (
	id TEXT PRIMARY KEY,
	vendor TEXT NOT NULL,
	version TEXT NOT NULL,
	major INTEGER NOT NULL,
	arch TEXT NOT NULL,
	path TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS modpacks (
	id TEXT PRIMARY KEY,
	provider TEXT NOT NULL,
	project_id TEXT NOT NULL,
	version_id TEXT NOT NULL,
	name TEXT NOT NULL,
	mc_version TEXT NOT NULL,
	loader TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS download_cache (
	sha256 TEXT PRIMARY KEY,
	path TEXT NOT NULL,
	size INTEGER NOT NULL,
	created_at TEXT NOT NULL
);
`
	if _, err := db.Exec(schema); err != nil {
		return fmt.Errorf("migrate schema: %w", err)
	}
	// Backward-compatible column additions.
	for _, stmt := range []string{
		"ALTER TABLE instances ADD COLUMN modpack_id TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE instances ADD COLUMN modpack_version TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE instances ADD COLUMN modpack_name TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE instances ADD COLUMN modpack_version_name TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE instances ADD COLUMN backup_interval_hours INTEGER NOT NULL DEFAULT 0",
		"ALTER TABLE instances ADD COLUMN backup_keep INTEGER NOT NULL DEFAULT 10",
		"ALTER TABLE instances ADD COLUMN rcon_enabled INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE instances ADD COLUMN eula_accepted_at TEXT NOT NULL DEFAULT ''",
	} {
		_, _ = db.Exec(stmt)
	}
	return nil
}
