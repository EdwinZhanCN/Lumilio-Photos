package http

import (
	"errors"
	"fmt"
	"io"
	"mime"
	nethttp "net/http"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
)

// legacy: server/internal/api/storage/candidates.go:34-121.
func registerCandidates(api *httpapi.API, reads Reads, writes Writes) {
	candidateProblems := []httpapi.Problem{
		documented(nethttp.StatusBadRequest, "Bad Request"),
		documented(nethttp.StatusConflict, "Confirmation required, stale assessment, typed storage refusal, Repository conflict, or a Repository command refusal"),
	}
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/storage/candidates",
		Summary:     "List repository candidates",
		Description: "Returns bounded direct-child facts for standalone and Docker workflows without accepting arbitrary filesystem paths.",
		Tags:        repoTags,
		Access:      httpapi.Read,
	}, read(reads, candidates))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/storage/candidates/open",
		Summary:     "Open repository candidate",
		Description: "Opens a valid .lumiliorepo by portable directory name. Prior repository-private state is preserved by class under a recovery receipt (Trash held, Studio records reassociated on proven content, staging and interrupted writes kept for export) before an authoritative initial scan, which restores each Asset's rating, liked flag, and user tags from its asset sidecar on proven content. Albums, People, Events, and share links return only from a catalog backup.",
		Tags:        repoTags,
		Access:      httpapi.Write,
		Problems:    candidateProblems,
	}, write(writes, openCandidate))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/storage/candidates/resolve",
		Summary:     "Resolve repository candidate identity",
		Description: "Resolves a same-identity direct child using user-facing decisions; no arbitrary filesystem path is accepted.",
		Tags:        repoTags,
		Access:      httpapi.Write,
		Problems:    candidateProblems,
	}, write(writes, resolveCandidate))
}

// legacy: server/internal/api/storage/recovery.go:37-119.
func registerRecovery(api *httpapi.API, reads Reads, writes Writes) {
	recoveryProblems := []httpapi.Problem{
		documented(nethttp.StatusBadRequest, "Bad Request"),
		documented(nethttp.StatusUnauthorized, "Unauthorized"),
		documented(nethttp.StatusForbidden, "Forbidden"),
		documented(nethttp.StatusNotFound, "Not Found"),
		documented(nethttp.StatusServiceUnavailable, "Repository unavailable"),
	}
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/storage/repositories/{id}/recovery",
		Summary:     "Get repository recovery inventory",
		Description: "Return the recovery receipts of a Repository, every preserved private file that awaits or had a decision, and the inherited Trash still held out of automatic expiry. Paths are relative to the Repository's private workspace.",
		Tags:        storageTags,
		Access:      httpapi.Read,
		Problems:    recoveryProblems,
	}, read(reads, recoveryInventory))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/storage/repositories/{id}/recovery/items/{item}/content",
		Summary:     "Export a recovery item",
		Description: "Download the bytes of one preserved private file (uncommitted staging, an unknown file, or an unproven Studio record) as an attachment. The item is unchanged.",
		Tags:        storageTags,
		Access:      httpapi.Read,
		Stream:      []string{"application/octet-stream"},
		Problems:    recoveryProblems,
	}, read(reads, recoveryItemContent))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodDelete,
		Path:        "/api/v1/storage/repositories/{id}/recovery/items/{item}",
		Summary:     "Delete a recovery item",
		Description: "Remove one preserved private file from disk and record the decision in the Repository's recovery receipt. Reassociated Studio records are live state and cannot be deleted here.",
		Tags:        storageTags,
		Access:      httpapi.Write,
		Problems: append(append([]httpapi.Problem(nil), recoveryProblems...),
			documented(nethttp.StatusConflict, "The item is not deletable from the inventory")),
	}, write(writes, deleteRecoveryItem))
}

// CreateRepositoryInput creates a regular Repository (legacy:
// repositories.go:22-25).
type CreateRepositoryInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           CreateRepositoryRequestDTO
}

// CreateRepositoryOutput is the created Repository under its key (legacy:
// repositories.go:27-30).
type CreateRepositoryOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           dto.CreateRepositoryResponseDTO
}

// AssessInput is the target to review (legacy: repositories.go:32).
type AssessInput struct{ Body StorageAssessmentRequestDTO }

// AssessOutput is the review (legacy: repositories.go:34).
type AssessOutput struct{ Body dto.StorageAssessmentDTO }

// CandidatesOutput lists the candidates (legacy: candidates.go:15-17).
type CandidatesOutput struct {
	Body ListRepositoryCandidatesResponseDTO
}

