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
	// Reasonable defaults for a desktop app.
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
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
	memory_mb INTEGER NOT NULL DEFAULT 2048,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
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
	// Ensure parent dir exists is caller's job; but guard against empty db file issues.
	_ = os.ModePerm
	return nil
}
