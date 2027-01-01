package app

import (
	"encoding/json"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/work/states"
)

func TestHostActivity(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name     string
		work     states.LedgerFacts
		activity bool
		upload   time.Time
		want     string
	}{
		{"idle", states.LedgerFacts{Scheduled: 1, Retryable: 2, Completed: 3}, false, now.Add(-2 * time.Minute), `{"working":false}`},
		{"running", states.LedgerFacts{Running: 1}, false, time.Time{}, `{"working":true}`},
		{"waiting for a worker", states.LedgerFacts{Available: 1}, false, time.Time{}, `{"working":true}`},
		{"importing", states.LedgerFacts{}, true, time.Time{}, `{"working":true}`},
		{"uploading", states.LedgerFacts{}, false, now.Add(-30 * time.Second), `{"working":true}`},
	} {
		route := hostActivity(func() states.LedgerFacts { return tc.work }, func() bool { return tc.activity }, tc.upload.After, clock.NewFake(now))
		out, err := route.Handle(nil)
		if err != nil {
			t.Fatal(err)
		}
		if body, _ := json.Marshal(out); string(body) != tc.want {
			t.Errorf("%s: %s", tc.name, body)
		}
	}
}
