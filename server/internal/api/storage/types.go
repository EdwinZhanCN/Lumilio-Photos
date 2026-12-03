package storage

import (
	"encoding/json"
	"time"

	"server/internal/api/problem"
	"server/internal/storage"

	"github.com/danielgtaylor/huma/v2"
)

// AdmissionDecisionDTO is the per-operation eligibility projection exposed on
// GET /api/v1/storage/targets. An empty reasons slice means unrestricted.
type AdmissionDecisionDTO struct {
	Allowed bool     `json:"allowed" example:"true"`
	Reasons []string `json:"reasons" example:"offline,paused"`
}

// StorageTargetDTO is one browse/upload selector entry. It intentionally omits
// paths, Storage Location identity, capacity, diagnostics, and verification.
type StorageTargetDTO struct {
	ID     string               `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name   string               `json:"name" example:"Family Photos"`
	Role   string               `json:"role" example:"regular" enum:"primary,regular"`
	Read   AdmissionDecisionDTO `json:"read"`
	Upload AdmissionDecisionDTO `json:"upload"`
}

// StorageTargetsResponseDTO is the authenticated non-admin storage selector.
type StorageTargetsResponseDTO struct {
	Targets []StorageTargetDTO `json:"targets"`
}

// StorageLocationViewDTO carries registration identity and the Location
// commands the kind-aware policy admits. Capacity and health are never
// authoritative on a Storage Location.
type StorageLocationViewDTO struct {
	ID              string `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name            string `json:"name" example:"Default Storage"`
	Kind            string `json:"kind" example:"default" enum:"default,external"`
	CanRemove       bool   `json:"can_remove"`
	BlockingReason  string `json:"blocking_reason,omitempty" example:"registered_repositories"`
	FilesPreserved  bool   `json:"files_preserved" example:"true"`
	RepositoryCount int64  `json:"repository_count" example:"2"`
	// Actions are the Location commands the policy admits on the current
	// facts (reconnect needs a positively unavailable original; detach needs
	// an empty external Location); UnavailableActions explain the withheld
	// ones with the shared blocker vocabulary. Menus render from these and
	// never invent a protected action.
	Actions            []string                   `json:"actions" example:"reconnect" enum:"reconnect,detach"`
	UnavailableActions []RepositoryActionBlockDTO `json:"unavailable_actions"`
}

// StorageRepositoryWritePolicyDTO exposes manual pause and space facts separately
// from reachability and current activity.
type StorageRepositoryWritePolicyDTO struct {
	Activity    string `json:"activity" example:"idle"`
	PauseReason string `json:"pause_reason,omitempty" example:"manual"`
}

