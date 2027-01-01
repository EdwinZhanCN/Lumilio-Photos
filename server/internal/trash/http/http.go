// Package http is the HTTP edge of the Repository trash: the preview, the
// trashing and the restoring of a selection of Assets, the permanent deletion,
// the emptying of the trash, the removal of missing entries, the held Assets and
// the acceptance of their retention, and the availability of one Asset,
// registered through huma as the old server registered them (DESIGN 9.1,
// amendment 483; legacy: server/internal/api/assets/lifecycle.go, types.go).
// huma has already checked the gates of gates.tsv and the parameters and the
// JSON bodies against the contract, and refused a purge body without
// `confirm: true`; a handler maps what it is given to the operations of
// internal/trash/ops and the answers to the contract's DTOs. The rest of the
// body half of INV-08 (one choice, an administrator for a Repository-wide
// action) is `trash.AuthorizeSelection`, called first, before any read.
package http

import (
	"errors"
	nethttp "net/http"
	"strings"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/ops"
)

// Reads is what the Read routes ask of the unit, on the request's own reader. It
// holds no writer (DESIGN 9.3).
type Reads interface {
	Authorize(rd *catalog.Reader, dl wait.Deadline, who trash.Caller, ids []id.ID) (ops.Selected, error)
	Availability(rd *catalog.Reader, dl wait.Deadline, who trash.Caller, aid id.ID) (ops.Availability, error)
	Held(rd *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) ([]id.ID, error)
	RetentionDays() int
}

// Writes is what the Write routes ask of the unit.
type Writes interface {
	Authorize(dl wait.Deadline, who trash.Caller, ids []id.ID) (ops.Selected, error)
	CheckRepository(dl wait.Deadline, rid id.ID) error
	Impact(dl wait.Deadline, who trash.Caller, ids []id.ID) (ops.Impact, error)
	Delete(dl wait.Deadline, who trash.Caller, ids []id.ID, requestID string) (ops.DeleteResult, error)
	Restore(dl wait.Deadline, who trash.Caller, ids []id.ID, requestID string) (ops.RestoreResult, error)
	DeletePermanently(dl wait.Deadline, sel ops.Selected, m ops.Meta) (ops.PurgeResult, error)
	EmptyTrash(dl wait.Deadline, sc owner.Scope, repository id.ID, m ops.Meta) (ops.PurgeResult, error)
	RemoveMissing(dl wait.Deadline, sel ops.Selected, repository id.ID, sc owner.Scope, m ops.Meta) (ops.PurgeResult, error)
	AcceptRetention(dl wait.Deadline, sel ops.Selected, repository id.ID, sc owner.Scope, m ops.Meta) (int64, error)
}

var (
	_ Reads  = (*ops.Reads)(nil)
	_ Writes = (*ops.Service)(nil)
)

var assetsTags = []string{"assets"}

