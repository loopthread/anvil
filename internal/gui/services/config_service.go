package services

import (
	"codeberg.org/loopthread/anvil/internal/core/instance"
	"codeberg.org/loopthread/anvil/internal/core/serverfiles"
	"codeberg.org/loopthread/anvil/internal/state"
)

// ConfigService exposes instance configuration files to the Wails frontend.
type ConfigService struct{}

// ServerProperties returns the parsed server.properties document.
func (s *ConfigService) ServerProperties(id string) (instance.PropertiesDoc, error) {
	return state.Inst.ReadServerProperties(id)
}

// SaveServerProperties writes the document back to disk.
func (s *ConfigService) SaveServerProperties(id string, doc instance.PropertiesDoc) error {
	return state.Inst.SaveServerProperties(id, doc)
}

// PropertySchema describes the known server.properties keys for the editor.
func (s *ConfigService) PropertySchema() []instance.PropertySpec {
	return instance.PropertySchema()
}

// ListFiles lists a directory inside the instance's server directory.
func (s *ConfigService) ListFiles(id, rel string) ([]serverfiles.Entry, error) {
	return state.Inst.ListServerFiles(id, rel)
}

// ReadFile reads a text file from the instance's server directory.
func (s *ConfigService) ReadFile(id, rel string) (serverfiles.Content, error) {
	return state.Inst.ReadServerFile(id, rel)
}

// WriteFile replaces a text file in the instance's server directory.
func (s *ConfigService) WriteFile(id, rel, text string) error {
	return state.Inst.WriteServerFile(id, rel, text)
}
