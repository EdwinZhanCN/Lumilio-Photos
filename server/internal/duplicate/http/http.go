// Package http is the HTTP edge of the duplicate unit: the group list, one
// group, the summary, the detection, and the merge, its undo and the dismissal
// of a group, registered through huma as the old server registered them (DESIGN 9.1,
// amendment 483; legacy: server/internal/api/duplicates). huma has already
// checked the gates of gates.tsv (signed in and initialized, and an
// administrator for the detection) and the parameters and the JSON bodies
// against the contract; a handler maps what it is given to the operations of
// internal/duplicate/ops and the answers to the contract's DTOs.
package http

import (
	"encoding/json"
	"errors"
	nethttp "net/http"
	"strings"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/duplicate"
	"lumilio.dev/server/internal/duplicate/ops"
	"lumilio.dev/server/internal/duplicate/store"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/trash"
)

// Reads is what the Read operations ask of the unit, on the request's own
// reader. It holds no writer (DESIGN 9.3).
type Reads interface {
	Groups(rd *catalog.Reader, dl wait.Deadline, sc owner.Scope, f ops.Filter) (ops.Listing, error)
	Group(rd *catalog.Reader, dl wait.Deadline, sc owner.Scope, gid id.ID) (ops.Group, error)
	Summary(rd *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) (duplicate.Summary, error)
}

// Writes is what the Write operations ask of the unit.
type Writes interface {
	Detect(dl wait.Deadline, sc owner.Scope, repository id.ID) (ops.Detection, error)
	Merge(dl wait.Deadline, sc owner.Scope, in ops.MergeIn) (store.Merged, error)
	Dismiss(dl wait.Deadline, sc owner.Scope, gid id.ID) error
	Undo(dl wait.Deadline, sc owner.Scope, gid id.ID, user owner.UserID) error
}

var (
	_ Reads  = (*ops.Reads)(nil)
	_ Writes = (*ops.Service)(nil)
)

var duplicatesTags = []string{"duplicates"}

// problems are the documented error responses of an operation, each described
// by its status text (legacy: api/duplicates/duplicates.go:88-95).
func problems(statuses ...int) []httpapi.Problem {
	out := make([]httpapi.Problem, 0, len(statuses))
	for _, status := range statuses {
		out = append(out, httpapi.Problem{Status: status, Description: nethttp.StatusText(status)})
	}
	return out
}

// Register adds the seven operations to api, in the old registration order
// (legacy: api/duplicates/duplicates.go:84-324). The gates are gates.tsv's
// (signed in and initialized, and an administrator for the detection); the
// three GETs are Read operations, the rest change the catalog.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/duplicates/summary",
		Summary:     "Get duplicate detection summary",
		Description: "Returns counts and recoverable space for pending duplicate groups, scoped by optional repository_id.",
		Tags:        duplicatesTags,
		Access:      httpapi.Read,
		Problems:    problems(nethttp.StatusBadRequest, nethttp.StatusInternalServerError),
	}, read(reads, summary))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/duplicates/groups",
		Summary:     "List duplicate groups",
		Description: "Paginated list of duplicate groups, scoped by repository and status (default pending).",
		Tags:        duplicatesTags,
		Access:      httpapi.Read,
		Problems:    problems(nethttp.StatusBadRequest, nethttp.StatusInternalServerError),
	}, read(reads, listGroups))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/duplicates/groups/{id}",
		Summary:     "Get a duplicate group",
		Description: "Returns one duplicate group with all assets and evidence edges.",
		Tags:        duplicatesTags,
		Access:      httpapi.Read,
		Problems:    problems(nethttp.StatusNotFound),
	}, read(reads, getGroup))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/duplicates/detect",
		Summary:     "Detect duplicates for a repository",
		Description: "Rebuilds the pending duplicate graph for a repository by combining exact-hash and pHash edges.",
		Tags:        duplicatesTags,
		Access:      httpapi.Write,
		Problems:    problems(nethttp.StatusBadRequest, nethttp.StatusInternalServerError),
	}, write(writes, detect))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/duplicates/groups/{id}/merge",
		Summary:     "Merge a duplicate group",
		Description: "Keeps the chosen asset, unions metadata from duplicates, and soft-deletes the remaining members.",
		Tags:        duplicatesTags,
		Access:      httpapi.Write,
		Problems:    problems(nethttp.StatusBadRequest, nethttp.StatusNotFound, nethttp.StatusConflict, nethttp.StatusInternalServerError),
	}, write(writes, merge))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/duplicates/groups/{id}/dismiss",
		Summary:     "Dismiss a duplicate group",
		Description: "Marks a duplicate group as dismissed without merging any assets.",
		Tags:        duplicatesTags,
		Access:      httpapi.Write,
		Problems:    problems(nethttp.StatusNotFound, nethttp.StatusConflict),
	}, write(writes, dismiss))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/duplicates/groups/{id}/undo",
		Summary:     "Undo the merge of a duplicate group",
		Description: "Restores the assets the merge moved to the trash, takes from the kept asset what the merge gave it and nobody changed since, and makes the group pending again.",
		Tags:        duplicatesTags,
		Access:      httpapi.Write,
		Problems:    problems(nethttp.StatusNotFound, nethttp.StatusConflict, nethttp.StatusInternalServerError),
	}, write(writes, undo))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// ---- inputs and outputs (legacy: api/duplicates/duplicates.go:21-82) ----

