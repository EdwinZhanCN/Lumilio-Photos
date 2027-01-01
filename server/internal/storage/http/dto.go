package http

import (
	"encoding/json"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
)

// The DTOs of the storage operations of this unit: each is the old struct
// with its tags verbatim (legacy: server/internal/api/storage/types.go); a
// list field of a response is httpapi.List, which huma documents as the old
// slice. The schemas other units' operations also reach (RepositoryDTO,
// RepositoryLocalSettings, CreateRepositoryResponseDTO, StorageAssessmentDTO,
// SuccessResponse) are internal/httpapi/dto's.

// AdmissionDecisionDTO is the per-operation eligibility projection exposed on
// GET /api/v1/storage/targets. An empty reasons slice means unrestricted
// (legacy: types.go:13-18).
type AdmissionDecisionDTO struct {
	Allowed bool                 `json:"allowed" example:"true"`
	Reasons httpapi.List[string] `json:"reasons" example:"offline,paused"`
}

// StorageTargetDTO is one browse/upload selector entry. It intentionally omits
// paths, Storage Location identity, capacity, diagnostics, and verification
// (legacy: types.go:20-28).
type StorageTargetDTO struct {
	ID     string               `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name   string               `json:"name" example:"Family Photos"`
	Role   string               `json:"role" example:"regular" enum:"primary,regular"`
	Read   AdmissionDecisionDTO `json:"read"`
	Upload AdmissionDecisionDTO `json:"upload"`
}

// StorageTargetsResponseDTO is the authenticated non-admin storage selector
// (legacy: types.go:30-33).
type StorageTargetsResponseDTO struct {
	Targets httpapi.List[StorageTargetDTO] `json:"targets"`
}

// StorageLocationViewDTO carries registration identity, the Location's folder
// with its reachability and the capacity pool it is in (absent while it is not
// active), and the Location commands the kind-aware policy admits (legacy: types.go:35-53).
type StorageLocationViewDTO struct {
	ID              string `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name            string `json:"name" example:"Default Storage"`
	Kind            string `json:"kind" example:"default" enum:"default,external"`
	Path            string `json:"path" example:"/data/storage"`
	Reachability    string `json:"reachability" example:"active" enum:"active,offline,error,maintenance"`
	CapacityGroupID string `json:"capacity_group_id,omitempty" example:"0"`
	CanRemove       bool   `json:"can_remove"`
	BlockingReason  string `json:"blocking_reason,omitempty" example:"registered_repositories"`
	FilesPreserved  bool   `json:"files_preserved" example:"true"`
	RepositoryCount int64  `json:"repository_count" example:"2"`
	// Actions are the Location commands the policy admits on the current
	// facts; UnavailableActions explain the withheld ones with the shared
	// blocker vocabulary.
	Actions            httpapi.List[string]                   `json:"actions" example:"reconnect" enum:"reconnect,detach"`
	UnavailableActions httpapi.List[RepositoryActionBlockDTO] `json:"unavailable_actions"`
}

// StorageRepositoryWritePolicyDTO exposes manual pause and space facts
// separately from reachability and current activity (legacy: types.go:55-60).
type StorageRepositoryWritePolicyDTO struct {
	Activity    string `json:"activity" example:"idle"`
	PauseReason string `json:"pause_reason,omitempty" example:"manual"`
}