// StorageRepositoryVerificationSummaryDTO summarizes the latest verification
// run when one is already queryable without extra filesystem work.
type StorageRepositoryVerificationSummaryDTO struct {
	OperationID string `json:"operation_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Status      string `json:"status,omitempty" example:"completed"`
	Mode        string `json:"mode,omitempty" example:"manual"`
}

// StorageRepositoryViewDTO is one admin storage grid row with distinct facts.
type StorageRepositoryViewDTO struct {
	ID                string  `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name              string  `json:"name" example:"Family Photos"`
	Role              string  `json:"role" example:"regular" enum:"primary,regular"`
	StorageLocationID string  `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	CapacityGroupID   *string `json:"capacity_group_id,omitempty" example:"0"`
	// MountPath is the directory where the backing filesystem is mounted on
	// the host running the Server: "/", "/Volumes/Backup", "/volume1", or a
	// Windows drive root such as "C:". It names the storage an operator
	// recognizes. It is raw host data and is never localized by the Server.
	// Empty when the mount could not be resolved.
	MountPath    string                          `json:"mount_path,omitempty" example:"/data/storage"`
	Filesystem   string                          `json:"filesystem,omitempty" example:"ext4"`
	Reachability string                          `json:"reachability" example:"active"`
	WritePolicy  StorageRepositoryWritePolicyDTO `json:"write_policy"`
	Activity     string                          `json:"activity" example:"idle"`
	MissingCount int64                           `json:"missing_count"`
	TrashCount   int64                           `json:"trash_count"`
	TrashBytes   int64                           `json:"trash_bytes"`
	// TrashHeldCount is how many trashed files are inherited and held out of
	// automatic expiry; RecoveryItemCount is how many preserved private files
	// still await a decision in the Repository's recovery inventory.
	TrashHeldCount    int64                                    `json:"trash_held_count"`
	RecoveryItemCount int64                                    `json:"recovery_item_count"`
	AssetCount        *int64                                   `json:"asset_count,omitempty" example:"1240"`
	Verification      *StorageRepositoryVerificationSummaryDTO `json:"verification,omitempty"`
	// Actions are the row commands the role-aware policy admits on the
	// current facts; UnavailableActions explain the withheld ones. Menus
	// render from these and never invent a protected action.
	Actions            []string                   `json:"actions" example:"verify,rename,detach" enum:"verify,rename,detach,reconnect"`
	UnavailableActions []RepositoryActionBlockDTO `json:"unavailable_actions"`
}

// StorageCapacityGroupDTO is one shared backing capacity pool for admin display.
type StorageCapacityGroupDTO struct {
	ID             string `json:"id" example:"0"`
	GroupingKnown  bool   `json:"grouping_known" example:"true"`
	CapacityKnown  bool   `json:"capacity_known" example:"true"`
	TotalBytes     uint64 `json:"total_bytes,omitempty" example:"1000000000000"`
	AvailableBytes uint64 `json:"available_bytes,omitempty" example:"500000000000"`
}

// StorageViewResponseDTO is the administrator storage read model.
type StorageViewResponseDTO struct {
	StorageLocations []StorageLocationViewDTO   `json:"storage_locations"`
	Repositories     []StorageRepositoryViewDTO `json:"repositories"`
	CapacityGroups   []StorageCapacityGroupDTO  `json:"capacity_groups"`
	ObservedAt       time.Time                  `json:"observed_at"`
}

// StorageLocationRemovalImpactDTO previews Storage Location detach impact.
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

// SetupPrimaryRepositoryRequestDTO creates the Primary Repository during
// authenticated setup. The acknowledgement binds to the assessment token the
// setup status reports for the Default Storage Location's primary target.
type SetupPrimaryRepositoryRequestDTO struct {
	Name            string `json:"name" minLength:"1" example:"Primary Repository"`
	StorageStrategy string `json:"storage_strategy,omitempty" example:"date"`
	// AssessmentToken and AcknowledgedRisks mirror CreateRepositoryRequestDTO;
	// the token comes from the setup status assessment or a
	// storage/confirmation-required Problem.
	AssessmentToken   string   `json:"assessment_token,omitempty" example:"v1.0123456789abcdef"`
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty" example:"removable_storage"`
}

// RepositoryRecoveryReceiptDTO is one registration's private-recovery
// receipt: what an open, copy, or adoption found under the Repository's
// private workspace. Counts are by class; files that need a decision are the
// inventory items.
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
// decision. Path is relative to the Repository's private workspace and
// never a host path.
type RepositoryRecoveryItemDTO struct {
	ID        string `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	ReceiptID string `json:"receipt_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Class     string `json:"class" example:"staging" enum:"trash,studio,asset_sidecars,staging,temp,logs,derived,unknown"`
	Path      string `json:"path" example:".lumilio/work/uploads/550e8400-e29b-41d4-a716-446655440000/upload.part"`
	Size      int64  `json:"size" example:"1048576"`
	// Disposition is what became of the item: preserved or moved bytes await
	// a decision; reassociated is a Studio record attached to its proven
	// Asset; ambiguous and unreadable records stay for review or export;
	// deleted was removed explicitly.
	Disposition string `json:"disposition" example:"moved" enum:"preserved,moved,reassociated,ambiguous,unreadable,deleted"`
	Present     bool   `json:"present" example:"true"`
	// Actions are the explicit decisions available for this item.
	Actions         []string   `json:"actions" enum:"export,delete"`
	AssetID         string     `json:"asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	ResolvedAssetID string     `json:"resolved_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
	Detail          string     `json:"detail,omitempty" example:"no present file in the Repository has the record's content"`
}

