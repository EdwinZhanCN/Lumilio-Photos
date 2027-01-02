// Package duplicate is the pure domain of duplicate groups (DESIGN 5.4, INV-36):
// the state table of the machine duplicate-group, the detection of near
// duplicates from stored perceptual hashes, and the decisions of merging and
// dismissing a group. A group is a connected component of the Assets of one
// owner in one Repository whose hashes are within a few bits of each other. This
// package touches no file and no database.
package duplicate

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

var (
	// ErrNotFound is a group that does not exist or that the caller's scope
	// does not see (legacy: ErrDuplicateGroupNotFound); a foreign group is
	// never told apart from an absent one.
	ErrNotFound = errors.New("duplicate group not found")
	// ErrAlreadyResolved is a merge or a dismissal of a group that is merged
	// or dismissed (legacy: ErrDuplicateGroupAlreadyResolved).
	ErrAlreadyResolved = errors.New("duplicate group already resolved")
	// ErrKeeperInvalid is a keeper or duplicate selection the group cannot
	// take (legacy: ErrDuplicateKeeperInvalid).
	ErrKeeperInvalid = errors.New("invalid keeper or duplicate selection")
	// ErrNoTrash is a merge asked while no Delete of the trash is registered:
	// the old server's answer when it was built without the repository trash,
	// an internal error (legacy: service.go:869-871; DESIGN 8.2, amendment
	// 473).
	ErrNoTrash = errors.New("duplicate resolution needs the repository trash")
	// ErrMergeFailed is a merge whose write fails after the Delete: the keeper
	// is no longer an active Asset or a duplicate's row is gone, an internal
	// error; the duplicates stay in the trash and the group pending (legacy:
	// service.go:893-896, 1035-1037; questions.md E90).
	ErrMergeFailed = errors.New("duplicate merge failed after the Delete")
	// ErrNotMerged is an undo of a group that is not merged.
	ErrNotMerged = errors.New("duplicate group is not merged")
	// ErrUndoGone is an undo of a merge that cannot be taken back whole: a
	// member was deleted for good, or the keeper is no longer active.
	ErrUndoGone = errors.New("a photo of the merge is gone")
	// ErrSuperseded is an undo of a merge while a later merge of one of its
	// photos stands: the later one is undone first.
	ErrSuperseded = errors.New("a later merge of a photo of this merge stands")
	// ErrTarget is a decision asked for a state the cell does not take, or a
	// refusal the cell does not name; a defect of the caller, not a refusal of
	// the table.
	ErrTarget = errors.New("duplicate: the cell does not take that state")
)

// DetectionVersion is bumped whenever detection semantics change (legacy:
// DuplicateDetectionVersion); it is stored with every group.
const DetectionVersion = "duplicates-v2"

// State is a state of duplicate-group; its text is the row label of the
// machine file and, but for Absent, the stored status.
type State string

// States of duplicate-group.
const (
	Absent    State = "Absent"
	Pending   State = "pending"
	Merged    State = "merged"
	Dismissed State = "dismissed"
)

// Valid reports a stored status: the closed set of the schema's CHECK.
func (s State) Valid() bool { return s == Pending || s == Merged || s == Dismissed }

// Event is an event of duplicate-group; its text is the column of the machine
// file up to the first " (".
type Event string

// Events of duplicate-group.
const (
	EvDetect           Event = "detect"
	EvMerge            Event = "merge"
	EvDismiss          Event = "dismiss"
	EvUndo             Event = "undo"
	EvRestart          Event = "restart"
	EvRepositoryDelete Event = "repository-delete"
)

// Method is the evidence behind a group (the schema's CHECK).
type Method string

// The methods. Only Phash is detected: a byte-identical file is one Asset with
// several entries, so an exact group cannot exist in the Asset graph (legacy:
// service.go DetectForRepository, step 1).
const (
	MethodExact Method = "exact"
	MethodPHash Method = "phash"
	MethodMixed Method = "mixed"
)

// Valid reports one of the closed set.
func (m Method) Valid() bool { return m == MethodExact || m == MethodPHash || m == MethodMixed }

// Role is a member's place in its group (the schema's CHECK).
type Role string

// The roles.
const (
	RoleCandidate Role = "candidate"
	RoleKeeper    Role = "keeper"
	RoleDuplicate Role = "duplicate"
)

// Valid reports one of the closed set.
func (r Role) Valid() bool { return r == RoleCandidate || r == RoleKeeper || r == RoleDuplicate }

// Group is one duplicate group row.
type Group struct {
	ID         id.ID
	Repository id.ID
	// Owner is the owner of the members; 0 when the row has none (such a group
	// is seen by an administrator's scope only).
	Owner      owner.UserID
	Method     Method
	Status     State
	AssetCount int64
	TotalSize  int64
	// Recommended and Keeper are the zero id for none.
	Recommended      id.ID
	Keeper           id.ID
	DetectionVersion string
	DetectedAt       time.Time
	// ResolvedAt is nil while the group is pending.
	ResolvedAt *time.Time
	// Changes is what the merge of a merged group did; nil for any other.
	Changes *Changes
	// Superseded is true for a merged group while a later merge of one of its
	// members stands.
	Superseded bool
}

