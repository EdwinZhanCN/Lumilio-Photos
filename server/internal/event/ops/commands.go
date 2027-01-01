package ops

// The operations of event-svc's routes (DESIGN 9.3): Reads is the read value
// of the Read routes, Commands the writes. Service and Deps of this package
// are event-projection's delivery; neither holds or embeds these.

import (
	"fmt"
	"log/slog"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/compose"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/share"
	shareops "lumilio.dev/server/internal/share/ops"
	sharestore "lumilio.dev/server/internal/share/store"
)

// ReadCatalog is what the read operations ask of the catalog: one method for
// each read of event/compose and event/store, each on the reader it is given
// and in one snapshot of it. A test gives the operations a fake.
type ReadCatalog interface {
	List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, q compose.ListQuery) (compose.Listed, error)
	Detail(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, ev id.ID, repository string) (compose.Detail, error)
	Assets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, ev string, repository string, limit int) (compose.AssetsPage, error)
	Route(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, ev id.ID) ([]compose.Point, error)
	EventRelations(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, ev id.ID) (compose.Relations, error)
	PersonRelations(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, person int64) (compose.Relations, error)
	RebuildStatus(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID) (eventstore.RebuildStatus, error)
}

// NewReadCatalog is the ReadCatalog of a read value: it holds nothing and has
// no writer (DESIGN 9.3, amendment 468).
func NewReadCatalog() ReadCatalog { return liveReads{} }

type liveReads struct{}

func view[T any](r *catalog.Reader, dl wait.Deadline, x db.Read[T]) (T, error) {
	return catalog.View(r, dl.Within(wait.ReadSnapshot), x)
}

func (liveReads) List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, q compose.ListQuery) (compose.Listed, error) {
	return view(r, dl, compose.List(sc, user, q))
}

func (liveReads) Detail(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, ev id.ID, repository string) (compose.Detail, error) {
	return view(r, dl, compose.Read(sc, user, ev, repository))
}

func (liveReads) Assets(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, ev string, repository string, limit int) (compose.AssetsPage, error) {
	return view(r, dl, compose.Assets(sc, user, ev, repository, limit))
}

func (liveReads) Route(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, ev id.ID) ([]compose.Point, error) {
	return view(r, dl, compose.Route(sc, user, ev))
}

func (liveReads) EventRelations(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, ev id.ID) (compose.Relations, error) {
	return view(r, dl, compose.EventRelations(sc, user, ev))
}

func (liveReads) PersonRelations(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID, person int64) (compose.Relations, error) {
	return view(r, dl, compose.PersonRelations(sc, user, person))
}

func (liveReads) RebuildStatus(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, user owner.UserID) (eventstore.RebuildStatus, error) {
	return view(r, dl, eventstore.OwnerState{}.Status(sc, user))
}

// ReadsConfig is what NewReads needs.
type ReadsConfig struct {
	Catalog ReadCatalog
	Log     *slog.Logger
}

// Reads is the read operations of the event routes: every read is on the
// request's own reader, in the signed-in user's events (legacy: owner,
// events.go:573-580: no read takes an owner from the request). It holds no
// writer (DESIGN 9.3).
type Reads struct {
	cfg ReadsConfig
	log *slog.Logger
}

// NewReads returns the read operations.
func NewReads(cfg ReadsConfig) *Reads {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Reads{cfg: cfg, log: log}
}

// eventsOf is the scope of every event read and correction: the signed-in
// user's own events, an administrator's too (legacy: owner, events.go:573-580).
func eventsOf(user owner.UserID) owner.Scope { return owner.Of(user) }

// List is GET /events: one page of at most limit summaries (the page reads
// limit+1 to know whether another follows, events.go:177-185).
func (s *Reads) List(r *catalog.Reader, dl wait.Deadline, user owner.UserID, q compose.ListQuery) (compose.Listed, error) {
	return s.cfg.Catalog.List(r, dl, eventsOf(user), user, q)
}

// Detail is GET /events/{id}.
func (s *Reads) Detail(r *catalog.Reader, dl wait.Deadline, user owner.UserID, ev string, repository string) (compose.Detail, error) {
	return s.cfg.Catalog.Detail(r, dl, eventsOf(user), user, compose.EventID(ev), repository)
}

// Assets is GET /events/{id}/assets.
func (s *Reads) Assets(r *catalog.Reader, dl wait.Deadline, user owner.UserID, ev string, repository string, limit int) (compose.AssetsPage, error) {
	return s.cfg.Catalog.Assets(r, dl, eventsOf(user), user, ev, repository, limit)
}

// Route is GET /events/{id}/route.
func (s *Reads) Route(r *catalog.Reader, dl wait.Deadline, user owner.UserID, ev string) ([]compose.Point, error) {
	return s.cfg.Catalog.Route(r, dl, eventsOf(user), user, compose.EventID(ev))
}

