package policy

import (
	"errors"
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/storage"
)

func rowFacts(reach storage.ReachState) Facts {
	return Facts{Role: storage.RoleRegular, Reachability: reach, Activity: storage.ActivityIdle}
}

func TestDecideReconnect(t *testing.T) {
	rid, other := id.Nth(7), id.Nth(8)
	proven := proof.MintUnavailable(rid)
	cases := []struct {
		name    string
		f       Facts
		o       Original
		nil     bool
		online  bool
		invalid bool
		blocked []Blocker
	}{
		{"online: no proof, row active", rowFacts(storage.ReachActive), Original{}, false, true, false, nil},
		{"online: no proof, row offline", rowFacts(storage.ReachOffline), Original{}, false, true, false, nil},
		{"inaccessible: active", rowFacts(storage.ReachActive), Original{Inaccessible: true}, false, false, false, []Blocker{BlockerOriginalInaccessible}},
		{"inaccessible: offline", rowFacts(storage.ReachOffline), Original{Inaccessible: true}, false, false, false, []Blocker{BlockerOriginalInaccessible}},
		{"proof: row active reads offline", rowFacts(storage.ReachActive), Original{Unavailable: proven}, true, false, false, nil},
		{"proof: row offline", rowFacts(storage.ReachOffline), Original{Unavailable: proven}, true, false, false, nil},
		{"proof: identity error", rowFacts(storage.ReachIdentityError), Original{Unavailable: proven}, true, false, false, nil},
		{"proof of another repository", rowFacts(storage.ReachActive), Original{Unavailable: proof.MintUnavailable(other)}, false, false, true, nil},
		{"a valid proof with inaccessible", rowFacts(storage.ReachActive), Original{Unavailable: proven, Inaccessible: true}, false, false, true, nil},
		{"proof: the primary is protected", Facts{Role: storage.RolePrimary, Reachability: storage.ReachOffline, Activity: storage.ActivityIdle}, Original{Unavailable: proven}, false, false, false, []Blocker{BlockerPrimaryProtected}},
		{"proof: recovery required", rowFacts(storage.ReachRecoveryRequired), Original{Unavailable: proven}, false, false, false, []Blocker{BlockerRecoveryRequired}},
		{"proof: maintenance", func() Facts {
			f := rowFacts(storage.ReachMaintenance)
			f.Activity = storage.ActivityPausedMaintenance
			return f
		}(), Original{Unavailable: proven}, false, false, false, []Blocker{BlockerMaintenance}},
		{"proof: pending operation", func() Facts { f := rowFacts(storage.ReachActive); f.PendingOperation = true; return f }(), Original{Unavailable: proven}, false, false, false, []Blocker{BlockerPendingOperation}},
		{"proof: stale activity of an unavailable original is allowed", func() Facts { f := rowFacts(storage.ReachActive); f.Activity = storage.ActivityScanning; return f }(), Original{Unavailable: proven}, true, false, false, nil},
	}
	for _, c := range cases {
		err := DecideReconnect(rid, c.f, c.o)
		var u *Unavailable
		switch {
		case c.nil:
			if err != nil {
				t.Errorf("%s: %v, want nil", c.name, err)
			}
		case c.online:
			if !errors.Is(err, ErrOriginalOnline) {
				t.Errorf("%s: %v, want ErrOriginalOnline", c.name, err)
			}
		case c.invalid:
			if !errors.Is(err, ErrInvalid) {
				t.Errorf("%s: %v, want ErrInvalid", c.name, err)
			}
		default:
			if !errors.As(err, &u) || u.Subject != "repository" || u.Action != ActionReconnect {
				t.Fatalf("%s: %v, want *Unavailable", c.name, err)
			}
			for _, b := range c.blocked {
				if !slices.Contains(u.Blockers, b) {
					t.Errorf("%s: blockers %v lack %s", c.name, u.Blockers, b)
				}
			}
		}
	}
}

// INV-46: nil is returned only with a valid proof that covers the repository.
func TestDecideReconnectNilNeedsAProof(t *testing.T) {
	rid := id.Nth(7)
	for _, reach := range []storage.ReachState{storage.ReachActive, storage.ReachOffline, storage.ReachIdentityError, storage.ReachRecoveryRequired, storage.ReachMaintenance} {
		for _, act := range []storage.ActivityState{storage.ActivityIdle, storage.ActivityScanning} {
			for _, role := range []storage.RoleState{storage.RoleRegular, storage.RolePrimary} {
				for _, pending := range []bool{false, true} {
					for _, inacc := range []bool{false, true} {
						f := Facts{Role: role, Reachability: reach, Activity: act, PendingOperation: pending}
						if err := DecideReconnect(rid, f, Original{Inaccessible: inacc}); err == nil {
							t.Errorf("admitted without a proof: %+v inaccessible=%v", f, inacc)
						}
						if err := DecideReconnect(rid, f, Original{Unavailable: proof.MintUnavailable(id.Nth(9))}); err == nil {
							t.Errorf("admitted with another repository's proof: %+v", f)
						}
					}
				}
			}
		}
	}
}
