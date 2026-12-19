package event_test

import (
	"testing"

	"lumilio.dev/server/internal/event"
)

// TestDecideCommitRejected is the cell commit-rejected of every state: the row
// stays as it is, and an absent row refuses.
func TestDecideCommitRejected(t *testing.T) {
	for _, c := range []struct {
		pipe *event.Pipeline
		want event.PipelineState
		ok   bool
	}{
		{nil, event.PipeAbsent, false},
		{&event.Pipeline{Source: 2}, event.PipePending, true},
		{&event.Pipeline{Source: 2, Applied: 2}, event.PipeApplied, true},
		{&event.Pipeline{Source: 2, TerminalError: "x"}, event.PipeTerminalFailed, true},
	} {
		got, err := event.DecideCommitRejected(c.pipe)
		if c.ok != (err == nil) || (c.ok && got != c.want) || (!c.ok && !event.Refused(err)) {
			t.Errorf("%v: %v, %v", c.want, got, err)
		}
	}
}

// TestDecideSchedulerPass is the cell scheduler-pass of every state: only a
// pending row is derived.
func TestDecideSchedulerPass(t *testing.T) {
	for _, c := range []struct {
		pipe *event.Pipeline
		want bool
	}{
		{nil, false},
		{&event.Pipeline{Source: 2}, true},
		{&event.Pipeline{Source: 2, Applied: 2}, false},
		{&event.Pipeline{Source: 2, TerminalError: "x"}, false},
	} {
		got, err := event.DecideSchedulerPass(c.pipe)
		if err != nil || got != c.want {
			t.Errorf("%v: %v, %v", event.PipelineOf(c.pipe), got, err)
		}
	}
}