// documented is one documented error response (legacy: assets.go:200-202).
func documented(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

func statusText(statuses ...int) []httpapi.Problem {
	out := make([]httpapi.Problem, 0, len(statuses))
	for _, s := range statuses {
		out = append(out, documented(s, nethttp.StatusText(s)))
	}
	return out
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// Register adds the eleven operations to api in the old registration order
// (legacy: lifecycle.go:75-358). The gates are gates.tsv's (Initialized with
// OptionalUser, the old assetGuards). The two GETs are Read operations; the
// nine others are Write, the preview too, a POST that changes nothing and
// reads on the generation's reader (DESIGN 9.3: a Read route is a GET).
func Register(api *httpapi.API, reads Reads, writes Writes) {
	// A purge, a removal of missing entries and an empty trash may name a
	// Repository, which needs an administrator (403); another user's Asset is
	// 404 on every route, as an unknown one.
	selectionProblems := statusText(nethttp.StatusBadRequest, nethttp.StatusUnauthorized, nethttp.StatusForbidden,
		nethttp.StatusNotFound, nethttp.StatusConflict, nethttp.StatusInternalServerError)
	assetsProblems := statusText(nethttp.StatusBadRequest, nethttp.StatusUnauthorized,
		nethttp.StatusNotFound, nethttp.StatusConflict, nethttp.StatusInternalServerError)
	oneAssetProblems := []httpapi.Problem{
		documented(nethttp.StatusBadRequest, "Invalid asset ID format"),
		documented(nethttp.StatusConflict, "asset_offline, asset_missing, or repository/conflict; no files moved"),
		documented(nethttp.StatusInternalServerError, "Internal server error"),
	}
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodGet,
		Path:    "/api/v1/assets/{id}/availability",
		Summary: "Check asset availability",
		Tags:    assetsTags,
		Access:  httpapi.Read,
		Problems: append(statusText(nethttp.StatusBadRequest, nethttp.StatusNotFound),
			documented(nethttp.StatusConflict, "asset_missing, asset_offline, or asset_trashed")),
	}, read(reads, availability))
	httpapi.Register(api, httpapi.Operation{
		Method:   nethttp.MethodPost,
		Path:     "/api/v1/assets/delete-impact",
		Summary:  "Preview asset deletion",
		Tags:     assetsTags,
		Access:   httpapi.Write,
		Problems: statusText(nethttp.StatusBadRequest, nethttp.StatusNotFound, nethttp.StatusInternalServerError),
	}, write(writes, deleteImpact))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/trash",
		Summary:     "TrashAssets",
		Description: "Move all present files of the selection into their Repository trash. Preflight applies to the whole selection.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Problems:    assetsProblems,
	}, write(writes, trashAssets))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/restore",
		Summary:     "RestoreAssets",
		Description: "Restore selected trashed files without overwriting. Reports each renamed destination.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Problems:    assetsProblems,
	}, write(writes, restoreAssets))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/delete-permanently",
		Summary:     "DeleteAssetsPermanently",
		Description: "Permanently unlink selected trashed files and purge their entries. Requires explicit confirmation.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Problems:    selectionProblems,
	}, write(writes, deletePermanently))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/remove-missing",
		Summary:     "RemoveMissingAssets",
		Description: "Remove missing entries of a selection or one Repository. No files are touched; metadata is lost if no entry remains.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Problems:    selectionProblems,
	}, write(writes, removeMissing))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/empty-trash",
		Summary:     "EmptyAssetTrash",
		Description: "Empty the authenticated owner scope or one administrator-selected Repository. Preserves copies outside the scope.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Problems:    selectionProblems,
	}, write(writes, emptyTrash))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/trash-holds",
		Summary:     "List held trashed Assets",
		Description: "List the Assets whose trashed files are held out of automatic expiry because the Trash inherited them from a Repository opened, copied, or restored into this catalog. Scoped to the caller's own Assets unless the caller is an administrator.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Problems:    statusText(nethttp.StatusBadRequest, nethttp.StatusUnauthorized, nethttp.StatusInternalServerError),
	}, read(reads, trashHolds))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/accept-retention",
		Summary:     "Accept retention for held trashed Assets",
		Description: "Lift the hold on the selected Assets' trashed files, or on every held file of one Repository in the caller's scope. The files then follow the configured retention counted from this acceptance; nothing is deleted now. Requires explicit confirmation.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Problems: statusText(nethttp.StatusBadRequest, nethttp.StatusUnauthorized, nethttp.StatusForbidden,
			nethttp.StatusNotFound, nethttp.StatusInternalServerError),
	}, write(writes, acceptRetention))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodDelete,
		Path:        "/api/v1/assets/{id}",
		Summary:     "Delete asset",
		Description: "Move every file of the asset into its Repository's trash (.lumilio/trash). The asset is hidden from browsing with its metadata kept and can be restored until the trash retention expires. Nothing moves when a Repository is offline or a file changed since the last scan.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Asset deleted successfully",
		Problems:    oneAssetProblems,
	}, write(writes, deleteAsset))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/{id}/restore",
		Summary:     "Restore asset",
		Description: "Move the asset's trashed files back to their original paths and show it again with its metadata. A taken path is never overwritten; the file is restored under a free sibling name.",
		Tags:        assetsTags,
		Access:      httpapi.Write,
		Success:     "Asset restored; renamed destination paths are reported",
		Problems:    oneAssetProblems,
	}, write(writes, restoreAsset))
}