// OpenCandidateInput opens a candidate (legacy: candidates.go:19-22).
type OpenCandidateInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           OpenRepositoryCandidateRequestDTO
}

// ResolveCandidateInput resolves a candidate (legacy: candidates.go:24-27).
type ResolveCandidateInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           ResolveRepositoryCandidateRequestDTO
}

// CandidateRepositoryOutput is the opened or resolved Repository under its
// key (legacy: candidates.go:29-32).
type CandidateRepositoryOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           dto.RepositoryDTO
}

// RecoveryItemInput names one recovery item (legacy: recovery.go:21-24).
type RecoveryItemInput struct {
	ID   string `path:"id" doc:"Repository UUID"`
	Item string `path:"item" doc:"Recovery item UUID"`
}

// DeleteRecoveryItemInput deletes one recovery item (legacy:
// recovery.go:26-31). The key names the decision in the recovery receipt; it
// is not echoed.
type DeleteRecoveryItemInput struct {
	ID             string `path:"id" doc:"Repository UUID"`
	Item           string `path:"item" doc:"Recovery item UUID"`
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
}

// RecoveryOutput is the inventory (legacy: recovery.go:33).
type RecoveryOutput struct{ Body RepositoryRecoveryDTO }

// RecoveryItemOutput is one item (legacy: recovery.go:35).
type RecoveryItemOutput struct{ Body RepositoryRecoveryItemDTO }

func riskCodes(rs []policy.Risk) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, string(r))
	}
	return out
}

// assessmentRefusal maps the classifier's refusals and the consent gate's
// answers, shared by every command that is admitted by an assessment: create,
// setup, candidate open and resolve (legacy: api/storage/problems.go
// assessmentRefusal).
func assessmentRefusal(err error) (problem.Refusal, bool) {
	var ref *policy.Refusal
	if !errors.As(err, &ref) {
		return problem.Refusal{}, false
	}
	r := problem.Refuse(ref.Problem, err)
	if ref.Problem == problem.StorageConfirmationRequired {
		r.Risks, r.AssessmentToken = riskCodes(ref.Risks), problem.Str(ref.Token)
	}
	return r, true
}

func repositoryConflict(cause error, conflictType, repository string, actions []string) problem.Refusal {
	r := problem.Refuse(problem.RepositoryConflict, cause)
	r.ConflictType, r.RepositoryID, r.Actions = problem.Str(conflictType), repository, actions
	return r
}

// createFailure maps every provisioning and assessment error of the create
// commands to its registered Problem (legacy: createFailure).
func createFailure(err error) problem.Refusal {
	if r, ok := assessmentRefusal(err); ok {
		return r
	}
	var (
		conflict *ops.RepositoryConflict
		existing *ops.ExistingFound
		invalid  *ops.MarkerInvalid
	)
	switch {
	case errors.Is(err, storage.ErrPrimaryRepositoryExists):
		return repositoryConflict(err, "primary_exists", "", nil)
	case errors.Is(err, storage.ErrPrimaryRepositoryRequired):
		return repositoryConflict(err, "primary_required", "", nil)
	case errors.Is(err, storage.ErrRepositoryExistsAtPath), errors.Is(err, ops.ErrInvalidName), errors.Is(err, ops.ErrInvalidDirectory):
		return problem.Refuse(problem.AboutBadRequest, err)
	case errors.Is(err, ops.ErrStorageLocationInvalid):
		return repositoryConflict(err, "storage_location_invalid", "", nil)
	case errors.Is(err, ops.ErrDirectoryConflict):
		return repositoryConflict(err, "repository_directory_conflict", "", nil)
	case errors.Is(err, repofs.ErrNotEmpty):
		return repositoryConflict(err, "repository_target_not_empty", "", nil)
	case errors.As(err, &conflict):
		return repositoryConflict(err, "repository_identity", conflict.RepositoryID, conflict.Actions)
	case errors.As(err, &existing):
		return repositoryConflict(err, "existing_repository_found", existing.RepositoryID, []string{"open"})
	case errors.As(err, &invalid):
		return repositoryConflict(err, "repository_marker_invalid", "", []string{"diagnose"})
	}
	// Everything else is a 400: a busy cause is made repository/busy by
	// normalized, and a reused Idempotency-Key, a running or unsettled
	// operation stay 400 as the old create commands answered them (legacy:
	// createFailure has no commandFailure branch).
	return normalized(problem.Refuse(problem.AboutBadRequest, err))
}

