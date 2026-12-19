package pipeline

import (
	"slices"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/receipt"
)

// Link is one stage generation a receipt waits for, with the state of the
// stage it names (legacy: asset_pipeline_receipt_stages joined with
// asset_pipeline_state).
type Link struct {
	Asset   id.ID
	Stage   Stage
	Desired int64
	// Applied, Terminal and UpdatedAt are the stage row's.
	Applied   int64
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

// DecideReceipt decides what the acknowledgement of a stage of asset does to a
// pending receipt of kind whose links are links. A stage of this Asset that
// ended terminally fails the receipt, with the code of the one ended last
// (E10, legacy: settleAssetPipelineReceipts); else the receipt completes (E11)
// when it has a link to this Asset, no link names a stage that has not applied
// its generation, and no paged reindex request still has a page to do
// (reindexOpen): completing earlier would stop the scheduler from continuing it.
func DecideReceipt(asset id.ID, kind receipt.Kind, links []Link, reindexOpen bool) Settlement {
	if !slices.Contains(SettleKinds, kind) {
		return Settlement{}
	}
	var failed *Link
	mine := false
	for i := range links {
		l := &links[i]
		if l.Asset != asset {
			continue
		}
		mine = true
		if l.Terminal != "" && (failed == nil || l.UpdatedAt.After(failed.UpdatedAt) ||
			l.UpdatedAt.Equal(failed.UpdatedAt) && l.Stage < failed.Stage) {
			failed = l
		}
	}
	switch {
	case failed != nil:
		return Settlement{Event: receipt.OnE10LinkedStageTerminal, Code: failed.Terminal}
	case !mine || reindexOpen:
		return Settlement{}
	}
	for _, l := range links {
		if l.Applied < l.Desired {
			return Settlement{}
		}
	}
	return Settlement{Event: receipt.OnE11LinkedStagesApplied}
}