// RepositoryRecoveryTrashDTO counts the inherited trashed files held out of
// automatic expiry until the user decides.
type RepositoryRecoveryTrashDTO struct {
	HeldCount int64 `json:"held_count" example:"3"`
	HeldBytes int64 `json:"held_bytes" example:"6291456"`
}

// RepositoryRecoveryDTO is the private-recovery inventory of one Repository.
type RepositoryRecoveryDTO struct {
	RepositoryID       string                         `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Receipts           []RepositoryRecoveryReceiptDTO `json:"receipts"`
	Items              []RepositoryRecoveryItemDTO    `json:"items"`
	Trash              RepositoryRecoveryTrashDTO     `json:"trash"`
	UnreadableReceipts []string                       `json:"unreadable_receipts"`
}

// CreateRepositoryRequestDTO creates a regular Repository in a direct-child
// folder of a registered Storage Location.
type CreateRepositoryRequestDTO struct {
	// Name is the mutable repository display name and is independent of its
	// stable on-disk folder.
	Name string `json:"name" minLength:"1" example:"Family Photos"`
	// DirectoryName is the single direct-child folder segment below the selected
	// Storage Location. It is required for regular repositories and omitted for
	// the primary repository, whose folder is always "primary".
	DirectoryName string `json:"directory_name,omitempty" example:"family-photos"`
	// StorageLocationID identifies a registered Storage Location. Empty selects the
	// configured default location. Clients never submit an arbitrary root path.
	StorageLocationID string `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Role              string `json:"role,omitempty" example:"regular"`
	StorageStrategy   string `json:"storage_strategy,omitempty" example:"date"`
	// AssessmentToken is the token returned by the create assessment (or by a
	// storage/confirmation-required Problem) for this exact target. It is
	// required whenever the target carries risks.
	AssessmentToken string `json:"assessment_token,omitempty" example:"v1.0123456789abcdef"`
	// AcknowledgedRisks lists every risk code the administrator acknowledged
	// against AssessmentToken. All risks the assessment reported must appear.
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty" example:"removable_storage,non_default_location"`
}