// candidateFailure maps a refused candidate open or resolve: the create
// refusals' consent answers, then the Repository command refusals, else a 400
// (legacy: candidateFailure). Only open answers the identity conflict as 409.
func candidateFailure(err error) problem.Refusal {
	if r, ok := assessmentRefusal(err); ok {
		return r
	}
	if r, ok := commandFailure(err); ok {
		return r
	}
	return normalized(problem.Refuse(problem.AboutBadRequest, err))
}

func optionalID(raw string) (id.ID, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return id.ID{}, nil
	}
	v, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, httpapi.BadRequest(fmt.Errorf("invalid storage_location_id: %w", err))
	}
	return v, nil
}

// optionalOneOf refuses a value outside allowed; empty is the default
// (legacy: storage.go:145-150).
func optionalOneOf(field, value string, allowed ...string) error {
	if value == "" || slices.Contains(allowed, value) {
		return nil
	}
	return httpapi.BadRequest(fmt.Errorf("%s must be one of %s", field, strings.Join(allowed, ", ")))
}

func assessmentDTO(a ops.Assessed) dto.StorageAssessmentDTO {
	return dto.StorageAssessmentDTO{
		Token: a.Token, Intent: string(a.Intent), StorageLocationID: a.Location.String(), StorageLocationKind: a.LocationKind,
		DirectoryName: a.Directory, Support: string(a.Class.Support), Problem: string(a.Class.Problem), Risks: riskCodes(a.Risks),
		CanCreate: a.Class.CanCreate, ExistingRepositoryID: a.ExistingID(), MarkerState: a.Facts.RepoMarker.State,
	}
}

func assess(writes Writes, c *httpapi.Call, in *AssessInput) (*AssessOutput, error) {
	lid, err := optionalID(in.Body.StorageLocationID)
	if err != nil {
		return nil, err
	}
	a, err := writes.Assess(c.Deadline(wait.Lease), policy.Intent(in.Body.Intent), lid, in.Body.DirectoryName)
	if err != nil {
		return nil, createFailure(err)
	}
	return &AssessOutput{Body: assessmentDTO(a)}, nil
}

// createRepository checks the body in the old order (legacy:
// repositories.go:77-96): the role and the strategy are known values, the
// name is valid, the role is not the Primary, the directory is valid.
func createRepository(writes Writes, c *httpapi.Call, in *CreateRepositoryInput) (*CreateRepositoryOutput, error) {
	body := in.Body
	if err := optionalOneOf("role", body.Role, "primary", "regular"); err != nil {
		return nil, err
	}
	if err := optionalOneOf("storage_strategy", body.StorageStrategy, "date", "flat", "cas"); err != nil {
		return nil, err
	}
	if err := ops.ValidateName(body.Name); err != nil {
		return nil, httpapi.BadRequest(err)
	}
	if body.Role == "primary" {
		return nil, httpapi.BadRequest(errors.New("primary repository must be created through setup"))
	}
	if err := ops.ValidateDirectory(body.DirectoryName); err != nil {
		return nil, httpapi.BadRequest(err)
	}
	key := headerKey(in.IdempotencyKey)
	lid, err := optionalID(body.StorageLocationID)
	if err != nil {
		return nil, keyed(c, key, err)
	}
	got, err := writes.CreateRepository(c.Deadline(wait.Lease), requestOf(c, key), ops.CreateSpec{
		Name: body.Name, Directory: body.DirectoryName, Location: lid, Strategy: body.StorageStrategy,
		Consent: ops.Consent{Token: body.AssessmentToken, Acknowledged: body.AcknowledgedRisks},
	})
	if err != nil {
		if r, ok := hostOwnerFailure(err, problem.AboutInternalServerError); ok {
			return nil, r
		}
		return nil, keyed(c, key, createFailure(err))
	}
	resp := dto.CreateRepositoryResponseDTO{Repository: repositoryDTO(got.Repository)}
	if len(got.Acknowledged) > 0 {
		resp.AcknowledgedRisks = riskCodes(got.Acknowledged)
	}
	return &CreateRepositoryOutput{IdempotencyKey: key, Body: resp}, nil
}

