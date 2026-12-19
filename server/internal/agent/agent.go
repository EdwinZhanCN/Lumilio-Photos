// Package agent is the pure side of the agent unit: the eleven state tables of
// its machines (DESIGN 5), the values its rows hold (threads, runs, refs,
// pending effects, pins), and the decisions that choose among the outcomes of a
// cell. The rows live in the tables of agent/store and are written only by its
// types (DESIGN 6.3); the loops, the registry of live runs, the conversation
// store, the tools and the routes are agent-svc's. The behaviour is the old
// server's (legacy: server/internal/agent, server/internal/api/agent).
package agent

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/table"
)

// Cardinalities, budgets and retentions of the old server. INV-63 (a mutation
// is bounded) and INV-64 (OCR is bounded) are these constants and the functions
// that use them.
const (
	// PolicyVersion is the version of the effect policies and of a plan
	// envelope the server executes (legacy: ref.CurrentPolicyVersion). A
	// thread or an effect of another version is not resumed or committed.
	PolicyVersion = 1
	// MaxBulkMutation bounds the like and the tag effect (tools/bulk_like.go:18).
	MaxBulkMutation = 1000
	// MaxAlbumAssets bounds the album effects (tools/create_album.go:20).
	MaxAlbumAssets = 5000
	// MaxMusicSelection bounds the playlist effect (core/music.go:13).
	MaxMusicSelection = 100
	// MaxTagsPerEffect bounds the tag vocabulary of one effect
	// (core/effect_runtime.go:33).
	MaxTagsPerEffect = 32
	// RefTTL is how long a ref survives without being referenced
	// (ref/ref.go:DefaultTTL).
	RefTTL = 2 * time.Hour
	// MaxRefsPerThread caps the refs of one (user, thread); the least
	// recently accessed are trimmed (ref/ref.go:DefaultMaxRefsPerScope).
	MaxRefsPerThread = 64
	// MaxSnapshotSize caps the Asset ids of one ref or pin (ref/ref.go).
	MaxSnapshotSize = 10000
	// MaxOCRRefAssets, MaxOCRLineRunes and MaxOCRTotalRunes bound what the
	// agent reads of stored OCR (tools/read_ocr.go:19-21).
	MaxOCRRefAssets  = 2
	MaxOCRLineRunes  = 500
	MaxOCRTotalRunes = 6000
	// DefaultPinSpan is the width and the height a pin gets when the request
	// leaves it out or non-positive (pins/pins.go:118-123).
	DefaultPinSpan = 4
)

// Refusals of the unit that are not cells of a table. A store returns them (or
// a *table.Refusal of a table) and writes nothing.
var (
	// ErrNotFound is a row that does not exist for the owner, which is the
	// same answer for another owner's row (legacy: sql.ErrNoRows).
	ErrNotFound = errors.New("agent: not found")
	// ErrInvalid is a value outside what the request may carry (400).
	ErrInvalid = errors.New("agent: invalid agent request")
	// ErrThreadBusy is a chat request for a thread that has a run bound: the
	// upsert's WHERE active_run_id IS NULL matched no row (legacy:
	// agent.sql:34, answered 400).
	ErrThreadBusy = errors.New("agent: the thread has an active run")
	// ErrActiveRun is a bind of a run to a thread that already has one
	// ("agent thread already has an active run", agent_service.go:300-302).
	ErrActiveRun = errors.New("agent: agent thread already has an active run")
	// ErrCardinality is an effect whose membership is empty or larger than its
	// policy allows (effect_runtime.go:75).
	ErrCardinality = errors.New("agent: effect membership cardinality is outside policy")
	// ErrEffectPolicy is a tool with no confirmed effect policy, or an effect
	// whose policy version is no longer executable.
	ErrEffectPolicy = errors.New("agent: the effect policy is not executable")
	// ErrUnauthorized is a membership that is not wholly the owner's active
	// Assets (the old sql.ErrNoRows of Prepare and Commit).
	ErrUnauthorized = errors.New("agent: the membership is not authorized")
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a programming error of the caller, never a user's refusal.
	ErrTarget = errors.New("agent: the cell does not take that state")
)

// take is the one read of a cell by a decision (the pattern of every unit):
//   - the cell has want among its outcomes: want.
//   - the cell refuses the event: the refusal, from unchanged.
//   - the cell takes the event and leaves the state as it is and want is not an
//     outcome: the event is ignored, (from, nil).
//   - otherwise the caller asked for a state the cell does not take: ErrTarget.
func take[S, E comparable](t *table.Table[S, E], from S, ev E, want S) (S, error) {
	outs, refusal := t.Step(from, ev)
	stays := false
	for _, o := range outs {
		if o.Kind == table.To {
			if o.State == want {
				return want, nil
			}
			stays = stays || o.State == from
		}
	}
	if refusal != nil {
		return from, refusal
	}
	if stays {
		return from, nil
	}
	return from, fmt.Errorf("%w: %s x %v, wanted %v", ErrTarget, fmt.Sprint(from), ev, want)
}