// StorageAssessmentRequestDTO selects a create target by registered Storage
// Location and direct-child folder. Clients never submit a filesystem path.
type StorageAssessmentRequestDTO struct {
	// Intent is the command the review is for: create_repository and
	// setup_primary review a create target, open_repository an existing
	// direct child of the Default Storage Location (the candidate journeys).
	Intent string `json:"intent" enum:"create_repository,setup_primary,open_repository" example:"create_repository"`
	// StorageLocationID identifies a registered Storage Location. Empty selects
	// the configured default; setup_primary and open_repository always use the default.
	StorageLocationID string `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	// DirectoryName is the direct-child folder for create_repository and open_repository; ignored for setup_primary.
	DirectoryName string `json:"directory_name,omitempty" example:"family-photos"`
}

// StorageAssessmentDTO is the Server's read-only review of one create
// target. The token binds a later acknowledgement to exactly these facts;
// capacity fluctuation does not change it, a changed mount, marker, or risk
// vocabulary does.
type StorageAssessmentDTO struct {
	Token               string `json:"token" example:"v1.0123456789abcdef"`
	Intent              string `json:"intent" enum:"create_repository,setup_primary,open_repository" example:"create_repository"`
	StorageLocationID   string `json:"storage_location_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	StorageLocationKind string `json:"storage_location_kind" enum:"default,external" example:"external"`
	DirectoryName       string `json:"directory_name" example:"family-photos"`
	// Support is supported, unsupported, or unknown; Problem names the typed
	// refusal when Support is not supported or the target needs materialization.
	Support string `json:"support" enum:"supported,unsupported,unknown" example:"supported"`
	Problem string `json:"problem,omitempty" example:"storage/unsupported-filesystem"`
	// Risks are the acknowledgements the create command will require.
	Risks []string `json:"risks" example:"removable_storage,non_default_location"`
	// CanCreate reports whether the target is reviewable for creation: an
	// absent or empty target with no Repository marker on supported storage.
	CanCreate bool `json:"can_create"`
	// ExistingRepositoryID is the identity of a valid .lumiliorepo already at the target, if any.
	ExistingRepositoryID string `json:"existing_repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	// MarkerState is the typed reading of the target's Repository marker.
	MarkerState string `json:"marker_state" enum:"valid,absent,permission_denied,unknown,corrupt,unsupported_version" example:"absent"`
}

// RepositoryDTO is one registered Repository.
type RepositoryDTO struct {
	ID                string                  `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name              string                  `json:"name" example:"Family Photos"`
	Path              string                  `json:"path" example:"/data/storage/Family Photos"`
	Role              string                  `json:"role" example:"regular"`
	IsPrimary         bool                    `json:"is_primary" example:"false"`
	StorageLocationID string                  `json:"storage_location_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Reachability      string                  `json:"reachability" example:"active"`
	Activity          string                  `json:"activity" example:"idle"`
	DefaultOwnerID    *int32                  `json:"default_owner_id,omitempty"`
	StorageStrategy   string                  `json:"storage_strategy" example:"date"`
	LocalSettings     RepositoryLocalSettings `json:"local_settings"`
}

// RepositoryLocalSettings are a Repository's local settings.
type RepositoryLocalSettings struct {
	HandleDuplicateFilenames string `json:"handle_duplicate_filenames" example:"uuid"`
}

// RenameRepositoryRequestDTO is a Repository's new display name.
type RenameRepositoryRequestDTO struct {
	Name string `json:"name" minLength:"1" example:"Family Archive"`
}

// LifecycleReceiptDTO is the durable operation a journaled storage command
// became. A retry that sends the same Idempotency-Key receives the same
// receipt with replayed set, never a second mutation.
type LifecycleReceiptDTO struct {
	OperationID string `json:"operation_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RequestID   string `json:"request_id" example:"3f0c2d2e-8d6d-4e4e-9b3a-8d2c7b1d9f10"`
	Kind        string `json:"kind" example:"rename_repository" enum:"rename_repository,detach_repository"`
	Status      string `json:"status" example:"completed" enum:"completed"`
	Replayed    bool   `json:"replayed" example:"false"`
}

// RenameRepositoryResponseDTO is the renamed Repository with its receipt.
type RenameRepositoryResponseDTO struct {
	Repository RepositoryDTO       `json:"repository"`
	Operation  LifecycleReceiptDTO `json:"operation"`
}

// DetachRepositoryResponseDTO confirms a detach: the registration is gone,
// every file stays, and the receipt answers a retry.
type DetachRepositoryResponseDTO struct {
	Operation      LifecycleReceiptDTO `json:"operation"`
	FilesPreserved bool                `json:"files_preserved" example:"true"`
}

// RepositoryActionBlockDTO explains one withheld row action with stable codes.
type RepositoryActionBlockDTO struct {
	Action       string   `json:"action" example:"rename" enum:"verify,rename,detach,reconnect"`
	Blockers     []string `json:"blockers" example:"primary_protected"`
	Alternatives []string `json:"alternatives,omitempty" example:"default_configuration"`
}

// RepositoryRemovalImpactDTO previews what a Repository detach removes from
// the catalog; files are always preserved.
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

