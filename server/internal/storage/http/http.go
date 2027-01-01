// Package http is the HTTP edge of the storage service unit: the operations of
// the Storage page that this unit serves, the candidates, the repository
// commands, the locations, the audit, the diagnostics and the recovery
// inventory, registered through huma as the old server registered them
// (DESIGN 9.1, amendment 483; legacy: server/internal/api/storage/*.go). huma
// has already checked the path, the parameters, the body against the
// registered types and the gates (User, Admin and Initialized, or User and
// Admin for the create commands which first-run setup uses); a handler maps
// its input to the operations of internal/storage/ops and the answers to the
// contract's DTOs and Problems.
//
// The package also holds the host-action operations of storage-host-actions
// (host_actions.go), registered the same way.
package http

import (
	"errors"
	"fmt"
	"io"
	nethttp "net/http"
	"strings"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// Reads is what the Read operations ask: the lists and views on the reader
// of the request's own read scope, and the recovery inventory and export,
// which the old server read under the Repository's lease (DESIGN 9.3). Its
// production value is *ops.Service, a counted site of 9.3 (U21).
type Reads interface {
	Targets(r *catalog.Reader, dl wait.Deadline) ([]ops.Target, error)
	View(r *catalog.Reader, dl wait.Deadline) (ops.View, error)
	Audit(r *catalog.Reader, dl wait.Deadline, f store.Filter) ([]storage.AuditRecord, error)
	Candidates(r *catalog.Reader, dl wait.Deadline) ([]ops.Candidate, error)
	Diagnostics(r *catalog.Reader, dl wait.Deadline, redact bool) ([]ops.Diagnostic, error)
	Inventory(dl wait.Deadline, rid id.ID) (ops.Inventory, error)
	ExportItem(dl wait.Deadline, rid id.ID, itemID string, begin func(it ops.RecoveryItem) (io.Writer, error)) error
	Now() time.Time
}

// Writes is what the Write operations ask: the previews (POST in the
// contract, so they take no reader and read on the generation's own), the
// assessment and the commands.
type Writes interface {
	LocationDetachImpact(r *catalog.Reader, dl wait.Deadline, lid id.ID) (ops.LocationImpact, error)
	RepositoryDetachImpact(r *catalog.Reader, dl wait.Deadline, rid id.ID) (ops.RepositoryImpact, error)
	DetachLocation(dl wait.Deadline, req ops.Request, lid id.ID) error
	DetachRepository(dl wait.Deadline, req ops.Request, rid id.ID, confirmationName string) (ops.Receipt, error)
	Rename(dl wait.Deadline, req ops.Request, rid id.ID, name string) (ops.Renamed, error)
	Assess(dl wait.Deadline, intent policy.Intent, lid id.ID, directory string) (ops.Assessed, error)
	CreateRepository(dl wait.Deadline, req ops.Request, spec ops.CreateSpec) (ops.Created, error)
	OpenCandidate(dl wait.Deadline, req ops.Request, directory string, c ops.Consent) (ops.Registered, error)
	ResolveCandidate(dl wait.Deadline, req ops.Request, directory, resolution string, c ops.Consent) (ops.Registered, error)
	DeleteItem(dl wait.Deadline, req ops.Request, rid id.ID, itemID string) (ops.RecoveryItem, error)
}

var (
	_ Reads  = (*ops.Service)(nil)
	_ Writes = (*ops.Service)(nil)
)

var (
	storageTags = []string{"storage"}
	repoTags    = []string{"repositories"}
)

func documented(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

// Register adds the storage operations of this unit to api (legacy:
// server/internal/api/storage/{view,repositories,locations,candidates,
// diagnostics,recovery}.go). Their gates are gates.tsv's.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	registerView(api, reads)
	registerRepositories(api, writes)
	registerLocations(api, writes)
	registerCandidates(api, reads, writes)
	registerDiagnostics(api, reads)
	registerRecovery(api, reads, writes)
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// legacy: server/internal/api/storage/view.go:26-75.
func registerView(api *httpapi.API, reads Reads) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/storage/targets",
		Summary:     "List storage targets",
		Description: "Return repository selectors with read and upload admission. Omits paths, Storage Locations, capacity, and verification.",
		Tags:        storageTags,
		Access:      httpapi.Read,
		Problems:    []httpapi.Problem{documented(nethttp.StatusUnauthorized, "Unauthorized")},
	}, read(reads, targets))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/storage/view",
		Summary:     "Get admin storage view",
		Description: "Return Storage Locations, repositories, and capacity groups for administration.",
		Tags:        storageTags,
		Access:      httpapi.Read,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusForbidden, "Forbidden"),
		},
	}, read(reads, storageView))
}