// SummaryInput optionally scopes the summary to one repository.
type SummaryInput struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Repository UUID to scope the summary"`
}

// SummaryOutput is the Utilities Rail card's metrics.
type SummaryOutput struct {
	Body DuplicateSummaryDTO
}

// ListGroupsInput filters and pages the duplicate groups. A limit outside
// 1–100 is the default 20, and a negative offset 0, as before Huma.
type ListGroupsInput struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Repository UUID"`
	Status       string `query:"status" enum:"pending,merged,dismissed" doc:"Group status; defaults to pending"`
	Limit        int    `query:"limit" default:"20" doc:"Page size (1-100)"`
	Offset       int    `query:"offset" default:"0" doc:"Page offset"`
}

// ListGroupsOutput is one page of duplicate groups.
type ListGroupsOutput struct {
	Body ListDuplicateGroupsResponseDTO
}

// GroupInput names a duplicate group.
type GroupInput struct {
	ID string `path:"id" format:"uuid" doc:"Duplicate group UUID"`
}

// GroupOutput is one duplicate group with its evidence edges.
type GroupOutput struct {
	Body DuplicateGroupDTO
}

// DetectInput names the repository to scan.
type DetectInput struct {
	Body DetectDuplicatesRequestDTO
}

// DetectOutput summarizes the detection run.
type DetectOutput struct {
	Body DetectDuplicatesResponseDTO
}

// MergeInput is the keeper and policy of a merge.
type MergeInput struct {
	ID             string `path:"id" format:"uuid" doc:"Duplicate group UUID"`
	IdempotencyKey string `header:"Idempotency-Key" doc:"Optional key that makes a retried merge one trash request"`
	Body           MergeDuplicateGroupRequestDTO
}

// MergeOutput summarizes the merge.
type MergeOutput struct {
	Body MergeDuplicateGroupResponseDTO
}

// UndoOutput reports that the merge was undone.
type UndoOutput struct {
	Body dto.MessageResponseDTO
}

// DismissOutput reports that the group was dismissed.
type DismissOutput struct {
	Body dto.MessageResponseDTO
}

// ---- the DTOs, field for field and tag for tag the old server's (legacy:
// api/duplicates/types.go) ----

// DuplicateAssetDTO describes a single member of a duplicate group.
// The embedded asset gives the UI everything it needs to render the thumbnail
// while role/file_size drive the merge picker UX.
type DuplicateAssetDTO struct {
	Asset    dto.AssetDTO `json:"asset"`
	Role     string       `json:"role" example:"keeper" enum:"keeper,duplicate,candidate"`
	FileSize int64        `json:"file_size" example:"6291456"`
	// Path is where the file is in the group's Repository, from its root.
	Path string `json:"path,omitempty" example:"2025/03/IMG_0001.jpg"`
}

// DuplicateEdgeDTO is the per-pair evidence behind a duplicate group, used by
// the UI to explain why the system flagged two photos as duplicates.
type DuplicateEdgeDTO struct {
	AssetIDA   string  `json:"asset_id_a" example:"550e8400-e29b-41d4-a716-446655440000"`
	AssetIDB   string  `json:"asset_id_b" example:"660e8400-e29b-41d4-a716-446655440001"`
	Method     string  `json:"method" example:"exact" enum:"exact,phash"`
	Distance   float64 `json:"distance" example:"0"`
	Confidence float64 `json:"confidence" example:"1.0"`
}