// RemoveRepositoryRequestDTO confirms a Repository detach by its name.
type RemoveRepositoryRequestDTO struct {
	// ConfirmationName must exactly match the current repository display name.
	ConfirmationName string `json:"confirmation_name" minLength:"1" example:"Family Photos"`
}

// CreateRepositoryResponseDTO returns the created Repository and the risks
// the administrator acknowledged to place it there.
type CreateRepositoryResponseDTO struct {
	Repository RepositoryDTO `json:"repository"`
	// AcknowledgedRisks are the risk codes the administrator acknowledged for
	// this placement; empty when the target carried none.
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty" example:"removable_storage"`
}

// LifecycleAuditEventDTO is one durable administrator lifecycle event.
type LifecycleAuditEventDTO struct {
	EventID          string          `json:"event_id"`
	OccurredAt       time.Time       `json:"occurred_at"`
	Actor            string          `json:"actor"`
	ActorUserID      *int32          `json:"actor_user_id,omitempty"`
	HostInstanceID   string          `json:"host_instance_id,omitempty"`
	RequestID        string          `json:"request_id,omitempty"`
	OperationID      string          `json:"operation_id,omitempty"`
	Action           string          `json:"action"`
	TargetType       string          `json:"target_type"`
	TargetID         string          `json:"target_id,omitempty"`
	Source           string          `json:"source"`
	ConfirmationType string          `json:"confirmation_type"`
	OldPath          string          `json:"old_path,omitempty"`
	NewPath          string          `json:"new_path,omitempty"`
	Result           string          `json:"result"`
	FailureStage     string          `json:"failure_stage,omitempty"`
	Details          json.RawMessage `json:"details" required:"false"`
}

// TransformSchema documents details as an object, as before; its Go type is
// raw JSON, which Huma would render as any value.
func (LifecycleAuditEventDTO) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["details"] = &huma.Schema{Type: huma.TypeObject}
	return s
}

// ListLifecycleAuditEventsResponseDTO is a page of lifecycle audit events.
type ListLifecycleAuditEventsResponseDTO struct {
	Events []LifecycleAuditEventDTO `json:"events"`
}

// StorageDiagnosticDTO is the filesystem and mount facts of one Storage
// Location or Repository.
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
// Location and Repository.
type StorageDiagnosticsResponseDTO struct {
	GeneratedAt time.Time              `json:"generated_at"`
	Items       []StorageDiagnosticDTO `json:"items"`
}

// StorageSupportBundleDTO is the diagnostics and recent audit events with
// every absolute path redacted.
type StorageSupportBundleDTO struct {
	GeneratedAt   time.Time                `json:"generated_at"`
	PathsRedacted bool                     `json:"paths_redacted"`
	Diagnostics   []StorageDiagnosticDTO   `json:"diagnostics"`
	AuditEvents   []LifecycleAuditEventDTO `json:"audit_events"`
}

// RepositoryCandidateDTO is one classified direct child of the Default
// Storage Location.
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

// ListRepositoryCandidatesResponseDTO lists the Repository candidates.
type ListRepositoryCandidatesResponseDTO struct {
	Candidates []RepositoryCandidateDTO `json:"candidates"`
}

// OpenRepositoryCandidateRequestDTO opens one Repository candidate.
type OpenRepositoryCandidateRequestDTO struct {
	// DirectoryName is a portable direct-child folder segment below the
	// configured default Storage Location, never an arbitrary host path.
	DirectoryName string `json:"directory_name" minLength:"1" example:"family-archive"`
	// AssessmentToken and AcknowledgedRisks bind the administrator's risk
	// acknowledgement to the open_repository assessment of this exact
	// folder; without them a risky folder answers storage/confirmation-required.
	AssessmentToken   string   `json:"assessment_token,omitempty" example:"v1.0123456789abcdef"`
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty" example:"mount_fingerprint_changed"`
}

