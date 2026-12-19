package httpapi

import (
	"net/http"
	"strings"
	"testing"
)

func TestBindRefusals(t *testing.T) {
	w := newWorld()
	user := opWithGate(t, "User|Initialized")
	readOp := byKeyOf(t)["GET /api/v1/albums"]
	if readOp.Path == "" {
		t.Fatal("GET /api/v1/albums is not in the contract")
	}
	nowhere := contractOp{Method: "GET", Path: "/api/v1/nowhere"}
	trace := contractOp{Method: "TRACE", Path: user.Path}
	noHandler := func(api *API) {
		Register[none, none](api, Operation{Method: user.Method, Path: user.Path, Access: Write}, nil)
	}
	cases := []struct {
		name string
		regs []Registration
		want string
	}{
		{"no operation", []Registration{stub(nowhere, nil)}, "is not an operation of the contract"},
		{"wrong method", []Registration{stubWith(trace, Read, nil)}, "is not an operation of the contract"},
		{"two operations", []Registration{stub(user, nil), stub(user, nil)}, "two operations claim"},
		{"no handler", []Registration{noHandler}, "has no handler"},
		{"no access", []Registration{stubWith(user, 0, nil)}, "has no access"},
		{"read that writes", []Registration{stubWith(readOp, Write, nil)}, "read-writes.tsv does not list"},
	}
	for _, c := range cases {
		_, err := Bind(baseConfig(w, c.regs...))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
		api := NewSpecAPI()
		for _, reg := range c.regs {
			reg(api)
		}
		if err := api.Err(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Err %v, want %q", c.name, err, c.want)
		}
	}
}

// huma's own refusal of a registration is a refusal of Bind, not a panic.
func TestBindReportsWhatHumaRefuses(t *testing.T) {
	op := opWithGate(t, "User|Initialized")
	type badInput struct {
		ID *string `path:"id"`
	}
	reg := func(api *API) {
		Register(api, Operation{Method: op.Method, Path: op.Path, Access: accessOf(op)},
			func(*Call, *badInput) (*none, error) { return nil, nil })
	}
	_, err := Bind(baseConfig(newWorld(), reg))
	if err == nil || !strings.Contains(err.Error(), "huma refuses") {
		t.Fatalf("%v", err)
	}
}

func TestBindNeedsClockAndNormalizer(t *testing.T) {
	cfg := baseConfig(newWorld())
	cfg.Clock = nil
	if _, err := Bind(cfg); err == nil {
		t.Fatal("no clock")
	}
	for name, cut := range map[string]func(*OriginPolicy){
		"Resolve":     func(p *OriginPolicy) { p.Resolve = nil },
		"Trusted":     func(p *OriginPolicy) { p.Trusted = nil },
		"Normalize":   func(p *OriginPolicy) { p.Normalize = nil },
		"CORSAllowed": func(p *OriginPolicy) { p.CORSAllowed = nil },
	} {
		cfg = baseConfig(newWorld())
		cut(&cfg.Origin)
		if _, err := Bind(cfg); err == nil {
			t.Errorf("an origin policy without %s was bound", name)
		}
	}
}

// The one GET operation that writes is the public share view counter.
func TestBindAcceptsTheListedReadThatWrites(t *testing.T) {
	op := byKeyOf(t)["GET /api/v1/public/shares/{token}"]
	if op.Path == "" {
		t.Fatal("operation missing")
	}
	mustBind(t, baseConfig(newWorld(), stubWith(op, Write, nil)))
}

func TestReadScopeIsFilledOnReadsOnly(t *testing.T) {
	w := newWorld()
	w.ready = true
	read := opWithGate(t, "User|Initialized")
	var scopeUser string
	var readOpen bool
	h := mustBind(t, baseConfig(w, stubWith(read, Read, func(c *Call) error {
		scopeUser = c.Read.Scope.String()
		readOpen = c.Read.Clock != nil
		return nil
	})))
	rec := doStub(h, read, hdr("Authorization", "Bearer user"))
	if rec.Code != 204 || scopeUser != "7" || !readOpen {
		t.Fatalf("%d scope %q", rec.Code, scopeUser)
	}
	doStub(h, read, hdr("Authorization", "Bearer admin"))
	if scopeUser != "everyone" {
		t.Fatalf("admin scope %q", scopeUser)
	}

	write := byKeyOf(t)["POST /api/v1/albums"]
	var filled bool
	h = mustBind(t, baseConfig(w, stubWith(write, Write, func(c *Call) error {
		filled = c.Read.Reader != nil || c.Read.Clock != nil
		return nil
	})))
	if rec := doStub(h, write, hdr("Authorization", "Bearer user")); rec.Code != 204 || filled {
		t.Fatalf("a Write operation got a ReadScope: %d", rec.Code)
	}
}

// Parameters are fields of the input, read and checked by huma.
func TestPathValuesReachTheHandler(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := byKeyOf(t)["GET /api/v1/assets/{id}"]
	if op.Path == "" {
		t.Fatal("GET /api/v1/assets/{id} is not in the contract")
	}
	type input struct {
		ID string `path:"id" format:"uuid"`
	}
	var got string
	reg := func(api *API) {
		Register(api, Operation{Method: op.Method, Path: op.Path, Access: Read, Status: http.StatusNoContent},
			func(_ *Call, in *input) (*none, error) { got = in.ID; return nil, nil })
	}
	h := mustBind(t, baseConfig(w, reg))
	rec := do(h, "GET", "/api/v1/assets/"+sampleUUID, hdr("Authorization", "Bearer user"), "")
	if rec.Code != http.StatusNoContent || got != sampleUUID {
		t.Fatalf("%d id %q", rec.Code, got)
	}
	// A value the schema refuses is the old 422, answered as about/bad-request.
	rec = do(h, "GET", "/api/v1/assets/not-a-uuid", hdr("Authorization", "Bearer user"), "")
	if p := problemOf(t, rec); rec.Code != 400 || p["type"] != "about:blank" || len(p) != 3 {
		t.Fatalf("%d %v", rec.Code, p)
	}
}

// A body that embeds Confirmed is refused without confirm: true before the
// handler (INV-08).
func TestConfirmedBodyIsRefusedBeforeTheHandler(t *testing.T) {
	w := newWorld()
	w.ready = true
	op := opWithGate(t, "User|Initialized")
	type body struct {
		Confirmed
		IDs []string `json:"ids,omitempty" required:"false"`
	}
	type input struct {
		Body body
	}
	called := 0
	reg := func(api *API) {
		Register(api, Operation{Method: op.Method, Path: op.Path, Access: accessOf(op), Status: http.StatusNoContent},
			func(_ *Call, in *input) (*none, error) { called++; return nil, nil })
	}
	h := mustBind(t, baseConfig(w, reg))
	auth := hdr("Authorization", "Bearer user", "Content-Type", "application/json")
	for _, payload := range []string{`{"confirm":false}`, `{"confirm":false,"ids":["a"]}`} {
		rec := do(h, op.Method, targetOf(op), auth, payload)
		if p := problemOf(t, rec); rec.Code != 400 || p["type"] != "about:blank" {
			t.Fatalf("%s: %d %v", payload, rec.Code, p)
		}
	}
	if called != 0 {
		t.Fatalf("the handler ran %d times", called)
	}
	if rec := do(h, op.Method, targetOf(op), auth, `{"confirm":true}`); rec.Code != 204 || called != 1 {
		t.Fatalf("%d %s, called %d", rec.Code, rec.Body.String(), called)
	}
}