func candidates(reads Reads, c *httpapi.Call, _ *struct{}) (*CandidatesOutput, error) {
	cs, err := reads.Candidates(c.Read.Reader, c.Deadline(wait.ReadSnapshot))
	if err != nil {
		return nil, httpapi.BadRequest(err)
	}
	out := make(httpapi.List[RepositoryCandidateDTO], 0, len(cs))
	for _, k := range cs {
		out = append(out, RepositoryCandidateDTO{
			DirectoryName: k.DirectoryName, Classification: string(k.Class), RepositoryID: k.RepositoryID, Name: k.Name,
			Writable: k.Writable, MountPoint: k.MountPoint, CanCreate: k.CanCreate, CanOpen: k.CanOpen,
			AllowedResolutions: k.Resolutions, CapacityKnown: k.CapacityKnown, TotalBytes: k.TotalBytes,
			AvailableBytes: k.AvailableBytes, Filesystem: k.Filesystem,
		})
	}
	return &CandidatesOutput{Body: ListRepositoryCandidatesResponseDTO{Candidates: out}}, nil
}

func openCandidate(writes Writes, c *httpapi.Call, in *OpenCandidateInput) (*CandidateRepositoryOutput, error) {
	if err := ops.ValidateDirectory(in.Body.DirectoryName); err != nil {
		return nil, httpapi.BadRequest(err)
	}
	key := headerKey(in.IdempotencyKey)
	got, err := writes.OpenCandidate(c.Deadline(wait.Lease), requestOf(c, key), in.Body.DirectoryName,
		ops.Consent{Token: in.Body.AssessmentToken, Acknowledged: in.Body.AcknowledgedRisks})
	if err != nil {
		if r, ok := hostOwnerFailure(err, problem.AboutBadRequest); ok {
			return nil, r
		}
		var conflict *ops.RepositoryConflict
		if errors.As(err, &conflict) {
			return nil, keyed(c, key, repositoryConflict(err, "repository_identity", conflict.RepositoryID, conflict.Actions))
		}
		return nil, keyed(c, key, candidateFailure(err))
	}
	return &CandidateRepositoryOutput{IdempotencyKey: key, Body: repositoryDTO(got.Repository)}, nil
}

func resolveCandidate(writes Writes, c *httpapi.Call, in *ResolveCandidateInput) (*CandidateRepositoryOutput, error) {
	key := headerKey(in.IdempotencyKey)
	got, err := writes.ResolveCandidate(c.Deadline(wait.Lease), requestOf(c, key), in.Body.DirectoryName, in.Body.Resolution,
		ops.Consent{Token: in.Body.AssessmentToken, Acknowledged: in.Body.AcknowledgedRisks})
	if err != nil {
		if r, ok := hostOwnerFailure(err, problem.AboutBadRequest); ok {
			return nil, r
		}
		return nil, keyed(c, key, candidateFailure(err))
	}
	return &CandidateRepositoryOutput{IdempotencyKey: key, Body: repositoryDTO(got.Repository)}, nil
}

// hostOwnerFailure answers a command refused at its Host Owner read, without
// the Idempotency-Key: the old handlers read the Host Owner before requestKey.
// The candidates answered both refusals as about:blank 400 through httpx.Fail
// (legacy: candidates.go:79-82, :101-104, :123-131); create returned the
// failed read raw, which httpx answered as about:blank 500 (legacy:
// repositories.go:93-96, :240-244; httpx/problem.go:117-121), both through
// httpx.Normalize (:36-42), as normalized is.
func hostOwnerFailure(err error, about problem.Code) (problem.Refusal, bool) {
	var owner *ops.HostOwnerError
	if !errors.As(err, &owner) {
		return problem.Refusal{}, false
	}
	return normalized(problem.Refuse(about, owner.Err)), true
}

// recoveryFailure maps a refused recovery read or decision (legacy:
// recoveryFailure): a Repository under maintenance, or a handle refused
// admission by a barrier, is repository/busy (the transport's normalization of
// every busy cause, legacy: recovery/service.go:659-662, httpx/problem.go:36-41;
// DESIGN INV-52), unreachable is repository/unavailable.
func recoveryFailure(err error) problem.Refusal {
	switch {
	case errors.Is(err, storage.ErrRepositoryBusy), errors.Is(err, repofs.ErrBusy):
		return problem.Refuse(problem.RepositoryBusy, err)
	case errors.Is(err, ops.ErrRecoveryOffline):
		return problem.Refuse(problem.RepositoryUnavailable, err)
	case errors.Is(err, ops.ErrItemNotFound):
		return problem.Refuse(problem.AboutNotFound, err)
	case errors.Is(err, ops.ErrItemNotDeletable):
		return problem.Refuse(problem.AboutConflict, err)
	}
	return problem.Refuse(problem.AboutInternalServerError, err)
}

