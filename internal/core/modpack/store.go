package modpack

import (
	"database/sql"
	"time"
)

type ModStore struct {
	db *sql.DB
}

func NewModStore(db *sql.DB) *ModStore { return &ModStore{db: db} }

func (s *ModStore) Record(instanceID string, mods []InstalledMod) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// clear existing
	if _, err := tx.Exec(`DELETE FROM installed_mods WHERE instance_id=?`, instanceID); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	for _, m := range mods {
		_, err := tx.Exec(`INSERT INTO installed_mods (instance_id,provider,project_id,file_id,file_name,sha1,sha512,size,created_at) VALUES (?,?,?,?,?,?,?,?,?)`,
			instanceID, string(m.Provider), m.ProjectID, m.FileID, m.FileName, m.SHA1, m.SHA512, m.Size, now)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *ModStore) List(instanceID string) ([]InstalledMod, error) {
	rows, err := s.db.Query(`SELECT provider,project_id,file_id,file_name,sha1,sha512,size FROM installed_mods WHERE instance_id=?`, instanceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []InstalledMod
	for rows.Next() {
		var m InstalledMod
		m.InstanceID = instanceID
		var prov string
		if err := rows.Scan(&prov, &m.ProjectID, &m.FileID, &m.FileName, &m.SHA1, &m.SHA512, &m.Size); err != nil {
			return nil, err
		}
		m.Provider = ProviderKind(prov)
		out = append(out, m)
	}
	return out, rows.Err()
}
