package processing

import (
	"time"

	"lumilio.dev/server/internal/work/states"
)

// ImportFailureWindow bounds how long a failed import stays on the Import
// card. The receipt itself is kept; an upload cannot be retried server-side,
// so an old failure would otherwise hold the card in attention forever
// (legacy: summary.go ImportFailureWindow).
const ImportFailureWindow = 7 * 24 * time.Hour

// DoneRefreshInterval bounds how often per-stage done counts are recomputed
// (legacy: summary.go DoneRefreshInterval). They need a full pass over the
// pipeline table and change slowly, so a monitor shows the state at the first
// read of each minute.
const DoneRefreshInterval = time.Minute

// StageFacts are the catalog counts of one stage, read in one snapshot.
type StageFacts struct {
	// Pending is the stage's rows that wait for work and hold no terminal
	// error; Failed the rows that hold one; Retrying, for a per-file stage
	// only, the pending rows still inside their cooldown.
	Pending, Failed, Retrying int64
	// Done is set for a per-file stage only: the rows applied at their
	// desired generation.
	Done *int64
	// Sources counts the Assets that wait, by the kind of receipt that
	// requested them; per-file stages only.
	Sources map[string]int64
	// Oldest is when the longest-waiting pending row last moved.
	Oldest *time.Time
}

// MediaFacts are the library totals of the idle panel.
type MediaFacts struct {
	// Total is the active Assets; InProgress those with a stage still
	// pending and none failed; AwaitingNode those of them whose only work is an
	// enrichment that waits for a Lumi node; Failed those with a failed stage.
	Total, InProgress, AwaitingNode, Failed int64
}

// Overall is one word for how processing stands.
type Overall string

// The states of Overall. Attention wins over busy.
const (
	OverallIdle      Overall = "idle"
	OverallBusy      Overall = "busy"
	OverallAttention Overall = "attention"
)

// Overall is how the processing of the Assets counted here stands.
func (m MediaFacts) Overall() Overall {
	switch {
	case m.Failed > 0:
		return OverallAttention
	case m.InProgress > 0:
		return OverallBusy
	}
	return OverallIdle
}

// Facts are what the catalog says, read in one snapshot.
type Facts struct {
	Now    time.Time
	Stages map[StageID]StageFacts
	Media  MediaFacts
}

// StageSummary is one stage card. Done and Sources are present only for
// per-file pipeline stages.
type StageSummary struct {
	ID             StageID
	Group          Group
	Unit           Unit
	Status         Status
	Remaining      int64
	Queued         int64
	Running        int64
	Retrying       int64
	Failed         int64
	Done           *int64
	Sources        map[string]int64
	OldestQueuedAt *time.Time
	LastActivityAt *time.Time
	Retryable      bool
}

// Overview is the idle panel: totals across stages.
type Overview struct {
	MediaTotal      int64
	MediaInProgress int64
	Running         int64
	FailedMedia     int64
	CatalogPending  int64
	// AwaitingNode is the Assets in progress that only wait for a Lumi node.
	AwaitingNode   int64
	LastActivityAt *time.Time
}

// Summary is the complete processing snapshot.
type Summary struct {
	GeneratedAt time.Time
	Overview    Overview
	Stages      []StageSummary
}

// deliveryFacts are what the ledger says of one stage's deliveries.
type deliveryFacts struct {
	running, retryable int64
	lastActivity       *time.Time
}

func deliveriesOf(l states.LedgerFacts) map[StageID]deliveryFacts {
	out := make(map[StageID]deliveryFacts, len(Stages))
	for _, g := range l.Groups {
		sid, ok := StageOfDelivery(g.Kind, g.Group)
		if !ok {
			continue
		}
		f := out[sid]
		f.running += g.Running
		f.retryable += g.Retryable
		if g.LastActivity != nil && (f.lastActivity == nil || g.LastActivity.After(*f.lastActivity)) {
			f.lastActivity = g.LastActivity
		}
		out[sid] = f
	}
	return out
}

// Summarize is INV-70: the stage cards and the overview are a function of the
// catalog's counts and the ledger's snapshot, nothing else (legacy:
// summary.go Reader.Summary). A per-file stage keeps its retry schedule in the
// catalog; every other stage has only its retryable deliveries as the retry
// fact. Queued is what is pending and neither running nor retrying, never
// below zero.
func Summarize(f Facts, l states.LedgerFacts) Summary {
	deliveries := deliveriesOf(l)
	s := Summary{GeneratedAt: f.Now.UTC(), Stages: make([]StageSummary, 0, len(Stages))}
	for _, spec := range Stages {
		c := f.Stages[spec.ID]
		d := deliveries[spec.ID]
		st := StageSummary{
			ID: spec.ID, Group: spec.Group, Unit: spec.Unit,
			Failed: c.Failed, Running: d.running, Done: c.Done, Sources: c.Sources,
			OldestQueuedAt: c.Oldest, LastActivityAt: d.lastActivity, Retryable: spec.Retryable,
		}
		if spec.AssetStage != "" {
			st.Retrying = c.Retrying
		} else {
			st.Retrying = d.retryable
		}
		st.Queued = max(0, c.Pending-st.Running-st.Retrying)
		st.Remaining = st.Queued + st.Running + st.Retrying
		st.Status = Derive(Counts{Failed: st.Failed, Running: st.Running, Retrying: st.Retrying, Queued: st.Queued})
		s.Stages = append(s.Stages, st)

		s.Overview.Running += st.Running
		if spec.Group == GroupCatalog {
			s.Overview.CatalogPending += st.Remaining
		}
		if d.lastActivity != nil && (s.Overview.LastActivityAt == nil || d.lastActivity.After(*s.Overview.LastActivityAt)) {
			s.Overview.LastActivityAt = d.lastActivity
		}
	}
	s.Overview.MediaTotal = f.Media.Total
	s.Overview.MediaInProgress = f.Media.InProgress
	s.Overview.FailedMedia = f.Media.Failed
	s.Overview.AwaitingNode = f.Media.AwaitingNode
	return s
}
