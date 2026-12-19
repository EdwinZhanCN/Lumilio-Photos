// Package receipt is the pure side of the operation receipt: the state table
// of the machine operation-receipt, the closed set of kinds, and the one
// decision that says which event may settle which kind (DESIGN 5; machine
// file migration/design/machines/operation-receipt.md). The row lives in
// catalog_operation_receipts and is written only by receipt/store.Receipts.
package receipt

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/table"
)

// Kind is what a receipt is for; its text is the stored `kind`.
type Kind string

// The closed set of kinds of the schema (CHECK on `kind`).
const (
	KindIngest    Kind = "ingest"
	KindReprocess Kind = "reprocess"
	KindRetry     Kind = "retry"
	KindReindex   Kind = "reindex"
	KindRebuild   Kind = "rebuild"
	KindBackup    Kind = "backup"
)

// Kinds lists every kind.
var Kinds = []Kind{KindIngest, KindReprocess, KindRetry, KindReindex, KindRebuild, KindBackup}

// Valid reports whether k is one of the closed set.
func (k Kind) Valid() bool {
	for _, o := range Kinds {
		if o == k {
			return true
		}
	}
	return false
}

// Stable terminal error codes the receipt itself decides. Other codes come
// from the stage or the quarantine that failed the receipt and are stored as
// given.
const (
	// CodeStagingQuarantined is the default code of a receipt whose staging
	// commit was quarantined (E8; legacy: server/app/pipeline_runtime.go:247-252).
	CodeStagingQuarantined = "staging_quarantined"
	// CodeCommitMissing settles an ingest receipt whose staging commit row is
	// gone with its Repository (E8, amendment 103).
	CodeCommitMissing = "commit_missing"
)

// CreateEvent is the creation event of a kind (Table A: E1 to E6).
func CreateEvent(k Kind) (Event, bool) {
	switch k {
	case KindIngest:
		return OnE1CreateIngest, true
	case KindReprocess:
		return OnE2CreateReprocess, true
	case KindRetry:
		return OnE3CreateRetry, true
	case KindReindex:
		return OnE4CreateReindex, true
	case KindRebuild:
		return OnE5CreateRebuild, true
	case KindBackup:
		return OnE6CreateBackup, true
	}
	return "", false
}

// Receipt is one row.
type Receipt struct {
	ID             string
	Kind           Kind
	Subject        string
	DesiredVersion int64
	AppliedVersion int64
	State          State
	TerminalError  string
}

// Settles lists the kinds an event of Table B or C may settle: the guard of
// the legacy UPDATE (`receipt.kind IN (...)`, `kind='rebuild'`). An empty list
// means the event settles no kind. E7 and E8 are ingest receipts, E9 the kind
// the caller names (checked by the store against the row).
func Settles(ev Event) []Kind {
	switch ev {
	case OnE7IngestDoneOk, OnE8IngestDoneTerminal:
		return []Kind{KindIngest}
	case OnE9BackupDone:
		return Kinds // the payload's kind must equal the row's: the store checks it
	case OnE10LinkedStageTerminal, OnE11LinkedStagesApplied:
		return []Kind{KindReprocess, KindRetry, KindReindex}
	case OnE12ReindexLastPage, OnE13ReindexTerminalFailure:
		return []Kind{KindReindex}
	case OnE14RebuildScopesPublished:
		return []Kind{KindRebuild}
	case OnE1CreateIngest, OnE2CreateReprocess, OnE3CreateRetry, OnE4CreateReindex, OnE5CreateRebuild, OnE6CreateBackup,
		OnE15DuplicateOrLateSettle, OnE16RestartOrCrash, OnE17QueueDbReplaced, OnE18LinkedAssetPurged, OnE19LinkedAssetInactive:
		return nil // creation, redelivery and environment events settle no row
	}
	return nil
}

// ErrKind is an event applied to a receipt of a kind it does not settle.
var ErrKind = errors.New("receipt: the event does not settle this kind")

// ErrNeedsFacts is a settle event whose cell has more than one next state:
// its decision is handed the fact that chooses (E12: SettleLastPage), so a
// generic settle never picks one of them (amendment 491).
var ErrNeedsFacts = errors.New("receipt: the cell has several outcomes; decide it with its facts")

// settles is the kind guard of Settles (ErrKind when kind is not one ev settles).
func settles(kind Kind, ev Event) error {
	for _, k := range Settles(ev) {
		if k == kind {
			return nil
		}
	}
	return fmt.Errorf("%w: %s on %s", ErrKind, ev, kind)
}

// Settle decides a settle event whose cell has one next state. It returns
// that state, the table's refusal when the receipt is already terminal (a
// duplicate or late settle, E15), ErrKind when the event does not settle the
// kind, or ErrNeedsFacts when the cell has several next states (E12). A
// refused settle changes nothing.
func Settle(from State, kind Kind, ev Event) (State, error) {
	if err := settles(kind, ev); err != nil {
		return from, err
	}
	outs, refusal := Table.Step(from, ev)
	var tos []State
	for _, o := range outs {
		if o.Kind == table.To {
			tos = append(tos, o.State)
		}
	}
	switch {
	case len(tos) == 1:
		return tos[0], nil
	case len(tos) > 1:
		return from, fmt.Errorf("%w: %s in %s", ErrNeedsFacts, ev, from)
	case refusal != nil:
		return from, refusal
	}
	return from, fmt.Errorf("receipt: %s in %s has no next state", ev, from)
}

// SettleLastPage decides E12, the commit of a reindex's last page, on a
// receipt of kind in from. outstanding is whether a link of the receipt
// names a stage generation not yet applied, read after the page's own stage
// requests in the same transaction (legacy: the NOT EXISTS of
// work/pipeline/catalog.go:252): the receipt then stays pending, to be
// completed by E11 when its last linked stage applies
// (catalog_handlers.go:740-762); else it completes. Both outcomes and the
// refusal of a settled or absent receipt come from Step (amendment 491).
func SettleLastPage(from State, kind Kind, outstanding bool) (State, error) {
	if err := settles(kind, OnE12ReindexLastPage); err != nil {
		return from, err
	}
	want := Completed
	if outstanding {
		want = Pending
	}
	outs, refusal := Table.Step(from, OnE12ReindexLastPage)
	for _, o := range outs {
		if o.Kind == table.To && o.State == want {
			return want, nil
		}
	}
	if refusal != nil {
		return from, refusal
	}
	return from, fmt.Errorf("receipt: %s in %s has no outcome %s", OnE12ReindexLastPage, from, want)
}

// Terminal reports whether a state is settled for good.
func (s State) Terminal() bool { return s == Completed || s == Failed }

// Applied is the applied_version a settle writes: the desired version when
// the receipt completes, otherwise the version it had (0 for a receipt that
// never applied; legacy: catalog_handlers.go:640-643, 802).
func Applied(to State, desired, current int64) int64 {
	if to == Completed {
		return desired
	}
	return current
}
