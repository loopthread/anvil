package instance

import (
	"fmt"
	"os"
	"path/filepath"
)

// ServerDir returns the directory that holds an instance's server files.
func (m *Manager) ServerDir(id string) (string, error) {
	if _, err := m.Get(id); err != nil {
		return "", err
	}
	return filepath.Join(m.Paths.Instances, id, "server"), nil
}

// ReadServerProperties returns the instance's server.properties document.
// A missing file yields an empty document, so the editor can still add keys.
func (m *Manager) ReadServerProperties(id string) (PropertiesDoc, error) {
	dir, err := m.ServerDir(id)
	if err != nil {
		return PropertiesDoc{}, err
	}
	data, err := os.ReadFile(filepath.Join(dir, "server.properties"))
	if err != nil {
		if os.IsNotExist(err) {
			return PropertiesDoc{LineEnding: "\n"}, nil
		}
		return PropertiesDoc{}, err
	}
	return ParseProperties(data), nil
}

// SaveServerProperties writes the document back after validating it. The
// previous file is copied to <data>/backups/config/<id>/server.properties.bak.
// Keys owned by Anvil cannot be edited, added or removed through the editor.
func (m *Manager) SaveServerProperties(id string, doc PropertiesDoc) error {
	in, err := m.Get(id)
	if err != nil {
		return err
	}
	if err := doc.Validate(); err != nil {
		return err
	}
	path := filepath.Join(m.Paths.Instances, id, "server", "server.properties")
	current := PropertiesDoc{LineEnding: "\n"}
	if data, err := os.ReadFile(path); err == nil {
		current = ParseProperties(data)
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := checkManagedProperties(doc, current, in); err != nil {
		return err
	}
	if len(current.Lines) > 0 {
		backup := filepath.Join(m.Paths.Backups, "config", id, "server.properties.bak")
		if err := os.MkdirAll(filepath.Dir(backup), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(backup, current.Bytes(), 0o600); err != nil {
			return err
		}
	}
	return writeFileAtomic(path, doc.Bytes(), 0o600)
}

// checkManagedProperties rejects changes to keys Anvil owns. Values are
// compared with the current file, not the database, so an out-of-sync file
// does not block unrelated edits.
func checkManagedProperties(doc, current PropertiesDoc, in Instance) error {
	for _, kv := range ManagedServerProperties(in) {
		key := kv[0]
		want, existed := current.Get(key)
		got, present := doc.Get(key)
		if existed {
			if !present || got != want {
				return fmt.Errorf("%s is managed by Anvil and cannot be edited here", key)
			}
		} else if present {
			return fmt.Errorf("%s is managed by Anvil and cannot be added here", key)
		}
	}
	return nil
}