// EventRelations is GET /events/{id}/relations.
func (s *Reads) EventRelations(r *catalog.Reader, dl wait.Deadline, user owner.UserID, ev string) (compose.Relations, error) {
	return s.cfg.Catalog.EventRelations(r, dl, eventsOf(user), user, compose.EventID(ev))
}

// PersonRelations is GET /people/{id}/events and /people/{id}/relations: the
// relations of one name (legacy: personRelations, events.go:536-558).
func (s *Reads) PersonRelations(r *catalog.Reader, dl wait.Deadline, user owner.UserID, person int64, relation string) (compose.Relations, error) {
	all, err := s.cfg.Catalog.PersonRelations(r, dl, eventsOf(user), user, person)
	if err != nil {
		return compose.Relations{}, err
	}
	out := all
	out.Relations = make([]compose.Relation, 0, len(all.Relations))
	for _, rel := range all.Relations {
		if rel.Relation == relation {
			out.Relations = append(out.Relations, rel)
		}
	}
	return out, nil
}

// RebuildStatus is GET /events/rebuild/status: the caller's own.
func (s *Reads) RebuildStatus(r *catalog.Reader, dl wait.Deadline, user owner.UserID) (eventstore.RebuildStatus, error) {
	return s.cfg.Catalog.RebuildStatus(r, dl, eventsOf(user), user)
}

// WriteCatalog is the writes of the event routes, each one transaction on the
// foreground lane under its budget (DESIGN 6.1).
type WriteCatalog interface {
	Merge(dl wait.Deadline, sc owner.Scope, user owner.UserID, ids []string, survivor string) (compose.Mutation, error)
	Split(dl wait.Deadline, sc owner.Scope, user owner.UserID, ev, beforeMedia string) (compose.Mutation, error)
	AddAssets(dl wait.Deadline, sc owner.Scope, user owner.UserID, ev string, assets []string) (compose.Mutation, error)
	RemoveMember(dl wait.Deadline, sc owner.Scope, user owner.UserID, ev, media string) (compose.Mutation, error)
	Patch(dl wait.Deadline, sc owner.Scope, user owner.UserID, ev string, p event.Patch) (compose.Mutation, error)
	Share(dl wait.Deadline, user owner.UserID, ev string, nl sharestore.NewLink) (share.Link, error)
	RequestRebuild(dl wait.Deadline, sc owner.Scope, user owner.UserID) (eventstore.RebuildRequest, error)
	PauseRebuilds(dl wait.Deadline, target owner.Scope, targetUser owner.UserID, paused bool, caller owner.Scope, callerUser owner.UserID) (eventstore.RebuildStatus, error)
}

// NewWriteCatalog is the WriteCatalog over the generation's foreground writer.
func NewWriteCatalog(foreground *catalog.Writer) WriteCatalog { return liveWrites{fg: foreground} }

type liveWrites struct{ fg *catalog.Writer }

func transact[T any](w *catalog.Writer, dl wait.Deadline, x db.Write[T]) (T, error) {
	return catalog.Transact(w, dl.Within(wait.WriteForeground), x)
}

func (c liveWrites) Merge(dl wait.Deadline, sc owner.Scope, user owner.UserID, ids []string, survivor string) (compose.Mutation, error) {
	return transact(c.fg, dl, compose.Merge(sc, user, ids, survivor))
}

func (c liveWrites) Split(dl wait.Deadline, sc owner.Scope, user owner.UserID, ev, beforeMedia string) (compose.Mutation, error) {
	return transact(c.fg, dl, compose.Split(sc, user, ev, beforeMedia))
}

func (c liveWrites) AddAssets(dl wait.Deadline, sc owner.Scope, user owner.UserID, ev string, assets []string) (compose.Mutation, error) {
	return transact(c.fg, dl, compose.AddAssets(sc, user, ev, assets))
}

func (c liveWrites) RemoveMember(dl wait.Deadline, sc owner.Scope, user owner.UserID, ev, media string) (compose.Mutation, error) {
	return transact(c.fg, dl, compose.RemoveMember(sc, user, ev, media))
}

func (c liveWrites) Patch(dl wait.Deadline, sc owner.Scope, user owner.UserID, ev string, p event.Patch) (compose.Mutation, error) {
	return transact(c.fg, dl, compose.Patch(sc, user, ev, p))
}

func (c liveWrites) Share(dl wait.Deadline, user owner.UserID, ev string, nl sharestore.NewLink) (share.Link, error) {
	return transact(c.fg, dl, compose.Share(user, ev, nl))
}

func (c liveWrites) RequestRebuild(dl wait.Deadline, sc owner.Scope, user owner.UserID) (eventstore.RebuildRequest, error) {
	return transact(c.fg, dl, eventstore.RebuildRuns{}.Request(sc, user))
}