// ResolveRepositoryCandidateRequestDTO applies a moved-original or
// independent-copy decision to one Repository candidate.
type ResolveRepositoryCandidateRequestDTO struct {
	DirectoryName     string   `json:"directory_name" minLength:"1" example:"family-archive"`
	Resolution        string   `json:"resolution" enum:"update_location,add_separate" example:"update_location"`
	AssessmentToken   string   `json:"assessment_token,omitempty" example:"v1.0123456789abcdef"`
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty" example:"mount_fingerprint_changed"`
}

// RepositoryScanQueuedDTO is the scan a verification request queued or
// joined.
type RepositoryScanQueuedDTO struct {
	OperationID  string `json:"operation_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryID string `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	// Mode is the scan trigger: manual, periodic, watcher, startup, or settle.
	Mode      string `json:"mode" example:"manual" enum:"manual,periodic,watcher,startup,settle"`
	Status    string `json:"status" example:"queued"`
	Inserted  bool   `json:"inserted" example:"true"`
	Coalesced bool   `json:"coalesced" example:"false"`
}

// RepositoryScanRunDTO is one scan of the repository index. Counters are
// incremental: seen entries, new and changed entries, hashed files, entries
// marked missing, restored, removed as moves, deferred inside the settle
// window, and read errors.
type RepositoryScanRunDTO struct {
	OperationID  string `json:"operation_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryID string `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	// Mode is the scan trigger: manual, periodic, watcher, startup, or settle.
	Mode        string  `json:"mode" example:"manual" enum:"manual,periodic,watcher,startup,settle"`
	RequestedBy *string `json:"requested_by,omitempty" example:"edwin"`
	// ScopePath is the scanned subtree; empty means the whole repository.
	ScopePath             string             `json:"scope_path" example:""`
	Status                string             `json:"status" example:"completed" enum:"queued,walking,sweeping,completed,offline,failed,cancelled"`
	CreatedAt             time.Time          `json:"created_at"`
	StartedAt             *time.Time         `json:"started_at,omitempty"`
	FinishedAt            *time.Time         `json:"finished_at,omitempty"`
	Seen                  int64              `json:"seen" example:"1200"`
	NewEntries            int64              `json:"new_entries" example:"12"`
	Changed               int64              `json:"changed" example:"3"`
	Hashed                int64              `json:"hashed" example:"15"`
	BytesHashed           int64              `json:"bytes_hashed" example:"524288"`
	Missing               int64              `json:"missing" example:"1"`
	Restored              int64              `json:"restored" example:"0"`
	Moved                 int64              `json:"moved" example:"2"`
	Deferred              int64              `json:"deferred" example:"0"`
	Errors                int64              `json:"errors" example:"0"`
	CancellationRequested bool               `json:"cancellation_requested" example:"false"`
	Problem               *problem.Reference `json:"problem,omitempty"`
}

// RepositoryScanRunListDTO lists recent scans of a Repository.
type RepositoryScanRunListDTO struct {
	Scans []RepositoryScanRunDTO `json:"scans"`
}

// SetupPrimaryRecoveryDTO counts the private state an adoption preserves
// by class: Trash under a hold, Studio records awaiting proof, asset
// sidecars (rating, liked, user tags) kept in place, staging kept for
// export, unknown files kept untouched.
type SetupPrimaryRecoveryDTO struct {
	TrashFiles        int   `json:"trash_files" example:"2"`
	TrashBytes        int64 `json:"trash_bytes" example:"4096"`
	StudioRecords     int   `json:"studio_records" example:"1"`
	AssetSidecarFiles int   `json:"asset_sidecar_files" example:"340"`
	StagingFiles      int   `json:"staging_files" example:"2"`
	UnknownFiles      int   `json:"unknown_files" example:"1"`
	LogFiles          int   `json:"log_files" example:"2"`
	DerivedFiles      int   `json:"derived_files" example:"12"`
	Receipts          int   `json:"receipts" example:"0"`
}

