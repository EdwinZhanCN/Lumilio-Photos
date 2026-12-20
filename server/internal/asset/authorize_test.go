package asset

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
)

// Nobody is 401, a stranger is auth/out-of-scope (404, as an unknown id), the
// owner and an administrator get the Asset's own partition.
func TestAuthorize(t *testing.T) {
	const alice, bob = owner.UserID(1), owner.UserID(2)
	cases := []struct {
		name string
		c    Caller
		code problem.Code
		text string
		want owner.UserID
	}{
		{"nobody", Caller{}, problem.AuthAuthenticationRequired, "authentication required", 0},
		{"nobody with an id and admin flag", Caller{User: alice, Admin: true}, problem.AuthAuthenticationRequired, "authentication required", 0},
		{"stranger", Caller{User: bob, Signed: true}, problem.OutOfScope, "another user's resource", 0},
		{"owner", Caller{User: alice, Signed: true}, "", "", alice},
		{"administrator", Caller{User: bob, Signed: true, Admin: true}, "", "", alice},
		{"owner administrator", Caller{User: alice, Signed: true, Admin: true}, "", "", alice},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s, err := Authorize(alice, tc.c)
			if tc.code != "" {
				var r problem.Refusal
				if !errors.As(err, &r) || r.Code != tc.code {
					t.Fatalf("err = %v, want %s", err, tc.code)
				}
				if r.Cause == nil || r.Cause.Error() != tc.text {
					t.Errorf("cause = %v, want %q", r.Cause, tc.text)
				}
				if s.Valid() {
					t.Error("a refusal returned a valid scope")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if u, ok := s.User(); !ok || u != tc.want || s.IsEveryone() || s.IsSystem() {
				t.Errorf("scope = %v", s)
			}
		})
	}
}
