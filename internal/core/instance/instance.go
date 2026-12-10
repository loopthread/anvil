package instance

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/loopthread/anvil/internal/core/config"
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

// DefaultBackupKeep is how many backups a new instance keeps. It is small on
// purpose: scheduled backups must not be able to fill the disk.
const DefaultBackupKeep = 10

// Instance is a single Minecraft server instance.
type Instance struct {
	ID            string
	Name          string
	MCVersion     string
	Loader        LoaderKind
	LoaderVersion string
	JavaID        string
	Port          int
	RCONPort      int
	RCONPassword  string
	// RCONEnabled controls whether Anvil enables the server's RCON console.
	// It is on by default because player management, remote commands and the
	// graceful cross-process stop need it, but vanilla RCON always listens on
	// every interface, so the operator can turn it off per instance.
	RCONEnabled         bool
	MemoryMB            int
	ModpackID           string
	ModpackVersion      string
	ModpackName         string
	ModpackVersionName  string
	BackupIntervalHours int
	// BackupKeep is how many backups retention keeps per instance; 0 keeps all
	// of them. The default is a small number so a scheduled backup cannot run
	// the disk out of space.
	BackupKeep int
	// EULAAcceptedAt records when the operator accepted the Minecraft EULA.
	// The zero value means it has not been accepted, and the server must not
	// be started.
	EULAAcceptedAt time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time

	// Paths is populated by the manager, not persisted.
	Paths config.Paths `json:"-"`
}

// Repository provides persistence for instances.
type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository { return &Repository{db: db} }

func (r *Repository) List() ([]Instance, error) {
	rows, err := r.db.Query(`SELECT id,name,mc_version,loader,loader_version,java_id,port,rcon_port,rcon_password,rcon_enabled,memory_mb,modpack_id,modpack_version,modpack_name,modpack_version_name,backup_interval_hours,backup_keep,eula_accepted_at,created_at,updated_at FROM instances ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Instance
	for rows.Next() {
		var in Instance
		var created, updated, eulaAccepted string
		if err := rows.Scan(&in.ID, &in.Name, &in.MCVersion, &in.Loader, &in.LoaderVersion, &in.JavaID, &in.Port, &in.RCONPort, &in.RCONPassword, &in.RCONEnabled, &in.MemoryMB, &in.ModpackID, &in.ModpackVersion, &in.ModpackName, &in.ModpackVersionName, &in.BackupIntervalHours, &in.BackupKeep, &eulaAccepted, &created, &updated); err != nil {
			return nil, err
		}
		in.EULAAcceptedAt, _ = time.Parse(time.RFC3339, eulaAccepted)
		in.CreatedAt, _ = time.Parse(time.RFC3339, created)
		in.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
		out = append(out, in)
	}
	return out, rows.Err()
}

func (r *Repository) Get(id string) (Instance, error) {
	row := r.db.QueryRow(`SELECT id,name,mc_version,loader,loader_version,java_id,port,rcon_port,rcon_password,rcon_enabled,memory_mb,modpack_id,modpack_version,modpack_name,modpack_version_name,backup_interval_hours,backup_keep,eula_accepted_at,created_at,updated_at FROM instances WHERE id=?`, id)
	var in Instance
	var created, updated, eulaAccepted string
	if err := row.Scan(&in.ID, &in.Name, &in.MCVersion, &in.Loader, &in.LoaderVersion, &in.JavaID, &in.Port, &in.RCONPort, &in.RCONPassword, &in.RCONEnabled, &in.MemoryMB, &in.ModpackID, &in.ModpackVersion, &in.ModpackName, &in.ModpackVersionName, &in.BackupIntervalHours, &in.BackupKeep, &eulaAccepted, &created, &updated); err != nil {
		if err == sql.ErrNoRows {
			return Instance{}, fmt.Errorf("instance %q not found", id)
		}
		return Instance{}, err
	}
	in.EULAAcceptedAt, _ = time.Parse(time.RFC3339, eulaAccepted)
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
	_, err := r.db.Exec(`INSERT INTO instances (id,name,mc_version,loader,loader_version,java_id,port,rcon_port,rcon_password,rcon_enabled,memory_mb,modpack_id,modpack_version,modpack_name,modpack_version_name,backup_interval_hours,backup_keep,eula_accepted_at,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		in.ID, in.Name, in.MCVersion, string(in.Loader), in.LoaderVersion, in.JavaID, in.Port, in.RCONPort, in.RCONPassword, in.RCONEnabled, in.MemoryMB, in.ModpackID, in.ModpackVersion, in.ModpackName, in.ModpackVersionName, in.BackupIntervalHours, in.BackupKeep, optionalTime(in.EULAAcceptedAt),
		in.CreatedAt.UTC().Format(time.RFC3339), in.UpdatedAt.UTC().Format(time.RFC3339))
	return err
}

// optionalTime formats t for an optional timestamp column: the zero value is
// stored as "" so it reads back as "never".
func optionalTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// AcceptEULA records the moment the operator accepted the Minecraft EULA.
// Callers must also write eula.txt (see Manager.AcceptEULA).
func (r *Repository) AcceptEULA(id string, at time.Time) error {
	_, err := r.db.Exec(`UPDATE instances SET eula_accepted_at=?, updated_at=? WHERE id=?`,
		optionalTime(at), time.Now().UTC().Format(time.RFC3339), id)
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

// SetRCONEnabled records whether Anvil enables the instance's RCON console.
func (r *Repository) SetRCONEnabled(id string, enabled bool) error {
	_, err := r.db.Exec(`UPDATE instances SET rcon_enabled=?, updated_at=? WHERE id=?`, enabled, time.Now().UTC().Format(time.RFC3339), id)
	return err
}

// SetBackupKeep records how many backups retention keeps for an instance.
func (r *Repository) SetBackupKeep(id string, keep int) error {
	_, err := r.db.Exec(`UPDATE instances SET backup_keep=?, updated_at=? WHERE id=?`, keep, time.Now().UTC().Format(time.RFC3339), id)
	return err
}

func (r *Repository) Delete(id string) error {
	_, err := r.db.Exec(`DELETE FROM instances WHERE id=?`, id)
	return err
}
