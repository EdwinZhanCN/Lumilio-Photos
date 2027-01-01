// Package http is the HTTP edge of event-svc: the thirteen Event operations
// and the two Person relation reads, registered through huma as the old
// server registered them (DESIGN 9.1, amendment 483; legacy:
// server/internal/api/events). huma has already checked the gates of
// gates.tsv, the parameters and the JSON bodies against the contract; a
// handler reads the identifiers the old handler read, in its order, maps what
// it is given to the operations of internal/event/ops and the answers to the
// contract's DTOs.
package http

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	nethttp "net/http"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/compose"
	"lumilio.dev/server/internal/event/ops"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/share"
)

// Reads is what the Read operations ask of the unit: every read is on the
// request's own reader, in the signed-in user's events. It holds no writer
// (DESIGN 9.3).
type Reads interface {
	List(r *catalog.Reader, dl wait.Deadline, user owner.UserID, q compose.ListQuery) (compose.Listed, error)
	Detail(r *catalog.Reader, dl wait.Deadline, user owner.UserID, ev string, repository string) (compose.Detail, error)
	Assets(r *catalog.Reader, dl wait.Deadline, user owner.UserID, ev string, repository string, limit int) (compose.AssetsPage, error)
	Route(r *catalog.Reader, dl wait.Deadline, user owner.UserID, ev string) ([]compose.Point, error)
	EventRelations(r *catalog.Reader, dl wait.Deadline, user owner.UserID, ev string) (compose.Relations, error)
	PersonRelations(r *catalog.Reader, dl wait.Deadline, user owner.UserID, person int64, relation string) (compose.Relations, error)
	RebuildStatus(r *catalog.Reader, dl wait.Deadline, user owner.UserID) (eventstore.RebuildStatus, error)
}

// Writes is what the Write operations ask of the unit.
type Writes interface {
	Merge(dl wait.Deadline, user owner.UserID, ids []string, survivor string) (ops.Corrected, error)
	Split(dl wait.Deadline, user owner.UserID, ev, beforeMedia string) (ops.Corrected, error)
	AddAssets(dl wait.Deadline, user owner.UserID, ev string, assets []string) (ops.Corrected, error)
	RemoveMember(dl wait.Deadline, user owner.UserID, ev, media string) (ops.Corrected, error)
	Patch(dl wait.Deadline, user owner.UserID, ev string, p event.Patch) (ops.Corrected, error)
	Share(dl wait.Deadline, user owner.UserID, ev string, in ops.ShareRequest) (share.Link, string, error)
	RequestRebuild(dl wait.Deadline, sc owner.Scope, target owner.UserID) (eventstore.RebuildRequest, error)
	PauseRebuilds(dl wait.Deadline, sc owner.Scope, target owner.UserID, paused bool, caller owner.UserID) (eventstore.RebuildStatus, error)
}

// The production values: ops.Service of this unit's ops package is
// event-projection's delivery, so the writes are ops.Commands.
var (
	_ Reads  = (*ops.Reads)(nil)
	_ Writes = (*ops.Commands)(nil)
)

var (
	eventTags  = []string{"events"}
	peopleTags = []string{"people"}
)

func operation(method, path, summary string, access httpapi.Access) httpapi.Operation {
	return httpapi.Operation{Method: method, Path: path, Summary: summary, Tags: eventTags, Access: access}
}

// Register adds the fifteen operations to api in the old order: the literal
// /events paths before the /events/{id} ones, then the Person relations
// (legacy: events.go:122-126).
func Register(api *httpapi.API, reads Reads, writes Writes) {
	registerOwnerOperations(api, reads, writes)
	registerEventOperations(api, reads, writes)
	registerPersonRelations(api, reads)
}