// ---- inputs and outputs (legacy: lifecycle.go:22-73) ----

// AssetInput names an Asset (legacy: assets.go AssetInput).
type AssetInput struct {
	ID string `path:"id" format:"uuid" doc:"Asset ID (UUID format)" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// IdempotencyKey names a Delete or Restore in the trash journal, so a
// retried request is recognized.
type IdempotencyKey struct {
	Key string `header:"Idempotency-Key" doc:"Journal request ID of the action"`
}

// AssetLifecycleInput names an Asset to delete or restore.
type AssetLifecycleInput struct {
	AssetInput
	IdempotencyKey
}

// AssetSelectionInput is a selection of Assets to move.
type AssetSelectionInput struct {
	IdempotencyKey
	Body AssetSelectionDTO
}

// DeleteImpactInput is a selection of Assets to preview.
type DeleteImpactInput struct {
	Body AssetSelectionDTO
}

// AssetPurgeInput is a confirmed selection or Repository.
type AssetPurgeInput struct {
	IdempotencyKey
	Body AssetPurgeRequestDTO
}

// TrashHoldsInput optionally limits the held Assets to one repository.
type TrashHoldsInput struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Limit to one Repository"`
}

// MessageOutput is a plain message.
type MessageOutput struct {
	Body dto.MessageResponseDTO
}

// AssetLifecycleOutput reports what a lifecycle action did.
type AssetLifecycleOutput struct {
	Body AssetLifecycleResultDTO
}

// AssetDeleteImpactOutput is what a deletion would move.
type AssetDeleteImpactOutput struct {
	Body AssetDeleteImpactDTO
}

// AssetTrashHoldsOutput is the held Assets.
type AssetTrashHoldsOutput struct {
	Body AssetTrashHoldsDTO
}

// AssetRetentionAcceptedOutput reports the released holds.
type AssetRetentionAcceptedOutput struct {
	Body AssetRetentionAcceptedDTO
}

// ---- DTOs (legacy: api/assets/types.go:195-253) ----

// AssetSelectionDTO identifies one complete lifecycle operation.
type AssetSelectionDTO struct {
	AssetIDs []string `json:"asset_ids" minItems:"1" maxItems:"10000"`
}

// AssetPurgeRequestDTO names a selection or one Repository for an
// irreversible action, which confirm must be true to run (the embedded
// Confirmed is the old Confirm field, last as it was).
type AssetPurgeRequestDTO struct {
	AssetIDs     []string `json:"asset_ids,omitempty" maxItems:"10000"`
	RepositoryID *string  `json:"repository_id,omitempty"`
	httpapi.Confirmed
}

// AssetDeleteImpactDTO is what deleting a selection would move into the
// repository trash, and how long the trash keeps it.
type AssetDeleteImpactDTO struct {
	Assets        int                                    `json:"assets"`
	Files         int                                    `json:"files"`
	Bytes         int64                                  `json:"bytes"`
	Repositories  httpapi.List[AssetImpactRepositoryDTO] `json:"repositories"`
	RetentionDays int                                    `json:"retention_days"`
}

// AssetImpactRepositoryDTO names a repository a deletion touches.
type AssetImpactRepositoryDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AssetLifecycleResultDTO reports what a lifecycle action did.
type AssetLifecycleResultDTO struct {
	Files   int                                `json:"files"`
	Assets  int                                `json:"assets"`
	Entries int64                              `json:"entries"`
	Bytes   int64                              `json:"bytes"`
	Renamed httpapi.List[AssetRestoredPathDTO] `json:"renamed"`
}

// AssetRestoredPathDTO is a restored file that took a free sibling name
// because its original path was taken.
type AssetRestoredPathDTO struct {
	AssetID      string `json:"asset_id"`
	OriginalPath string `json:"original_path"`
	RestoredPath string `json:"restored_path"`
}