// DuplicateGroupDTO is one connected component of the duplicate graph.
type DuplicateGroupDTO struct {
	GroupID                  string     `json:"group_id" example:"7c0a4220-1f15-4eb5-94e1-1f4b1d3e4f12"`
	RepositoryID             string     `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Method                   string     `json:"method" example:"mixed" enum:"exact,phash,mixed"`
	Status                   string     `json:"status" example:"pending" enum:"pending,merged,dismissed"`
	AssetCount               int32      `json:"asset_count" example:"3"`
	TotalSize                int64      `json:"total_size" example:"15728640"`
	RecoverableBytes         int64      `json:"recoverable_bytes" example:"10485760"`
	RecommendedKeeperAssetID *string    `json:"recommended_keeper_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	KeeperAssetID            *string    `json:"keeper_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	DetectionVersion         string     `json:"detection_version" example:"duplicates-v2"`
	DetectedAt               time.Time  `json:"detected_at" example:"2026-05-12T08:23:45Z"`
	ResolvedAt               *time.Time `json:"resolved_at,omitempty" example:"2026-05-12T08:25:00Z"`
	// CanUndo is true for a merge that can be undone: no photo of it was deleted
	// for good, the kept one is still in the library and no later merge of one
	// of them stands.
	CanUndo bool                            `json:"can_undo" example:"false"`
	Assets  httpapi.List[DuplicateAssetDTO] `json:"assets"`
	Edges   httpapi.List[DuplicateEdgeDTO]  `json:"edges,omitempty"`
}

// DuplicateSummaryDTO powers the Utilities Rail entry card.
type DuplicateSummaryDTO struct {
	PendingGroups     int64      `json:"pending_groups" example:"7"`
	MergedGroups      int64      `json:"merged_groups" example:"2"`
	DismissedGroups   int64      `json:"dismissed_groups" example:"0"`
	PendingAssets     int64      `json:"pending_assets" example:"18"`
	RecoverableAssets int64      `json:"recoverable_assets" example:"11"`
	RecoverableBytes  int64      `json:"recoverable_bytes" example:"68157440"`
	LastDetectedAt    *time.Time `json:"last_detected_at,omitempty" example:"2026-05-12T08:23:45Z"`
}

// ListDuplicateGroupsResponseDTO is the paginated list response.
type ListDuplicateGroupsResponseDTO struct {
	Groups httpapi.List[DuplicateGroupDTO] `json:"groups"`
	Total  int64                           `json:"total" example:"7"`
	Limit  int                             `json:"limit" example:"20"`
	Offset int                             `json:"offset" example:"0"`
}

// DetectDuplicatesRequestDTO is the body for POST /duplicates/detect.
type DetectDuplicatesRequestDTO struct {
	RepositoryID string `json:"repository_id" format:"uuid" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// DetectDuplicatesResponseDTO summarizes a detection run for the UI.
type DetectDuplicatesResponseDTO struct {
	Groups         int       `json:"groups" example:"7"`
	ExactGroups    int       `json:"exact_groups" example:"4"`
	PHashGroups    int       `json:"phash_groups" example:"2"`
	MixedGroups    int       `json:"mixed_groups" example:"1"`
	AssetsAffected int       `json:"assets_affected" example:"18"`
	GeneratedAt    time.Time `json:"generated_at" example:"2026-05-12T08:23:45Z"`
}

// MergeDuplicatePolicyDTO mirrors duplicates.MergeMetadataPolicy. Each flag is
// optional and defaults to the Apple Photos-style "union safe metadata" set.
type MergeDuplicatePolicyDTO struct {
	Albums      *bool `json:"albums,omitempty" example:"true"`
	Tags        *bool `json:"tags,omitempty" example:"true"`
	Rating      *bool `json:"rating,omitempty" example:"true"`
	Liked       *bool `json:"liked,omitempty" example:"true"`
	Description *bool `json:"description,omitempty" example:"true"`
	// Faces re-parents face_items onto the keeper. Only applied for exact
	// duplicate groups (the service enforces this constraint).
	Faces *bool `json:"faces,omitempty" example:"false"`
}

// MergeDuplicateGroupRequestDTO is the body for POST /duplicates/groups/:id/merge.
type MergeDuplicateGroupRequestDTO struct {
	KeeperAssetID     string                   `json:"keeper_asset_id" format:"uuid" example:"550e8400-e29b-41d4-a716-446655440000"`
	DuplicateAssetIDs []string                 `json:"duplicate_asset_ids,omitempty" example:"660e8400-e29b-41d4-a716-446655440001"`
	Policy            *MergeDuplicatePolicyDTO `json:"policy,omitempty"`
}

// MergeDuplicateGroupResponseDTO summarizes the merge result for the UI.
type MergeDuplicateGroupResponseDTO struct {
	GroupID          string               `json:"group_id" example:"7c0a4220-1f15-4eb5-94e1-1f4b1d3e4f12"`
	KeeperAssetID    string               `json:"keeper_asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	MergedDuplicates httpapi.List[string] `json:"merged_duplicates" example:"660e8400-e29b-41d4-a716-446655440001"`
	RecoveredBytes   int64                `json:"recovered_bytes" example:"10485760"`
}