func registerOwnerOperations(api *httpapi.API, reads Reads, writes Writes) {
	list := operation(nethttp.MethodGet, "/api/v1/events", "List Events", httpapi.Read)
	list.Description = "List owner-scoped Events, optionally projecting membership counts and covers to one repository."
	httpapi.Register(api, list, read(reads, listEvents))
	httpapi.Register(api, operation(nethttp.MethodGet, "/api/v1/events/rebuild/status", "Get Event rebuild status", httpapi.Read), read(reads, rebuildStatus))
	rebuild := operation(nethttp.MethodPost, "/api/v1/events/rebuild", "Rebuild Events", httpapi.Write)
	rebuild.Status = nethttp.StatusAccepted
	httpapi.Register(api, rebuild, write(writes, requestRebuild))
	httpapi.Register(api, operation(nethttp.MethodPatch, "/api/v1/events/rebuild/state", "Set Event rebuild state", httpapi.Write), write(writes, setRebuildState))
	httpapi.Register(api, operation(nethttp.MethodPost, "/api/v1/events/merge", "Merge Events", httpapi.Write), write(writes, merge))
}

func registerEventOperations(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, operation(nethttp.MethodGet, "/api/v1/events/{id}", "Get Event", httpapi.Read), read(reads, getEvent))
	httpapi.Register(api, operation(nethttp.MethodGet, "/api/v1/events/{id}/assets", "Get Event assets", httpapi.Read), read(reads, eventAssets))
	httpapi.Register(api, operation(nethttp.MethodGet, "/api/v1/events/{id}/route", "Get Event route", httpapi.Read), read(reads, eventRoute))
	httpapi.Register(api, operation(nethttp.MethodGet, "/api/v1/events/{id}/relations", "Get Event relations", httpapi.Read), read(reads, eventRelations))
	httpapi.Register(api, operation(nethttp.MethodPatch, "/api/v1/events/{id}", "Update Event", httpapi.Write), write(writes, patchEvent))
	httpapi.Register(api, operation(nethttp.MethodPost, "/api/v1/events/{id}/share", "Share Event", httpapi.Write), write(writes, shareEvent))
	httpapi.Register(api, operation(nethttp.MethodPost, "/api/v1/events/{id}/split", "Split Event", httpapi.Write), write(writes, split))
	httpapi.Register(api, operation(nethttp.MethodPost, "/api/v1/events/{id}/members", "Add Event members", httpapi.Write), write(writes, addMembers))
	httpapi.Register(api, operation(nethttp.MethodDelete, "/api/v1/events/{id}/members/{mediaItemId}", "Remove Event member", httpapi.Write), write(writes, removeMember))
}

func registerPersonRelations(api *httpapi.API, reads Reads) {
	events := operation(nethttp.MethodGet, "/api/v1/people/{id}/events", "Get a Person's Events", httpapi.Read)
	events.Tags = peopleTags
	httpapi.Register(api, events, read(reads, personEvents))
	relations := operation(nethttp.MethodGet, "/api/v1/people/{id}/relations", "Get Person relations", httpapi.Read)
	relations.Tags = peopleTags
	httpapi.Register(api, relations, read(reads, personRelations))
}

// read is a handler over the request's own read scope.
func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

// write is a handler of a Write operation.
func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

func readDeadline(c *httpapi.Call) wait.Deadline  { return c.Deadline(wait.ReadSnapshot) }
func writeDeadline(c *httpapi.Call) wait.Deadline { return c.Deadline(wait.WriteForeground) }

// ---- identity and refusals ----

var (
	// errNoPrincipal is an operation reached without a signed-in user, which
	// the User gate never lets through (legacy: httpx.RequirePrincipal, 401).
	errNoPrincipal = errors.New("event: no signed-in user")
	// errAdminRequired is a rebuild command naming another owner by a caller
	// who is not an administrator (legacy: events.go:590-592).
	errAdminRequired = errors.New("admin required")
	// errContradictory is a PATCH that sets and clears one override (legacy:
	// events.go:377-380).
	errContradictory = errors.New("contradictory set and clear")
	// errCursor is a cursor of GET /events that does not continue this list
	// (legacy: events.go:166-172).
	errCursor = errors.New("invalid cursor")
)

// userOf is the signed-in user, whose Events every operation reads (legacy:
// owner, events.go:573-580).
func userOf(c *httpapi.Call) (owner.UserID, error) {
	if c.Principal == nil {
		return 0, problem.Refuse(problem.AboutUnauthorized, errNoPrincipal)
	}
	return c.Principal.User, nil
}

