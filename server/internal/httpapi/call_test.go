package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

// An anonymous Call answers the old httpx.RequirePrincipal refusal
// (amendment 567).
func TestRequirePrincipalRefusesNobody(t *testing.T) {
	c := &Call{}
	p, err := c.RequirePrincipal()
	if p != (Principal{}) {
		t.Fatalf("principal %+v for nobody", p)
	}
	var ref problem.Refusal
	if !errors.As(err, &ref) {
		t.Fatalf("error %v is not a refusal", err)
	}
	if ref.Code != problem.AuthAuthenticationRequired {
		t.Fatalf("code %s", ref.Code)
	}
	if ref.Cause == nil || ref.Cause.Error() != "user not found in context" {
		t.Fatalf("cause %v", ref.Cause)
	}
	row, ok := problem.Lookup(ref.Code)
	if !ok || row.Status != http.StatusUnauthorized || row.Type != needAuth {
		t.Fatalf("row %+v", row)
	}
}

func TestRequirePrincipalAnswersTheAttachedOne(t *testing.T) {
	for _, want := range []Principal{{User: 7}, {User: 1, Admin: true}} {
		attached := want
		c := &Call{Principal: &attached}
		p, err := c.RequirePrincipal()
		if err != nil || p != want {
			t.Fatalf("principal %+v, error %v; want %+v", p, err, want)
		}
	}
}

// Through Bind, an OptionalUser route whose handler needs a caller answers
// 401 auth/authentication-required for no header, a token the verifier
// refuses and an expired one, and runs for a signed-in caller (amendment 567).
func TestRequirePrincipalThroughBind(t *testing.T) {
	op := opWithGate(t, "Initialized|OptionalUser")
	cells := []struct {
		name   string
		header http.Header
		status int
		user   bool
	}{
		{"no header", nil, 401, false},
		{"Bearer junk", hdr("Authorization", "Bearer junk"), 401, false},
		{"expired token", hdr("Authorization", "Bearer expired"), 401, false},
		{"signed in", hdr("Authorization", "Bearer user"), 200, true},
	}
	for _, cell := range cells {
		t.Run(cell.name, func(t *testing.T) {
			w := newWorld()
			w.ready = true
			ran := false
			cfg := baseConfig(w, func(api *API) {
				Register(api, Operation{Method: op.Method, Path: op.Path, Access: accessOf(op), Status: http.StatusOK},
					func(c *Call, _ *none) (*none, error) {
						p, err := c.RequirePrincipal()
						if err != nil {
							return nil, err
						}
						ran = true
						if p.User != 7 {
							t.Errorf("principal %+v", p)
						}
						return &none{}, nil
					})
			})
			verify := cfg.Deps.Authenticate
			expiredCalls := 0
			cfg.Deps.Authenticate = func(dl wait.Deadline, token string) (Principal, error) {
				if token == "expired" {
					expiredCalls++
					return Principal{}, errors.New("token is expired")
				}
				return verify(dl, token)
			}
			rec := doStub(mustBind(t, cfg), op, cell.header)
			if rec.Code != cell.status {
				t.Fatalf("status %d, want %d (%s)", rec.Code, cell.status, rec.Body.String())
			}
			if ran != cell.user {
				t.Fatalf("handler ran past RequirePrincipal: %v", ran)
			}
			if cell.name == "expired token" && expiredCalls != 1 {
				t.Fatalf("expired token verified %d times", expiredCalls)
			}
			if cell.status == 401 {
				if got := problemOf(t, rec)["type"]; got != needAuth {
					t.Fatalf("type %v, want %v", got, needAuth)
				}
			}
		})
	}
}
