// Package cloud is the pure side of the cloud unit: the four state tables of
// the machines cloud-credential, cloud-import-run, cloud-sync-cursor and
// cloud-sync-file (DESIGN 5; machine files under migration/design/machines),
// the values the rows hold, and the decisions that choose among the outcomes
// of a cell. The rows live in cloud_credentials, cloud_import_runs,
// cloud_sync_cursors and cloud_sync_files and are written only by the types
// of cloud/store (DESIGN 6.3).
package cloud

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

// Refusals of the unit that are not cells of a table. A store returns them
// (or a *table.Refusal of a table) and writes nothing.
var (
	// ErrNotFound is a credential, run or binding that does not exist
	// (legacy: sql.ErrNoRows, which no handler mapped, so HTTP 500;
	// questions.md E71).
	ErrNotFound = errors.New("cloud: not found")
	// ErrAccessDenied is a row of another owner (legacy:
	// ErrCredentialAccessDenied, sync_service.go:60).
	ErrAccessDenied = errors.New("cloud: cloud credential access denied")
	// ErrNoPendingChallenge is a verify with no pending authentication entry
	// in memory (sync_service.go:317-319).
	ErrNoPendingChallenge = errors.New("cloud: no pending authentication challenge for credential")
	// ErrNoBinding is an import start for a Repository with no enabled
	// binding (sync_service.go:524-535: sql.ErrNoRows).
	ErrNoBinding = errors.New("cloud: repository has no cloud binding")
	// ErrBindingDisabled is a start through a disabled binding
	// (sync_service.go:536-538).
	ErrBindingDisabled = errors.New("cloud: repository cloud binding is disabled")
	// ErrNotConnected is a bind or an import start with a credential that is
	// not connected (sync_service.go:485-487, 548-550).
	ErrNotConnected = errors.New("cloud: cloud credential is not connected")
	// ErrImportRunning is the single-flight refusal: an import of the
	// Repository is queued, running or cancelling (sync_service.go:565-571;
	// the bind of questions.md E80).
	ErrImportRunning = errors.New("cloud: an import is already running for this repository")
	// ErrNotCancellable is a cancel of a run that is neither active nor
	// cancelled (sync_service.go:708-710).
	ErrNotCancellable = errors.New("cloud: cloud import run is not cancellable")
	// ErrNotResumable is a resume of a run that is not interrupted, failed or
	// cancelled (sync_service.go:757-762).
	ErrNotResumable = errors.New("cloud: cloud import run is not resumable")
	// ErrInvalid is a request with a value outside the closed sets.
	ErrInvalid = errors.New("cloud: invalid request")
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a programming error of the caller, never a user's refusal.
	ErrTarget = errors.New("cloud: the cell does not take that state")
)

// Credential is one row of cloud_credentials: a provider account of one
// owner. Secret and IdentityHash are the service's alone; a view that goes to
// a client leaves them out (sync_service.go:108-111 of the old records).
type Credential struct {
	ID             id.ID
	Provider       string
	DisplayName    string
	IdentityHash   string
	MaskedIdentity string
	Status         CredentialState
	ArtifactDir    string // "" is NULL
	Owner          owner.UserID
	CreatedAt      time.Time
	UpdatedAt      time.Time
	// PublicConfig is nil when the row holds none (`{}`).
	PublicConfig map[string]string
	// Secret is the sealed secret; nil when the row holds none.
	Secret []byte
}