// legacy: server/internal/api/storage/repositories.go:61-234.
func registerRepositories(api *httpapi.API, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/storage/repositories",
		Summary:     "Create repository",
		Description: "Create a repository in an explicit direct-child storage folder below a registered Storage Location. Empty storage_location_id selects the configured default. Existing .lumiliorepo targets are returned as structured recovery facts and are never opened implicitly.",
		Tags:        repoTags,
		Access:      httpapi.Write,
		Success:     "Repository created successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusForbidden, "Forbidden"),
			documented(nethttp.StatusConflict, "Repository conflict or typed storage refusal (confirmation required, stale assessment, unsupported filesystem, not a mounted volume, observation unknown, permission denied, materialization required)"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, createRepository))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/storage/assessments",
		Summary:     "Assess a Repository create target",
		Description: "Read-only review of the direct-child folder a create command would use below a registered Storage Location: support, typed refusal, the risks the administrator must acknowledge, and the token those acknowledgements are bound to. Capacity changes keep the token valid; a changed mount, marker, or risk set invalidates it. No path is accepted or returned.",
		Tags:        repoTags,
		Access:      httpapi.Write,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusForbidden, "Forbidden"),
			documented(nethttp.StatusConflict, "Storage Location or storage folder conflict"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, assess))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/storage/repositories/{id}/rename",
		Summary:     "Rename repository",
		Description: "Change the display name without changing identity, path, storage strategy, duplicate handling, owner, role, or root.",
		Tags:        repoTags,
		Access:      httpapi.Write,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Bad Request"),
			documented(nethttp.StatusNotFound, "Not Found"),
			documented(nethttp.StatusConflict, "Action withheld by the role-aware policy, Repository busy, ownership held elsewhere, identity mismatch, or a reused Idempotency-Key with another payload"),
		},
	}, write(writes, rename))
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodPost,
		Path:    "/api/v1/storage/repositories/{id}/detach-impact",
		Summary: "Preview repository detach impact",
		Tags:    storageTags,
		Access:  httpapi.Write,
	}, write(writes, repositoryImpact))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/storage/repositories/{id}/detach",
		Summary:     "Detach repository registration",
		Description: "Remove a non-primary repository registration after an exact repository-name confirmation. Original media remains on disk.",
		Tags:        storageTags,
		Access:      httpapi.Write,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Bad Request"),
			documented(nethttp.StatusNotFound, "Not Found"),
			documented(nethttp.StatusConflict, "Action withheld by the role-aware policy (the Primary is protected), Repository busy, or a reused Idempotency-Key with another payload"),
		},
	}, write(writes, detachRepository))
}

// legacy: server/internal/api/storage/locations.go:34-89.
func registerLocations(api *httpapi.API, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodPost,
		Path:    "/api/v1/storage/locations/{id}/detach-impact",
		Summary: "Preview Storage Location detach impact",
		Tags:    storageTags,
		Access:  httpapi.Write,
	}, write(writes, locationImpact))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/storage/locations/{id}/detach",
		Summary:     "Detach Storage Location registration",
		Description: "Remove an empty, idle external Storage Location from Lumilio. Original files are preserved.",
		Tags:        storageTags,
		Access:      httpapi.Write,
	}, write(writes, detachLocation))
}