// recoveryIDs parses the Repository and the item (legacy: parseRecoveryItem).
func recoveryIDs(rawID, rawItem string) (rid id.ID, item string, err error) {
	rid, err = parseID(rawID)
	if err != nil {
		return id.ID{}, "", err
	}
	item = strings.TrimSpace(rawItem)
	if _, perr := id.Parse(item); perr != nil {
		return id.ID{}, "", httpapi.BadRequest(fmt.Errorf("invalid recovery item id: %w", perr))
	}
	return rid, item, nil
}

func recoveryItemDTO(it ops.RecoveryItem) RepositoryRecoveryItemDTO {
	return RepositoryRecoveryItemDTO{
		ID: it.ItemID, ReceiptID: it.ReceiptID, Class: string(it.Class), Path: it.Path, Size: it.Size,
		Disposition: string(it.Disposition), Present: it.Present, Actions: it.Actions,
		AssetID: it.AssetID, ResolvedAssetID: it.ResolvedAssetID, ResolvedAt: it.ResolvedAt, Detail: it.Detail,
	}
}

func recoveryInventory(reads Reads, c *httpapi.Call, in *RepositoryPathInput) (*RecoveryOutput, error) {
	rid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	inv, err := reads.Inventory(c.Deadline(wait.Lease), rid)
	if err != nil {
		return nil, recoveryFailure(err)
	}
	out := RepositoryRecoveryDTO{
		RepositoryID:       inv.RepositoryID.String(),
		Receipts:           make(httpapi.List[RepositoryRecoveryReceiptDTO], 0, len(inv.Receipts)),
		Items:              make(httpapi.List[RepositoryRecoveryItemDTO], 0, len(inv.Items)),
		Trash:              RepositoryRecoveryTrashDTO{HeldCount: inv.TrashHeld, HeldBytes: inv.TrashHeldBytes},
		UnreadableReceipts: inv.UnreadableReceipts,
	}
	for _, rc := range inv.Receipts {
		out.Receipts = append(out.Receipts, RepositoryRecoveryReceiptDTO{
			ID: rc.ReceiptID, Event: string(rc.Event), RecordedAt: rc.RecordedAt, Actor: rc.Actor,
			SourceRepositoryID: rc.SourceRepositoryID, TrashFiles: rc.Trash.Files, TrashBytes: rc.Trash.Bytes,
			LogFiles: rc.Logs.Files, DerivedFiles: rc.Derived.Files, AssetSidecarFiles: rc.AssetSidecars.Files,
			ItemsTruncated: rc.ItemsTruncated,
		})
	}
	for _, it := range inv.Items {
		out.Items = append(out.Items, recoveryItemDTO(it))
	}
	return &RecoveryOutput{Body: out}, nil
}

func deleteRecoveryItem(writes Writes, c *httpapi.Call, in *DeleteRecoveryItemInput) (*RecoveryItemOutput, error) {
	rid, item, err := recoveryIDs(in.ID, in.Item)
	if err != nil {
		return nil, err
	}
	got, err := writes.DeleteItem(c.Deadline(wait.Lease), requestOf(c, strings.TrimSpace(in.IdempotencyKey)), rid, item)
	if err != nil {
		return nil, recoveryFailure(err)
	}
	return &RecoveryItemOutput{Body: recoveryItemDTO(got)}, nil
}

// recoveryItemContent runs the export in the handler: the operation holds the
// Repository's lease while it copies, and a refusal before the first byte is
// still a Problem. Once the answer has started the edge can only log what
// ended it, so the returned stream writes nothing more (legacy:
// recovery.go:75-97, where the open came first and the copy in the stream).
func recoveryItemContent(reads Reads, c *httpapi.Call, in *RecoveryItemInput) (*huma.StreamResponse, error) {
	rid, item, err := recoveryIDs(in.ID, in.Item)
	if err != nil {
		return nil, err
	}
	wrote := false
	err = reads.ExportItem(c.Deadline(wait.Lease), rid, item, func(it ops.RecoveryItem) (io.Writer, error) {
		h := c.W.Header()
		h.Set("Content-Type", "application/octet-stream")
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(it.Path)}))
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		if it.Size > 0 {
			h.Set("Content-Length", strconv.FormatInt(it.Size, 10))
		}
		c.W.WriteHeader(nethttp.StatusOK)
		wrote = true
		return c.W, nil
	})
	switch {
	case err == nil:
		return httpapi.Stream(func(nethttp.ResponseWriter, *nethttp.Request) {}), nil
	case !wrote:
		return nil, recoveryFailure(err)
	}
	// The answer has started; the edge logs what ended it.
	return nil, err
}