// StorageRepositoryVerificationSummaryDTO summarizes the latest verification
// run (legacy: types.go:62-68).
type StorageRepositoryVerificationSummaryDTO struct {
	OperationID string `json:"operation_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Status      string `json:"status,omitempty" example:"completed"`
	Mode        string `json:"mode,omitempty" example:"manual"`
}

// StorageRepositoryViewDTO is one admin storage grid row with distinct facts
// (legacy: types.go:70-102). MountPath is the directory where the backing
// filesystem is mounted on the host running the Server, raw host data, empty
// when the mount could not be resolved. TrashHeldCount is how many trashed
// files are inherited and held out of automatic expiry; RecoveryItemCount is
// how many preserved private files still await a decision. LastScanAt is when
// the latest scan finished, or started while it runs. Actions are the row
// commands the role-aware policy admits; UnavailableActions explain the
// withheld ones.
type StorageRepositoryViewDTO struct {
	ID                 string                                   `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name               string                                   `json:"name" example:"Family Photos"`
	Role               string                                   `json:"role" example:"regular" enum:"primary,regular"`
	StorageLocationID  string                                   `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	CapacityGroupID    *string                                  `json:"capacity_group_id,omitempty" example:"0"`
	MountPath          string                                   `json:"mount_path,omitempty" example:"/data/storage"`
	Filesystem         string                                   `json:"filesystem,omitempty" example:"ext4"`
	Reachability       string                                   `json:"reachability" example:"active"`
	WritePolicy        StorageRepositoryWritePolicyDTO          `json:"write_policy"`
	Activity           string                                   `json:"activity" example:"idle"`
	MissingCount       int64                                    `json:"missing_count"`
	TrashCount         int64                                    `json:"trash_count"`
	TrashBytes         int64                                    `json:"trash_bytes"`
	TrashHeldCount     int64                                    `json:"trash_held_count"`
	RecoveryItemCount  int64                                    `json:"recovery_item_count"`
	AssetCount         *int64                                   `json:"asset_count,omitempty" example:"1240"`
	Verification       *StorageRepositoryVerificationSummaryDTO `json:"verification,omitempty"`
	LastScanAt         *time.Time                               `json:"last_scan_at,omitempty"`
	Actions            httpapi.List[string]                     `json:"actions" example:"verify,rename,detach" enum:"verify,rename,detach,reconnect"`
	UnavailableActions httpapi.List[RepositoryActionBlockDTO]   `json:"unavailable_actions"`
}

// StorageCapacityGroupDTO is one shared backing capacity pool for admin
// display (legacy: types.go:104-111).
type StorageCapacityGroupDTO struct {
	ID             string `json:"id" example:"0"`
	GroupingKnown  bool   `json:"grouping_known" example:"true"`
	CapacityKnown  bool   `json:"capacity_known" example:"true"`
	TotalBytes     uint64 `json:"total_bytes,omitempty" example:"1000000000000"`
	AvailableBytes uint64 `json:"available_bytes,omitempty" example:"500000000000"`
}

// StorageViewResponseDTO is the administrator storage read model (legacy:
// types.go:113-119).
type StorageViewResponseDTO struct {
	StorageLocations httpapi.List[StorageLocationViewDTO]   `json:"storage_locations"`
	Repositories     httpapi.List[StorageRepositoryViewDTO] `json:"repositories"`
	CapacityGroups   httpapi.List[StorageCapacityGroupDTO]  `json:"capacity_groups"`
	ObservedAt       time.Time                              `json:"observed_at"`
}

// StorageLocationRemovalImpactDTO previews Storage Location detach impact
// (legacy: types.go:121-131).
type StorageLocationRemovalImpactDTO struct {
	StorageLocationID    string `json:"storage_location_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	StorageLocationName  string `json:"storage_location_name" example:"External Archive"`
	Kind                 string `json:"kind" example:"external" enum:"default,external"`
	RepositoryCount      int64  `json:"repository_count" example:"0"`
	ActiveOperationCount int64  `json:"active_operation_count" example:"0"`
	CanRemove            bool   `json:"can_remove"`
	BlockingReason       string `json:"blocking_reason,omitempty" example:"registered_repositories"`
	FilesPreserved       bool   `json:"files_preserved" example:"true"`
}

// RepositoryRecoveryReceiptDTO is one registration's private-recovery
// receipt (legacy: types.go:146-162).
type RepositoryRecoveryReceiptDTO struct {
	ID                 string    `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Event              string    `json:"event" example:"open" enum:"open,register_copy,adopt,startup"`
	RecordedAt         time.Time `json:"recorded_at"`
	Actor              string    `json:"actor,omitempty" example:"web:user:1"`
	SourceRepositoryID string    `json:"source_repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	TrashFiles         int       `json:"trash_files" example:"2"`
	TrashBytes         int64     `json:"trash_bytes" example:"4096"`
	AssetSidecarFiles  int       `json:"asset_sidecar_files" example:"340"`
	LogFiles           int       `json:"log_files" example:"2"`
	DerivedFiles       int       `json:"derived_files" example:"12"`
	ItemsTruncated     int       `json:"items_truncated,omitempty" example:"0"`
}

