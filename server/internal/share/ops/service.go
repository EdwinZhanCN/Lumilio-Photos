// Package ops is the operations of the share unit: the owner's six routes on
// share links and the eight public routes a share token opens (legacy:
// server/internal/sharing, server/internal/api/sharing). Every transaction body
// is a function of share/store and every decision of internal/share; this
// package decides in which order they run, in which scope, which refusal each
// failure is, and how a snapshot's bytes are served.
//
// A public route is authorized by its token alone (DESIGN 6.3, amendment 443):
// the token read makes a store.Grant, and every later read takes it in place of
// a scope.
package ops

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/share"
	"lumilio.dev/server/internal/share/store"
)

// Pins resolves a pin's current membership for its owner (legacy:
// pins.Service.AssetIDs); agent-svc registers it. A pin the owner does not
// hold is share.ErrNotFound.
type Pins interface {
	AssetIDs(r *catalog.Reader, dl wait.Deadline, user owner.UserID, pin id.ID) ([]id.ID, error)
}

// Limiter refuses an attempt made too soon after too many others, with the
// sign-in's own policies (auth/ops.RateLimiter).
type Limiter interface {
	AllowNetwork(now time.Time, scope string, client netip.Addr) error
	AllowCredential(now time.Time, scope, value string) error
	ResetCredential(scope, value string)
}

// unlockAttempts is the Limiter's scope of Unlock.
const unlockAttempts = "share_unlock"

// Request is what a write route asks for its deadline (*httpapi.Call is one):
// the route's reads and its transaction run under its WriteForeground budget.
type Request interface {
	Deadline(b wait.Budget) wait.Deadline
}

// Within is the Request of work that has a deadline already, a test's.
type Within wait.Deadline

// Deadline is the budget b, never later than the deadline w is.
func (w Within) Deadline(b wait.Budget) wait.Deadline { return wait.Deadline(w).Within(b) }

// Config is what New needs.
type Config struct {
	Catalog Catalog
	// Reader is the generation's own reader, used by the write routes' reads: a
	// Write route carries no request reader.
	Reader *catalog.Reader
	Clock  clock.Clock
	Keys   Keys
	// Limiter bounds the guesses at a link's password.
	Limiter Limiter
	// Rand is the source of tokens; crypto/rand when nil.
	Rand io.Reader
	Log  *slog.Logger
}

// Service is the write side of the unit: the owner's changes, the creation of a
// link and the one public route that counts (the metadata read, which records a
// view: read-writes.tsv).
type Service struct {
	cfg  Config
	log  *slog.Logger
	pins *cell.Cell[Pins]
}

// New returns the service.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	if cfg.Rand == nil {
		cfg.Rand = rand.Reader
	}
	return &Service{cfg: cfg, log: log, pins: cell.New[Pins](nil)}
}

// RegisterPins gives the service the means to resolve a pin source. Until
// agent-svc registers it a pin source is the internal error the old server
// answered when built without pins (legacy: "pin sharing unavailable").
func (s *Service) RegisterPins(p Pins) error {
	if p == nil {
		return errors.New("share: a nil pin resolver")
	}
	if !cell.Do(s.pins, func(c *Pins) bool {
		if *c != nil {
			return false
		}
		*c = p
		return true
	}) {
		return errors.New("share: the pin resolver is already registered")
	}
	return nil
}

func bad(err error) error      { return problem.Refuse(problem.AboutBadRequest, err) }
func notFound(err error) error { return problem.Refuse(problem.AboutNotFound, err) }

// refuse maps a refusal of the model or the store to its Problem. Every one is
// an untyped row, as the old handlers answered them (legacy: problem.About).
func refuse(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, share.ErrNotFound):
		return notFound(err)
	case errors.Is(err, share.ErrNotDeletable), errors.Is(err, share.ErrTooLarge),
		errors.Is(err, share.ErrSourceEmpty), errors.Is(err, share.ErrInvalidSource):
		return bad(err)
	}
	return err
}