// AdoptPrimaryRepositoryRequestDTO is the explicit adoption of the
// Repository already at the primary target. Every field binds the command
// to the review the administrator saw: the identity, the token, and the
// risks acknowledged for that placement.
type AdoptPrimaryRepositoryRequestDTO struct {
	ExpectedRepositoryID string   `json:"expected_repository_id" minLength:"1" example:"550e8400-e29b-41d4-a716-446655440000"`
	AssessmentToken      string   `json:"assessment_token" minLength:"1" example:"v1.0123456789abcdef"`
	AcknowledgedRisks    []string `json:"acknowledged_risks,omitempty" example:"removable_storage"`
}

// AdoptPrimaryRepositoryResponseDTO returns the adopted Primary Repository,
// the acknowledged risks, and what the adoption preserved. The recovery
// inventory on the Storage page carries every item afterwards.
type AdoptPrimaryRepositoryResponseDTO struct {
	Repository        RepositoryDTO `json:"repository"`
	AcknowledgedRisks []string      `json:"acknowledged_risks"`
	// RecoveryReceiptID names the adopt receipt; empty when the tree carried
	// no private state.
	RecoveryReceiptID string                   `json:"recovery_receipt_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Recovery          *SetupPrimaryRecoveryDTO `json:"recovery,omitempty"`
	LayoutRepaired    []string                 `json:"layout_repaired,omitempty" example:".lumilio"`
	Replayed          bool                     `json:"replayed"`
}

// NativeHostCapabilityDTO tells the Web client whether this Server process has
// an in-process Desktop host that can present a native directory picker.
type NativeHostCapabilityDTO struct {
	Available bool `json:"available"`
}

// CreateHostActionRequestDTO requests one native host storage action.
type CreateHostActionRequestDTO struct {
	Kind              string `json:"kind" enum:"authorize_storage_location,open_repository,locate_storage_location,locate_repository" example:"open_repository"`
	SessionID         string `json:"session_id,omitempty" example:"web-session-4d4d"`
	Purpose           string `json:"purpose,omitempty" example:"Open an existing photo repository"`
	Name              string `json:"name,omitempty" example:"External Archive"`
	StorageLocationID string `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryID      string `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	ExpectedVersion   uint64 `json:"expected_version,omitempty" example:"0"`
	ExpiresInSeconds  int64  `json:"expires_in_seconds,omitempty" example:"600"`
}

// ResolveHostActionRequestDTO answers a review the native task stopped at. A
// confirm_risk resolution acknowledges the storage_risk review by its exact
// risk codes, the same consent shape as the create command; an
// acknowledgement that does not cover every reported code is refused.
type ResolveHostActionRequestDTO struct {
	Resolution        string   `json:"resolution" enum:"update_location,add_separate,confirm_risk" example:"add_separate"`
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty" example:"removable_storage"`
}

// HostActionRefusalDTO is the role-aware policy verdict that withheld a
// native task, with the same action, blocker, and alternative vocabulary as
// the storage/action-unavailable Problem of the HTTP command.
type HostActionRefusalDTO struct {
	Action       string   `json:"action" example:"reconnect" enum:"verify,rename,detach,reconnect"`
	Blockers     []string `json:"blockers,omitempty" example:"primary_protected"`
	Alternatives []string `json:"alternatives,omitempty" example:"default_configuration"`
}

// HostActionConflictDTO is a review the task stopped at: an identity conflict
// with its legal resolutions, or a storage_risk review whose risk_warnings
// are the stable risk codes of the shared storage assessment.
type HostActionConflictDTO struct {
	Type               string   `json:"type" example:"repository_identity" enum:"repository_identity,storage_location_identity,storage_risk"`
	RepositoryID       string   `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	StorageLocationID  string   `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	AllowedResolutions []string `json:"allowed_resolutions,omitempty" example:"add_separate"`
	RiskWarnings       []string `json:"risk_warnings,omitempty" example:"removable_storage"`
}

