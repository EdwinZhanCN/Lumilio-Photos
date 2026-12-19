package states

import (
	"fmt"
	"time"
)

// WakeFacts is what the deriver knows when its pass has ended.
type WakeFacts struct {
	// Failed is true when the pass ended in an error (E4).
	Failed bool
	// Earliest is the earliest instant at which something not yet due
	// becomes due, as far as the pass learned it; zero when none.
	Earliest time.Time
}

// Wake is how long the deriver waits: the retry budget after a failed pass,
// the idle budget otherwise, in both cases never past Until when HasUntil
// (DESIGN 7.3, amendment 008).
type Wake struct {
	Retry    bool
	HasUntil bool
	Until    time.Time
}

// DecideWake is `min(DeriverIdle, earliest due instant)`, or after a failed
// pass `min(DeriverRetry, earliest due instant known)`.
func DecideWake(f WakeFacts) Wake {
	return Wake{Retry: f.Failed, HasUntil: !f.Earliest.IsZero(), Until: f.Earliest}
}

// Plan is what one registered deriver answers: the deliveries due now and the
// earliest instant at which something not yet due becomes due (zero for
// none).
type Plan struct {
	Due  []Insert
	Next time.Time
}

// Merge adds the answer of one deriver to the pass's.
func (p Plan) Merge(o Plan) Plan {
	p.Due = append(append([]Insert(nil), p.Due...), o.Due...)
	if !o.Next.IsZero() && (p.Next.IsZero() || o.Next.Before(p.Next)) {
		p.Next = o.Next
	}
	return p
}

// SchedStep takes event ev in state from and returns the next state. The
// deriver's goroutine owns the value; a cell with two outcomes does not
// occur in catalog-scheduler. A refused event leaves the state.
func SchedStep(from SchedState, ev SchedEvent) (SchedState, error) {
	outcomes, refusal := SchedTable.Step(from, ev)
	if refusal != nil {
		return from, refusal
	}
	if len(outcomes) != 1 {
		return from, fmt.Errorf("catalog-scheduler: cell (%s, %s) has no single next state", from, ev)
	}
	return outcomes[0].State, nil
}

// GenStep takes event ev in state from (queue-database, owned by the
// generation). A cell with two outcomes (closed x E12) is answered by the
// caller's choice: hasLock says whether this process holds the lock.
func GenStep(from GenState, ev GenEvent, hasLock bool) (GenState, error) {
	outcomes, refusal := GenTable.Step(from, ev)
	if len(outcomes) == 0 {
		return from, refusal
	}
	if len(outcomes) == 1 {
		return outcomes[0].State, nil
	}
	want := GenOpenUnproven
	if hasLock {
		want = GenOwned
	}
	for _, o := range outcomes {
		if o.State == want {
			return want, nil
		}
	}
	return from, refusal
}