// NewShare is the body of a create as the route read it.
type NewShare struct {
	Title            string
	Description      *string
	SourceKind       string
	SourceRef        *string
	AssetIDs         []string
	ExpiresInDays    int
	AllowDownload    bool
	IncludeOriginals bool
	// Password is asked of whoever opens the link; "" for none.
	Password string
}

// Create is POST /share-links: the source is resolved into a snapshot in the
// caller's scope (an administrator's reaches every owner's Assets, as the old
// ownerScope did), then one link is written owned by the caller. It answers the
// link and its token.
func (s *Service) Create(rq Request, user owner.UserID, sc owner.Scope, in NewShare) (share.Link, string, error) {
	dl := rq.Deadline(wait.WriteForeground)
	explicit := make([]id.ID, 0, len(in.AssetIDs))
	for _, raw := range in.AssetIDs {
		v, err := id.Parse(raw)
		if err != nil {
			return share.Link{}, "", bad(err)
		}
		explicit = append(explicit, v)
	}
	ids, err := s.resolve(dl, user, sc, in.SourceKind, in.SourceRef, explicit)
	if err != nil {
		return share.Link{}, "", refuse(err)
	}
	return s.insert(dl, user, in, in.SourceKind, in.SourceRef, ids)
}

// Mint is the token of a link and its settings from in (title, description,
// expiry days, download flags; the source fields of in are ignored), made before
// the transaction that writes the link: the Event share of event-svc writes it
// with compose.CreateResolved inside its own transaction (legacy:
// CreateResolvedSnapshot; amendment 478). The link keeps the token's seed and
// hash, and the hash of its password.
func (s *Service) Mint(in NewShare) (nl store.NewLink, token string, err error) {
	password, err := s.cfg.Keys.hashPassword(in.Password)
	if err != nil {
		return store.NewLink{}, "", err
	}
	token, seed, hash, err := s.cfg.Keys.newToken(s.cfg.Rand)
	if err != nil {
		return store.NewLink{}, "", err
	}
	return store.NewLink{
		TokenHash: hash, TokenSeed: seed, PasswordHash: password, Title: in.Title, Description: in.Description,
		ExpiresInDays: in.ExpiresInDays, AllowDownload: in.AllowDownload, IncludeOriginals: in.IncludeOriginals,
	}, token, nil
}

func (s *Service) insert(dl wait.Deadline, user owner.UserID, in NewShare, kind string, ref *string, ids []id.ID) (share.Link, string, error) {
	nl, token, err := s.Mint(in)
	if err != nil {
		return share.Link{}, "", err
	}
	nl.SourceKind, nl.SourceRef, nl.AssetIDs = kind, ref, ids
	link, err := s.cfg.Catalog.Create(dl, owner.Of(user), nl)
	if err != nil {
		return share.Link{}, "", refuse(err)
	}
	return link, token, nil
}

// Edit is the body of a patch as the route read it: a nil field keeps its value.
type Edit struct {
	Title            *string
	Description      *string
	AllowDownload    *bool
	IncludeOriginals *bool
	ExtendDays       *int
}

// linkID reads the link an id names; one that is not an identifier is not found
// (legacy: ownerAndShare).
func linkID(raw string) (id.ID, error) {
	v, err := id.Parse(raw)
	if err != nil {
		return id.ID{}, notFound(err)
	}
	return v, nil
}

// Patch is PATCH /share-links/{id}: the settings, then the expiry.
func (s *Service) Patch(rq Request, user owner.UserID, raw string, e Edit) (share.Link, error) {
	dl := rq.Deadline(wait.WriteForeground)
	link, err := linkID(raw)
	if err != nil {
		return share.Link{}, err
	}
	l, err := s.cfg.Catalog.Patch(dl, owner.Of(user), link, store.Settings(e))
	return s.cfg.Keys.addressed(l, s.cfg.Clock.Now()), refuse(err)
}

