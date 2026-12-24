// Package http is the HTTP edge of the setup unit: the public status of
// first-run setup, the administrator's review of the Primary Repository target
// and the two commands that make the Primary Repository, registered through
// huma as the old server registered them (DESIGN 9.1, amendment 483; legacy:
// server/internal/api/system/setup.go, api/storage/setup.go). huma has already
// checked the body and the gates of gates.tsv; a handler maps its input to the
// operations of internal/setup/ops and the answers to the contract's DTOs and
// Problems.
package http

import (
	"errors"
	"fmt"
	nethttp "net/http"
	"slices"
	"strings"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/setup"
	"lumilio.dev/server/internal/setup/ops"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// Reads is what the Read operations ask, each on the reader of the request's
// own read scope (DESIGN 9.3). Its production value is *ops.Service.
type Reads interface {
	Status(r *catalog.Reader, dl wait.Deadline) (setup.Status, error)
	PrimaryTarget(r *catalog.Reader, dl wait.Deadline) (ops.Target, error)
}

// Writes is what the two commands ask: the readiness the create checks first,
// and the commands.
type Writes interface {
	Ready(dl wait.Deadline) (bool, error)
	CreatePrimary(dl wait.Deadline, req storageops.Request, spec ops.CreateSpec) (ops.Created, error)
	AdoptPrimary(dl wait.Deadline, req storageops.Request, spec ops.AdoptSpec) (ops.Adopted, error)
}

var (
	_ Reads  = (*ops.Service)(nil)
	_ Writes = (*ops.Service)(nil)
)

var setupTags = []string{"setup"}

func documented(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

// Register adds the four operations to api (legacy:
// server/internal/api/system/setup.go:16-56, api/storage/setup.go:35-131).
// Their gates are gates.tsv's.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/setup/status",
		Summary:     "Get system setup status",
		Description: "Report whether the first owner and primary repository have been created. Public and phase-only: it never carries a host path, a marker reading, or a review token; those are the authenticated setup primary target.",
		Tags:        setupTags,
		Access:      httpapi.Read,
		Success:     "Setup status retrieved successfully",
		Problems:    []httpapi.Problem{documented(nethttp.StatusInternalServerError, "Internal server error")},
	}, read(reads, status))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/setup/primary-target",
		Summary:     "Review the Primary Repository setup target",
		Description: "Read-only review for the authenticated administrator while first-run setup has not completed: the configured Default Storage Location and its root marker, and the state of its primary/ folder with the actions setup may take (create, adopt the compatible Repository already there, or start fresh elsewhere), the risks to acknowledge, the token those acknowledgements bind to, and the private state an adoption would preserve. Nothing is written. Once setup is complete only setup_complete is reported.",
		Tags:        setupTags,
		Access:      httpapi.Read,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusForbidden, "Forbidden"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, read(reads, primaryTarget))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/setup/primary-repository",
		Summary:     "Create primary repository during setup",
		Description: "Create the single primary repository when first-run setup has not completed. Returns 409 once setup is complete.",
		Tags:        setupTags,
		Access:      httpapi.Write,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusConflict, "Setup already completed, Repository conflict, or typed storage refusal"),
		},
	}, write(writes, createPrimary))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/setup/primary-repository/adopt",
		Summary:     "Adopt the existing Primary Repository during setup",
		Description: "Explicitly register the compatible, unregistered Repository found at the Default Storage Location's primary/ folder as this catalog's Primary Repository, keeping its identity and originals. The command binds to the setup primary target review: the expected Repository identity, the assessment token, and every reported risk acknowledged. Private state (Trash, Studio records, asset sidecars, unfinished uploads, interrupted writes, unknown files) is preserved by class under a recovery receipt; the initial scan restores each Asset's rating, liked flag, and user tags from its asset sidecar on proven content, while Albums, People, Events, and share links return only from a catalog backup. A missing layout is completed with empty directories only. Returns 409 once setup is complete, when the target is not adoptable, or with a typed storage refusal.",
		Tags:        setupTags,
		Access:      httpapi.Write,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusForbidden, "Forbidden"),
			documented(nethttp.StatusConflict, "Setup already completed, target not adoptable, layout obstructed, Repository conflict, or typed storage refusal"),
		},
	}, write(writes, adoptPrimary))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// SetupStatusOutput is the public status (legacy: system/setup.go:12).
