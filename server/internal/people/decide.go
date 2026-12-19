package people

import (
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

// Decisions of the machines person-cluster, face-cluster-membership and
// people-rebuild. Each reads one cell of its table; a store loads the facts,
// calls the decision, and applies the state it returns or writes nothing.

// PersonOf is the state of a face cluster row: Absent when there is none.
func PersonOf(found, confirmed, hidden bool) PersonState {
	switch {
	case !found:
		return PersonAbsent
	case confirmed && hidden:
		return PersonConfirmedHidden
	case confirmed:
		return PersonConfirmed
	case hidden:
		return PersonAutoHidden
	}
	return PersonAuto
}

// Confirmed reports the states with is_confirmed = 1.
func (s PersonState) Confirmed() bool { return s == PersonConfirmed || s == PersonConfirmedHidden }

// Hidden reports the states with is_hidden = 1.
func (s PersonState) Hidden() bool { return s == PersonAutoHidden || s == PersonConfirmedHidden }

// personNotFound turns the refusal of an Absent row into ErrNotFound (the 404
// the cell names); any other refusal stays.
func personNotFound(from PersonState, err error) error {
	if err != nil && from == PersonAbsent {
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return err
}

// DecideRecognizeCreate is event recognize-create: recognition makes a new
// cluster. The cell refuses an existing one.
func DecideRecognizeCreate(from PersonState) (PersonState, error) {
	return take(PersonTable, from, PerRecognizeCreate, PersonAuto)
}

// DecideRename is event rename: the name is replaced (trimmed; blank is
// ErrInvalid, api/people/people.go:281-284, from the request alone before the
// person is read) and the person is confirmed. from is the row's stored state
// (Absent: no row the scope sees), readable whether the person read
// (GetPersonByIDScoped) sees it: a live row it does not see, one whose every
// face is on an Asset that is not active, steps its cell's refusal as
// ErrNotFound and is unchanged (amendment 560). An absent person is ErrNotFound.
func DecideRename(from PersonState, readable bool, name string) (PersonState, string, error) {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" {
		return from, "", fmt.Errorf("%w: name cannot be empty", ErrInvalid)
	}
	if !readable && from != PersonAbsent {
		return from, "", refusedAs(ErrNotFound, PersonTable, from, PerRename)
	}
	to, err := take(PersonTable, from, PerRename, PersonOf(true, true, from.Hidden()))
	if err != nil {
		return from, "", personNotFound(from, err)
	}
	return to, trimmed, nil
}

// DecideHide is the events hide (hidden) and unhide: the flag is set and
// hidden_at with it, the name and confirmation are kept. An absent person is
// ErrNotFound.
func DecideHide(from PersonState, hidden bool) (PersonState, error) {
	ev := PerUnhide
	if hidden {
		ev = PerHide
	}
	to, err := take(PersonTable, from, ev, PersonOf(true, from.Confirmed(), hidden))
	return to, personNotFound(from, err)
}

// DecideSetCover is event set-cover: the face must be a member of the person,
// else the live cell's refusal as ErrNotFound (service.go:894-901). The flags
// are unchanged. An absent person is ErrNotFound.
func DecideSetCover(from PersonState, isMember bool) (PersonState, error) {
	if !isMember && from != PersonAbsent {
		return from, refusedAs(ErrNotFound, PersonTable, from, PerSetCover)
	}
	to, err := take(PersonTable, from, PerSetCover, from)
	return to, personNotFound(from, err)
}

// refusedAs steps the cell of (from, ev) for its refusal and wraps it in
// sentinel; a cell without a refusal is ErrTarget.
func refusedAs[S, E comparable](sentinel error, t *table.Table[S, E], from S, ev E) error {
	_, refusal := t.Step(from, ev)
	if refusal == nil {
		return fmt.Errorf("%w: %s x %v has no refusal", ErrTarget, fmt.Sprint(from), ev)
	}
	return fmt.Errorf("%w: %w", sentinel, refusal)
}

// MergePerson is one person of a merge as the store loaded it.
type MergePerson struct {
	State PersonState
	Owner owner.UserID
}

// DecideMerge is the events merge-target and merge-source (service.go:771-813).
// The target is checked first, then each source in order: an absent one is
// ErrNotFound, one of another owner than the target's steps its merge-source
// cell's refusal as ErrCrossOwner (service.go:788-792). sources are those left
// once repeats and the target are dropped (MergeSet); none left steps the
// target's merge-target cell's refusal as ErrMergeNoSource, after every
// source's (service.go:795-797; amendment 561). The target keeps its state;
// every source ends Absent.
func DecideMerge(target MergePerson, sources []MergePerson) (PersonState, error) {
	if _, err := take(PersonTable, target.State, PerMergeTarget, target.State); err != nil {
		return target.State, personNotFound(target.State, err)
	}
	for _, s := range sources {
		if s.State == PersonAbsent {
			_, err := take(PersonTable, s.State, PerMergeSource, PersonAbsent)
			return target.State, personNotFound(s.State, err)
		}
		if s.Owner != target.Owner {
			return target.State, refusedAs(ErrCrossOwner, PersonTable, s.State, PerMergeSource)
		}
		if _, err := take(PersonTable, s.State, PerMergeSource, PersonAbsent); err != nil {
			return target.State, err
		}
	}
	if len(sources) == 0 {
		return target.State, refusedAs(ErrMergeNoSource, PersonTable, target.State, PerMergeTarget)
	}
	return target.State, nil
}

// DecideEmptied is event emptied: a person whose last member went is deleted,
// named or not (service.go:493-497); the state is the cell's. A person with
// members meets no event: the column is the emptied person's.
func DecideEmptied(from PersonState, members int64) (PersonState, error) {
	if members > 0 {
		return from, nil
	}
	return take(PersonTable, from, PerEmptied, PersonAbsent)
}

// DecideSweep is event rebuild-sweep on an empty cluster. The reset in front
// of a rebuild deletes every empty one (faces_03.sql:70-76); the sweep after
// recognition (spareConfirmed) deletes an empty one unless it is confirmed
// (faces_03.sql:61-68), and the confirmed one keeps its state. A cluster with
// members meets no event: the column is the empty cluster's.
func DecideSweep(from PersonState, members int64, spareConfirmed bool) (PersonState, error) {
	if members > 0 {
		return from, nil
	}
	want := PersonAbsent
	if spareConfirmed && from.Confirmed() {
		want = from
	}
	return take(PersonTable, from, PerRebuildSweep, want)
}

// MemberOf is the state of a face: Gone when the face row is, Unclustered
// without a membership, else by the membership's flag.
func MemberOf(faceExists, isMember, manual bool) MemberState {
	switch {
	case !faceExists:
		return MemberGone
	case !isMember:
		return MemberUnclustered
	case manual:
		return MemberManual
	}
	return MemberAutomatic
}

// memberNotFound turns the refusal of a face with no row or no membership into
// ErrNotFound (the 404 the cell names); (none) gives Gone's refusals
// (amendment 514).
func memberNotFound(from MemberState, err error) error {
	if err != nil && (from == MemberNone || from == MemberGone || from == MemberUnclustered) {
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return err
}

// DecideAssign is event recognize-assign: the face joins a cluster as an
// automatic member; a manual one stays manual. A face that is gone is refused.
func DecideAssign(from MemberState) (MemberState, error) {
	want := MemberAutomatic
	if from == MemberManual {
		want = MemberManual
	}
	return take(MemberTable, from, MemRecognizeAssign, want)
}

// MoveFacts is what a move reads of the face beside its state.
type MoveFacts struct {
	// Readable: GetFaceForCorrectionScoped finds the face, on an active Asset,
	// with a Repository, of an owner the scope sees (faces_04.sql:75-76).
	Readable bool
	// SameOwner: the face's Asset owner is the target person's.
	SameOwner bool
	// SameCluster: the face is already a member of the target.
	SameCluster bool
}

// DecideMove is event move: the face becomes a manual member of the target.
// A face that is gone is ErrNotFound. A live face steps its cell's refusals in
// the old order (service.go:822-833; amendment 560): one the face lookup does
// not find is ErrNotFound, then one of another owner than the target's is
// ErrCrossOwner. write is false when the face is already in the target: the
// old service returned before any write (service.go:841), after both
// refusals, so the face keeps its flag.
func DecideMove(from MemberState, f MoveFacts) (to MemberState, write bool, err error) {
	if from == MemberGone || from == MemberNone {
		_, err := take(MemberTable, from, MemMove, MemberManual)
		return from, false, memberNotFound(from, err)
	}
	if !f.Readable {
		return from, false, refusedAs(ErrNotFound, MemberTable, from, MemMove)
	}
	if !f.SameOwner {
		return from, false, refusedAs(ErrCrossOwner, MemberTable, from, MemMove)
	}
	if f.SameCluster && (from == MemberAutomatic || from == MemberManual) {
		to, err = take(MemberTable, from, MemMove, from)
		return to, false, err
	}
	to, err = take(MemberTable, from, MemMove, MemberManual)
	return to, err == nil, err
}

// DecideRemove is event remove: the membership is deleted and the face stays
// unclustered. ofNamed is whether the face's own membership is of the named
// person (service.go:870-877): a face without it, a member of another person
// included, steps its own cell's refusal, ErrNotFound; its membership stays.
func DecideRemove(from MemberState, ofNamed bool) (MemberState, error) {
	want := MemberUnclustered
	if !ofNamed {
		want = from
	}
	to, err := take(MemberTable, from, MemRemove, want)
	var refusal *table.Refusal
	if errors.As(err, &refusal) {
		return to, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return to, err
}

// DecideMemberMerge is event merge: every member of a source becomes a manual
// member of the target.
func DecideMemberMerge(from MemberState) (MemberState, error) {
	to, err := take(MemberTable, from, MemMerge, MemberManual)
	return to, memberNotFound(from, err)
}

// DecideRedetect is event redetect: the face rows of an Asset are deleted
// when its face result is replaced (service.go:247-251); the re-detected faces
// are new instances, (none) x detect (DecideDetect, amendment 514), carried
// over by DecideCarry.
func DecideRedetect(from MemberState) (MemberState, error) {
	return take(MemberTable, from, MemRedetect, MemberGone)
}

// DecideReset is event rebuild-reset: an automatic membership in scope is
// deleted, a manual one kept (faces_03.sql:44-59).
func DecideReset(from MemberState) (MemberState, error) {
	want := from
	if from == MemberAutomatic {
		want = MemberUnclustered
	}
	return take(MemberTable, from, MemRebuildReset, want)
}

// DecideRebuildStart is event start of people-rebuild: a call over an idle,
// done or failed rebuild enters loading; one over a running rebuild is
// ErrConflict (the resolved cells: 409).
func DecideRebuildStart(from RebuildState) (RebuildState, error) {
	to, err := take(RebuildTable, from, RebStart, RebuildLoading)
	if err != nil {
		return from, fmt.Errorf("%w: %w", ErrConflict, err)
	}
	return to, nil
}

// StepRebuild is one event of a rebuild that moves it to want; a want the
// cell does not name is ErrTarget, a refusal is the table's.
func StepRebuild(from RebuildState, ev RebuildEvent, want RebuildState) (RebuildState, error) {
	return take(RebuildTable, from, ev, want)
}

// Apply is what an apply of face results does about the fence it read.
type Apply struct {
	// ClearStale is set when the fence names a rebuild the apply saw ended: the
	// apply removes it in its own transaction and proceeds.
	ClearStale bool
}

// DecideApply is the Decide of an apply of face results (DESIGN 6.6,
// amendments 004, 013). fence is the row read inside the apply's own
// transaction, nil for none. ended are the rebuilds the apply saw done or
// failed before it submitted: a fence naming one is stale. Any other fence
// refuses the apply with ErrRebuildRunning.
func DecideApply(fence *Fence, ended []Fence) (Apply, error) {
	if fence == nil {
		return Apply{}, nil
	}
	for _, e := range ended {
		if e == *fence {
			return Apply{ClearStale: true}, nil
		}
	}
	return Apply{}, ErrRebuildRunning
}

// DecideDetect is event detect: a face result applied for an Asset inserts one
// face row per detected face (service.go:265-318), each stepped from (none)
// (DESIGN 5.3, amendment 514). The state is the one the cell names, never a
// constant of the caller: a cell that refuses is its refusal, and one that does
// not name exactly one next state is ErrTarget.
func DecideDetect(from MemberState) (MemberState, error) {
	outs, refusal := MemberTable.Step(from, MemDetect)
	if refusal != nil {
		return from, refusal
	}
	var next []MemberState
	for _, o := range outs {
		if o.Kind == table.To {
			next = append(next, o.State)
		}
	}
	if len(next) != 1 || len(outs) != 1 {
		return from, fmt.Errorf("%w: %s x %v names %d outcomes, not one state", ErrTarget, from, MemDetect, len(outs))
	}
	return next[0], nil
}

// DecideCarry is event carry-over on a face a re-detection just made: it
// becomes an automatic or a manual member of the person its box overlaps.
func DecideCarry(from MemberState, manual bool) (MemberState, error) {
	want := MemberAutomatic
	if manual {
		want = MemberManual
	}
	return take(MemberTable, from, MemCarryOver, want)
}