func (c liveWrites) PauseRebuilds(dl wait.Deadline, target owner.Scope, targetUser owner.UserID, paused bool, caller owner.Scope, callerUser owner.UserID) (eventstore.RebuildStatus, error) {
	return transact(c.fg, dl, compose.PauseRebuilds(target, targetUser, paused, caller, callerUser))
}

// Minter makes the token and settings of a share link before the transaction
// that writes it: share/ops.Service.Mint (amendment 478).
type Minter interface {
	Mint(in shareops.NewShare) (sharestore.NewLink, string, error)
}

// CommandsConfig is what NewCommands needs.
type CommandsConfig struct {
	Catalog WriteCatalog
	Shares  Minter
	Log     *slog.Logger
}

// Commands is the write operations of the event routes.
type Commands struct {
	cfg CommandsConfig
	log *slog.Logger
}

// NewCommands returns the write operations.
func NewCommands(cfg CommandsConfig) *Commands {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Commands{cfg: cfg, log: log}
}

// Corrected is what a correction answers: the Event as it reads after the
// write, and whether a rebuild is pending.
type Corrected struct {
	Event   compose.Summary
	Pending bool
}

// corrected is m, or event.ErrNotFound when the Event did not read back: the
// write stands, as the old route's commit did before its resolution missed
// (legacy: service.go:868, events.go:413-417).
func corrected(m compose.Mutation, err error) (Corrected, error) {
	if err != nil {
		return Corrected{}, err
	}
	if !m.Found {
		return Corrected{}, fmt.Errorf("%w: the corrected event does not resolve", event.ErrNotFound)
	}
	return Corrected{Event: m.Event, Pending: m.Pending}, nil
}

// Merge is POST /events/merge.
func (c *Commands) Merge(dl wait.Deadline, user owner.UserID, ids []string, survivor string) (Corrected, error) {
	return corrected(c.cfg.Catalog.Merge(dl, eventsOf(user), user, ids, survivor))
}

// Split is POST /events/{id}/split: the source Event is answered.
func (c *Commands) Split(dl wait.Deadline, user owner.UserID, ev, beforeMedia string) (Corrected, error) {
	return corrected(c.cfg.Catalog.Split(dl, eventsOf(user), user, ev, beforeMedia))
}

// AddAssets is POST /events/{id}/members.
func (c *Commands) AddAssets(dl wait.Deadline, user owner.UserID, ev string, assets []string) (Corrected, error) {
	return corrected(c.cfg.Catalog.AddAssets(dl, eventsOf(user), user, ev, assets))
}

// RemoveMember is DELETE /events/{id}/members/{mediaItemId}.
func (c *Commands) RemoveMember(dl wait.Deadline, user owner.UserID, ev, media string) (Corrected, error) {
	return corrected(c.cfg.Catalog.RemoveMember(dl, eventsOf(user), user, ev, media))
}

// Patch is PATCH /events/{id} after the route's check of a field both set and
// cleared.
func (c *Commands) Patch(dl wait.Deadline, user owner.UserID, ev string, p event.Patch) (Corrected, error) {
	return corrected(c.cfg.Catalog.Patch(dl, eventsOf(user), user, ev, p))
}

// ShareRequest is the body of POST /events/{id}/share.
type ShareRequest struct {
	Title            string
	Description      *string
	ExpiresInDays    int
	AllowDownload    bool
	IncludeOriginals bool
	Password         string
}

// Share is POST /events/{id}/share: the token is minted before the
// transaction that resolves the Event and writes the link (amendment 478). It
// answers the link and its token.
func (c *Commands) Share(dl wait.Deadline, user owner.UserID, ev string, in ShareRequest) (share.Link, string, error) {
	nl, token, err := c.cfg.Shares.Mint(shareops.NewShare{
		Title: in.Title, Description: in.Description, ExpiresInDays: in.ExpiresInDays,
		AllowDownload: in.AllowDownload, IncludeOriginals: in.IncludeOriginals, Password: in.Password,
	})
	if err != nil {
		return share.Link{}, "", err
	}
	link, err := c.cfg.Catalog.Share(dl, user, ev, nl)
	if err != nil {
		return share.Link{}, "", err
	}
	return link, token, nil
}

// RequestRebuild is POST /events/rebuild for the target owner the route
// decided, in its scope.
func (c *Commands) RequestRebuild(dl wait.Deadline, sc owner.Scope, target owner.UserID) (eventstore.RebuildRequest, error) {
	return c.cfg.Catalog.RequestRebuild(dl, sc, target)
}

// PauseRebuilds is PATCH /events/rebuild/state: the target owner's flag is
// set and the caller's own status answered (legacy: events.go:239-259).
func (c *Commands) PauseRebuilds(dl wait.Deadline, sc owner.Scope, target owner.UserID, paused bool, caller owner.UserID) (eventstore.RebuildStatus, error) {
	return c.cfg.Catalog.PauseRebuilds(dl, sc, target, paused, eventsOf(caller), caller)
}