type SetupStatusOutput struct{ Body SetupStatusDTO }

// SetupPrimaryTargetOutput is the administrator's review (legacy:
// system/setup.go:14).
type SetupPrimaryTargetOutput struct{ Body SetupPrimaryTargetDTO }

// SetupPrimaryInput creates the Primary Repository (legacy:
// storage/setup.go:17-20).
type SetupPrimaryInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           SetupPrimaryRepositoryRequestDTO
}

// CreateRepositoryOutput is the created Primary Repository under its key
// (legacy: storage/repositories.go:27-30).
type CreateRepositoryOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           dto.CreateRepositoryResponseDTO
}

// AdoptPrimaryInput adopts the Repository at the primary target (legacy:
// storage/setup.go:22-25).
type AdoptPrimaryInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           AdoptPrimaryRepositoryRequestDTO
}

// AdoptPrimaryOutput is the adopted Primary Repository under its key (legacy:
// storage/setup.go:27-30).
type AdoptPrimaryOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           AdoptPrimaryRepositoryResponseDTO
}

func status(reads Reads, c *httpapi.Call, _ *struct{}) (*SetupStatusOutput, error) {
	st, err := reads.Status(c.Read.Reader, c.Deadline(wait.ReadSnapshot))
	if err != nil {
		return nil, err
	}
	return &SetupStatusOutput{Body: SetupStatusDTO{
		Initialized: st.Initialized, AdminInitialized: st.AdminInitialized, PrimaryRepositoryInitialized: st.PrimaryRepositoryInitialized,
		RuntimeState: st.RuntimeState, RuntimeReason: st.RuntimeReason, NextRegistrationRole: st.NextRegistrationRole,
		RegistrationOpen: st.RegistrationOpen,
	}}, nil
}

func riskCodes(rs []policy.Risk) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, string(r))
	}
	return out
}

func assessmentDTO(a storageops.Assessed) dto.StorageAssessmentDTO {
	return dto.StorageAssessmentDTO{
		Token: a.Token, Intent: string(a.Intent), StorageLocationID: a.Location.String(), StorageLocationKind: a.LocationKind,
		DirectoryName: a.Directory, Support: string(a.Class.Support), Problem: string(a.Class.Problem), Risks: riskCodes(a.Risks),
		CanCreate: a.Class.CanCreate, ExistingRepositoryID: a.ExistingID(), MarkerState: a.Facts.RepoMarker.State,
	}
}

// recoveryDTO is the counts of a receipt (legacy: ToSetupPrimaryRecoveryDTO):
// the items of the classes the old counts named, every other item and every
// truncated one unknown.
func recoveryDTO(rc repofs.Receipt, receipts int) *SetupPrimaryRecoveryDTO {
	d := &SetupPrimaryRecoveryDTO{
		TrashFiles: rc.Trash.Files, TrashBytes: rc.Trash.Bytes, AssetSidecarFiles: rc.AssetSidecars.Files,
		LogFiles: rc.Logs.Files, DerivedFiles: rc.Derived.Files, UnknownFiles: rc.ItemsTruncated, Receipts: receipts,
	}
	for _, it := range rc.Items {
		switch it.Class {
		case repofs.ClassItemStudio:
			d.StudioRecords++
		case repofs.ClassItemStaging:
			d.StagingFiles++
		case repofs.ClassItemTrash, repofs.ClassItemAssetSidecars, repofs.ClassItemTemp, repofs.ClassItemLogs, repofs.ClassItemDerived, repofs.ClassItemUnknown:
			d.UnknownFiles++
		default:
			d.UnknownFiles++
		}
	}
	return d
}

