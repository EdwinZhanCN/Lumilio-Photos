package http

import (
	"time"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
)

// The DTOs of the setup operations, field for field and tag for tag the old
// server's (legacy: server/internal/api/system/setup_types.go,
// settings_types.go:62-66, api/storage/types.go). RepositoryDTO,
// CreateRepositoryResponseDTO and StorageAssessmentDTO are shared with
// storage-svc and come from internal/httpapi/dto.

// SetupStatusDTO reports the durable owner and primary-repository gates. It
// is public, so it carries phase facts only; the administrator's review of
// the Primary Repository target is SetupPrimaryTargetDTO (legacy:
// setup_types.go:10-25).
type SetupStatusDTO struct {
	Initialized                  bool `json:"initialized"`
	AdminInitialized             bool `json:"admin_initialized"`
	PrimaryRepositoryInitialized bool `json:"primary_repository_initialized"`
	// RuntimeState is independent of bootstrap completion. An initialized
	// instance can be degraded while its default Storage Location is offline.
	RuntimeState  string `json:"runtime_state" example:"active"`
	RuntimeReason string `json:"runtime_reason,omitempty" example:"storage_recovery_required"`
	// NextRegistrationRole is the role the next /auth/register will assign
	// ("admin" while no admin exists yet, "user" afterwards).
	NextRegistrationRole string `json:"next_registration_role"`
	// RegistrationOpen says whether /auth/register would admit a new account:
	// always while no account exists yet, afterwards as the administrator set.
	RegistrationOpen bool `json:"registration_open" doc:"Whether a new account can be registered: always while there is none, afterwards as the administrator set."`
}

// RepositoryDefaultsDTO is the wizard's view of the repository defaults
// (legacy: settings_types.go:62-66).
type RepositoryDefaultsDTO struct {
	StorageLocation   string `json:"storage_location" example:"/data/storage"`
	Strategy          string `json:"strategy" example:"date"`
	DuplicateHandling string `json:"duplicate_handling" example:"rename"`
}

// SetupDefaultStorageDTO is what the configured Default Storage Location
// looks like to this catalog: registered or not, and the state of its root
// marker. Path is the configured storage.path (administrator only).
type SetupDefaultStorageDTO struct {
	Path       string `json:"path" example:"/data/storage"`
	Registered bool   `json:"registered"`
	// State names the one condition that decides what setup can do here.
	State       string `json:"state" example:"ready" enum:"ready,offline,path_changed,marker_missing,marker_invalid,marker_unsupported,identity_mismatch,repository_marker,unregistered,unavailable"`
	MarkerState string `json:"marker_state,omitempty" example:"valid" enum:"valid,absent,permission_denied,unknown,corrupt,unsupported_version"`
	Detail      string `json:"detail,omitempty" example:"parse storage location marker: yaml: line 1"`
}

// SetupPrimaryExistingDTO describes the Repository marker already at the
// primary target. No path is exposed.
type SetupPrimaryExistingDTO struct {
	RepositoryID  string     `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name          string     `json:"name,omitempty" example:"Primary Storage"`
	MarkerVersion string     `json:"marker_version,omitempty" example:"1.0"`
	CreatedAt     *time.Time `json:"created_at,omitempty"`
	// RegisteredRole is set when the identity is already registered in this
	// catalog; setup cannot adopt it then.
	RegisteredRole string `json:"registered_role,omitempty" example:"regular" enum:"primary,regular"`
}

// SetupPrimaryRecoveryDTO is the private state an adoption preserves (legacy:
// api/storage/types.go:534-544).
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

// SetupPrimaryReviewDTO is the Server's review of <default>/primary: the
// state, the actions setup may take, the shared assessment with its token
// and risks, and what an adoption would find.
type SetupPrimaryReviewDTO struct {
	State string `json:"state" example:"adoptable" enum:"creatable,adoptable,layout_repairable,registered,nonempty_unmarked,marker_invalid,marker_unsupported,unavailable"`
	// Actions are the legal transitions; fresh_elsewhere is always listed
	// before the Primary Repository exists.
	Actions    httpapi.List[string]     `json:"actions" enum:"create,adopt,fresh_elsewhere"`
	Assessment dto.StorageAssessmentDTO `json:"assessment"`
	// LayoutMissing lists the layout directories an adoption would add.
	LayoutMissing []string                 `json:"layout_missing,omitempty" example:".lumilio"`
	Existing      *SetupPrimaryExistingDTO `json:"existing,omitempty"`
	Recovery      *SetupPrimaryRecoveryDTO `json:"recovery,omitempty"`
}

// SetupPrimaryTargetDTO is the authenticated administrator's setup review.
// Target is absent while the Default Storage Location is not usable (its
// state says why) and once setup is complete.
type SetupPrimaryTargetDTO struct {
	SetupComplete bool `json:"setup_complete"`
	// NativeHost reports a Desktop host: a fresh Default Storage Location is
	// chosen in Desktop Settings and applied; without it the operator edits
	// storage.path in the manifest and restarts.
	NativeHost         bool                   `json:"native_host"`
	RepositoryDefaults RepositoryDefaultsDTO  `json:"repository_defaults"`
	DefaultStorage     SetupDefaultStorageDTO `json:"default_storage"`
	Target             *SetupPrimaryReviewDTO `json:"target,omitempty"`
}

// SetupPrimaryRepositoryRequestDTO creates the Primary Repository during
// authenticated setup. The acknowledgement binds to the assessment token the
// setup status reports for the Default Storage Location's primary target
// (legacy: api/storage/types.go:133-144).
type SetupPrimaryRepositoryRequestDTO struct {
	Name            string `json:"name" minLength:"1" example:"Primary Repository"`
	StorageStrategy string `json:"storage_strategy,omitempty" example:"date"`
	// AssessmentToken and AcknowledgedRisks mirror CreateRepositoryRequestDTO;
	// the token comes from the setup status assessment or a
	// storage/confirmation-required Problem.
	AssessmentToken   string   `json:"assessment_token,omitempty" example:"v1.0123456789abcdef"`
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty" example:"removable_storage"`
}

// AdoptPrimaryRepositoryRequestDTO is the explicit adoption of the
// Repository already at the primary target. Every field binds the command
// to the review the administrator saw: the identity, the token, and the
// risks acknowledged for that placement (legacy: api/storage/types.go:546-554).
type AdoptPrimaryRepositoryRequestDTO struct {
	ExpectedRepositoryID string   `json:"expected_repository_id" minLength:"1" example:"550e8400-e29b-41d4-a716-446655440000"`
	AssessmentToken      string   `json:"assessment_token" minLength:"1" example:"v1.0123456789abcdef"`
	AcknowledgedRisks    []string `json:"acknowledged_risks,omitempty" example:"removable_storage"`
}

// AdoptPrimaryRepositoryResponseDTO returns the adopted Primary Repository,
// the acknowledged risks, and what the adoption preserved (legacy:
// api/storage/types.go:556-568).
type AdoptPrimaryRepositoryResponseDTO struct {
	Repository        dto.RepositoryDTO    `json:"repository"`
	AcknowledgedRisks httpapi.List[string] `json:"acknowledged_risks"`
	// RecoveryReceiptID names the adopt receipt; empty when the tree carried
	// no private state.
	RecoveryReceiptID string                   `json:"recovery_receipt_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Recovery          *SetupPrimaryRecoveryDTO `json:"recovery,omitempty"`
	LayoutRepaired    []string                 `json:"layout_repaired,omitempty" example:".lumilio"`
	Replayed          bool                     `json:"replayed"`
}