// targetOwner is the owner a rebuild command changes and the scope it is
// changed in: the caller's own when owner_id is absent or names the caller;
// another owner's only for an administrator, 403 for anyone else (legacy:
// events.go:582-594). An owner that does not exist is not refused here: the
// write's own error answers, as the old foreign key did.
func targetOwner(c *httpapi.Call, requested *int32) (owner.Scope, owner.UserID, error) {
	user, err := userOf(c)
	if err != nil {
		return owner.Scope{}, 0, err
	}
	if requested == nil || owner.UserID(*requested) == user {
		return owner.Of(user), user, nil
	}
	if !c.Principal.IsAdmin() {
		return owner.Scope{}, 0, problem.Refuse(problem.AboutForbidden, errAdminRequired)
	}
	return owner.Everyone(), owner.UserID(*requested), nil
}

// repositoryParam is the optional repository_id of a list: trimmed, "" for
// none, its canonical form otherwise; one that is not a UUID is a 400 (legacy:
// optionalRepository, events.go:617-628).
func repositoryParam(raw string) (string, error) {
	repo, given, err := event.RepositoryParam(raw)
	if err != nil {
		return "", httpapi.BadRequest(err)
	}
	if !given {
		return "", nil
	}
	return repo.String(), nil
}

// fail answers an Event error (legacy: failure, events.go:596-609): 404 for a
// missing Event, 409 for a refused correction or a paused or stale rebuild,
// and the old 500 otherwise. A refusal of the read cell's repository_id, a
// blank title or a cover that is not a UUID is the route's 400 (amendment
// 545); event.ErrInvalid otherwise is a fault (500).
func fail(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, event.ErrRepositoryInvalid), errors.Is(err, event.ErrBlankTitle), errors.Is(err, event.ErrCoverInvalid):
		return httpapi.BadRequest(err)
	case errors.Is(err, event.ErrNotFound):
		return problem.Refuse(problem.AboutNotFound, err)
	case errors.Is(err, event.ErrConstraintConflict), errors.Is(err, event.ErrWouldBeEmpty),
		errors.Is(err, event.ErrPaused), errors.Is(err, event.ErrStaleRevision):
		return problem.Refuse(problem.AboutConflict, err)
	}
	return fmt.Errorf("event: %w", err)
}

// failCorrection is fail for merge, split, add and remove: an absorbed event
// is event/absorbed and a trigger's refusal, or a merge that leaves the
// survivor empty, event/operation-failed, each a 409 with nothing written.
func failCorrection(err error) error {
	switch {
	case errors.Is(err, event.ErrAbsorbed):
		return problem.Refuse(problem.EventAbsorbed, err)
	case errors.Is(err, event.ErrMergeEmpty), errors.Is(err, event.ErrInactiveTarget), errors.Is(err, event.ErrCoverNotMember),
		errors.Is(err, event.ErrNotEmpty), errors.Is(err, event.ErrRedirect):
		return problem.Refuse(problem.EventOperationFailed, err)
	}
	return fail(err)
}

// ---- owner operations (legacy: events.go:130-280) ----

// cursor is the opaque position of GET /events (legacy: eventCursor,
// events.go:39-45).
type cursor struct {
	Version       int    `json:"v"`
	StartAt       int64  `json:"start_at"`
	EventID       string `json:"event_id"`
	RepositoryID  string `json:"repository_id,omitempty"`
	IncludeHidden bool   `json:"include_hidden,omitempty"`
}

// decodeCursor reads a cursor of this list: one that does not decode, is not
// version 1, names no UUID, or was made for another repository_id or
// include_hidden is a 400 (legacy: events.go:164-172).
func decodeCursor(raw, repository string, includeHidden bool) (cursor, error) {
	var cur cursor
	if raw == "" {
		return cur, nil
	}
	body, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(body, &cur) != nil || cur.Version != 1 {
		return cursor{}, httpapi.BadRequest(errCursor)
	}
	if _, err := id.Parse(cur.EventID); err != nil || cur.RepositoryID != repository || cur.IncludeHidden != includeHidden {
		return cursor{}, httpapi.BadRequest(errCursor)
	}
	return cur, nil
}