func reviewDTO(rv *ops.Review) *SetupPrimaryReviewDTO {
	out := &SetupPrimaryReviewDTO{
		State: string(rv.State), Actions: append([]string{}, rv.Actions...), Assessment: assessmentDTO(rv.Assessed),
		LayoutMissing: append([]string(nil), rv.LayoutMissing...),
	}
	if ex := rv.Existing; ex != nil {
		d := &SetupPrimaryExistingDTO{RepositoryID: ex.RepositoryID, Name: ex.Name, MarkerVersion: ex.MarkerVersion}
		if ex.RegisteredRole != "" {
			d.RegisteredRole = string(ex.RegisteredRole)
		}
		if !ex.CreatedAt.IsZero() {
			t := ex.CreatedAt
			d.CreatedAt = &t
		}
		out.Existing = d
	}
	if rv.Recovery != nil {
		out.Recovery = recoveryDTO(rv.Recovery.Receipt, rv.Recovery.Receipts)
	}
	return out
}

func primaryTarget(reads Reads, c *httpapi.Call, _ *struct{}) (*SetupPrimaryTargetOutput, error) {
	t, err := reads.PrimaryTarget(c.Read.Reader, c.Deadline(wait.Lease))
	if err != nil {
		return nil, err
	}
	out := SetupPrimaryTargetDTO{
		SetupComplete: t.SetupComplete,
		// TODO(port): a Desktop host is not part of this build.
		NativeHost: false,
		RepositoryDefaults: RepositoryDefaultsDTO{
			StorageLocation: t.Defaults.StorageLocation, Strategy: t.Defaults.Strategy, DuplicateHandling: t.Defaults.DuplicateHandling,
		},
		DefaultStorage: SetupDefaultStorageDTO{
			Path: t.DefaultStorage.ConfiguredPath, Registered: t.DefaultStorage.Registered, State: string(t.DefaultStorage.State),
			MarkerState: t.DefaultStorage.MarkerState, Detail: t.DefaultStorage.Detail,
		},
	}
	if t.Review != nil {
		out.Target = reviewDTO(t.Review)
	}
	return &SetupPrimaryTargetOutput{Body: out}, nil
}

// headerKey is the Idempotency-Key a journaled command runs under: the
// client's, or a fresh one (legacy: storage.go:103-108).
func headerKey(header string) string {
	if k := strings.TrimSpace(header); k != "" {
		return k
	}
	return id.Random().New().String()
}

// requestOf is the journal identity of a setup command: the signed-in
// administrator, or the setup itself (legacy: actor(ctx, "web:setup")).
func requestOf(c *httpapi.Call, key string) storageops.Request {
	req := storageops.Request{RequestID: key, Actor: "web:setup"}
	if c.Principal != nil && c.Principal.IsAdmin() {
		uid := int64(c.Principal.User)
		req.Actor, req.ActorUserID = fmt.Sprintf("web:user:%d", uid), &uid
	}
	return req
}

// keyed answers a journaled command's refusal with the Idempotency-Key it ran
// under, as its success is.
func keyed(c *httpapi.Call, key string, err error) error {
	c.W.Header().Set("Idempotency-Key", key)
	return err
}

func repositoryDTO(r store.Repo) dto.RepositoryDTO {
	cfg := storageops.DecodeConfig(r.Config)
	activity, _ := r.Activity.Columns()
	out := dto.RepositoryDTO{
		ID: r.ID.String(), Name: r.Name, Path: r.Path, Role: string(r.Role), IsPrimary: r.Role == storage.RolePrimary,
		StorageLocationID: r.Location.String(), Reachability: string(r.Reachability), Activity: activity,
		StorageStrategy: cfg.StorageStrategy, LocalSettings: dto.RepositoryLocalSettings{HandleDuplicateFilenames: cfg.LocalSettings.HandleDuplicateFilenames},
	}
	if r.DefaultOwner != nil {
		v := int32(*r.DefaultOwner)
		out.DefaultOwnerID = &v
	}
	return out
}

// The strategies a new Repository may use (legacy: storageStrategies).
var storageStrategies = []string{"date", "flat", "cas"}