// AssetTrashHoldsDTO lists the Assets whose trashed files are held out of
// automatic expiry because the Trash inherited them from a Repository that
// was opened, copied, or restored into this catalog. RetentionDays is how long
// the other trashed files are kept before they are deleted permanently.
type AssetTrashHoldsDTO struct {
	AssetIDs      httpapi.List[string] `json:"asset_ids"`
	Count         int                  `json:"count" example:"3"`
	RetentionDays int                  `json:"retention_days" example:"30"`
}

// AssetRetentionAcceptedDTO reports how many held trashed files now follow
// the ordinary retention, counted from the acceptance.
type AssetRetentionAcceptedDTO struct {
	Entries int64 `json:"entries" example:"3"`
}

// ---- the request ----

// caller is who asks: nobody for an anonymous call of an OptionalUser route.
func caller(c *httpapi.Call) trash.Caller {
	if c.Principal == nil {
		return trash.Caller{}
	}
	return trash.Caller{Signed: true, User: c.Principal.User, Admin: c.Principal.IsAdmin()}
}

// scopeOf is the owner scope of a Repository-wide action for p, the signed-in
// caller RequirePrincipal answered (legacy: httpx.OwnerScope, nil for an
// administrator). It takes the Principal, not the Call, so it cannot be reached
// with nobody: the old anonymous every-owner scope (B1) is gone (amendment 567).
//
// TODO(port): the table of owners in DESIGN 6.3 names this site for empty-trash
// only; the old remove-missing and accept-retention of a Repository, which only
// an administrator may ask, also took no owner argument and read every owner's
// entries, so they take this scope too.
func scopeOf(p httpapi.Principal) owner.Scope {
	if p.IsAdmin() {
		// An administrator's empty-trash covers every owner (B4: a documented
		// administrator power).
		return owner.Everyone()
	}
	return owner.Of(p.User)
}

// readScopeOf is the scope of the held Assets for p, the signed-in caller
// RequirePrincipal answered: the scope the gate put in the ReadScope, one
// user's own for a user, every owner's for an administrator (amendment 567).
func readScopeOf(p httpapi.Principal) owner.Scope {
	return p.Scope()
}

func parseID(text string) (id.ID, error) {
	v, err := id.Parse(text)
	if err != nil {
		return id.ID{}, httpapi.BadRequest(err)
	}
	return v, nil
}

// checkedIDs is the old authorizeSelection loop (legacy: lifecycle.go:393-412): the
// ids are parsed in order and each Asset is checked as it comes, so an Asset
// that fails its check before a malformed id answers its own refusal, and the
// malformed id answers 400 only when everything before it passed. authorize
// checks the ids parsed so far, in order.
func checkedIDs(texts []string, authorize func(ids []id.ID) error) ([]id.ID, error) {
	ids := make([]id.ID, 0, len(texts))
	var malformed error
	for _, t := range texts {
		v, err := id.Parse(t)
		if err != nil {
			malformed = httpapi.BadRequest(err)
			break
		}
		ids = append(ids, v)
	}
	if err := authorize(ids); err != nil {
		return nil, fail(err)
	}
	if malformed != nil {
		return nil, malformed
	}
	return ids, nil
}

// purge is a checked confirmed request: the Assets named, the Repository, and
// who asks (legacy: purgeRequest).
type purge struct {
	sel        ops.Selected
	repository id.ID
	meta       ops.Meta
}

