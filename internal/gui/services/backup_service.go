package services

import (
	"context"

	"github.com/loopthread/anvil/internal/core/backup"
	"github.com/loopthread/anvil/internal/state"
)

type BackupService struct{}

func (s *BackupService) Create(instanceID string) (backup.Backup, error) {
	return state.Backup.Create(context.Background(), instanceID)
}

func (s *BackupService) List(instanceID string) ([]backup.Backup, error) {
	return state.Backup.List(instanceID)
}

func (s *BackupService) Restore(instanceID, backupPath string) error {
	return state.Backup.Restore(context.Background(), instanceID, backupPath)
}

func (s *BackupService) Delete(backupPath string) error {
	return state.Backup.Delete(backupPath)
}

func (s *BackupService) SetBackupInterval(instanceID string, hours int) error {
	return state.Inst.SetBackupInterval(instanceID, hours)
}

// SetBackupKeep sets how many backups retention keeps for an instance; 0 keeps
// every backup.
func (s *BackupService) SetBackupKeep(instanceID string, keep int) error {
	return state.Inst.SetBackupKeep(instanceID, keep)
}