func createPrimary(writes Writes, c *httpapi.Call, in *SetupPrimaryInput) (*CreateRepositoryOutput, error) {
	body := in.Body
	// Only an administrator sets the Primary Repository (amendment 567, B5, a
	// deliberate fix of the old server, which let any signed-in user do it). The
	// gate stays the old registration's `User`, so an anonymous caller is still
	// the gate's 401 and a body huma refuses still its 400; this refusal comes
	// before the readiness check, so a plain user after setup is 403, not 409.
	// The answer is the `Admin` guard's, as `.../adopt` and `primary-target` give.
	// TODO(port): amendment 567: the contract lists 200 and 409 only for this
	// operation; no Problems entry is added for the 403.
	if c.Principal == nil || !c.Principal.IsAdmin() {
		return nil, problem.Refuse(problem.AuthPermissionDenied, errors.New("admin access required"))
	}
	// The readiness check comes next, before any validation of the handler:
	// once setup is complete the answer is the 409 (legacy: storage/setup.go:47-56).
	ready, err := writes.Ready(c.Deadline(wait.ReadSnapshot))
	if err != nil {
		return nil, err
	}
	if ready {
		return nil, problem.Refuse(problem.AboutConflict, storage.ErrPrimaryRepositoryExists)
	}
	if body.StorageStrategy != "" && !slices.Contains(storageStrategies, body.StorageStrategy) {
		return nil, httpapi.BadRequest(fmt.Errorf("storage_strategy must be one of %s", strings.Join(storageStrategies, ", ")))
	}
	if err := storageops.ValidateName(body.Name); err != nil {
		return nil, httpapi.BadRequest(err)
	}
	key := headerKey(in.IdempotencyKey)
	got, err := writes.CreatePrimary(c.Deadline(wait.Lease), requestOf(c, key), ops.CreateSpec{
		Name: body.Name, Strategy: body.StorageStrategy,
		Consent: storageops.Consent{Token: body.AssessmentToken, Acknowledged: body.AcknowledgedRisks},
	})
	if err != nil {
		if errors.Is(err, storage.ErrPrimaryRepositoryExists) || errors.Is(err, setup.ErrAdminRequired) {
			return nil, keyed(c, key, problem.Refuse(problem.AboutConflict, err))
		}
		return nil, keyed(c, key, createFailure(err))
	}
	resp := dto.CreateRepositoryResponseDTO{Repository: repositoryDTO(got.Repository)}
	if len(got.Acknowledged) > 0 {
		resp.AcknowledgedRisks = riskCodes(got.Acknowledged)
	}
	return &CreateRepositoryOutput{IdempotencyKey: key, Body: resp}, nil
}

func adoptPrimary(writes Writes, c *httpapi.Call, in *AdoptPrimaryInput) (*AdoptPrimaryOutput, error) {
	// No readiness short-circuit here: the journaled command answers a retry of
	// a completed adoption with its result (Idempotency-Key), and refuses any
	// new adoption once the primary exists.
	if c.Principal == nil || !c.Principal.IsAdmin() {
		return nil, problem.Refuse(problem.AuthPermissionDenied, ops.ErrAdminRequired)
	}
	key := headerKey(in.IdempotencyKey)
	got, err := writes.AdoptPrimary(c.Deadline(wait.Lease), requestOf(c, key), ops.AdoptSpec{
		ExpectedRepositoryID: in.Body.ExpectedRepositoryID,
		Consent:              storageops.Consent{Token: in.Body.AssessmentToken, Acknowledged: in.Body.AcknowledgedRisks},
	})
	if err != nil {
		return nil, keyed(c, key, adoptFailure(err))
	}
	resp := AdoptPrimaryRepositoryResponseDTO{
		Repository: repositoryDTO(got.Repository), AcknowledgedRisks: riskCodes(got.Acknowledged),
		RecoveryReceiptID: got.ReceiptID, LayoutRepaired: append([]string(nil), got.LayoutRepaired...), Replayed: got.Replayed,
	}
	if got.Receipt != nil {
		resp.Recovery = recoveryDTO(*got.Receipt, 0)
	}
	return &AdoptPrimaryOutput{IdempotencyKey: key, Body: resp}, nil
}