// RepositoryRecoveryItemDTO is one preserved file awaiting or past a
// decision; Path is relative to the Repository's private workspace (legacy:
// types.go:164-185).
type RepositoryRecoveryItemDTO struct {
	ID          string `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	ReceiptID   string `json:"receipt_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Class       string `json:"class" example:"staging" enum:"trash,studio,asset_sidecars,staging,temp,logs,derived,unknown"`
	Path        string `json:"path" example:".lumilio/work/uploads/550e8400-e29b-41d4-a716-446655440000/upload.part"`
	Size        int64  `json:"size" example:"1048576"`
	Disposition string `json:"disposition" example:"moved" enum:"preserved,moved,reassociated,ambiguous,unreadable,deleted"`
	Present     bool   `json:"present" example:"true"`
	// Actions are the explicit decisions available for this item.
	Actions         httpapi.List[string] `json:"actions" enum:"export,delete"`
	AssetID         string               `json:"asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	ResolvedAssetID string               `json:"resolved_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	ResolvedAt      *time.Time           `json:"resolved_at,omitempty"`
	Detail          string               `json:"detail,omitempty" example:"no present file in the Repository has the record's content"`
}

// RepositoryRecoveryTrashDTO counts the inherited trashed files held out of
// automatic expiry until the user decides (legacy: types.go:187-192).
type RepositoryRecoveryTrashDTO struct {
	HeldCount int64 `json:"held_count" example:"3"`
	HeldBytes int64 `json:"held_bytes" example:"6291456"`
}

// RepositoryRecoveryDTO is the private-recovery inventory of one Repository
// (legacy: types.go:194-201).
type RepositoryRecoveryDTO struct {
	RepositoryID       string                                     `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Receipts           httpapi.List[RepositoryRecoveryReceiptDTO] `json:"receipts"`
	Items              httpapi.List[RepositoryRecoveryItemDTO]    `json:"items"`
	Trash              RepositoryRecoveryTrashDTO                 `json:"trash"`
	UnreadableReceipts httpapi.List[string]                       `json:"unreadable_receipts"`
}

// CreateRepositoryRequestDTO creates a regular Repository in a direct-child
// folder of a registered Storage Location (legacy: types.go:203-226). Name is
// the display name; DirectoryName the single direct-child folder segment;
// an empty StorageLocationID selects the configured default; the
// AssessmentToken and AcknowledgedRisks bind the administrator's
// acknowledgement to the assessment of this exact target.
type CreateRepositoryRequestDTO struct {
	Name              string   `json:"name" minLength:"1" example:"Family Photos"`
	DirectoryName     string   `json:"directory_name,omitempty" example:"family-photos"`
	StorageLocationID string   `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Role              string   `json:"role,omitempty" example:"regular"`
	StorageStrategy   string   `json:"storage_strategy,omitempty" example:"date"`
	AssessmentToken   string   `json:"assessment_token,omitempty" example:"v1.0123456789abcdef"`
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty" example:"removable_storage,non_default_location"`
}

// StorageAssessmentRequestDTO selects a create target by registered Storage
// Location and direct-child folder; clients never submit a filesystem path
// (legacy: types.go:228-239).
type StorageAssessmentRequestDTO struct {
	Intent            string `json:"intent" enum:"create_repository,setup_primary,open_repository" example:"create_repository"`
	StorageLocationID string `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	DirectoryName     string `json:"directory_name,omitempty" example:"family-photos"`
}

// RenameRepositoryRequestDTO is a Repository's new display name (legacy:
// types.go:286-289).
type RenameRepositoryRequestDTO struct {
	Name string `json:"name" minLength:"1" example:"Family Archive"`
}

// LifecycleReceiptDTO is the durable operation a journaled storage command
// became; a retry with the same Idempotency-Key receives it with replayed set
// (legacy: types.go:291-300).
type LifecycleReceiptDTO struct {
	OperationID string `json:"operation_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RequestID   string `json:"request_id" example:"3f0c2d2e-8d6d-4e4e-9b3a-8d2c7b1d9f10"`
	Kind        string `json:"kind" example:"rename_repository" enum:"rename_repository,detach_repository"`
	Status      string `json:"status" example:"completed" enum:"completed"`
	Replayed    bool   `json:"replayed" example:"false"`
}

// RenameRepositoryResponseDTO is the renamed Repository with its receipt
// (legacy: types.go:302-306).
type RenameRepositoryResponseDTO struct {
	Repository dto.RepositoryDTO   `json:"repository"`
	Operation  LifecycleReceiptDTO `json:"operation"`
}

// DetachRepositoryResponseDTO confirms a detach (legacy: types.go:308-313).
type DetachRepositoryResponseDTO struct {
	Operation      LifecycleReceiptDTO `json:"operation"`
	FilesPreserved bool                `json:"files_preserved" example:"true"`
}

