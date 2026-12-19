package projection_test

import (
	"testing"

	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/projection"
	"lumilio.dev/server/internal/kernel/owner"
)

var k43 = projection.ProjectionKey{Owner: owner.UserID(1), Source: 4, Version: 3}

// TestAdmit checks every state of the pipeline row against the delivery's key,
// then the pause and the owner's revision for the row that matches.
func TestAdmit(t *testing.T) {
	row := func(applied uint64, term string) *event.Pipeline {
		return &event.Pipeline{Source: 4, Version: 3, Applied: applied, TerminalError: term}
	}
	at := func(paused bool, source uint64) *event.OwnerState {
		return &event.OwnerState{Paused: paused, SourceRevision: source}
	}
	for _, c := range []struct {
		name  string
		pipe  *event.Pipeline
		owner *event.OwnerState
		key   projection.ProjectionKey
		want  projection.Admission
	}{
		{"absent row", nil, at(false, 4), k43, projection.Superseded},
		{"pending, current", row(0, ""), at(false, 4), k43, projection.Compute},
		{"pending, source moved on", row(0, ""), at(false, 4), projection.ProjectionKey{Owner: 1, Source: 3, Version: 3}, projection.Superseded},
		{"pending, version moved on", row(0, ""), at(false, 4), projection.ProjectionKey{Owner: 1, Source: 4, Version: 2}, projection.Superseded},
		{"applied", row(4, ""), at(false, 4), k43, projection.AlreadyApplied},
		{"applied, key is older", row(4, ""), at(false, 4), projection.ProjectionKey{Owner: 1, Source: 3, Version: 3}, projection.Superseded},
		{"terminal-failed, in-flight job commits", row(0, "x"), at(false, 4), k43, projection.Compute},
		{"terminal-failed, key moved", row(0, "x"), at(false, 4), projection.ProjectionKey{Owner: 1, Source: 4, Version: 1}, projection.Superseded},
		{"pending, paused owner", row(0, ""), at(true, 4), k43, projection.Superseded},
		{"pending, owner revision ahead", row(0, ""), at(false, 5), k43, projection.Superseded},
		{"pending, owner revision behind", row(0, ""), at(false, 3), k43, projection.Superseded},
		{"pending, no owner row", row(0, ""), nil, k43, projection.Superseded},
		{"applied and paused is still applied", row(4, ""), at(true, 4), k43, projection.AlreadyApplied},
	} {
		got, err := projection.Admit(c.pipe, c.owner, c.key)
		if err != nil || got != c.want {
			t.Errorf("%s: Admit = %v, %v; want %v", c.name, got, err, c.want)
		}
	}
}