// Revoke is POST /share-links/{id}/revoke.
func (s *Service) Revoke(rq Request, user owner.UserID, raw string) (share.Link, error) {
	dl := rq.Deadline(wait.WriteForeground)
	link, err := linkID(raw)
	if err != nil {
		return share.Link{}, err
	}
	l, err := s.cfg.Catalog.Revoke(dl, owner.Of(user), link)
	return s.cfg.Keys.addressed(l, s.cfg.Clock.Now()), refuse(err)
}

// Delete is DELETE /share-links/{id}.
func (s *Service) Delete(rq Request, user owner.UserID, raw string) error {
	dl := rq.Deadline(wait.WriteForeground)
	link, err := linkID(raw)
	if err != nil {
		return err
	}
	return refuse(s.cfg.Catalog.Delete(dl, owner.Of(user), link))
}

// Shared is a public share as whoever holds its token sees it.
type Shared struct {
	share.Link
	// Sharer is the display name of the link's owner, "" when they set none: a
	// username is what its owner signs in with, and is never given away.
	Sharer string
}

// Metadata is GET /public/shares/{token}: the link a token names while it is
// active and open, and one view counted. A view that cannot be counted is logged and the
// answer is still the metadata, as the old handler did (legacy: public.go:104-106;
// amendment 443).
func (s *Service) Metadata(rq Request, token string) (Shared, error) {
	dl := rq.Deadline(wait.WriteForeground)
	g, err := resolveToken(s.cfg.Catalog, s.cfg.Reader, dl, s.cfg.Clock, s.cfg.Keys, token)
	if err != nil {
		return Shared{}, err
	}
	if err := s.cfg.Catalog.RecordView(dl, g); err != nil {
		s.log.Warn("share view was not recorded", "share", g.Link().ID.String(), "err", err)
	}
	return Shared{Link: g.Link(), Sharer: g.Sharer()}, nil
}

// Unlock is POST /public/shares/{token}/unlock: the token that opens a link for
// whoever gave its password, and when it stops. The guesses at one link are
// limited whoever makes them: someone who holds the link can hold up the others
// for a few minutes, which costs less than a password found by guessing from
// many addresses. A link without a password opens with its own token.
func (s *Service) Unlock(rq Request, client netip.Addr, raw, password string) (string, time.Time, error) {
	dl := rq.Deadline(wait.WriteForeground)
	token, _ := split(raw)
	g, err := find(s.cfg.Catalog, s.cfg.Reader, dl, s.cfg.Clock, s.cfg.Keys, token)
	if err != nil {
		return "", time.Time{}, err
	}
	l, now := g.Link(), s.cfg.Clock.Now()
	if l.PasswordHash == "" {
		return token, l.ExpiresAt, nil
	}
	if err := s.cfg.Limiter.AllowNetwork(now, unlockAttempts, client); err != nil {
		return "", time.Time{}, err
	}
	if err := s.cfg.Limiter.AllowCredential(now, unlockAttempts, l.ID.String()); err != nil {
		return "", time.Time{}, err
	}
	if !s.cfg.Keys.passwordMatches(l.PasswordHash, password) {
		return "", time.Time{}, problem.Refuse(problem.SharePasswordIncorrect, errors.New("the share link's password is another"))
	}
	s.cfg.Limiter.ResetCredential(unlockAttempts, l.ID.String())
	until := now.Add(unlockLife).Truncate(time.Second)
	if l.ExpiresAt.Before(until) {
		until = l.ExpiresAt.Truncate(time.Second)
	}
	return s.cfg.Keys.unlocked(token, until, l), until, nil
}

// ---------------------------------------------------------------------------
// Sources.