// legacy: server/internal/api/storage/diagnostics.go:40-93.
func registerDiagnostics(api *httpapi.API, reads Reads) {
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodGet,
		Path:    "/api/v1/storage/diagnostics",
		Summary: "Get Storage Location and repository diagnostics",
		Tags:    repoTags,
		Access:  httpapi.Read,
	}, read(reads, diagnostics))
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodGet,
		Path:    "/api/v1/storage/support-bundle",
		Summary: "Download a path-redacted storage support bundle",
		Tags:    repoTags,
		Access:  httpapi.Read,
	}, read(reads, supportBundle))
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodGet,
		Path:    "/api/v1/storage/audit",
		Summary: "List repository lifecycle audit events",
		Tags:    repoTags,
		Access:  httpapi.Read,
	}, read(reads, audit))
}

// RepositoryPathInput names a Repository (legacy: repositories.go:18-20).
type RepositoryPathInput struct {
	ID string `path:"id" doc:"Repository UUID"`
}

// LocationPathInput names a Storage Location (legacy: locations.go:16-18).
type LocationPathInput struct {
	ID string `path:"id" doc:"Storage Location UUID"`
}

// TargetsOutput is the selector (legacy: view.go:21).
type TargetsOutput struct{ Body StorageTargetsResponseDTO }

// ViewOutput is the administrator view (legacy: view.go:23).
type ViewOutput struct{ Body StorageViewResponseDTO }

// AuditInput pages the lifecycle audit (legacy: diagnostics.go:21-27). The
// journal clamps the page: a limit outside 1-200 is 100.
type AuditInput struct {
	Limit      int64  `query:"limit" default:"100" doc:"Maximum events (1-200)"`
	Offset     int64  `query:"offset" default:"0" doc:"Pagination offset"`
	TargetType string `query:"target_type" doc:"Only events about this target type"`
	TargetID   string `query:"target_id" doc:"Only events about this target"`
}

// AuditOutput is one page of events (legacy: diagnostics.go:29-31).
type AuditOutput struct {
	Body ListLifecycleAuditEventsResponseDTO
}

// DiagnosticsOutput lists the diagnostics (legacy: diagnostics.go:33).
type DiagnosticsOutput struct{ Body StorageDiagnosticsResponseDTO }

// SupportBundleOutput is the redacted bundle as an attachment (legacy:
// diagnostics.go:35-38).
type SupportBundleOutput struct {
	ContentDisposition string `header:"Content-Disposition"`
	Body               StorageSupportBundleDTO
}

// LocationImpactOutput is a Location detach preview (legacy: locations.go:25-27).
type LocationImpactOutput struct {
	Body StorageLocationRemovalImpactDTO
}

// RepositoryImpactOutput is a Repository detach preview (legacy:
// repositories.go:47).
type RepositoryImpactOutput struct{ Body RepositoryRemovalImpactDTO }

// RenameInput renames a Repository (legacy: repositories.go:36-40).
type RenameInput struct {
	ID             string `path:"id" doc:"Repository UUID"`
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           RenameRepositoryRequestDTO
}

// RenameOutput is the renamed Repository under its key (legacy:
// repositories.go:42-45).
type RenameOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           RenameRepositoryResponseDTO
}

// DetachRepositoryInput detaches a Repository (legacy: repositories.go:49-53).
type DetachRepositoryInput struct {
	ID             string `path:"id" doc:"Repository UUID"`
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           RemoveRepositoryRequestDTO
}

// DetachRepositoryOutput is the detach receipt under its key (legacy:
// repositories.go:55-58).
type DetachRepositoryOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           DetachRepositoryResponseDTO
}

// DetachLocationInput detaches a Storage Location (legacy: locations.go:20-23).
type DetachLocationInput struct {
	ID             string `path:"id" doc:"Storage Location UUID"`
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
}

// DetachLocationOutput confirms a Location detach under its key (legacy:
// locations.go:29-32).
type DetachLocationOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           dto.SuccessResponse
}

// pathID parses an {id} segment without choosing the answer to a malformed
// one: the legacy handlers answered each operation differently.
func pathID(raw string) (id.ID, error) {
	return id.Parse(strings.TrimSpace(raw))
}

