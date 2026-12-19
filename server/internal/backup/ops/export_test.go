package ops

import (
	"errors"

	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/kernel/wait"
)

// Side is a side of a step's marker writes (DESIGN 6.8): after the Plan's
// write and before Do, or after Do and before the To write.
type Side int

const (
	AfterPlan Side = iota
	AfterDo
)

// RunToCrash runs the list resume picks for ev from the marker as it is, with
// run's own start, Plan, Do and To writes, and stops at crash point (at, side)
// of that list: the caller then discards the Journal, as a crash discards the
// process. reached is false when the run does not pass that point (at is
// before the start resume answers, or past the list's end).
func (j *Journal) RunToCrash(dl wait.Deadline, ev backup.JournalEvent, at int, side Side) (reached bool, err error) {
	m, st, steps, i, err := j.begin(ev, fileLists())
	if err != nil {
		return false, err
	}
	if at < i || at >= len(steps) {
		return false, nil
	}
	for k := i; k <= at; k++ {
		s := steps[k]
		if err := j.plan(dl, &m, s); err != nil {
			return true, err
		}
		if k == at && side == AfterPlan {
			return true, nil
		}
		if err := j.do(dl, &m, s); err != nil {
			return true, err
		}
		if k == at {
			return true, nil
		}
		if err := j.reach(&m, &st, s); err != nil {
			return true, err
		}
	}
	return true, nil
}

// ErrIO is the error of a step that fails as an I/O error would.
var ErrIO = errors.New("test: a step failed as an I/O error would")

// List names a step list.
type List int

const (
	ApplyList List = iota
	CompleteList
	RollbackList
)

// Len is the number of steps of list l.
func Len(l List) int { return len(l.of(fileLists())) }

func (l List) of(ls lists) []fileStep {
	switch l {
	case ApplyList:
		return ls.apply
	case CompleteList:
		return ls.complete
	case RollbackList:
		return ls.rollback
	}
	return nil
}

// RunFailing is run over copies of the lists in which step at of list l has
// a Do that fails with ErrIO (DESIGN 6.8: an I/O error is a test copy of a
// list with one Do that fails).
func (j *Journal) RunFailing(dl wait.Deadline, ev backup.JournalEvent, l List, at int) (backup.JournalState, error) {
	ls := fileLists()
	failing := append([]fileStep(nil), l.of(ls)...)
	failing[at].Do = func(*Journal, wait.Deadline, *marker) error { return ErrIO }
	switch l {
	case ApplyList:
		ls.apply = failing
	case CompleteList:
		ls.complete = failing
	case RollbackList:
		ls.rollback = failing
	}
	return j.runLists(dl, ev, ls)
}

// Journal is the service's journal.
func (s *Service) Journal() *Journal { return s.journal }

// Run is one run of the job.
func (s *Service) Run(dl wait.Deadline, force bool) (backup.Run, error) { return s.run(dl, force) }

// Hold enters the fence as a Restore command would, until the returned
// function is called.
func (s *Service) Hold() (func(), error) { return s.fence.enter(true) }
