package ops

import (
	"testing"

	"lumilio.dev/server/internal/backup"
)

// resume is the recovery decision table of the file journal (DESIGN 6.8,
// amendment 538): a row per (event, state, layout) the restore-journal cells
// of E2, E3 and E4 name, with E6's "the layout decides" (legacy:
// restore.go:205-300, :306-347, :396-399, :513-614).
func TestResumeTable(t *testing.T) {
	const (
		E2 = backup.JournalOnE2StartupApply
		E3 = backup.JournalOnE3HealthOk
		E4 = backup.JournalOnE4HealthFailed
	)
	type out int
	const (
		none    out = iota // nothing to run
		list               // the list and index given
		refused            // the cell's refusal
		bad                // a layout no row names (E7)
	)
	var (
		a    = layout{active: true}
		as   = layout{active: true, staged: true}
		ap   = layout{active: true, previous: true}
		ps   = layout{previous: true, staged: true}
		aps  = layout{active: true, previous: true, staged: true}
		p    = layout{previous: true}
		s    = layout{staged: true}
		pf   = layout{previous: true, failed: true}
		apf  = layout{active: true, previous: true, failed: true}
		af   = layout{active: true, failed: true}
		f    = layout{failed: true}
		zero = layout{}
	)
	for _, c := range []struct {
		ev    backup.JournalEvent
		st    backup.JournalState
		l     layout
		out   out
		steps []fileStep
		i     int
	}{
		{E2, backup.JournalNone, zero, none, nil, 0},
		{E3, backup.JournalNone, zero, none, nil, 0},
		{E4, backup.JournalNone, zero, none, nil, 0},

		// E2 from staged: the layout decides (RS:220-300).
		{E2, backup.JournalStaged, a, list, applySteps, 0},
		{E2, backup.JournalStaged, as, list, applySteps, 0},
		{E2, backup.JournalStaged, ps, list, applySteps, 1},
		{E2, backup.JournalStaged, ap, list, applySteps, 1},
		{E2, backup.JournalStaged, aps, bad, nil, 0},
		{E2, backup.JournalStaged, p, bad, nil, 0},
		{E2, backup.JournalStaged, s, bad, nil, 0},
		{E2, backup.JournalStaged, zero, bad, nil, 0},
		// E2 from previous_preserved and active_installed (RS:306-347).
		{E2, backup.JournalPreviousPreserved, ps, list, applySteps, 1},
		{E2, backup.JournalPreviousPreserved, ap, list, applySteps, 1},
		{E2, backup.JournalPreviousPreserved, aps, bad, nil, 0},
		{E2, backup.JournalPreviousPreserved, p, bad, nil, 0},
		{E2, backup.JournalPreviousPreserved, as, bad, nil, 0},
		{E2, backup.JournalActiveInstalled, ap, list, applySteps, 2},
		{E2, backup.JournalActiveInstalled, aps, bad, nil, 0},
		{E2, backup.JournalActiveInstalled, ps, bad, nil, 0},
		// E2 from verified: applied again, nothing to run (RS:365-366).
		{E2, backup.JournalVerified, zero, list, applySteps, len(applySteps)},
		// E2 from completed: the cleanup (RS:211-213).
		{E2, backup.JournalCompleted, zero, list, completeSteps, 1},
		// E2 from a rollback state: the rollback, the layout deciding (RS:205-209, :520-612).
		{E2, backup.JournalRollbackStarted, ap, list, rollbackSteps, 1},
		{E2, backup.JournalRollbackStarted, pf, list, rollbackSteps, 1},
		{E2, backup.JournalRollbackStarted, apf, bad, nil, 0},
		{E2, backup.JournalRollbackStarted, a, bad, nil, 0},
		{E2, backup.JournalFailedPreserved, pf, list, rollbackSteps, 2},
		{E2, backup.JournalFailedPreserved, af, list, rollbackSteps, 2},
		{E2, backup.JournalFailedPreserved, apf, bad, nil, 0},
		{E2, backup.JournalFailedPreserved, f, bad, nil, 0},
		{E2, backup.JournalPreviousRestored, af, list, rollbackSteps, 3},

		// E3 (RS:396-399).
		{E3, backup.JournalVerified, zero, list, completeSteps, 0},
		{E3, backup.JournalCompleted, zero, list, completeSteps, 1},
		{E3, backup.JournalStaged, zero, refused, nil, 0},
		{E3, backup.JournalPreviousPreserved, zero, refused, nil, 0},
		{E3, backup.JournalActiveInstalled, zero, refused, nil, 0},
		{E3, backup.JournalRollbackStarted, zero, refused, nil, 0},
		{E3, backup.JournalFailedPreserved, zero, refused, nil, 0},
		{E3, backup.JournalPreviousRestored, zero, refused, nil, 0},

		// E4 (RS:513-614).
		{E4, backup.JournalActiveInstalled, zero, list, rollbackSteps, 0},
		{E4, backup.JournalVerified, zero, list, rollbackSteps, 0},
		{E4, backup.JournalRollbackStarted, ap, list, rollbackSteps, 1},
		{E4, backup.JournalRollbackStarted, pf, list, rollbackSteps, 1},
		{E4, backup.JournalRollbackStarted, p, bad, nil, 0},
		{E4, backup.JournalFailedPreserved, pf, list, rollbackSteps, 2},
		{E4, backup.JournalFailedPreserved, af, list, rollbackSteps, 2},
		{E4, backup.JournalFailedPreserved, a, bad, nil, 0},
		{E4, backup.JournalPreviousRestored, zero, list, rollbackSteps, 3},
		{E4, backup.JournalStaged, zero, refused, nil, 0},
		{E4, backup.JournalPreviousPreserved, zero, refused, nil, 0},
		{E4, backup.JournalCompleted, zero, refused, nil, 0},
	} {
		steps, i, err := resume(c.ev, c.st, c.l)
		name := string(c.ev) + " " + string(c.st)
		switch c.out {
		case none:
			if steps != nil || err != nil {
				t.Errorf("%s %+v: %d steps, %v", name, c.l, len(steps), err)
			}
		case list:
			if err != nil || len(steps) == 0 || &steps[0] != &c.steps[0] || i != c.i {
				t.Errorf("%s %+v: %d steps from %d, %v; want %d", name, c.l, len(steps), i, err, c.i)
			}
		case refused:
			if steps != nil || !backup.Refused(err) {
				t.Errorf("%s: %v, want the cell's refusal", name, err)
			}
		case bad:
			if steps != nil || err == nil || backup.Refused(err) {
				t.Errorf("%s %+v: %v, want a layout error", name, c.l, err)
			}
		}
	}
}

// Every marker write of a list is a cell of restore-journal from the state
// the step before it leaves (DESIGN 5.3).
func TestStepListsFollowTheJournalTable(t *testing.T) {
	for _, c := range []struct {
		steps []fileStep
		from  backup.JournalState
	}{
		{applySteps, backup.JournalStaged},
		{completeSteps, backup.JournalVerified},
		{rollbackSteps, backup.JournalVerified},
		{rollbackSteps, backup.JournalActiveInstalled},
	} {
		st := c.from
		for k, s := range c.steps {
			if err := backup.Take(backup.JournalTable, st, s.On, s.To); err != nil {
				t.Errorf("%v step %d: %v", c.from, k, err)
			}
			st = s.To
		}
		if st != backup.JournalVerified && st != backup.JournalNone {
			t.Errorf("a list from %v ends in %v", c.from, st)
		}
	}
}