// parseID parses an {id} segment; a malformed one is a bad request (legacy:
// parseRepositoryID).
func parseID(raw string) (id.ID, error) {
	v, err := pathID(raw)
	if err != nil {
		return id.ID{}, httpapi.BadRequest(err)
	}
	return v, nil
}

func decisionDTO(d storage.Decision) AdmissionDecisionDTO {
	reasons := make(httpapi.List[string], 0, len(d.Reasons))
	for _, r := range d.Reasons {
		reasons = append(reasons, string(r))
	}
	return AdmissionDecisionDTO{Allowed: d.Allowed, Reasons: reasons}
}

func roleName(r storage.RoleState) string {
	if r == storage.RolePrimary {
		return "primary"
	}
	return "regular"
}

func targets(reads Reads, c *httpapi.Call, _ *struct{}) (*TargetsOutput, error) {
	ts, err := reads.Targets(c.Read.Reader, c.Deadline(wait.ReadSnapshot))
	if err != nil {
		return nil, err
	}
	out := make(httpapi.List[StorageTargetDTO], 0, len(ts))
	for _, t := range ts {
		out = append(out, StorageTargetDTO{ID: t.ID.String(), Name: t.Name, Role: roleName(t.Role), Read: decisionDTO(t.Read), Upload: decisionDTO(t.Upload)})
	}
	return &TargetsOutput{Body: StorageTargetsResponseDTO{Targets: out}}, nil
}

func blockDTO(action string, blockers, alternatives []string) RepositoryActionBlockDTO {
	return RepositoryActionBlockDTO{Action: action, Blockers: blockers, Alternatives: alternatives}
}

// repositoryActions splits the role-aware policy into the admitted action codes
// and the explained withheld ones; both lists are always present so the Web
// never confuses "no actions" with "actions unknown".
func repositoryActions(p policy.Policy) (httpapi.List[string], httpapi.List[RepositoryActionBlockDTO]) {
	actions, blocked := httpapi.List[string]{}, httpapi.List[RepositoryActionBlockDTO]{}
	for _, v := range p.Verdicts {
		if v.Allowed() {
			actions = append(actions, string(v.Action))
			continue
		}
		blocked = append(blocked, blockDTO(string(v.Action), policy.Codes(v.Blockers), policy.Codes(v.Alternatives)))
	}
	return actions, blocked
}

func locationActions(p policy.LocationPolicy) (httpapi.List[string], httpapi.List[RepositoryActionBlockDTO]) {
	actions, blocked := httpapi.List[string]{}, httpapi.List[RepositoryActionBlockDTO]{}
	for _, v := range p.Verdicts {
		if v.Allowed() {
			actions = append(actions, string(v.Action))
			continue
		}
		blocked = append(blocked, blockDTO(string(v.Action), policy.Codes(v.Blockers), policy.Codes(v.Alternatives)))
	}
	return actions, blocked
}