// HostActionResultDTO is what a native task produced.
type HostActionResultDTO struct {
	RepositoryID      string                 `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	StorageLocationID string                 `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name              string                 `json:"name,omitempty" example:"External Archive"`
	Conflict          *HostActionConflictDTO `json:"conflict,omitempty"`
}

// HostActionDTO intentionally omits both the native-host nonce and the selected
// filesystem path. Those values stay inside the in-process Desktop control
// plane and never enter the shared HTTP contract.
type HostActionDTO struct {
	ID                string               `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RequestID         string               `json:"request_id" example:"web-host-action-4d4d"`
	Kind              string               `json:"kind" example:"open_repository"`
	Actor             string               `json:"actor" example:"web:user:1"`
	Purpose           string               `json:"purpose,omitempty" example:"Open an existing photo repository"`
	Name              string               `json:"name,omitempty" example:"External Archive"`
	StorageLocationID string               `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryID      string               `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	ExpectedVersion   uint64               `json:"expected_version,omitempty"`
	Status            string               `json:"status" example:"pending" enum:"pending,running,needs_decision,succeeded,failed,cancelled,expired"`
	Result            *HostActionResultDTO `json:"result,omitempty"`
	// Problem names why a failed or expired task ended: the typed storage
	// Problem of the refusal when the cause has one, else the generic
	// host-action failure. Refusal carries the policy verdict's blockers.
	Problem     *problem.Reference    `json:"problem,omitempty"`
	Refusal     *HostActionRefusalDTO `json:"refusal,omitempty"`
	ExpiresAt   time.Time             `json:"expires_at"`
	CreatedAt   time.Time             `json:"created_at"`
	UpdatedAt   time.Time             `json:"updated_at"`
	CompletedAt *time.Time            `json:"completed_at,omitempty"`
}

// ToStorageAssessmentDTO projects a Server assessment onto the wire. The
// resolved path and raw observation stay on the Server.
func ToStorageAssessmentDTO(assessment *storage.CreateTargetAssessment) StorageAssessmentDTO {
	risks := storage.RiskCodes(assessment.Risks)
	if risks == nil {
		risks = []string{}
	}
	return StorageAssessmentDTO{
		Token:                assessment.Token,
		Intent:               string(assessment.Intent),
		StorageLocationID:    assessment.StorageLocationID.String(),
		StorageLocationKind:  string(assessment.StorageLocationKind),
		DirectoryName:        assessment.DirectoryName,
		Support:              string(assessment.Assessment.Classification.Support),
		Problem:              string(assessment.Problem()),
		Risks:                risks,
		CanCreate:            assessment.Assessment.Capabilities.ReviewCreate,
		ExistingRepositoryID: assessment.ExistingRepositoryID(),
		MarkerState:          string(assessment.Assessment.Observation.RepositoryMarker.State),
	}
}

// ToSetupPrimaryRecoveryDTO folds a receipt into class counts. Summarized
// classes carry their own counts; every listed item that is neither a
// Studio record nor staging, and every item past the receipt's limit, is
// unknown.
func ToSetupPrimaryRecoveryDTO(receipt storage.RecoveryReceipt, receipts int) *SetupPrimaryRecoveryDTO {
	counts := &SetupPrimaryRecoveryDTO{
		TrashFiles: receipt.Trash.Files, TrashBytes: receipt.Trash.Bytes, AssetSidecarFiles: receipt.AssetSidecars.Files,
		LogFiles: receipt.Logs.Files, DerivedFiles: receipt.Derived.Files, UnknownFiles: receipt.ItemsTruncated, Receipts: receipts,
	}
	for _, item := range receipt.Items {
		switch item.Class {
		case storage.PrivateClassStudio:
			counts.StudioRecords++
		case storage.PrivateClassStaging:
			counts.StagingFiles++
		default:
			counts.UnknownFiles++
		}
	}
	return counts
}
