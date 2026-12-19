package processing

import "fmt"

// Status is derived from a stage's counts; the first matching rule wins (the
// states of the machine processing-stage-status).
type Status string

// The five statuses.
const (
	StatusAttention Status = "attention"
	StatusWorking   Status = "working"
	StatusRetrying  Status = "retrying"
	StatusWaiting   Status = "waiting"
	StatusIdle      Status = "idle"
)

// Counts are the four counts a status is derived from.
type Counts struct {
	Failed, Running, Retrying, Queued int64
}

// Derive is the rule column of the machine file: failures outrank running
// work, which outranks a cooldown, which outranks waiting (legacy:
// summary.go deriveStatus).
func Derive(c Counts) Status {
	switch {
	case c.Failed > 0:
		return StatusAttention
	case c.Running > 0:
		return StatusWorking
	case c.Retrying > 0:
		return StatusRetrying
	case c.Queued > 0:
		return StatusWaiting
	default:
		return StatusIdle
	}
}

// Next asks the cell (from, ev) of the table for the status the facts after
// the event give: it returns Derive(after) when the cell's outcomes name it
// and an error when they do not (a defect of the caller's facts; the table has
// no refusal).
func Next(from Status, ev StatusEvent, after Counts) (Status, error) {
	outcomes, refusal := StatusTable.Step(from, ev)
	if refusal != nil {
		return from, refusal
	}
	to := Derive(after)
	for _, o := range outcomes {
		if o.State == to {
			return to, nil
		}
	}
	return from, fmt.Errorf("processing: %s -> %s is not an outcome of %s", from, to, ev)
}