func storageView(reads Reads, c *httpapi.Call, _ *struct{}) (*ViewOutput, error) {
	v, err := reads.View(c.Read.Reader, c.Deadline(wait.ReadSnapshot))
	if err != nil {
		return nil, err
	}
	out := StorageViewResponseDTO{
		StorageLocations: make(httpapi.List[StorageLocationViewDTO], 0, len(v.Locations)),
		Repositories:     make(httpapi.List[StorageRepositoryViewDTO], 0, len(v.Repositories)),
		CapacityGroups:   make(httpapi.List[StorageCapacityGroupDTO], 0, len(v.Groups)),
		ObservedAt:       v.ObservedAt,
	}
	for _, l := range v.Locations {
		a, u := locationActions(l.Policy)
		out.StorageLocations = append(out.StorageLocations, StorageLocationViewDTO{
			ID: l.Impact.Location.ID.String(), Name: l.Impact.Location.Name, Kind: string(l.Impact.Location.Kind),
			Path: l.Impact.Location.Path, Reachability: string(l.Impact.Location.Status), CapacityGroupID: l.GroupID,
			CanRemove: l.Impact.CanRemove, BlockingReason: l.Impact.BlockingReason, FilesPreserved: l.Impact.FilesPreserved,
			RepositoryCount: l.Impact.RepositoryCount, Actions: a, UnavailableActions: u,
		})
	}
	for _, r := range v.Repositories {
		a, u := repositoryActions(r.Policy)
		activity, pause := r.Repository.Activity.Columns()
		assets := r.Counts.Assets
		row := StorageRepositoryViewDTO{
			ID: r.Repository.ID.String(), Name: r.Repository.Name, Role: roleName(r.Repository.Role),
			StorageLocationID: r.Repository.Location.String(), MountPath: r.Path.MountPath, Filesystem: r.Path.Filesystem,
			Reachability: string(r.Repository.Reachability), WritePolicy: StorageRepositoryWritePolicyDTO{Activity: activity, PauseReason: pause},
			Activity: activity, MissingCount: r.Counts.Missing, TrashCount: r.Counts.Trash, TrashBytes: r.Counts.TrashBytes,
			TrashHeldCount: r.Counts.TrashHeld, RecoveryItemCount: r.RecoveryItemCount, AssetCount: &assets,
			Actions: a, UnavailableActions: u,
		}
		if r.GroupID != "" {
			g := r.GroupID
			row.CapacityGroupID = &g
		}
		row.LastScanAt = r.LastScanAt
		if r.Verification != nil {
			row.Verification = &StorageRepositoryVerificationSummaryDTO{OperationID: r.Verification.OperationID, Status: r.Verification.Status, Mode: r.Verification.Mode}
		}
		out.Repositories = append(out.Repositories, row)
	}
	for _, g := range v.Groups {
		out.CapacityGroups = append(out.CapacityGroups, StorageCapacityGroupDTO{ID: g.ID, GroupingKnown: g.GroupingKnown, CapacityKnown: g.CapacityKnown, TotalBytes: g.TotalBytes, AvailableBytes: g.AvailableBytes})
	}
	return &ViewOutput{Body: out}, nil
}

func auditDTOs(rs []storage.AuditRecord, redact bool) httpapi.List[LifecycleAuditEventDTO] {
	out := make(httpapi.List[LifecycleAuditEventDTO], 0, len(rs))
	for _, r := range rs {
		oldPath, newPath, details, actorName := r.OldPath, r.NewPath, r.DetailsJSON, r.ActorName
		if redact {
			// A bundle leaves the instance: no person is named in it.
			actorName = ""
			oldPath, newPath, details = ops.RedactPath(oldPath), ops.RedactPath(newPath), ops.RedactDetails(details)
		}
		var actorUser *int32
		if r.ActorUserID != nil {
			v := int32(*r.ActorUserID)
			actorUser = &v
		}
		out = append(out, LifecycleAuditEventDTO{
			EventID: r.EventID, OccurredAt: r.OccurredAt, Actor: r.Actor, ActorUserID: actorUser, ActorName: actorName,
			HostInstanceID: r.HostInstanceID, RequestID: r.RequestID, OperationID: r.OperationID,
			Action: r.Action, TargetType: r.TargetType, TargetID: r.TargetID, TargetName: r.TargetName, Source: r.Source,
			ConfirmationType: r.ConfirmationType, OldPath: oldPath, NewPath: newPath,
			Result: r.Result, FailureStage: r.FailureStage, Details: details,
		})
	}
	return out
}

func audit(reads Reads, c *httpapi.Call, in *AuditInput) (*AuditOutput, error) {
	events, err := reads.Audit(c.Read.Reader, c.Deadline(wait.ReadSnapshot), store.Filter{TargetType: in.TargetType, TargetID: in.TargetID, Limit: in.Limit, Offset: in.Offset})
	if err != nil {
		return nil, httpapi.BadRequest(err)
	}
	return &AuditOutput{Body: ListLifecycleAuditEventsResponseDTO{Events: auditDTOs(events, false)}}, nil
}

