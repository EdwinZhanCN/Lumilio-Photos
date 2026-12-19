package httpapi

import (
	"errors"
	"net/http"
	"testing"
)

type gateCell struct {
	name   string
	gate   string
	setup  func(w *world)
	header http.Header
	status int
	typ    string // problem type; "" when the handler answers
}

const (
	notInit    = "https://lumilio.org/problems/bootstrap/app-not-initialized"
	expired    = "https://lumilio.org/problems/auth/session-expired"
	needAuth   = "https://lumilio.org/problems/auth/authentication-required"
	denied     = "https://lumilio.org/problems/auth/permission-denied"
	untrusted  = "https://lumilio.org/problems/auth/untrusted-origin"
	aboutBlank = "about:blank"
)

// Every cell of the gate state table: the first guard that refuses answers
// (DESIGN 9.2, amendment 172), so the same facts answer differently under two
// orders of the same guards.
func TestGateCells(t *testing.T) {
	uninit := func(w *world) { w.ready = false }
	ready := func(w *world) { w.ready = true }
	user := hdr("Authorization", "Bearer user")
	admin := hdr("Authorization", "Bearer admin")
	cells := []gateCell{
		{"User|Initialized uninit anonymous", "User|Initialized", uninit, nil, 401, expired},
		{"User|Initialized uninit user", "User|Initialized", uninit, user, 409, notInit},
		{"User|Initialized ready user", "User|Initialized", ready, user, 204, ""},
		{"User|Initialized ready anonymous", "User|Initialized", ready, nil, 401, expired},
		{"User|Initialized bad scheme", "User|Initialized", ready, hdr("Authorization", "Basic user"), 401, expired},
		{"User|Initialized three parts", "User|Initialized", ready, hdr("Authorization", "Bearer user x"), 401, expired},
		{"User|Initialized lower bearer", "User|Initialized", ready, hdr("Authorization", "bearer user"), 401, expired},
		{"User|Initialized unknown token", "User|Initialized", ready, hdr("Authorization", "Bearer nope"), 401, expired},
		{"Initialized|User uninit anonymous", "Initialized|User", uninit, nil, 409, notInit},
		{"Initialized|User uninit user", "Initialized|User", uninit, user, 409, notInit},
		{"Initialized|User ready anonymous", "Initialized|User", ready, nil, 401, expired},
		{"Initialized|User ready user", "Initialized|User", ready, user, 204, ""},
		{"Initialized ready", "Initialized", ready, nil, 204, ""},
		{"Initialized readiness error", "Initialized", func(w *world) { w.ready = true; w.readyErr = errors.New("db") }, nil, 409, notInit},
		{"Initialized|OptionalUser uninit", "Initialized|OptionalUser", uninit, user, 409, notInit},
		{"Initialized|OptionalUser anonymous", "Initialized|OptionalUser", ready, nil, 204, ""},
		{"Initialized|OptionalUser bad token passes", "Initialized|OptionalUser", ready, hdr("Authorization", "Bearer nope"), 204, ""},
		{"Initialized|OptionalUser|User anonymous", "Initialized|OptionalUser|User", ready, nil, 401, expired},
		{"Initialized|OptionalUser|User user", "Initialized|OptionalUser|User", ready, user, 204, ""},
		{"User|Admin|Initialized user", "User|Admin|Initialized", ready, user, 403, denied},
		{"User|Admin|Initialized admin", "User|Admin|Initialized", ready, admin, 204, ""},
		{"User|Admin|Initialized admin uninit", "User|Admin|Initialized", uninit, admin, 409, notInit},
		{"User|Admin|Initialized user uninit", "User|Admin|Initialized", uninit, user, 403, denied},
		{"User|Admin|Initialized anonymous", "User|Admin|Initialized", ready, nil, 401, expired},
		{"User|Initialized|Admin user uninit", "User|Initialized|Admin", uninit, user, 409, notInit},
		{"User|Initialized|Admin user ready", "User|Initialized|Admin", ready, user, 403, denied},
		{"Initialized|OptionalUser|User|Admin anonymous", "Initialized|OptionalUser|User|Admin", ready, nil, 401, expired},
		{"Initialized|OptionalUser|User|Admin user", "Initialized|OptionalUser|User|Admin", ready, user, 403, denied},
		{"User", "User", uninit, user, 204, ""},
		{"User anonymous", "User", uninit, nil, 401, expired},
		{"OptionalUser anonymous", "OptionalUser", uninit, nil, 204, ""},
		{"Open", "Open", uninit, nil, 204, ""},
		{"Initialized|User|AgentEnabled off", "Initialized|User|AgentEnabled", func(w *world) { w.ready = true; w.agentOn = false }, user, 404, aboutBlank},
		{"Initialized|User|AgentEnabled on", "Initialized|User|AgentEnabled", func(w *world) { w.ready = true; w.agentOn = true }, user, 204, ""},
		{"Initialized|User|AgentEnabled error", "Initialized|User|AgentEnabled", func(w *world) { w.ready = true; w.agentErr = errors.New("db") }, user, 500, aboutBlank},
		{"Initialized|User|AgentEnabled uninit", "Initialized|User|AgentEnabled", uninit, user, 409, notInit},
		{"Initialized|User|AgentEnabled anonymous", "Initialized|User|AgentEnabled", func(w *world) { w.ready = true; w.agentOn = true }, nil, 401, expired},
		{"TrustedOrigin none", "TrustedOrigin", uninit, nil, 204, ""},
		{"TrustedOrigin cross-site no origin", "TrustedOrigin", uninit, hdr("Sec-Fetch-Site", "cross-site"), 403, untrusted},
		{"TrustedOrigin same-origin", "TrustedOrigin", uninit, hdr("Origin", "http://example.com"), 204, ""},
		{"TrustedOrigin other origin", "TrustedOrigin", uninit, hdr("Origin", "http://other.example"), 403, untrusted},
		{"TrustedOrigin configured origin", "TrustedOrigin", uninit, hdr("Origin", "https://app.example.com"), 204, ""},
		{"TrustedOrigin bad referer", "TrustedOrigin", uninit, hdr("Referer", "not a url"), 403, untrusted},
		{"TrustedOrigin same referer", "TrustedOrigin", uninit, hdr("Referer", "http://example.com/login"), 204, ""},
		{"User|TrustedOrigin untrusted before nothing", "User|TrustedOrigin", uninit, hdr("Authorization", "Bearer user", "Origin", "http://other.example"), 403, untrusted},
		{"User|TrustedOrigin anonymous", "User|TrustedOrigin", uninit, hdr("Origin", "http://other.example"), 401, expired},
	}
	for _, c := range cells {
		t.Run(c.name, func(t *testing.T) {
			op := opWithGate(t, c.gate)
			w := newWorld()
			c.setup(w)
			h := mustBind(t, baseConfig(w, stub(op, nil)))
			rec := doStub(h, op, c.header)
			if rec.Code != c.status {
				t.Fatalf("%s: status %d, want %d (%s)", op.Key(), rec.Code, c.status, rec.Body.String())
			}
			if c.typ != "" {
				if got := problemOf(t, rec)["type"]; got != c.typ {
					t.Fatalf("type %v, want %v", got, c.typ)
				}
			}
		})
	}
}

// The guards after the first refusal never run.
func TestRefusalStopsTheGate(t *testing.T) {
	op := opWithGate(t, "Initialized|User")
	w := newWorld()
	h := mustBind(t, baseConfig(w, stub(op, nil)))
	rec := doStub(h, op, hdr("Authorization", "Bearer user"))
	if rec.Code != 409 || w.authCalls != 0 {
		t.Fatalf("status %d, authenticator called %d times", rec.Code, w.authCalls)
	}
}

func TestMissingDepsRefuse(t *testing.T) {
	op := opWithGate(t, "User|Initialized")
	cfg := baseConfig(newWorld(), stub(op, nil))
	cfg.Deps = GateDeps{}
	h := mustBind(t, cfg)
	rec := doStub(h, op, hdr("Authorization", "Bearer user"))
	if rec.Code != 401 {
		t.Fatalf("no verifier: %d", rec.Code)
	}
	op = opWithGate(t, "Initialized")
	cfg = baseConfig(newWorld(), stub(op, nil))
	cfg.Deps = GateDeps{}
	rec = doStub(mustBind(t, cfg), op, nil)
	if rec.Code != 409 {
		t.Fatalf("no readiness check: %d", rec.Code)
	}
}
