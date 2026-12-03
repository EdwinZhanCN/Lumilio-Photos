package cloud

import (
	"encoding/json"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
)

// Credential is one connected cloud provider account as its owner sees it:
// identity, status, and public configuration. Its secret material, identity
// hash, and session directory stay inside the service.
type Credential struct {
	CredentialID   uuid.UUID
	Provider       string
	DisplayName    string
	MaskedIdentity string
	Status         string
	OwnerID        int32
	// PublicConfig is nil when the credential has none.
	PublicConfig map[string]string
	// CreatedAt and UpdatedAt are zero when not recorded.
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ImportRun is one cloud import run of a Repository and its counters.
type ImportRun struct {
	RunID           uuid.UUID
	RepositoryID    uuid.UUID
	CredentialID    uuid.UUID
	OwnerID         int32
	Provider        string
	Status          string
	TotalSeen       int64
	DownloadedCount int64
	ImportedCount   int64
	SkippedCount    int64
	FailedCount     int64
	// StartedAt and FinishedAt are nil until the run starts and finishes.
	StartedAt  *time.Time
	FinishedAt *time.Time
	// CreatedAt and UpdatedAt are zero when not recorded.
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Binding binds a credential to a Repository with the remote scope it
// imports.
type Binding struct {
	Provider string
	OwnerID  int32
	Enabled  bool
	// RemoteScope is nil when the binding imports the whole account.
	RemoteScope map[string]string
	// LastImportRunID is nil until the binding has run an import.
	LastImportRunID *uuid.UUID
}

func toCredential(row repo.CloudCredential) Credential {
	return Credential{
		CredentialID:   row.CredentialID,
		Provider:       row.Provider,
		DisplayName:    row.DisplayName,
		MaskedIdentity: row.MaskedIdentity,
		Status:         row.Status,
		OwnerID:        row.OwnerID,
		PublicConfig:   publicStringMap(row.PublicConfig),
		CreatedAt:      timeOrZero(row.CreatedAt),
		UpdatedAt:      timeOrZero(row.UpdatedAt),
	}
}

func toCredentials(rows []repo.CloudCredential) []Credential {
	credentials := make([]Credential, 0, len(rows))
	for _, row := range rows {
		credentials = append(credentials, toCredential(row))
	}
	return credentials
}

func toImportRun(row repo.CloudImportRun) ImportRun {
	return ImportRun{
		RunID:           row.RunID,
		RepositoryID:    row.RepositoryID,
		CredentialID:    row.CredentialID,
		OwnerID:         row.OwnerID,
		Provider:        row.Provider,
		Status:          row.Status,
		TotalSeen:       row.TotalSeen,
		DownloadedCount: row.DownloadedCount,
		ImportedCount:   row.ImportedCount,
		SkippedCount:    row.SkippedCount,
		FailedCount:     row.FailedCount,
		StartedAt:       timePointer(row.StartedAt),
		FinishedAt:      timePointer(row.FinishedAt),
		CreatedAt:       timeOrZero(row.CreatedAt),
		UpdatedAt:       timeOrZero(row.UpdatedAt),
	}
}

func toBinding(row repo.RepositoryCloudBinding) Binding {
	binding := Binding{
		Provider:    row.Provider,
		OwnerID:     row.OwnerID,
		Enabled:     row.Enabled,
		RemoteScope: publicStringMap(row.RemoteScope),
	}
	if row.LastImportRunID.Valid {
		runID := row.LastImportRunID.UUID
		binding.LastImportRunID = &runID
	}
	return binding
}

// publicStringMap decodes a stored string map; empty, invalid, or empty-object
// JSON is nil.
func publicStringMap(data dbtypes.JSON) map[string]string {
	if len(data) == 0 {
		return nil
	}
	var values map[string]string
	if err := json.Unmarshal(data, &values); err != nil || len(values) == 0 {
		return nil
	}
	return values
}

func timeOrZero(value dbtypes.Timestamp) time.Time {
	if !value.Valid {
		return time.Time{}
	}
	return value.Time
}

func timePointer(value dbtypes.Timestamp) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}