func diagnosticDTOs(ds []ops.Diagnostic) httpapi.List[StorageDiagnosticDTO] {
	out := make(httpapi.List[StorageDiagnosticDTO], 0, len(ds))
	for _, d := range ds {
		out = append(out, StorageDiagnosticDTO{
			TargetType: d.TargetType, TargetID: d.TargetID, ParentTargetID: d.ParentTargetID, Name: d.Name, Kind: d.Kind, Role: d.Role,
			Path: d.Path, CanonicalPath: d.CanonicalPath, Reachability: d.Reachability, Writable: d.Info.Writable,
			CapacityKnown: d.Info.CapacityKnown, TotalBytes: d.Info.TotalBytes, AvailableBytes: d.Info.AvailableBytes,
			SafetyMarginBytes: d.SafetyMargin, WritableBudgetBytes: d.WritableBudget, Filesystem: d.Info.Filesystem,
			MountID: d.Info.MountID, MountSource: d.Info.MountSource, Device: d.Info.Device, Inode: d.Info.Inode,
			EffectiveUID: d.Info.EffectiveUID, EffectiveGID: d.Info.EffectiveGID,
			CaseBehaviorKnown: d.Info.CaseBehaviorKnown, CaseSensitive: d.Info.CaseSensitive,
			LockHolder: d.LockHolder, LastCoordination: d.LastCoordination, MarkerUUID: d.MarkerUUID,
			MountFingerprint: d.Info.MountFingerprint, RegisteredMountFingerprint: d.RegisteredMountFingerprint,
			MountFingerprintChanged: d.MountFingerprintChanged, NetworkFilesystem: d.Info.NetworkFilesystem,
			RemovableLikely: d.Info.RemovableLikely, CloudSyncProvider: d.Info.CloudSyncProvider,
		})
	}
	return out
}

func diagnostics(reads Reads, c *httpapi.Call, _ *struct{}) (*DiagnosticsOutput, error) {
	ds, err := reads.Diagnostics(c.Read.Reader, c.Deadline(wait.ReadSnapshot), false)
	if err != nil {
		return nil, err
	}
	return &DiagnosticsOutput{Body: StorageDiagnosticsResponseDTO{GeneratedAt: reads.Now().UTC(), Items: diagnosticDTOs(ds)}}, nil
}

func supportBundle(reads Reads, c *httpapi.Call, _ *struct{}) (*SupportBundleOutput, error) {
	dl := c.Deadline(wait.ReadSnapshot)
	ds, err := reads.Diagnostics(c.Read.Reader, dl, true)
	if err != nil {
		return nil, err
	}
	events, err := reads.Audit(c.Read.Reader, dl, store.Filter{Limit: 200})
	if err != nil {
		return nil, err
	}
	return &SupportBundleOutput{
		ContentDisposition: `attachment; filename="lumilio-storage-support.json"`,
		Body:               StorageSupportBundleDTO{GeneratedAt: reads.Now().UTC(), PathsRedacted: true, Diagnostics: diagnosticDTOs(ds), AuditEvents: auditDTOs(events, true)},
	}, nil
}

func locationImpact(writes Writes, c *httpapi.Call, in *LocationPathInput) (*LocationImpactOutput, error) {
	lid, err := pathID(in.ID)
	if err != nil {
		// No Storage Location has a malformed id, as the Repository previews
		// answer.
		return nil, problem.Refuse(problem.AboutNotFound, err)
	}
	imp, err := writes.LocationDetachImpact(nil, c.Deadline(wait.ReadSnapshot), lid)
	if err != nil {
		if errors.Is(err, storage.ErrStorageLocationNotFound) {
			return nil, problem.Refuse(problem.AboutNotFound, err)
		}
		return nil, err
	}
	return &LocationImpactOutput{Body: StorageLocationRemovalImpactDTO{
		StorageLocationID: imp.Location.ID.String(), StorageLocationName: imp.Location.Name, Kind: string(imp.Location.Kind),
		RepositoryCount: imp.RepositoryCount, ActiveOperationCount: imp.ActiveOps, CanRemove: imp.CanRemove,
		BlockingReason: imp.BlockingReason, FilesPreserved: imp.FilesPreserved,
	}}, nil
}

