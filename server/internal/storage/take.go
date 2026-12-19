package storage

import (
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/table"
)

// Take asks a table whether event ev is taken in state from and leads to
// state to. It is the link DESIGN 5.3 asks of every store function that
// changes a state column: a target that is not among the cell's outcomes is
// refused. The error is the table's *table.Refusal when the cell refuses and
// has no such outcome.
func Take[S, E comparable](t *table.Table[S, E], from S, ev E, to S) error {
	outs, refusal := t.Step(from, ev)
	for _, o := range outs {
		if o.Kind == table.To && o.State == to {
			return nil
		}
	}
	if refusal != nil {
		return refusal
	}
	return &table.Refusal{Machine: t.Name(), State: fmt.Sprint(from), Event: fmt.Sprint(ev), Reason: fmt.Sprintf("does not lead to %v", to)}
}

// TakeDelete asks a table whether event ev in state from may delete the
// instance.
func TakeDelete[S, E comparable](t *table.Table[S, E], from S, ev E) error {
	outs, refusal := t.Step(from, ev)
	for _, o := range outs {
		if o.Kind == table.Deleted {
			return nil
		}
	}
	if refusal != nil {
		return refusal
	}
	return &table.Refusal{Machine: t.Name(), State: fmt.Sprint(from), Event: fmt.Sprint(ev), Reason: "does not delete"}
}

// Refused reports whether err is a table refusal.
func Refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

// StepTo steps from x ev once and answers nil when the cell leads to to.
// refuse is the fact that selects the cell's refusal (a path another row
// holds): when it is non-nil the cell must refuse, and refuse is answered
// joined with the cell's refusal; a cell with no refusal is an error, not a
// way round the table. A cell that does not lead to to refuses as Take does.
// It is the one step of a cell whose outcomes are `-> to ; refused(…)`, so a
// refusal never comes after the cell accepted the move (amendment 504).
func StepTo[S, E comparable](t *table.Table[S, E], from S, ev E, to S, refuse error) error {
	outs, refusal := t.Step(from, ev)
	if !leadsTo(outs, to) {
		if refusal != nil {
			return refusal
		}
		return &table.Refusal{Machine: t.Name(), State: fmt.Sprint(from), Event: fmt.Sprint(ev), Reason: fmt.Sprintf("does not lead to %v", to)}
	}
	return selected(t, from, ev, refusal, refuse)
}

// StepDelete is StepTo of a cell whose outcomes are `-> (deleted) ; refused(…)`:
// nil when the cell deletes and refuse is nil, refuse joined with the cell's
// refusal when refuse is set.
func StepDelete[S, E comparable](t *table.Table[S, E], from S, ev E, refuse error) error {
	outs, refusal := t.Step(from, ev)
	deletes := false
	for _, o := range outs {
		deletes = deletes || o.Kind == table.Deleted
	}
	if !deletes {
		if refusal != nil {
			return refusal
		}
		return &table.Refusal{Machine: t.Name(), State: fmt.Sprint(from), Event: fmt.Sprint(ev), Reason: "does not delete"}
	}
	return selected(t, from, ev, refusal, refuse)
}

// StepCreate steps the `(none)` row of a machine for the event that inserts
// a row and answers the state the row is written with: the cell's one
// `-> state` outcome. refuse selects the cell's refusal as StepTo does
// (DESIGN 5.3, amendments 443, 504).
func StepCreate[S, E comparable](t *table.Table[S, E], none S, ev E, refuse error) (S, error) {
	var zero S
	outs, refusal := t.Step(none, ev)
	var to []S
	for _, o := range outs {
		if o.Kind == table.To && o.State != none {
			to = append(to, o.State)
		}
	}
	if len(to) != 1 {
		if refusal != nil {
			return zero, refusal
		}
		return zero, fmt.Errorf("%s: %v x %v inserts no single state: %v", t.Name(), none, ev, outs)
	}
	if err := selected(t, none, ev, refusal, refuse); err != nil {
		return zero, err
	}
	return to[0], nil
}

// StepAbsent steps the `(none)` row of a machine for an id that names no row
// (DESIGN 5.3, amendments 443, 504). A cell that refuses answers notFound
// joined with its refusal; a cell whose one outcome is `-> (none)` answers
// nil: there is no row and nothing is written. A cell that leads anywhere
// else is no absent-row event, and an error.
func StepAbsent[S, E comparable](t *table.Table[S, E], none S, ev E, notFound error) error {
	outs, refusal := t.Step(none, ev)
	if refusal != nil {
		if len(outs) != 0 {
			return fmt.Errorf("%s: %v x %v takes the event as well as refusing it", t.Name(), none, ev)
		}
		return fmt.Errorf("%w: %w", notFound, refusal)
	}
	if len(outs) == 1 && outs[0].Kind == table.To && outs[0].State == none {
		return nil
	}
	return fmt.Errorf("%s: %v x %v takes the event: %v", t.Name(), none, ev, outs)
}

// StepRefusal steps from x ev and answers the cell's refusal named name,
// joined with cause: the cell must refuse, and one of its refusals (the
// reason cut at " ; ", a leading backquote dropped) must begin with name. It
// is the step of a refusal decided from a fact that is no state of the table
// (a caller who is not the owner, a wrong nonce, a path another row holds),
// so the refusal is the cell's and comes in its order (amendments 505, 508,
// 525, 534). A cell that does not name it is an error that wraps neither
// cause nor a refusal: no way round the table.
func StepRefusal[S, E comparable](t *table.Table[S, E], from S, ev E, name string, cause error) error {
	_, err := t.Step(from, ev)
	var refusal *table.Refusal
	if errors.As(err, &refusal) {
		for _, seg := range strings.Split(refusal.Reason, " ; ") {
			if strings.HasPrefix(strings.TrimPrefix(seg, "`"), name) {
				return fmt.Errorf("%w: %w", cause, refusal)
			}
		}
	}
	return fmt.Errorf("%s: %v x %v names no refusal %q", t.Name(), from, ev, name)
}

func leadsTo[S comparable](outs []table.Outcome[S], to S) bool {
	for _, o := range outs {
		if o.Kind == table.To && o.State == to {
			return true
		}
	}
	return false
}

func selected[S, E comparable](t *table.Table[S, E], from S, ev E, refusal, refuse error) error {
	if refuse == nil {
		return nil
	}
	if refusal == nil {
		// Not wrapped: the table does not refuse here, so refuse is no answer.
		return fmt.Errorf("%s: %v x %v has no refusal for %s", t.Name(), from, ev, refuse.Error())
	}
	return fmt.Errorf("%w: %w", refuse, refusal)
}