// resolve materializes a source into the snapshot of Asset ids a link keeps
// (legacy: resolveSourceAssetIDs). Every kind reads in the caller's scope, so a
// share never shows more than its owner could see.
func (s *Service) resolve(dl wait.Deadline, user owner.UserID, sc owner.Scope, kind string, ref *string, explicit []id.ID) ([]id.ID, error) {
	c, r := s.cfg.Catalog, s.cfg.Reader
	switch kind {
	case share.SourceAssetSnapshot:
		if len(explicit) == 0 {
			return nil, share.ErrSourceEmpty
		}
		if len(explicit) > share.MaxAssets {
			return nil, share.ErrTooLarge
		}
		ids, err := c.Explicit(r, dl, sc, dedupe(explicit))
		if err != nil {
			return nil, err
		}
		if len(ids) == 0 {
			return nil, share.ErrSourceEmpty
		}
		return ids, nil
	case share.SourceAlbum, share.SourcePerson:
		n, err := intRef(ref)
		if err != nil {
			return nil, err
		}
		p := queryOf()
		if kind == share.SourceAlbum {
			p.Album = &n
		} else {
			p.Person = &n
		}
		return s.collect(dl, sc, p)
	case share.SourceUtilityQuery:
		if blank(ref) {
			return nil, fmt.Errorf("%w: utility_query source requires source_ref (tag name)", share.ErrInvalidSource)
		}
		source := "zeroshot"
		p := queryOf()
		p.TagName, p.TagSource = ref, &source
		return s.collect(dl, sc, p)
	case share.SourcePin:
		if blank(ref) {
			return nil, fmt.Errorf("%w: pin source requires source_ref (pin id)", share.ErrInvalidSource)
		}
		pin, err := id.Parse(strings.TrimSpace(*ref))
		if err != nil {
			return nil, fmt.Errorf("%w: invalid pin source_ref: %w", share.ErrInvalidSource, err)
		}
		resolver := cell.Do(s.pins, func(c *Pins) Pins { return *c })
		if resolver == nil {
			// TODO(port): agent-svc registers the resolver (RegisterPins); until then the
			// answer is the old server's for a build without pins, the internal error.
			return nil, errors.New("pin sharing unavailable")
		}
		// Pins have no administrator bypass: always the concrete owner (legacy).
		ids, err := resolver.AssetIDs(r, dl, user, pin)
		if err != nil {
			return nil, err
		}
		if err := share.CheckSnapshot(len(ids)); err != nil {
			return nil, err
		}
		return ids, nil
	}
	return nil, fmt.Errorf("%w: unsupported source_kind %q", share.ErrInvalidSource, kind)
}

func queryOf() browse.Params {
	// One more than the bound, so that a source of more is told from one of exactly the bound.
	return browse.Params{SearchType: browse.SearchFilename, SortBy: browse.SortDateCaptured, Limit: share.MaxAssets + 1}
}

func (s *Service) collect(dl wait.Deadline, sc owner.Scope, p browse.Params) ([]id.ID, error) {
	ids, err := s.cfg.Catalog.Collect(s.cfg.Reader, dl, sc, p)
	if err != nil {
		return nil, err
	}
	if err := share.CheckSnapshot(len(ids)); err != nil {
		return nil, err
	}
	return ids, nil
}

func blank(ref *string) bool { return ref == nil || strings.TrimSpace(*ref) == "" }

// intRef is a source_ref that names an album or a person: a decimal number that
// fits 32 bits (legacy: parseInt32Ref).
func intRef(ref *string) (int64, error) {
	if blank(ref) {
		return 0, fmt.Errorf("%w: source_ref is required for this source_kind", share.ErrInvalidSource)
	}
	v, err := strconv.ParseInt(strings.TrimSpace(*ref), 10, 32)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid source_ref: %w", share.ErrInvalidSource, err)
	}
	return v, nil
}

func dedupe(ids []id.ID) []id.ID {
	seen := make(map[id.ID]struct{}, len(ids))
	out := make([]id.ID, 0, len(ids))
	for _, v := range ids {
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}
