package instance

import (
	"path/filepath"

	"codeberg.org/loopthread/anvil/internal/core/serverfiles"
)

// ListServerFiles lists a directory inside an instance's server directory.
func (m *Manager) ListServerFiles(id, rel string) ([]serverfiles.Entry, error) {
	dir, err := m.ServerDir(id)
	if err != nil {
		return nil, err
	}
	return serverfiles.List(dir, rel)
}

// ReadServerFile reads a text file from an instance's server directory.
func (m *Manager) ReadServerFile(id, rel string) (serverfiles.Content, error) {
	dir, err := m.ServerDir(id)
	if err != nil {
		return serverfiles.Content{}, err
	}
	return serverfiles.Read(dir, rel, serverfiles.MaxReadBytes)
}

// WriteServerFile replaces a text file in an instance's server directory.
// The previous contents are kept under <data>/backups/config/<id>/files.
func (m *Manager) WriteServerFile(id, rel, text string) error {
	dir, err := m.ServerDir(id)
	if err != nil {
		return err
	}
	backup := filepath.Join(m.Paths.Backups, "config", id, "files")
	return serverfiles.Write(dir, rel, text, backup)
}