// parseID reads a UUID of the request; one that is not is a 400 (legacy:
// parseGroupID, uuid.Parse of a body's identifier).
func parseID(text string) (id.ID, error) {
	v, err := id.Parse(text)
	if err != nil {
		return id.ID{}, httpapi.BadRequest(err)
	}
	return v, nil
}

// optionalRepository is the repository_id query parameter, trimmed; none is the
// zero id (legacy: optionalRepositoryID).
func optionalRepository(raw string) (id.ID, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return id.ID{}, nil
	}
	return parseID(raw)
}

// caller is the signed-in principal of a Write operation; the gate refused
// anonymous callers; this guard is unreachable.
func caller(c *httpapi.Call) (httpapi.Principal, error) {
	if c.Principal == nil {
		return httpapi.Principal{}, problem.Refuse(problem.AboutUnauthorized, errors.New("unauthorized"))
	}
	return *c.Principal, nil
}

// fail is the refusal an operation's error is (legacy: the switch of each
// handler): a Delete the trash refused is its reason's Problem, a group that
// is absent or another user's 404, a resolved group 409, as is an undo of one
// that is not merged, has lost a photo or has a later merge on top, a keeper or
// duplicate selection the group cannot take 400, everything else (no trash, a merge
// that failed after the Delete) the plain error, an internal error. The
// trash's rejection is read first, as the old merge read it.
func fail(err error) error {
	var refusal problem.Refusal
	var rejection *trash.Rejection
	switch {
	case err == nil:
		return nil
	case errors.As(err, &refusal):
		return err
	case errors.As(err, &rejection):
		return trashFailure(err, rejection)
	case errors.Is(err, duplicate.ErrNotFound):
		return problem.Refuse(problem.AboutNotFound, err)
	case errors.Is(err, duplicate.ErrAlreadyResolved), errors.Is(err, duplicate.ErrNotMerged), errors.Is(err, duplicate.ErrUndoGone),
		errors.Is(err, duplicate.ErrSuperseded):
		return problem.Refuse(problem.AboutConflict, err)
	case errors.Is(err, duplicate.ErrKeeperInvalid):
		return problem.Refuse(problem.AboutBadRequest, err)
	}
	return err
}