func repositoryImpact(writes Writes, c *httpapi.Call, in *RepositoryPathInput) (*RepositoryImpactOutput, error) {
	rid, err := pathID(in.ID)
	if err != nil {
		// The old preview answered 404 for every failure of its load.
		return nil, problem.Refuse(problem.AboutNotFound, err)
	}
	imp, err := writes.RepositoryDetachImpact(nil, c.Deadline(wait.ReadSnapshot), rid)
	if err != nil {
		// The old preview answered 404 for every failure of its load.
		return nil, problem.Refuse(problem.AboutNotFound, err)
	}
	return &RepositoryImpactOutput{Body: RepositoryRemovalImpactDTO{
		RepositoryID: imp.Repository.ID.String(), RepositoryName: imp.Repository.Name, AssetCount: imp.Assets,
		CatalogMediaBytes: imp.MediaBytes, AlbumCount: imp.AlbumCount, ActiveTaskCount: imp.ActiveTasks,
		CloudImportCount: imp.CloudImports, PrivateStateBytes: imp.PrivateStateBytes, PrivateStateFound: imp.PrivateStateFound,
		FilesPreserved: true,
	}}, nil
}

// headerKey is the Idempotency-Key a journaled command runs under: the
// client's, or a fresh one (legacy: storage.go:103-108).
func headerKey(header string) string {
	if k := strings.TrimSpace(header); k != "" {
		return k
	}
	return id.Random().New().String()
}

func requestOf(c *httpapi.Call, key string) ops.Request {
	req := ops.Request{RequestID: key, Actor: "web:admin"}
	if c.Principal != nil && c.Principal.IsAdmin() {
		uid := int64(c.Principal.User)
		req.Actor, req.ActorUserID = fmt.Sprintf("web:user:%d", uid), &uid
	}
	return req
}

// keyed answers a journaled command's refusal with the Idempotency-Key it ran
// under, as its success is (legacy: storage.go:110-114): the header is set on
// the writer the Problem is answered through.
func keyed(c *httpapi.Call, key string, err error) error {
	c.W.Header().Set("Idempotency-Key", key)
	return err
}

func receiptDTO(r ops.Receipt) LifecycleReceiptDTO {
	return LifecycleReceiptDTO{OperationID: r.OperationID, RequestID: r.RequestID, Kind: r.Kind, Status: r.Status, Replayed: r.Replayed}
}

func repositoryDTO(r store.Repo) dto.RepositoryDTO {
	cfg := ops.DecodeConfig(r.Config)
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

// commandFailure maps the refusals of a storage command to their Problems
// (legacy: api/storage/problems.go commandFailure); ok is false for a failure
// the command does not name.
func commandFailure(err error) (problem.Refusal, bool) {
	r, ok := commandRefusal(err)
	return normalized(r), ok
}

// normalized is the transport's last word on a refusal: a cause that wraps
// ErrRepositoryBusy is the retryable repository/busy whatever the handler
// mapped it to, except the storage commands' own storage/busy (legacy:
// httpx.Normalize).
func normalized(r problem.Refusal) problem.Refusal {
	if r.Cause != nil && r.Code != problem.StorageBusy && errors.Is(r.Cause, storage.ErrRepositoryBusy) {
		return problem.Refuse(problem.RepositoryBusy, r.Cause)
	}
	return r
}

func commandRefusal(err error) (problem.Refusal, bool) {
	var u *policy.Unavailable
	switch {
	case errors.As(err, &u):
		r := problem.Refuse(problem.StorageActionUnavailable, err)
		r.Action, r.Blockers, r.Alternatives = problem.Str(string(u.Action)), policy.Codes(u.Blockers), policy.Codes(u.Alternatives)
		return r, true
	case errors.Is(err, policy.ErrOriginalOnline):
		return problem.Refuse(problem.StorageOriginalOnline, err), true
	case errors.Is(err, storage.ErrVolumeUnqualified), errors.Is(err, repofs.ErrUnqualified):
		return problem.Refuse(problem.StorageVolumeUnqualified, err), true
	case errors.Is(err, storage.ErrLifecycleRequestConflict):
		return problem.Refuse(problem.AboutConflict, err), true
	case errors.Is(err, ops.ErrLifecycleOperationRunning), errors.Is(err, storage.ErrRepositoryBusy):
		return problem.Refuse(problem.StorageBusy, err), true
	case errors.Is(err, ops.ErrOwnershipUnavailable):
		return problem.Refuse(problem.StorageOwnershipUnavailable, err), true
	case errors.Is(err, ops.ErrRepositoryIDMismatch):
		return problem.Refuse(problem.StorageIdentityMismatch, err), true
	case errors.Is(err, ops.ErrLifecycleRecoveryRequired):
		return problem.Refuse(problem.StorageRecoveryRequired, err), true
	case errors.Is(err, storage.ErrRepositoryOffline):
		return problem.Refuse(problem.RepositoryUnavailable, err), true
	}
	return problem.Refusal{}, false
}

// rename: huma decodes and checks the body before the handler, so a refused
// body carries no key; a malformed id reaches RenameRepository and is answered
// keyed (legacy: api/storage/repositories.go:160-171).
func rename(writes Writes, c *httpapi.Call, in *RenameInput) (*RenameOutput, error) {
	key := headerKey(in.IdempotencyKey)
	rid, err := parseID(in.ID)
	if err != nil {
		return nil, keyed(c, key, err)
	}
	got, err := writes.Rename(c.Deadline(wait.Lease), requestOf(c, key), rid, in.Body.Name)
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrRepositoryNotFound):
			return nil, keyed(c, key, problem.Refuse(problem.AboutNotFound, err))
		}
		if ref, ok := commandFailure(err); ok {
			return nil, keyed(c, key, ref)
		}
		return nil, keyed(c, key, normalized(problem.Refuse(problem.AboutBadRequest, err)))
	}
	return &RenameOutput{IdempotencyKey: key, Body: RenameRepositoryResponseDTO{Repository: repositoryDTO(got.Repository), Operation: receiptDTO(got.Receipt)}}, nil
}

