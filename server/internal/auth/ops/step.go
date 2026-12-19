package ops

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/table"
)

// takes is the step of (from, event) that takes the event to `to`: nil when
// the cell names `-> to`; the cell's refusal when it names none; an error of
// the table when it names other states only. A memory machine's writer calls
// it for every change it makes, so a change no cell names is never made
// silently (DESIGN 5.3).
func takes[S, E comparable](t *table.Table[S, E], from S, event E, to S) error {
	outcomes, refusal := t.Step(from, event)
	for _, o := range outcomes {
		if o.Kind == table.To && o.State == to {
			return nil
		}
	}
	if refusal != nil && len(outcomes) == 0 {
		return refusal
	}
	return fmt.Errorf("%s: the cell of %v x %v does not lead to %v", t.Name(), from, event, to)
}

// refusedAs is the refusal of (from, event) for a writer that chose it among
// the cell's outcomes: as, joined with the *table.Refusal Step gives the
// cell, so errors.Is finds as and errors.As the refusal; an error of the
// table when the cell names no refusal, so a writer never refuses where its
// table does not (DESIGN 5.3, amendment 508).
func refusedAs[S, E comparable](t *table.Table[S, E], from S, event E, as error) error {
	if _, refusal := t.Step(from, event); refusal != nil {
		return fmt.Errorf("%w: %w", as, refusal)
	}
	return errors.New(t.Name() + ": the cell of " + fmt.Sprint(from) + " x " + fmt.Sprint(event) + " does not refuse " + as.Error())
}

// answered is the answer of a cell whose outcome is a state and whose note
// answers the attempt with an error (`-> mfa_pending — … auth/mfa-invalid`):
// the error, or the step's own error when the table does not take the event.
func answered(step, answer error) error {
	if step != nil {
		return errors.Join(answer, step)
	}
	return answer
}