// purgeRequest checks a confirmed selection or Repository in the old order
// (legacy: lifecycle.go:384-418): the confirmation (Register refused a body
// without it before the handler), exactly one of the two (none of either for an
// empty trash, which then covers the caller's scope), a Repository only for an
// administrator, the Repository's id and its existence, and every selected
// Asset accessible.
func purgeRequest(w Writes, c *httpapi.Call, in *AssetPurgeInput, empty bool) (purge, error) {
	var out purge
	body := in.Body
	who := caller(c)
	// AuthorizeSelection reads the choice of the body, not its ids: the ids are
	// parsed after the administrator check, as the old handler did.
	if err := trash.AuthorizeSelection(who, trash.Selection{
		Assets: make([]id.ID, len(body.AssetIDs)), HasRepository: body.RepositoryID != nil, Confirm: body.Confirm, Empty: empty,
	}); err != nil {
		return out, selectionFailure(err)
	}
	dl := c.Deadline(wait.WriteForeground)
	if body.RepositoryID != nil {
		var err error
		if out.repository, err = parseID(*body.RepositoryID); err != nil {
			return out, err
		}
		if err := w.CheckRepository(dl, out.repository); err != nil {
			if errors.Is(err, storage.ErrRepositoryNotFound) {
				return out, problem.Refuse(problem.AboutNotFound, err)
			}
			return out, err
		}
	}
	if _, err := checkedIDs(body.AssetIDs, func(ids []id.ID) error {
		var err error
		out.sel, err = w.Authorize(dl, who, ids)
		return err
	}); err != nil {
		return out, err
	}
	out.meta = ops.MetaOf(who, strings.TrimSpace(in.Key))
	out.meta.Confirmation = trash.ConfirmationExplicit
	return out, nil
}

// oldText is an error whose text is the old server's, capital letter and all
// (legacy: lifecycle.go purgeRequest).
type oldText string

func (m oldText) Error() string { return string(m) }

// selectionFailure is the 400 or 403 of a body AuthorizeSelection refused.
func selectionFailure(err error) error {
	switch {
	case errors.Is(err, trash.ErrAdminRequired):
		return problem.Refuse(problem.AboutForbidden, oldText(trash.AdminRequiredMessage))
	case errors.Is(err, trash.ErrConfirm), errors.Is(err, trash.ErrChoose):
		return problem.Refuse(problem.AboutBadRequest, err)
	}
	return err
}

// fail is the refusal an operation's error is (legacy: trashFailure): a refused
// move is the typed Asset Problem of its reason, or repository/conflict with the
// reason as its conflict type and the actions the Web may offer; a Repository a
// storage command holds, a claim another action holds and a stopping server are
// repository/busy; everything else is the plain error.
func fail(err error) error {
	var refusal problem.Refusal
	var rejection *trash.Rejection
	switch {
	case err == nil:
		return nil
	case errors.As(err, &refusal):
		return err
	case errors.As(err, &rejection):
		return rejectionFailure(err, rejection)
	case isBusy(err):
		return problem.Refuse(problem.RepositoryBusy, err)
	}
	return err
}

func isBusy(err error) bool {
	return errors.Is(err, storage.ErrRepositoryBusy) || errors.Is(err, trash.ErrJournalRunning) ||
		errors.Is(err, repofs.ErrBusy) || errors.Is(err, repofs.ErrStopped)
}

func rejectionFailure(err error, r *trash.Rejection) error {
	if isBusy(r.Cause) {
		return problem.Refuse(problem.RepositoryBusy, err)
	}
	switch r.Reason {
	case trash.ReasonRepositoryOffline:
		return problem.Refuse(problem.AssetOffline, err)
	case trash.ReasonAssetMissing, trash.ReasonTrashFileMissing:
		return problem.Refuse(problem.AssetMissing, err)
	}
	out := problem.Refuse(problem.RepositoryConflict, err)
	out.ConflictType, out.Actions = problem.Str(r.Reason), r.Actions()
	if !r.Repository.IsZero() {
		out.RepositoryID = r.Repository.String()
	}
	return out
}

func purgeDTO(r ops.PurgeResult) *AssetLifecycleOutput {
	return &AssetLifecycleOutput{Body: AssetLifecycleResultDTO{Files: r.Files, Assets: r.Assets, Entries: r.Entries, Bytes: r.Bytes, Renamed: httpapi.List[AssetRestoredPathDTO]{}}}
}

func restoreDTO(r ops.RestoreResult) *AssetLifecycleOutput {
	out := AssetLifecycleResultDTO{Files: r.Files, Renamed: make(httpapi.List[AssetRestoredPathDTO], 0, len(r.Renamed))}
	for _, f := range r.Renamed {
		out.Renamed = append(out.Renamed, AssetRestoredPathDTO{AssetID: f.Asset.String(), OriginalPath: f.Original, RestoredPath: f.Restored})
	}
	return &AssetLifecycleOutput{Body: out}
}