// trashFailure is the Problem of a refused trash move: the typed Asset Problems
// for an unavailable file, and repository/conflict, with the reason as its
// conflict type and the actions the Web may offer, for a changed file or
// another refusal (legacy: trashFailure).
func trashFailure(err error, r *trash.Rejection) error {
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

// summary is GET /api/v1/duplicates/summary (legacy: duplicates.go:97-123).
func summary(reads Reads, c *httpapi.Call, in *SummaryInput) (*SummaryOutput, error) {
	repository, err := optionalRepository(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	s, err := reads.Summary(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, repository)
	if err != nil {
		return nil, fail(err)
	}
	return &SummaryOutput{Body: DuplicateSummaryDTO{
		PendingGroups: s.PendingGroups, MergedGroups: s.MergedGroups, DismissedGroups: s.DismissedGroups,
		PendingAssets: s.PendingAssets, RecoverableAssets: s.RecoverableAssets, RecoverableBytes: s.RecoverableBytes,
		LastDetectedAt: utc(s.LastDetectedAt),
	}}, nil
}

// listGroups is GET /api/v1/duplicates/groups (legacy: duplicates.go:125-167).
func listGroups(reads Reads, c *httpapi.Call, in *ListGroupsInput) (*ListGroupsOutput, error) {
	repository, err := optionalRepository(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	got, err := reads.Groups(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, ops.Filter{
		Repository: repository, Status: duplicate.State(in.Status), Limit: int64(in.Limit), Offset: int64(in.Offset),
	})
	if err != nil {
		return nil, fail(err)
	}
	out := ListDuplicateGroupsResponseDTO{
		Groups: make(httpapi.List[DuplicateGroupDTO], 0, len(got.Groups)), Total: got.Total, Limit: int(got.Limit), Offset: int(got.Offset),
	}
	for _, g := range got.Groups {
		out.Groups = append(out.Groups, groupDTO(g, false))
	}
	return &ListGroupsOutput{Body: out}, nil
}

// getGroup is GET /api/v1/duplicates/groups/{id} (legacy: duplicates.go:169-191).
func getGroup(reads Reads, c *httpapi.Call, in *GroupInput) (*GroupOutput, error) {
	gid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	g, err := reads.Group(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, gid)
	if err != nil {
		return nil, fail(err)
	}
	return &GroupOutput{Body: groupDTO(g, true)}, nil
}

// detect is POST /api/v1/duplicates/detect (legacy: duplicates.go:193-217).
func detect(writes Writes, c *httpapi.Call, in *DetectInput) (*DetectOutput, error) {
	who, err := caller(c)
	if err != nil {
		return nil, err
	}
	repository, err := parseID(in.Body.RepositoryID)
	if err != nil {
		return nil, err
	}
	got, err := writes.Detect(c.Deadline(wait.WriteForeground), who.Scope(), repository)
	if err != nil {
		return nil, fail(err)
	}
	return &DetectOutput{Body: DetectDuplicatesResponseDTO{
		Groups: got.Groups, ExactGroups: got.Exact, PHashGroups: got.PHash, MixedGroups: got.Mixed,
		AssetsAffected: got.AssetsAffected, GeneratedAt: got.GeneratedAt.UTC(),
	}}, nil
}

// merge is POST /api/v1/duplicates/groups/{id}/merge (legacy:
// duplicates.go:219-287).
func merge(writes Writes, c *httpapi.Call, in *MergeInput) (*MergeOutput, error) {
	who, err := caller(c)
	if err != nil {
		return nil, err
	}
	gid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	keeper, err := parseID(in.Body.KeeperAssetID)
	if err != nil {
		return nil, err
	}
	dups := make([]id.ID, 0, len(in.Body.DuplicateAssetIDs))
	for _, raw := range in.Body.DuplicateAssetIDs {
		d, err := parseID(raw)
		if err != nil {
			return nil, err
		}
		dups = append(dups, d)
	}
	policy := duplicate.DefaultPolicy()
	if p := in.Body.Policy; p != nil {
		apply(&policy.Albums, p.Albums)
		apply(&policy.Tags, p.Tags)
		apply(&policy.Rating, p.Rating)
		apply(&policy.Liked, p.Liked)
		apply(&policy.Description, p.Description)
		apply(&policy.Faces, p.Faces)
	}
	got, err := writes.Merge(c.Deadline(wait.Lease), who.Scope(), ops.MergeIn{
		Request:   duplicate.MergeRequest{Group: gid, Keeper: keeper, Duplicates: dups, Policy: policy},
		RequestID: strings.TrimSpace(in.IdempotencyKey), User: who.User,
	})
	if err != nil {
		return nil, fail(err)
	}
	merged := make(httpapi.List[string], len(got.Duplicates))
	for i, d := range got.Duplicates {
		merged[i] = d.String()
	}
	return &MergeOutput{Body: MergeDuplicateGroupResponseDTO{
		GroupID: got.Group.String(), KeeperAssetID: got.Keeper.String(), MergedDuplicates: merged, RecoveredBytes: got.Recovered,
	}}, nil
}

// dismiss is POST /api/v1/duplicates/groups/{id}/dismiss (legacy:
// duplicates.go:289-313).
func dismiss(writes Writes, c *httpapi.Call, in *GroupInput) (*DismissOutput, error) {
	who, err := caller(c)
	if err != nil {
		return nil, err
	}
	gid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	if err := writes.Dismiss(c.Deadline(wait.WriteForeground), who.Scope(), gid); err != nil {
		return nil, fail(err)
	}
	return &DismissOutput{Body: dto.MessageResponseDTO{Message: "Duplicate group dismissed"}}, nil
}

// undo is POST /api/v1/duplicates/groups/{id}/undo.
func undo(writes Writes, c *httpapi.Call, in *GroupInput) (*UndoOutput, error) {
	who, err := caller(c)
	if err != nil {
		return nil, err
	}
	gid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	if err := writes.Undo(c.Deadline(wait.Lease), who.Scope(), gid, who.User); err != nil {
		return nil, fail(err)
	}
	return &UndoOutput{Body: dto.MessageResponseDTO{Message: "Duplicate merge undone"}}, nil
}

func apply(dst *bool, src *bool) {
	if src != nil {
		*dst = *src
	}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func optID(v id.ID) *string {
	if v.IsZero() {
		return nil
	}
	s := v.String()
	return &s
}

// groupDTO renders a group with the Assets of its members; a member whose Asset
// is gone is left out. Edges are included on request (the list omits them)
// (legacy: toGroupDTOs).
func groupDTO(g ops.Group, withEdges bool) DuplicateGroupDTO {
	grp := g.Detail.Group
	d := DuplicateGroupDTO{
		GroupID: grp.ID.String(), RepositoryID: grp.Repository.String(), Method: string(grp.Method), Status: string(grp.Status),
		AssetCount: int32(grp.AssetCount), TotalSize: grp.TotalSize, RecoverableBytes: duplicate.Recoverable(grp, g.Detail.Members),
		RecommendedKeeperAssetID: optID(grp.Recommended), KeeperAssetID: optID(grp.Keeper),
		DetectionVersion: grp.DetectionVersion, DetectedAt: grp.DetectedAt.UTC(), ResolvedAt: utc(grp.ResolvedAt),
		CanUndo: duplicate.CanUndo(grp, g.Detail.Members),
		Assets:  make(httpapi.List[DuplicateAssetDTO], 0, len(g.Detail.Members)),
	}
	for _, m := range g.Detail.Members {
		a, ok := g.Assets[m.Asset]
		if !ok {
			continue
		}
		d.Assets = append(d.Assets, DuplicateAssetDTO{Asset: assetDTO(a), Role: string(m.Role), FileSize: m.FileSize, Path: m.Path})
	}
	if withEdges {
		d.Edges = make(httpapi.List[DuplicateEdgeDTO], 0, len(g.Detail.Edges))
		for _, e := range g.Detail.Edges {
			d.Edges = append(d.Edges, DuplicateEdgeDTO{
				AssetIDA: e.A.String(), AssetIDB: e.B.String(), Method: string(e.Method), Distance: e.Distance, Confidence: e.Confidence,
			})
		}
	}
	return d
}

// assetDTO is the old ToAssetDTO of a member's Asset (legacy:
// api/assetquery/types.go:106-154): the file size, the hash, the predictions
// and the stack are left out, as the old ToAssetDTO left them.
func assetDTO(a assetstore.Asset) dto.AssetDTO {
	ownerID := int32(a.Owner)
	d := dto.AssetDTO{
		AssetID: a.ID.String(), OwnerID: &ownerID, ContentID: a.ContentID.String(), Type: string(a.Type),
		OriginalFilename: a.OriginalFilename, MimeType: a.MimeType, Width: narrow(a.Width), Height: narrow(a.Height), Duration: a.Duration,
		UploadTime: a.UploadTime.UTC(), GPSLatitude: a.GPSLatitude, GPSLongitude: a.GPSLongitude, Rating: narrow(a.Rating),
		LifecycleState: string(a.Lifecycle), Status: dto.AssetStatusDTO{State: statusState(a.Status)},
		Colors: dto.ColorsOf(a.Colors),
	}
	if a.TakenTime != nil {
		t := a.TakenTime.UTC()
		d.TakenTime = &t
	}
	if a.CaptureOffsetMinutes != nil {
		v := int16(*a.CaptureOffsetMinutes)
		d.CaptureOffsetMinutes = &v
	}
	liked := a.Liked
	d.Liked = &liked
	if a.SpecificMetadata != "" {
		d.Metadata = json.RawMessage(a.SpecificMetadata)
	}
	return d
}

func narrow(v *int64) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

// The three states of an Asset's processing as the product shows it (legacy:
// assetquery.ToAssetStatusDTO).
const (
	stateProcessing = "processing"
	stateCompleted  = "completed"
	stateFailed     = "failed"
)

// statusState reads the catalog's status column: any value it cannot read as
// one of the three states counts as processing.
func statusState(raw string) string {
	var stored struct {
		State string `json:"state"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &stored) != nil {
		return stateProcessing
	}
	switch stored.State {
	case stateCompleted, stateFailed, stateProcessing:
		return stored.State
	}
	return stateProcessing
}
