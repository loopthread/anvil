package instance

import (
	"database/sql"
	"fmt"
	"time"

	"codeberg.org/loopthread/anvil/internal/core/config"
)

// LoaderKind enumerates supported server loaders.
type LoaderKind string

const (
	LoaderVanilla  LoaderKind = "vanilla"
	LoaderForge    LoaderKind = "forge"
	LoaderFabric   LoaderKind = "fabric"
	LoaderQuilt    LoaderKind = "quilt"
	LoaderNeoForge LoaderKind = "neoforge"
)

// Instance is a single Minecraft server instance.
type Instance struct {
	ID                  string
	Name                string
	MCVersion           string
	Loader              LoaderKind
	LoaderVersion       string
	JavaID              string
	Port                int
	RCONPort            int
	RCONPassword        string
	MemoryMB            int
	ModpackID           string
	ModpackVersion      string
	ModpackName         string
	ModpackVersionName  string
	BackupIntervalHours int
	CreatedAt           time.Time
	UpdatedAt           time.Time

	// Paths is populated by the manager, not persisted.
	Paths config.Paths `json:"-"`
}

// Repository provides persistence for instances.
type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

func (r *Repository) List() ([]Instance, error) {
	rows, err := r.db.Query(`SELECT id,name,mc_version,loader,loader_version,java_id,port,rcon_port,rcon_password,memory_mb,modpack_id,modpack_version,modpack_name,modpack_version_name,backup_interval_hours,created_at,updated_at FROM instances ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Instance
	for rows.Next() {
		var in Instance
		var created, updated string
		if err := rows.Scan(&in.ID, &in.Name, &in.MCVersion, &in.Loader, &in.LoaderVersion, &in.JavaID, &in.Port, &in.RCONPort, &in.RCONPassword, &in.MemoryMB, &in.ModpackID, &in.ModpackVersion, &in.ModpackName, &in.ModpackVersionName, &in.BackupIntervalHours, &created, &updated); err != nil {
			return nil, err
		}
		in.CreatedAt, _ = time.Parse(time.RFC3339, created)
		in.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
		out = append(out, in)
	}
	return out, rows.Err()
}

func (r *Repository) Get(id string) (Instance, error) {
	row := r.db.QueryRow(`SELECT id,name,mc_version,loader,loader_version,java_id,port,rcon_port,rcon_password,memory_mb,modpack_id,modpack_version,modpack_name,modpack_version_name,backup_interval_hours,created_at,updated_at FROM instances WHERE id=?`, id)
	var in Instance
	var created, updated string
	if err := row.Scan(&in.ID, &in.Name, &in.MCVersion, &in.Loader, &in.LoaderVersion, &in.JavaID, &in.Port, &in.RCONPort, &in.RCONPassword, &in.MemoryMB, &in.ModpackID, &in.ModpackVersion, &in.ModpackName, &in.ModpackVersionName, &in.BackupIntervalHours, &created, &updated); err != nil {
		if err == sql.ErrNoRows {
			return Instance{}, fmt.Errorf("instance %q not found", id)
		}
		return Instance{}, err
	}
	in.CreatedAt, _ = time.Parse(time.RFC3339, created)
	in.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return in, nil
}

func (r *Repository) Create(in Instance) error {
	if in.CreatedAt.IsZero() {
		in.CreatedAt = time.Now().UTC()
	}
	if in.UpdatedAt.IsZero() {
		in.UpdatedAt = in.CreatedAt
	}
	_, err := r.db.Exec(`INSERT INTO instances (id,name,mc_version,loader,loader_version,java_id,port,rcon_port,rcon_password,memory_mb,modpack_id,modpack_version,modpack_name,modpack_version_name,backup_interval_hours,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		in.ID, in.Name, in.MCVersion, string(in.Loader), in.LoaderVersion, in.JavaID, in.Port, in.RCONPort, in.RCONPassword, in.MemoryMB, in.ModpackID, in.ModpackVersion, in.ModpackName, in.ModpackVersionName, in.BackupIntervalHours,
		in.CreatedAt.UTC().Format(time.RFC3339), in.UpdatedAt.UTC().Format(time.RFC3339))
	return err
}

// UpdateModpack records the installed modpack identity and its display name.
func (r *Repository) UpdateModpack(id, modpackID, version, name, versionName string) error {
	_, err := r.db.Exec(`UPDATE instances SET modpack_id=?, modpack_version=?, modpack_name=?, modpack_version_name=?, updated_at=? WHERE id=?`, modpackID, version, name, versionName, time.Now().UTC().Format(time.RFC3339), id)
	return err
}

func (r *Repository) SetBackupInterval(id string, hours int) error {
	_, err := r.db.Exec(`UPDATE instances SET backup_interval_hours=?, updated_at=? WHERE id=?`, hours, time.Now().UTC().Format(time.RFC3339), id)
	return err
}

func (r *Repository) Delete(id string) error {
	_, err := r.db.Exec(`DELETE FROM instances WHERE id=?`, id)
	return err
}