func message(text string) *MessageOutput {
	return &MessageOutput{Body: dto.MessageResponseDTO{Message: text}}
}

// ---- the Read operations ----

func availability(reads Reads, c *httpapi.Call, in *AssetInput) (*MessageOutput, error) {
	aid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	got, err := reads.Availability(c.Read.Reader, c.Deadline(wait.ReadSnapshot), caller(c), aid)
	if err != nil {
		return nil, fail(err)
	}
	var code problem.Code
	switch got {
	case ops.Offline:
		code = problem.AssetOffline
	case ops.Trashed:
		code = problem.AssetTrashed
	case ops.Missing:
		code = problem.AssetMissing
	case ops.Available:
		return message("available"), nil
	}
	return nil, problem.Refuse(code, errors.New("asset unavailable"))
}

// trashHolds lists the held Assets; a blank repository_id is none (legacy:
// RepositoryScope.repository, assets.go:953-963). Its first statement refuses an
// anonymous caller, an invalid or expired token included, 401
// auth/authentication-required, before the parameter is parsed or anything is
// read (amendment 567, B1 fixed); a signed-in one reads in readScopeOf(p).
func trashHolds(reads Reads, c *httpapi.Call, in *TrashHoldsInput) (*AssetTrashHoldsOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	var repository id.ID
	if raw := strings.TrimSpace(in.RepositoryID); raw != "" {
		var err error
		if repository, err = parseID(raw); err != nil {
			return nil, err
		}
	}
	held, err := reads.Held(c.Read.Reader, c.Deadline(wait.ReadSnapshot), readScopeOf(p), repository)
	if err != nil {
		return nil, fail(err)
	}
	out := AssetTrashHoldsDTO{AssetIDs: make(httpapi.List[string], 0, len(held)), Count: len(held), RetentionDays: reads.RetentionDays()}
	for _, a := range held {
		out.AssetIDs = append(out.AssetIDs, a.String())
	}
	return &AssetTrashHoldsOutput{Body: out}, nil
}

// ---- the Write operations ----

func deleteImpact(w Writes, c *httpapi.Call, in *DeleteImpactInput) (*AssetDeleteImpactOutput, error) {
	dl := c.Deadline(wait.ReadSnapshot)
	ids, err := checkedIDs(in.Body.AssetIDs, func(ids []id.ID) error {
		_, err := w.Authorize(dl, caller(c), ids)
		return err
	})
	if err != nil {
		return nil, err
	}
	got, err := w.Impact(dl, caller(c), ids)
	if err != nil {
		return nil, fail(err)
	}
	out := AssetDeleteImpactDTO{
		Assets: got.Assets, Files: got.Files, Bytes: got.Bytes, RetentionDays: got.RetentionDays,
		Repositories: make(httpapi.List[AssetImpactRepositoryDTO], 0, len(got.Repositories)),
	}
	for _, r := range got.Repositories {
		out.Repositories = append(out.Repositories, AssetImpactRepositoryDTO{ID: r.ID.String(), Name: r.Name})
	}
	return &AssetDeleteImpactOutput{Body: out}, nil
}

func trashAssets(w Writes, c *httpapi.Call, in *AssetSelectionInput) (*AssetLifecycleOutput, error) {
	ids, err := checkedIDs(in.Body.AssetIDs, func(ids []id.ID) error {
		_, err := w.Authorize(c.Deadline(wait.WriteForeground), caller(c), ids)
		return err
	})
	if err != nil {
		return nil, err
	}
	// TODO(port): the design bounds no request deadline for a trash action
	// (6.5); the Lease budget, the one a merge's Delete runs under, is used for
	// the Delete, the Restore and the purges.
	got, err := w.Delete(c.Deadline(wait.Lease), caller(c), ids, strings.TrimSpace(in.Key))
	if err != nil {
		return nil, fail(err)
	}
	return &AssetLifecycleOutput{Body: AssetLifecycleResultDTO{
		Files: got.Files, Assets: got.Assets, Bytes: got.Bytes, Renamed: httpapi.List[AssetRestoredPathDTO]{},
	}}, nil
}