// RepositoryActionBlockDTO explains one withheld row action with stable codes
// (legacy: types.go:315-320).
type RepositoryActionBlockDTO struct {
	Action       string               `json:"action" example:"rename" enum:"verify,rename,detach,reconnect"`
	Blockers     httpapi.List[string] `json:"blockers" example:"primary_protected"`
	Alternatives []string             `json:"alternatives,omitempty" example:"default_configuration"`
}

// RepositoryRemovalImpactDTO previews what a Repository detach removes from
// the catalog; files are always preserved (legacy: types.go:322-335).
type RepositoryRemovalImpactDTO struct {
	RepositoryID      string `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryName    string `json:"repository_name" example:"Family Photos"`
	AssetCount        int64  `json:"asset_count" example:"1240"`
	CatalogMediaBytes int64  `json:"catalog_media_bytes" example:"4294967296"`
	AlbumCount        int64  `json:"album_count" example:"12"`
	ActiveTaskCount   int64  `json:"active_task_count" example:"0"`
	CloudImportCount  int64  `json:"cloud_import_count" example:"2"`
	PrivateStateBytes int64  `json:"private_state_bytes" example:"1048576"`
	PrivateStateFound bool   `json:"private_state_found" example:"true"`
	FilesPreserved    bool   `json:"files_preserved" example:"true"`
}

// RemoveRepositoryRequestDTO confirms a Repository detach by its name; the
// name must exactly match the current display name (legacy: types.go:337-341).
type RemoveRepositoryRequestDTO struct {
	ConfirmationName string `json:"confirmation_name" minLength:"1" example:"Family Photos"`
}

// LifecycleAuditEventDTO is one durable administrator lifecycle event
// (legacy: types.go:352-371). ActorName is the signed-in actor's name now,
// absent for the Server's own work; TargetName is the Repository's or Storage
// Location's name at the time of the event.
type LifecycleAuditEventDTO struct {
	EventID          string          `json:"event_id"`
	OccurredAt       time.Time       `json:"occurred_at"`
	Actor            string          `json:"actor"`
	ActorUserID      *int32          `json:"actor_user_id,omitempty"`
	ActorName        string          `json:"actor_name,omitempty"`
	HostInstanceID   string          `json:"host_instance_id,omitempty"`
	RequestID        string          `json:"request_id,omitempty"`
	OperationID      string          `json:"operation_id,omitempty"`
	Action           string          `json:"action"`
	TargetType       string          `json:"target_type"`
	TargetID         string          `json:"target_id,omitempty"`
	TargetName       string          `json:"target_name,omitempty"`
	Source           string          `json:"source"`
	ConfirmationType string          `json:"confirmation_type"`
	OldPath          string          `json:"old_path,omitempty"`
	NewPath          string          `json:"new_path,omitempty"`
	Result           string          `json:"result"`
	FailureStage     string          `json:"failure_stage,omitempty"`
	Details          json.RawMessage `json:"details" required:"false"`
}

// TransformSchema documents details as an object, as before; its Go type is
// raw JSON, which huma would render as any value (legacy: types.go:373-378).
func (LifecycleAuditEventDTO) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["details"] = &huma.Schema{Type: huma.TypeObject}
	return s
}

// ListLifecycleAuditEventsResponseDTO is a page of lifecycle audit events
// (legacy: types.go:380-383).
type ListLifecycleAuditEventsResponseDTO struct {
	Events httpapi.List[LifecycleAuditEventDTO] `json:"events"`
}

// StorageDiagnosticDTO is the filesystem and mount facts of one Storage
// Location or Repository (legacy: types.go:385-421).
type StorageDiagnosticDTO struct {
	TargetType                 string     `json:"target_type"`
	TargetID                   string     `json:"target_id"`
	ParentTargetID             string     `json:"parent_target_id,omitempty"`
	Kind                       string     `json:"kind,omitempty" example:"default" enum:"default,external"`
	Role                       string     `json:"role,omitempty" example:"primary" enum:"primary,regular"`
	Name                       string     `json:"name"`
	Path                       string     `json:"path"`
	CanonicalPath              string     `json:"canonical_path"`
	Reachability               string     `json:"reachability"`
	Writable                   bool       `json:"writable"`
	CapacityKnown              bool       `json:"capacity_known"`
	TotalBytes                 uint64     `json:"total_bytes,omitempty"`
	AvailableBytes             uint64     `json:"available_bytes,omitempty"`
	SafetyMarginBytes          uint64     `json:"safety_margin_bytes,omitempty"`
	WritableBudgetBytes        uint64     `json:"writable_budget_bytes,omitempty"`
	Filesystem                 string     `json:"filesystem,omitempty"`
	MountID                    string     `json:"mount_id,omitempty"`
	MountSource                string     `json:"mount_source,omitempty"`
	Device                     string     `json:"device,omitempty"`
	Inode                      uint64     `json:"inode,omitempty"`
	EffectiveUID               string     `json:"effective_uid,omitempty"`
	EffectiveGID               string     `json:"effective_gid,omitempty"`
	CaseBehaviorKnown          bool       `json:"case_behavior_known"`
	CaseSensitive              bool       `json:"case_sensitive"`
	LockHolder                 string     `json:"lock_holder,omitempty"`
	LastCoordination           *time.Time `json:"last_coordination,omitempty"`
	MarkerUUID                 string     `json:"marker_uuid,omitempty"`
	MountFingerprint           string     `json:"mount_fingerprint,omitempty"`
	RegisteredMountFingerprint string     `json:"registered_mount_fingerprint,omitempty"`
	MountFingerprintChanged    bool       `json:"mount_fingerprint_changed"`
	NetworkFilesystem          bool       `json:"network_filesystem"`
	RemovableLikely            bool       `json:"removable_likely"`
	CloudSyncProvider          string     `json:"cloud_sync_provider,omitempty"`
}

// StorageDiagnosticsResponseDTO lists the diagnostics of every Storage
// Location and Repository (legacy: types.go:423-428).
type StorageDiagnosticsResponseDTO struct {
	GeneratedAt time.Time                          `json:"generated_at"`
	Items       httpapi.List[StorageDiagnosticDTO] `json:"items"`
}

// StorageSupportBundleDTO is the diagnostics and recent audit events with
// every absolute path redacted (legacy: types.go:430-437).
type StorageSupportBundleDTO struct {
	GeneratedAt   time.Time                            `json:"generated_at"`
	PathsRedacted bool                                 `json:"paths_redacted"`
	Diagnostics   httpapi.List[StorageDiagnosticDTO]   `json:"diagnostics"`
	AuditEvents   httpapi.List[LifecycleAuditEventDTO] `json:"audit_events"`
}

// RepositoryCandidateDTO is one classified direct child of the Default
// Storage Location (legacy: types.go:439-455).
type RepositoryCandidateDTO struct {
	DirectoryName      string   `json:"directory_name" example:"family-archive"`
	Classification     string   `json:"classification" example:"existing_repository"`
	RepositoryID       string   `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name               string   `json:"name,omitempty" example:"Family Archive"`
	Writable           bool     `json:"writable"`
	MountPoint         bool     `json:"mount_point"`
	CanCreate          bool     `json:"can_create"`
	CanOpen            bool     `json:"can_open"`
	AllowedResolutions []string `json:"allowed_resolutions,omitempty" example:"update_location,add_separate"`
	CapacityKnown      bool     `json:"capacity_known"`
	TotalBytes         uint64   `json:"total_bytes,omitempty"`
	AvailableBytes     uint64   `json:"available_bytes,omitempty"`
	Filesystem         string   `json:"filesystem,omitempty"`
}

// ListRepositoryCandidatesResponseDTO lists the Repository candidates (legacy:
// types.go:457-460).
type ListRepositoryCandidatesResponseDTO struct {
	Candidates httpapi.List[RepositoryCandidateDTO] `json:"candidates"`
}

// OpenRepositoryCandidateRequestDTO opens one Repository candidate by its
// portable direct-child folder segment (legacy: types.go:462-472).
type OpenRepositoryCandidateRequestDTO struct {
	DirectoryName     string   `json:"directory_name" minLength:"1" example:"family-archive"`
	AssessmentToken   string   `json:"assessment_token,omitempty" example:"v1.0123456789abcdef"`
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty" example:"mount_fingerprint_changed"`
}

// ResolveRepositoryCandidateRequestDTO applies a moved-original or
// independent-copy decision to one Repository candidate (legacy:
// types.go:474-481).
type ResolveRepositoryCandidateRequestDTO struct {
	DirectoryName     string   `json:"directory_name" minLength:"1" example:"family-archive"`
	Resolution        string   `json:"resolution" enum:"update_location,add_separate" example:"update_location"`
	AssessmentToken   string   `json:"assessment_token,omitempty" example:"v1.0123456789abcdef"`
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty" example:"mount_fingerprint_changed"`
}
