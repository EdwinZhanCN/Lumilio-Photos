package pipeline

import (
	"slices"
	"time"

	"lumilio.dev/server/internal/receipt"
)

// Link is a stage of an Asset that a receipt waits for, as its row stands.
type Link struct {
	Stage     Stage
	Terminal  string
	UpdatedAt time.Time
}

// Settlement is what an acknowledgement does to a receipt waiting for stages.
type Settlement struct {
	// Event is the receipt event, the zero value when the receipt stays pending.
	Event receipt.Event
	// Code is the terminal error a failed receipt carries.
	Code string
}

// Settles reports whether the settlement ends the receipt.
func (s Settlement) Settles() bool { return s.Event != "" }

// SettleKinds are the receipt kinds that wait for stages.
var SettleKinds = []receipt.Kind{receipt.KindReprocess, receipt.KindRetry, receipt.KindReindex}

// DecideReceipt decides what the acknowledgement of a stage of an Asset does to
// a pending receipt of kind whose links to that Asset are links. A stage of this
// Asset that ended terminally fails the receipt, with the code of the one ended
// last (E10, legacy: settleAssetPipelineReceipts); else the receipt completes
// (E11) when it has a link to this Asset, no link, of whatever Asset, names a
// stage that has not applied its generation (outstanding), and no paged reindex
// request still has a page to do (reindexOpen): completing earlier would stop
// the scheduler from continuing it.
func DecideReceipt(kind receipt.Kind, links []Link, outstanding, reindexOpen bool) Settlement {
	if !slices.Contains(SettleKinds, kind) {
		return Settlement{}
	}
	var failed *Link
	for i := range links {
		l := &links[i]
		if l.Terminal != "" && (failed == nil || l.UpdatedAt.After(failed.UpdatedAt) ||
			l.UpdatedAt.Equal(failed.UpdatedAt) && l.Stage < failed.Stage) {
			failed = l
		}
	}
	switch {
	case failed != nil:
		return Settlement{Event: receipt.OnE10LinkedStageTerminal, Code: failed.Terminal}
	case len(links) == 0 || outstanding || reindexOpen:
		return Settlement{}
	}
	return Settlement{Event: receipt.OnE11LinkedStagesApplied}
}