func restoreAssets(w Writes, c *httpapi.Call, in *AssetSelectionInput) (*AssetLifecycleOutput, error) {
	ids, err := checkedIDs(in.Body.AssetIDs, func(ids []id.ID) error {
		_, err := w.Authorize(c.Deadline(wait.WriteForeground), caller(c), ids)
		return err
	})
	if err != nil {
		return nil, err
	}
	got, err := w.Restore(c.Deadline(wait.Lease), caller(c), ids, strings.TrimSpace(in.Key))
	if err != nil {
		return nil, fail(err)
	}
	return restoreDTO(got), nil
}

func deletePermanently(w Writes, c *httpapi.Call, in *AssetPurgeInput) (*AssetLifecycleOutput, error) {
	req, err := purgeRequest(w, c, in, false)
	if err != nil {
		return nil, err
	}
	if !req.repository.IsZero() {
		return nil, problem.Refuse(problem.AboutBadRequest, trash.ErrSelectionRequired)
	}
	got, err := w.DeletePermanently(c.Deadline(wait.Lease), req.sel, req.meta)
	if err != nil {
		return nil, fail(err)
	}
	return purgeDTO(got), nil
}

func removeMissing(w Writes, c *httpapi.Call, in *AssetPurgeInput) (*AssetLifecycleOutput, error) {
	req, err := purgeRequest(w, c, in, false)
	if err != nil {
		return nil, err
	}
	// purgeRequest refused nobody already, as recorded (401 for a selection,
	// 403 for a Repository), so this refusal is unreachable (amendment 567).
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	got, err := w.RemoveMissing(c.Deadline(wait.Lease), req.sel, req.repository, scopeOf(p), req.meta)
	if err != nil {
		return nil, fail(err)
	}
	return purgeDTO(got), nil
}

// emptyTrash is POST /api/v1/assets/empty-trash. Its first statement refuses an
// anonymous caller, an invalid or expired token included, 401
// auth/authentication-required, after huma's validation (a body without
// `confirm: true` is still 400) and before the body's checks or any read
// (amendment 567, B1 fixed); a signed-in one empties scopeOf(p).
func emptyTrash(w Writes, c *httpapi.Call, in *AssetPurgeInput) (*AssetLifecycleOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	req, err := purgeRequest(w, c, in, true)
	if err != nil {
		return nil, err
	}
	got, err := w.EmptyTrash(c.Deadline(wait.Lease), scopeOf(p), req.repository, req.meta)
	if err != nil {
		return nil, fail(err)
	}
	return purgeDTO(got), nil
}

func acceptRetention(w Writes, c *httpapi.Call, in *AssetPurgeInput) (*AssetRetentionAcceptedOutput, error) {
	req, err := purgeRequest(w, c, in, false)
	if err != nil {
		return nil, err
	}
	// purgeRequest refused nobody already, as recorded (401 for a selection,
	// 403 for a Repository), so this refusal is unreachable (amendment 567).
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	got, err := w.AcceptRetention(c.Deadline(wait.WriteForeground), req.sel, req.repository, scopeOf(p), req.meta)
	if err != nil {
		return nil, fail(err)
	}
	return &AssetRetentionAcceptedOutput{Body: AssetRetentionAcceptedDTO{Entries: got}}, nil
}

func deleteAsset(w Writes, c *httpapi.Call, in *AssetLifecycleInput) (*MessageOutput, error) {
	aid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	if _, err := w.Delete(c.Deadline(wait.Lease), caller(c), []id.ID{aid}, strings.TrimSpace(in.Key)); err != nil {
		return nil, fail(err)
	}
	return message("Asset deleted successfully"), nil
}

func restoreAsset(w Writes, c *httpapi.Call, in *AssetLifecycleInput) (*AssetLifecycleOutput, error) {
	aid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	got, err := w.Restore(c.Deadline(wait.Lease), caller(c), []id.ID{aid}, strings.TrimSpace(in.Key))
	if err != nil {
		return nil, fail(err)
	}
	return restoreDTO(got), nil
}