// Member is one Asset's place in a Group.
type Member struct {
	Asset    id.ID
	Role     Role
	FileSize int64
	// Path is where the member's file is in the group's Repository; "" when it
	// has no present file there. Detection leaves it empty.
	Path string
	// Lifecycle is the state of the member's Asset. Detection leaves it empty.
	Lifecycle asset.LifecycleState
}

// Edge is the evidence that joins two members; A sorts before B.
type Edge struct {
	A, B       id.ID
	Method     Method
	Distance   float64
	Confidence float64
}

// Detail is a group with its members, and with its edges when they were loaded.
type Detail struct {
	Group   Group
	Members []Member
	Edges   []Edge
}

// Summary is the metrics of the Utilities card.
type Summary struct {
	PendingGroups     int64
	MergedGroups      int64
	DismissedGroups   int64
	PendingAssets     int64
	RecoverableAssets int64
	RecoverableBytes  int64
	LastDetectedAt    *time.Time
}

// Recoverable is the bytes a merge of the group frees: the total size less the
// largest member, none for a group of fewer than two Assets (legacy:
// api/duplicates toGroupDTOs).
func Recoverable(g Group, members []Member) int64 {
	var largest int64
	for _, m := range members {
		largest = max(largest, m.FileSize)
	}
	if g.AssetCount >= 2 && g.TotalSize > largest {
		return g.TotalSize - largest
	}
	return 0
}

// Refused reports a refusal of a cell of the table.
func Refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

// RefusedFor reports a refusal of the cell (from, ev) for the one reason the
// decision chose; the tests read which refusal of a cell a decision made.
func RefusedFor(err error, from State, ev Event) (reason string, ok bool) {
	var r *table.Refusal
	if !errors.As(err, &r) || r.State != string(from) || r.Event != string(ev) {
		return "", false
	}
	return r.Reason, true
}

// take is the one step of a decision that changes the state (DESIGN 5.3): the
// facts chose want, and the cell (from, ev) must name it, or the decision is
// a defect of the caller (ErrTarget). A cell that refuses and does not name
// want answers its refusal, unchosen; no decision here asks for that.
func take(from State, ev Event, want State) (State, error) {
	outs, refusal := Table.Step(from, ev)
	for _, o := range outs {
		if o.Kind == table.To && o.State == want {
			return want, nil
		}
	}
	if refusal != nil {
		return from, fmt.Errorf("%w: %s x %s does not take %s: %w", ErrTarget, from, ev, want, refusal)
	}
	return from, fmt.Errorf("%w: %s x %s, wanted %s", ErrTarget, from, ev, want)
}

// refuse is the refusal of the cell (from, ev) that the facts chose: reason
// must be one of the reasons the cell names (joined by " ; "), and the answer
// wraps as and the cell's *table.Refusal narrowed to that one reason, so
// errors.Is finds as and errors.As the refusal. A cell that does not name the
// reason is ErrTarget: a decision never refuses where its cell does not.
func refuse(from State, ev Event, reason string, as error) error {
	_, refusal := Table.Step(from, ev)
	var r *table.Refusal
	if !errors.As(refusal, &r) || !slices.Contains(strings.Split(r.Reason, reasonSep), reason) {
		return fmt.Errorf("%w: %s x %s does not refuse %q", ErrTarget, from, ev, reason)
	}
	one := *r
	one.Reason = reason
	return fmt.Errorf("%w: %w", as, &one)
}

// DecideDetect is the detect column for one row: a pending group the detection
// deletes (-> Absent) and a group it inserts (Absent -> pending). A resolved
// group is kept as it is; the store never asks for one.
func DecideDetect(from State) (State, error) {
	switch from {
	case Absent:
		return take(Absent, EvDetect, Pending)
	case Pending:
		return take(Pending, EvDetect, Absent)
	case Merged, Dismissed:
		return take(from, EvDetect, from)
	}
	return take(from, EvDetect, from)
}

// DecideDismiss is the dismiss column. visible is false for a group that does
// not exist or that the scope does not see: the scope's Absent (amendment
// 524). The answer is the state to write.
func DecideDismiss(visible bool, status State) (State, error) {
	switch {
	case !visible:
		return Absent, refuse(Absent, EvDismiss, reasonNotFound, ErrNotFound)
	case status != Pending:
		return status, refuse(status, EvDismiss, reasonResolved, ErrAlreadyResolved)
	}
	return take(Pending, EvDismiss, Dismissed)
}

// DefaultPageSize is the page of a list that asks for none or for more than
// MaxPageSize.
const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

// NormalizePage is the page a list reads: a limit outside 1 to 100 is the
// default 20, and a negative offset 0 (legacy: api/duplicates ListGroups and
// service ListGroups).
func NormalizePage(limit, offset int64) (int64, int64) {
	if limit <= 0 || limit > MaxPageSize {
		limit = DefaultPageSize
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}
