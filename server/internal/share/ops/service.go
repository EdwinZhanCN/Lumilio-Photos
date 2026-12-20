// Package ops is the operations of the share unit: the owner's six routes on
// share links and the seven public routes a share token opens (legacy:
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
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"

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

// tokenBytes is the size of a token before its encoding.
const tokenBytes = 32

// HashScope is the scope the token-hashing key is derived under from the root
// secret, apart from the keys of the tokens of sign-in (legacy: sharing/service.go).
const HashScope = "share.token.hash.v1"

// Pins resolves a pin's current membership for its owner (legacy:
// pins.Service.AssetIDs); agent-svc registers it. A pin the owner does not
// hold is share.ErrNotFound.
type Pins interface {
	AssetIDs(r *catalog.Reader, dl wait.Deadline, user owner.UserID, pin id.ID) ([]id.ID, error)
}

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
	// HashKey is the key tokens are hashed with: statefs.DeriveScopedSecret of
	// the root secret under HashScope.
	HashKey []byte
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

// hashToken is HMAC-SHA256 of a token under the hashing key.
func hashToken(key []byte, token string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(token))
	return mac.Sum(nil)
}

func (s *Service) newToken() (token string, hash []byte, err error) {
	raw := make([]byte, tokenBytes)
	if _, err := io.ReadFull(s.cfg.Rand, raw); err != nil {
		return "", nil, fmt.Errorf("generate share token: %w", err)
	}
	token = base64.RawURLEncoding.EncodeToString(raw)
	return token, hashToken(s.cfg.HashKey, token), nil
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
}

// Create is POST /share-links: the source is resolved into a snapshot in the
// caller's scope (an administrator's reaches every owner's Assets, as the old
// ownerScope did), then one link is written owned by the caller. The token is
// returned once and never stored (legacy: Create).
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
// CreateResolvedSnapshot; amendment 478). The token is returned once and never
// stored.
func (s *Service) Mint(in NewShare) (nl store.NewLink, token string, err error) {
	token, hash, err := s.newToken()
	if err != nil {
		return store.NewLink{}, "", err
	}
	return store.NewLink{
		TokenHash: hash, Title: in.Title, Description: in.Description,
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
	return l, refuse(err)
}

// Revoke is POST /share-links/{id}/revoke.
func (s *Service) Revoke(rq Request, user owner.UserID, raw string) (share.Link, error) {
	dl := rq.Deadline(wait.WriteForeground)
	link, err := linkID(raw)
	if err != nil {
		return share.Link{}, err
	}
	l, err := s.cfg.Catalog.Revoke(dl, owner.Of(user), link)
	return l, refuse(err)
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

// Metadata is GET /public/shares/{token}: the link a token names while it is
// active, and one view counted. A view that cannot be counted is logged and the
// answer is still the metadata, as the old handler did (legacy: public.go:104-106;
// amendment 443).
func (s *Service) Metadata(rq Request, token string) (share.Link, error) {
	dl := rq.Deadline(wait.WriteForeground)
	g, err := resolveToken(s.cfg.Catalog, s.cfg.Reader, dl, s.cfg.Clock, s.cfg.HashKey, token)
	if err != nil {
		return share.Link{}, err
	}
	if err := s.cfg.Catalog.RecordView(dl, g); err != nil {
		s.log.Warn("share view was not recorded", "share", g.Link().ID.String(), "err", err)
	}
	return g.Link(), nil
}

// resolveToken is the old resolve: a blank token is not found, a token is
// trimmed, and an unknown, expired, revoked or deleted one is the same answer,
// as is any other failure of the read.
func resolveToken(c ReadCatalog, r *catalog.Reader, dl wait.Deadline, clk clock.Clock, key []byte, token string) (store.Grant, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return store.Grant{}, notFound(errors.New("missing token"))
	}
	g, err := c.Resolve(r, dl, hashToken(key, token), clk.Now())
	if err != nil {
		// Any failure of the read is not found (legacy: public.go:421-424).
		return store.Grant{}, notFound(err)
	}
	return g, nil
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