func detachRepository(writes Writes, c *httpapi.Call, in *DetachRepositoryInput) (*DetachRepositoryOutput, error) {
	key := headerKey(in.IdempotencyKey)
	rid, err := pathID(in.ID)
	if err != nil {
		// The old handler found no row for a malformed id and its replay
		// found no journal row either: 404.
		return nil, keyed(c, key, problem.Refuse(problem.AboutNotFound, err))
	}
	rc, err := writes.DetachRepository(c.Deadline(wait.Lease), requestOf(c, key), rid, in.Body.ConfirmationName)
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrRepositoryNotFound):
			return nil, keyed(c, key, problem.Refuse(problem.AboutNotFound, err))
		case errors.Is(err, ops.ErrConfirmationMismatch):
			return nil, keyed(c, key, httpapi.BadRequest(err))
		}
		if ref, ok := commandFailure(err); ok {
			return nil, keyed(c, key, ref)
		}
		return nil, keyed(c, key, normalized(problem.Refuse(problem.AboutInternalServerError, err)))
	}
	return &DetachRepositoryOutput{IdempotencyKey: key, Body: DetachRepositoryResponseDTO{Operation: receiptDTO(rc), FilesPreserved: true}}, nil
}

func detachLocation(writes Writes, c *httpapi.Call, in *DetachLocationInput) (*DetachLocationOutput, error) {
	lid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	key := headerKey(in.IdempotencyKey)
	if err := writes.DetachLocation(c.Deadline(wait.Lease), requestOf(c, key), lid); err != nil {
		switch {
		case errors.Is(err, storage.ErrStorageLocationNotFound):
			return nil, problem.Refuse(problem.AboutNotFound, err)
		case errors.Is(err, storage.ErrStorageLocationNotRemovable), errors.Is(err, storage.ErrStorageLocationInUse), errors.Is(err, storage.ErrRepositoryBusy):
			return nil, keyed(c, key, normalized(problem.Refuse(problem.AboutConflict, err)))
		}
		return nil, keyed(c, key, normalized(problem.Refuse(problem.AboutInternalServerError, err)))
	}
	return &DetachLocationOutput{IdempotencyKey: key, Body: dto.SuccessResponse{Message: "Storage Location registration removed; files were preserved"}}, nil
}