func encodeCursor(c cursor) (string, error) {
	body, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("event: encode cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(body), nil
}

func listEvents(reads Reads, c *httpapi.Call, in *ListInput) (*ListOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	repository, err := repositoryParam(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	cur, err := decodeCursor(in.Cursor, repository, in.IncludeHidden)
	if err != nil {
		return nil, err
	}
	listed, err := reads.List(c.Read.Reader, readDeadline(c), user, compose.ListQuery{
		Repository: repository, IncludeHidden: in.IncludeHidden,
		AfterEvent: cur.EventID, AfterStart: cur.StartAt, Limit: in.Limit + 1,
	})
	if err != nil {
		// The old list answered its errors raw (500).
		return nil, fmt.Errorf("event: %w", err)
	}
	summaries := listed.Events
	hasMore := len(summaries) > in.Limit
	if hasMore {
		summaries = summaries[:in.Limit]
	}
	out := EventListPageDTO{Events: make(httpapi.List[EventSummaryDTO], 0, len(summaries)), Total: listed.Total}
	for _, s := range summaries {
		out.Events = append(out.Events, summaryDTO(s))
	}
	if hasMore && len(out.Events) > 0 {
		last := out.Events[len(out.Events)-1]
		if out.NextCursor, err = encodeCursor(cursor{
			Version: 1, StartAt: last.StartAt, EventID: last.EventID,
			RepositoryID: repository, IncludeHidden: in.IncludeHidden,
		}); err != nil {
			return nil, err
		}
	}
	return &ListOutput{Body: out}, nil
}

func rebuildStatus(reads Reads, c *httpapi.Call, _ *struct{}) (*StatusOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	st, err := reads.RebuildStatus(c.Read.Reader, readDeadline(c), user)
	if err != nil {
		return nil, fmt.Errorf("event: %w", err)
	}
	return &StatusOutput{Body: statusDTO(st)}, nil
}

func requestRebuild(writes Writes, c *httpapi.Call, in *RebuildInput) (*RebuildOutput, error) {
	sc, target, err := targetOwner(c, in.Body.OwnerID)
	if err != nil {
		return nil, err
	}
	rq, err := writes.RequestRebuild(writeDeadline(c), sc, target)
	if err != nil {
		// The old route answered RequestRebuild's errors raw (500).
		return nil, fmt.Errorf("event: %w", err)
	}
	return &RebuildOutput{Body: EventRebuildAcceptedDTO{
		RunID: rq.Run.String(), OwnerID: int32(target), RequestedRevision: int64(rq.RequestedRevision),
	}}, nil
}

func setRebuildState(writes Writes, c *httpapi.Call, in *RebuildStateInput) (*StatusOutput, error) {
	sc, target, err := targetOwner(c, in.Body.OwnerID)
	if err != nil {
		return nil, err
	}
	st, err := writes.PauseRebuilds(writeDeadline(c), sc, target, in.Body.Paused, c.Principal.User)
	if err != nil {
		return nil, fmt.Errorf("event: %w", err)
	}
	return &StatusOutput{Body: statusDTO(st)}, nil
}

func merge(writes Writes, c *httpapi.Call, in *MergeInput) (*MutationOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	res, err := writes.Merge(writeDeadline(c), user, in.Body.EventIDs, in.Body.SurvivorEventID)
	if err != nil {
		return nil, failCorrection(err)
	}
	return mutated(res), nil
}

// ---- event operations (legacy: events.go:282-524) ----

func getEvent(reads Reads, c *httpapi.Call, in *EventInput) (*DetailOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	d, err := reads.Detail(c.Read.Reader, readDeadline(c), user, in.ID, in.RepositoryID)
	if err != nil {
		return nil, fail(err)
	}
	return &DetailOutput{Body: EventDetailDTO{
		EventSummaryDTO: summaryDTO(d.Summary), AlgorithmVersion: event.AlgorithmVersion, PendingRebuild: d.Pending,
	}}, nil
}

func eventAssets(reads Reads, c *httpapi.Call, in *AssetsInput) (*AssetsOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	repository, err := repositoryParam(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	page, err := reads.Assets(c.Read.Reader, readDeadline(c), user, in.ID, repository, in.Limit)
	if err != nil {
		return nil, fail(err)
	}
	out := EventAssetsPageDTO{Assets: make(httpapi.List[EventAssetDTO], 0, len(page.Assets)), OmittedMembers: page.Total}
	for _, a := range page.Assets {
		out.Assets = append(out.Assets, EventAssetDTO{Position: a.Position, MediaItemID: a.Media, AssetID: a.Asset})
	}
	return &AssetsOutput{Body: out}, nil
}

func eventRoute(reads Reads, c *httpapi.Call, in *RouteInput) (*RouteOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	route, err := reads.Route(c.Read.Reader, readDeadline(c), user, in.ID)
	if err != nil {
		return nil, fail(err)
	}
	out := EventRouteDTO{Points: make(httpapi.List[EventRoutePointDTO], 0, len(route))}
	for _, p := range route {
		out.Points = append(out.Points, EventRoutePointDTO(p))
	}
	return &RouteOutput{Body: out}, nil
}

func eventRelations(reads Reads, c *httpapi.Call, in *RelationsInput) (*RelationsOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	rel, err := reads.EventRelations(c.Read.Reader, readDeadline(c), user, in.ID)
	if err != nil {
		return nil, fail(err)
	}
	return &RelationsOutput{Body: relationsDTO(rel)}, nil
}

func patchEvent(writes Writes, c *httpapi.Call, in *PatchInput) (*MutationOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	b := in.Body
	if (b.TitleOverride != nil && b.ClearTitleOverride) || (b.CoverMediaItemID != nil && b.ClearCoverOverride) {
		return nil, httpapi.BadRequest(errContradictory)
	}
	res, err := writes.Patch(writeDeadline(c), user, in.ID, event.Patch{
		Title: b.TitleOverride, ClearTitle: b.ClearTitleOverride,
		Cover: b.CoverMediaItemID, ClearCover: b.ClearCoverOverride, Hidden: b.IsHidden,
	})
	if err != nil {
		return nil, fail(err)
	}
	return &MutationOutput{Body: EventMutationResponseDTO{Event: summaryDTO(res.Event), PendingRebuild: res.Pending}}, nil
}

func shareEvent(writes Writes, c *httpapi.Call, in *ShareInput) (*ShareOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	b := in.Body
	l, token, err := writes.Share(writeDeadline(c), user, in.ID, ops.ShareRequest{
		Title: b.Title, Description: b.Description, ExpiresInDays: b.ExpiresInDays,
		AllowDownload: b.AllowDownload, IncludeOriginals: b.IncludeOriginals, Password: b.Password,
	})
	if err != nil {
		return nil, failShare(err)
	}
	return &ShareOutput{Body: createdDTO(l, token)}, nil
}

// failShare is fail for an Event share: a snapshot over share.MaxAssets is a
// 409 (legacy: events.go:458-460) and one of no Asset, every member trashed,
// share/event-all-trashed (400).
func failShare(err error) error {
	switch {
	case errors.Is(err, share.ErrTooLarge):
		return problem.Refuse(problem.AboutConflict, err)
	case errors.Is(err, share.ErrSourceEmpty):
		return problem.Refuse(problem.ShareEventAllTrashed, err)
	}
	return fail(err)
}

func split(writes Writes, c *httpapi.Call, in *SplitInput) (*MutationOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	res, err := writes.Split(writeDeadline(c), user, in.ID, in.Body.BeforeMediaItemID)
	if err != nil {
		return nil, failCorrection(err)
	}
	return mutated(res), nil
}

func addMembers(writes Writes, c *httpapi.Call, in *AddMembersInput) (*MutationOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	res, err := writes.AddAssets(writeDeadline(c), user, in.ID, in.Body.AssetIDs)
	if err != nil {
		return nil, failCorrection(err)
	}
	return mutated(res), nil
}

func removeMember(writes Writes, c *httpapi.Call, in *RemoveMemberInput) (*MutationOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	res, err := writes.RemoveMember(writeDeadline(c), user, in.ID, in.MediaItemID)
	if err != nil {
		return nil, failCorrection(err)
	}
	return mutated(res), nil
}

// ---- person relations (legacy: events.go:526-558) ----

func personEvents(reads Reads, c *httpapi.Call, in *PersonInput) (*RelationsOutput, error) {
	return relationsOf(reads, c, in.ID, "appears_in")
}

func personRelations(reads Reads, c *httpapi.Call, in *PersonRelationsInput) (*RelationsOutput, error) {
	return relationsOf(reads, c, in.ID, in.Relation)
}

func relationsOf(reads Reads, c *httpapi.Call, person int32, relation string) (*RelationsOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	rel, err := reads.PersonRelations(c.Read.Reader, readDeadline(c), user, int64(person), relation)
	if err != nil {
		return nil, fail(err)
	}
	return &RelationsOutput{Body: relationsDTO(rel)}, nil
}

// ---- answers ----

// mutated is the answer of merge, split, add and remove, which the old route
// answered pending whatever the owner's state (legacy: events.go:568-570).
func mutated(res ops.Corrected) *MutationOutput {
	return &MutationOutput{Body: EventMutationResponseDTO{Event: summaryDTO(res.Event), PendingRebuild: true}}
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func summaryDTO(s compose.Summary) EventSummaryDTO {
	d := EventSummaryDTO{
		EventID: s.Event.String(), StartAt: s.Start, EndAt: s.End, Timezone: s.Timezone,
		TitleOverride: s.TitleOverride, CoverMediaItemID: optional(s.Cover), CoverAssetID: optional(s.CoverAsset),
		IsHidden: s.Hidden, MediaCount: s.MediaCount, DisplayableCount: s.DisplayableCount,
		CanonicalCount: s.Canonical, ProjectedCount: s.Projected,
		FrameAssetIDs: s.Frames, PlaceNames: s.Places,
	}
	if !s.RedirectedFrom.IsZero() {
		d.RedirectedFrom = s.RedirectedFrom.String()
	}
	return d
}

func runID(v id.ID) string {
	if v.IsZero() {
		return ""
	}
	return v.String()
}

func statusDTO(st eventstore.RebuildStatus) EventRebuildStatusDTO {
	return EventRebuildStatusDTO{
		Initialized: st.Initialized, AlgorithmVersion: st.AlgorithmVersion, Paused: st.Paused,
		Revision: int64(st.Revision), SourceRevision: int64(st.SourceRevision), PublishedRevision: int64(st.PublishedRevision),
		PendingRanges: st.PendingRanges, Pending: st.Pending,
		QueuedRunID: runID(st.QueuedRun), RunningRunID: runID(st.RunningRun),
		LastSuccessRunID: runID(st.LastSuccessRun), LastFailureRunID: runID(st.LastFailureRun),
		LastErrorCode: st.LastErrorCode,
	}
}

func relationsDTO(rel compose.Relations) EventRelationsResponseDTO {
	out := EventRelationsResponseDTO{
		Relations: make(httpapi.List[ResourceRelation], 0, len(rel.Relations)),
		Complete:  rel.Complete, SourceVersion: rel.SourceVersion,
	}
	for _, r := range rel.Relations {
		out.Relations = append(out.Relations, ResourceRelation{
			From: ResourceRef{Kind: r.From.Kind, ID: r.From.ID}, Relation: r.Relation,
			To: ResourceRef{Kind: r.To.Kind, ID: r.To.ID}, Origin: r.Origin,
			Facts: map[string]any{r.Fact: r.Count},
		})
	}
	return out
}

// createdDTO is the created link with its raw token, as share's own create
// answers it (legacy: sharingapi.ToShareLinkDTO, events.go:454).
func createdDTO(l share.Link, token string) dto.CreateShareLinkResponseDTO {
	d := dto.CreateShareLinkResponseDTO{
		Token: token, ShareID: l.ID.String(), Title: l.Title, Description: l.Description, SourceKind: l.SourceKind,
		SourceRef: l.SourceRef, AssetCount: int(l.AssetCount), AllowDownload: l.AllowDownload,
		IncludeOriginals: l.IncludeOriginals, Status: l.Status, ExpiresAt: l.ExpiresAt, CreatedAt: l.CreatedAt,
		UpdatedAt: l.UpdatedAt, ViewCount: l.ViewCount, PasswordSet: l.PasswordHash != "",
	}
	if !l.RevokedAt.IsZero() {
		t := l.RevokedAt
		d.RevokedAt = &t
	}
	if !l.LastViewedAt.IsZero() {
		t := l.LastViewedAt
		d.LastViewedAt = &t
	}
	return d
}
