//go:build !release

package httpapi

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// Without the tag release a contract operation no unit claims answers 501
// with the untyped bootstrap/not-implemented row, and is logged once.
func TestUnroutedOperationAnswers501(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := opWithGate(t, "User|Initialized")
	var logs bytes.Buffer
	cfg := baseConfig(w)
	cfg.Log = slog.New(slog.NewTextHandler(&logs, nil))
	h := mustBind(t, cfg)
	rec := doStub(h, op, hdr("Authorization", "Bearer user"))
	if rec.Code != 501 {
		t.Fatalf("status %d", rec.Code)
	}
	p := problemOf(t, rec)
	if p["type"] != "about:blank" || p["status"] != float64(501) || len(p) != 3 {
		t.Fatalf("%v", p)
	}
	if n := strings.Count(logs.String(), "operation="+"\""+op.Key()+"\""); n != 1 {
		t.Fatalf("logged %d times\n%s", n, logs.String())
	}
	// The 501 is behind the gate: anonymous is still refused first.
	rec = doStub(h, op, nil)
	if rec.Code != 401 {
		t.Fatalf("anonymous status %d", rec.Code)
	}
}
