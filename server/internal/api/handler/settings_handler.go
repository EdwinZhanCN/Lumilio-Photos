package handler

import (
	"server/internal/system"
)

type SettingsHandler struct {
	backupService system.BackupService
}

func NewSettingsHandler(backupService system.BackupService) *SettingsHandler {
	return &SettingsHandler{backupService: backupService}
}