// ImportRun is one row of cloud_import_runs.
type ImportRun struct {
	ID         id.ID
	Repository id.ID
	Credential id.ID
	Owner      owner.UserID
	Provider   string
	Status     ImportRunState
	// ResumeOf is the run this one resumes; the zero id for none.
	ResumeOf        id.ID
	TotalSeen       int64
	DownloadedCount int64
	ImportedCount   int64
	SkippedCount    int64
	FailedCount     int64
	Error           string // "" is NULL
	// StartedAt and FinishedAt are the zero time until the run starts and ends.
	StartedAt  time.Time
	FinishedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Binding is one row of repository_cloud_bindings: a credential bound to a
// Repository with the remote scope it imports. It has no machine (DESIGN
// 5.4): the rows are changed by the commands that bind, disable and start.
type Binding struct {
	Repository id.ID
	Credential id.ID
	Owner      owner.UserID
	Provider   string
	// RemoteScope is nil when the binding imports the whole account (`{}`).
	RemoteScope map[string]string
	Enabled     bool
	// LastRun is the zero id until the binding has run an import.
	LastRun   id.ID
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Source names the rows of cursors and synced files: the Repository, the
// credential and the provider they belong to.
type Source struct {
	Repository id.ID
	Credential id.ID
	Provider   string
}

// take is the one way a Decide function reads a cell: the caller's facts have
// chosen the state want among the outcomes of the cell (DESIGN 5.1: "the
// implementation may produce any of them and no other"), and take checks the
// choice. recompute lists the states a `-> (recomputed)` outcome may produce.
//
//   - want is an outcome: the event is taken; changed is want != from.
//   - the cell refuses and want is not an outcome: the cell's refusal.
//   - the cell takes the event and leaves the state as it is (`-> from` is its
//     one kind of outcome that is not a change) and want is not an outcome:
//     the event is ignored, (from, false, nil).
//   - otherwise the caller asked for a state the cell does not take: ErrTarget.
func take[S, E comparable](t *table.Table[S, E], from S, ev E, want S, recompute ...S) (to S, changed bool, err error) {
	return choose(t, from, ev, false, want, recompute...)
}

// takeOwned is take for a cell whose first outcome is the owner refusal
// (amendments 525, 526), once ownerRefusal has let the caller through: that
// refusal is decided, so a cell that also leaves the state as it is ignores
// an event whose want is not an outcome (removed x verify-fail, cancelled x
// cancel) where take would answer the owner refusal. A cell with no outcome,
// or whose outcomes neither include want nor leave the state, still refuses:
// its other refusal (not cancellable, not resumable, no pending challenge,
// removed).
func takeOwned[S, E comparable](t *table.Table[S, E], from S, ev E, want S, recompute ...S) (to S, changed bool, err error) {
	return choose(t, from, ev, true, want, recompute...)
}

func choose[S, E comparable](t *table.Table[S, E], from S, ev E, staysFirst bool, want S, recompute ...S) (to S, changed bool, err error) {
	outs, refusal := t.Step(from, ev)
	stays := false
	for _, o := range outs {
		switch o.Kind {
		case table.To:
			if o.State == want {
				return want, want != from, nil
			}
			stays = stays || o.State == from
		case table.Recomputed:
			for _, r := range recompute {
				if r == want {
					return want, want != from, nil
				}
			}
		case table.Deleted:
		}
	}
	if stays && staysFirst {
		return from, false, nil
	}
	if refusal != nil {
		return from, false, refusal
	}
	if stays {
		return from, false, nil
	}
	return from, false, fmt.Errorf("%w: %s x %v, wanted %v", ErrTarget, fmt.Sprint(from), ev, want)
}

// refuseAs is the refusal of (from, ev) chosen by the caller's facts: as,
// wrapped with the *table.Refusal Step gives the cell, so errors.Is finds as
// and errors.As the refusal. A cell that names no refusal is ErrTarget, so a
// decision never refuses where its table does not.
func refuseAs[S, E comparable](t *table.Table[S, E], from S, ev E, as error) error {
	if _, refusal := t.Step(from, ev); refusal != nil {
		return fmt.Errorf("%w: %w", as, refusal)
	}
	return fmt.Errorf("%w: %s x %v does not refuse %q", ErrTarget, fmt.Sprint(from), ev, as.Error())
}

// ownerRefusal is the first outcome of every existing row's cell in the
// request columns of cloud-credential and of cloud-import-run's cancel and
// resume: a caller who is not an administrator and not the row's owner is
// refused after the read and before every other check, ErrAccessDenied
// (legacy ErrCredentialAccessDenied, 403; sync_service.go:684-693, 1009-1025;
// amendments 525, 526). owns is that the caller's scope sees the row's owner.
// absent is the machine's absent row, which has no owner: its cell's own
// refusal is the caller's to step. nil lets the caller through. reason is the
// machine's owner-refusal text: the cell's refusal must name it first (the
// whole reason, or the reason followed by " ; " and the cell's other refusal),
// or the owner refusal is not the cell's and asking for it is ErrTarget.
func ownerRefusal[S, E comparable](t *table.Table[S, E], absent, from S, ev E, owns bool, reason string) error {
	if owns || from == absent {
		return nil
	}
	_, err := t.Step(from, ev)
	var refusal *table.Refusal
	if !errors.As(err, &refusal) || (refusal.Reason != reason && !strings.HasPrefix(refusal.Reason, reason+" ; ")) {
		return fmt.Errorf("%w: %s x %v does not name the owner refusal %q first", ErrTarget, fmt.Sprint(from), ev, reason)
	}
	return fmt.Errorf("%w: %w", ErrAccessDenied, refusal)
}

// refusalOnly reports the refusal of a cell that has no outcome at all, nil
// for a cell that takes the event. A caller that cannot yet know which
// outcome its facts will choose (a provider call is still to be made) asks
// this first.
func refusalOnly[S, E comparable](t *table.Table[S, E], from S, ev E) error {
	outs, refusal := t.Step(from, ev)
	if len(outs) == 0 {
		return refusal
	}
	return nil
}
