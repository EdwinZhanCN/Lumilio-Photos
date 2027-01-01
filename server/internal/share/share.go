// Package share is the pure domain of share links (DESIGN 5.4): the state
// table of the machine share-link, the derivation of its state from a row and
// the clock, the decisions a store takes along a cell, and the arithmetic of
// a link's expiry. It touches no file and no database.
//
// A link is a snapshot: the Asset ids it names are fixed at creation and a
// purged Asset takes the link with it (follower share_links_follow_asset_delete
// of share/store, 6.3 rule A). Its token is never stored: a row keeps its hash
// and the seed it is derived from under a key the catalog does not hold, and
// none of them is made here.
package share

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

var (
	// ErrNotFound is a link that does not exist for the caller, or a public
	// token that resolves to no live link (legacy: ErrShareLinkNotFound).
	ErrNotFound = errors.New("share link not found")
	// ErrExpired and ErrRevoked are the ErrNotFound of a token whose link is no
	// longer active, which its holder is told apart from a wrong address.
	ErrExpired = fmt.Errorf("share link has expired: %w", ErrNotFound)
	ErrRevoked = fmt.Errorf("share link was revoked: %w", ErrNotFound)
	// ErrNotDeletable is a delete of a link that is still active (legacy:
	// ErrShareLinkNotDeletable, 400).
	ErrNotDeletable = errors.New("share link must be expired or revoked before it can be deleted")
	// ErrTooLarge is a source that resolves to more than MaxAssets Assets.
	ErrTooLarge = errors.New("share source resolves to too many assets")
	// ErrSourceEmpty is a source that resolves to no Asset.
	ErrSourceEmpty = errors.New("share source resolves to no assets")
	// ErrInvalidSource is a source kind this server does not know.
	ErrInvalidSource = errors.New("invalid share source")
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a defect of the caller, not a refusal of the table.
	ErrTarget = errors.New("share: the cell does not take that state")
)

const (
	// DefaultExpiryDays is the lifetime of a link, and an extension, when none
	// or a non-positive one is asked for.
	DefaultExpiryDays = 30
	// MaxExpiryDays bounds both.
	MaxExpiryDays = 365
	// MaxAssets bounds the snapshot of one link, so zip downloads and public
	// browse pages stay bounded.
	MaxAssets = 5000
)

// Source kinds of a link (the CHECK of share_links.source_kind).
const (
	SourceAssetSnapshot = "asset_snapshot"
	SourceAlbum         = "album"
	SourcePerson        = "person"
	SourceUtilityQuery  = "utility_query"
	SourcePin           = "pin"
)

// Stored statuses of a link; expiry is not one of them.
const (
	StatusActive  = "active"
	StatusRevoked = "revoked"
)

// ValidSource reports a source kind a link can have.
func ValidSource(kind string) bool {
	switch kind {
	case SourceAssetSnapshot, SourceAlbum, SourcePerson, SourceUtilityQuery, SourcePin:
		return true
	}
	return false
}

// Link is one share link as its owner and the public operations see it. It
// never carries the token hash.
type Link struct {
	ID    id.ID
	Owner owner.UserID
	// TokenSeed is what the token is derived from. Token is set on the links an
	// owner reads, while they are active (share/ops); the store leaves it empty.
	TokenSeed []byte
	Token     string
	// PasswordHash is the bcrypt hash of the link's password, "" for none.
	PasswordHash string
	Title        string
	Description  *string
	SourceKind   string
	SourceRef    *string
	// AssetIDs is the snapshot taken at creation, in snapshot order.
	AssetIDs         []id.ID
	AssetCount       int64
	AllowDownload    bool
	IncludeOriginals bool
	// Status is StatusActive or StatusRevoked; expiry is read from ExpiresAt.
	Status    string
	ExpiresAt time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
	// RevokedAt and LastViewedAt are the zero time until the link is revoked
	// or first viewed.
	RevokedAt    time.Time
	LastViewedAt time.Time
	ViewCount    int64
}

// Has reports whether the snapshot names an Asset (legacy: AssetInShare).
func (l Link) Has(asset id.ID) bool {
	for _, a := range l.AssetIDs {
		if a == asset {
			return true
		}
	}
	return false
}

// StateOf is the state of a stored link at now (the States section of the
// machine file; a partition tried in this order): revoked when its status says
// so; expired when it is active but its expiry is not after now; active
// otherwise. A token with no row is Deleted, which is not derived here.
func StateOf(status string, expires, now time.Time) State {
	switch {
	case status == StatusRevoked:
		return Revoked
	case !expires.After(now):
		return Expired
	}
	return Active
}

// StateOfLink is StateOf of a link.
func StateOfLink(l Link, now time.Time) State { return StateOf(l.Status, l.ExpiresAt, now) }

// ClampDays is the lifetime in days a request gets (legacy: clampExpiryDays).
func ClampDays(days int) int {
	switch {
	case days <= 0:
		return DefaultExpiryDays
	case days > MaxExpiryDays:
		return MaxExpiryDays
	}
	return days
}

