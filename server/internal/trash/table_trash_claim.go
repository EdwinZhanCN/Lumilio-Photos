package trash

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine trash-claim (DESIGN 5.3): the cells of
// migration/design/machines/trash-claim.md, checked cell by cell by tabletest.Conform.
//
// It is the in-memory claim of one trash action; its cell is ops.Claims, the table is declared here (DESIGN 5.3).

// ClaimState is a state of trash-claim; its text is the row label of the machine file.
type ClaimState string

// ClaimEvent is an event of trash-claim; its text is the column of the machine file.
type ClaimEvent string

// States of trash-claim.
const (
	ClaimFree ClaimState = "free"
	ClaimHeld ClaimState = "held"
)

// Events of trash-claim.
const (
	ClaimOnK1Claim          ClaimEvent = "K1 claim"
	ClaimOnK2Release        ClaimEvent = "K2 release"
	ClaimOnK3HoldsQuery     ClaimEvent = "K3 holds_query"
	ClaimOnK4RestartOrCrash ClaimEvent = "K4 restart_or_crash"
	ClaimOnK5ContextCancel  ClaimEvent = "K5 context_cancel"
)

var claimStates = []ClaimState{ClaimFree, ClaimHeld}
var claimEvents = []ClaimEvent{ClaimOnK1Claim, ClaimOnK2Release, ClaimOnK3HoldsQuery, ClaimOnK4RestartOrCrash, ClaimOnK5ContextCancel}

// ClaimTable is migration/design/machines/trash-claim.md.
var ClaimTable = table.New("trash-claim", claimStates, claimEvents,
	// free
	table.Go(ClaimFree, ClaimOnK1Claim, ClaimHeld).OrRefuse("another key of the same claim is held: errClaimed, no key of the call is taken"),
	table.Go(ClaimFree, ClaimOnK2Release, ClaimFree),
	table.Go(ClaimFree, ClaimOnK3HoldsQuery, ClaimFree),
	table.Go(ClaimFree, ClaimOnK4RestartOrCrash, ClaimFree),
	table.Go(ClaimFree, ClaimOnK5ContextCancel, ClaimFree),
	// held
	table.Refuse[ClaimState, ClaimEvent](ClaimHeld, ClaimOnK1Claim, "errClaimed: 'another Trash action holds <key>', wraps ErrRepository..."),
	table.Go(ClaimHeld, ClaimOnK2Release, ClaimFree),
	table.Go(ClaimHeld, ClaimOnK3HoldsQuery, ClaimHeld),
	table.Go(ClaimHeld, ClaimOnK4RestartOrCrash, ClaimFree),
	table.Go(ClaimHeld, ClaimOnK5ContextCancel, ClaimFree),
)