func addDays(t time.Time, days int) time.Time {
	return t.Add(time.Duration(ClampDays(days)) * 24 * time.Hour).UTC().Truncate(time.Microsecond)
}

// ExpiryOf is the expiry of a link created at now for days.
func ExpiryOf(now time.Time, days int) time.Time { return addDays(now, days) }

// ExtendedExpiry is the new expiry of an extension: max(now, current) plus
// days, so an expired link counts from now, not from a stale past expiry.
func ExtendedExpiry(current, now time.Time, days int) time.Time {
	base := now
	if current.After(base) {
		base = current
	}
	return addDays(base, days)
}

// CheckSnapshot refuses a snapshot of no Asset or of more than MaxAssets.
func CheckSnapshot(n int) error {
	switch {
	case n > MaxAssets:
		return ErrTooLarge
	case n == 0:
		return ErrSourceEmpty
	}
	return nil
}

// ---------------------------------------------------------------------------
// Decisions. Each is a step of Table; none returns a state the cell does not
// name, and none exempts a pair.

// DecideCreate is event Create: a new link is a new instance with an id and a
// token of its own, so the table is asked about no instance, (none), and the
// state the cell names is the state of the row made (amendment 443).
func DecideCreate() (State, error) { return take(Table, None, OnCreate, Active) }

// DecideAccess is event PublicAccess: only an active link answers a token. A
// token with no row refuses with ErrNotFound, a link that is no longer active
// with the ErrExpired or ErrRevoked that is one.
func DecideAccess(from State) error {
	_, err := take(Table, from, OnPublicAccess, from)
	return mapRefusal(from, OnPublicAccess, err)
}

// DecideRevoke is event Revoke: any stored link becomes revoked, the update has
// no status guard; a link with no row is ErrNotFound.
func DecideRevoke(from State) (State, error) {
	to, err := take(Table, from, OnRevoke, Revoked)
	return to, mapRefusal(from, OnRevoke, err)
}

// DecideExtend is event Extend. after is the state of the row the write leaves
// (StateOf of the new expiry): an expired link is active again, a revoked one
// stays revoked with its expiry moved.
func DecideExtend(from, after State) (State, error) {
	to, err := take(Table, from, OnExtend, after)
	return to, mapRefusal(from, OnExtend, err)
}

// DecideSettings is event UpdateSettings: the title, description and flags are
// written and the state is as it was. after is the state of the row the write
// leaves.
func DecideSettings(from, after State) (State, error) {
	to, err := take(Table, from, OnUpdateSettings, after)
	return to, mapRefusal(from, OnUpdateSettings, err)
}

// DecideDelete is event Delete: only a revoked or expired link is deleted; an
// active one is ErrNotDeletable and a missing one ErrNotFound.
func DecideDelete(from State) (State, error) {
	to, err := take(Table, from, OnDelete, Deleted)
	return to, mapRefusal(from, OnDelete, err)
}

// DecideAssetPurged is event AssetPurged, which the follower
// share_links_follow_asset_delete raises in the transaction that deletes an
// Asset: the link is deleted when its snapshot names the Asset, whatever its
// status, and otherwise stays as it was. No Go caller raises it; a storage test
// reads the follower's effect against this decision.
func DecideAssetPurged(from State, names bool) (State, error) {
	want := from
	if names && from != None { // an absent instance names no Asset
		want = Deleted
	}
	return take(Table, from, OnAssetPurged, want)
}

// DecideTTLElapses is event TTLElapses, which no code raises: the clock passes
// a link's expiry and nothing is written. after is StateOf at the later
// instant.
func DecideTTLElapses(from, after State) (State, error) {
	return take(Table, from, OnTTLElapses, after)
}

// DecideRestart is event ServerRestart: no code touches a link at startup.
func DecideRestart(from State) (State, error) {
	return take(Table, from, OnServerRestart, from)
}

func mapRefusal(from State, ev Event, err error) error {
	if err == nil || !Refused(err) {
		return err
	}
	switch {
	case ev == OnDelete && from == Active:
		return fmt.Errorf("%w: %w", ErrNotDeletable, err)
	case ev == OnPublicAccess && from == Expired:
		return fmt.Errorf("%w: %w", ErrExpired, err)
	case ev == OnPublicAccess && from == Revoked:
		return fmt.Errorf("%w: %w", ErrRevoked, err)
	}
	return fmt.Errorf("%w: %w", ErrNotFound, err)
}

// take is one step of a table towards want: the state want when the cell names
// it; the table's refusal when the cell refuses; ErrTarget otherwise. A caller
// that means "no write" asks for from, and gets it only if the cell names it.
func take[S, E comparable](t *table.Table[S, E], from S, ev E, want S) (S, error) {
	outs, refusal := t.Step(from, ev)
	for _, o := range outs {
		if o.Kind == table.To && o.State == want {
			return want, nil
		}
	}
	if refusal != nil {
		return from, refusal
	}
	return from, fmt.Errorf("%w: %s x %v, wanted %v", ErrTarget, fmt.Sprint(from), ev, want)
}

// Refused reports a refusal of a cell.
func Refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}
