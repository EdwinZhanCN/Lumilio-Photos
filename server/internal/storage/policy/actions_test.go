package policy

import (
	"slices"
	"testing"

	"lumilio.dev/server/internal/storage"
)

func allowed(p Policy) []Action {
	var out []Action
	for _, v := range p.Verdicts {
		if v.Allowed() {
			out = append(out, v.Action)
		}
	}
	return out
}

// Every (role, reachability) cell of the old policy, checked by the actions it
// admits for an idle Repository with nothing pending.
func TestDeriveActionsByRoleAndReachability(t *testing.T) {
	cases := []struct {
		name  string
		facts Facts
		want  []Action
	}{
		{"regular active", Facts{Role: storage.RoleRegular, Reachability: storage.ReachActive, Activity: storage.ActivityIdle}, []Action{ActionVerify, ActionRename, ActionDetach}},
		{"primary active", Facts{Role: storage.RolePrimary, Reachability: storage.ReachActive, Activity: storage.ActivityIdle}, []Action{ActionVerify}},
		{"regular offline", Facts{Role: storage.RoleRegular, Reachability: storage.ReachOffline, Activity: storage.ActivityIdle}, []Action{ActionDetach, ActionReconnect}},
		{"regular identity error", Facts{Role: storage.RoleRegular, Reachability: storage.ReachIdentityError, Activity: storage.ActivityIdle}, []Action{ActionDetach, ActionReconnect}},
		{"regular recovery required", Facts{Role: storage.RoleRegular, Reachability: storage.ReachRecoveryRequired, Activity: storage.ActivityIdle}, nil},
		{"regular maintenance", Facts{Role: storage.RoleRegular, Reachability: storage.ReachMaintenance, Activity: storage.ActivityPausedMaintenance}, nil},
		{"regular scanning", Facts{Role: storage.RoleRegular, Reachability: storage.ReachActive, Activity: storage.ActivityScanning}, []Action{ActionVerify, ActionRename}},
		{"offline with stale activity", Facts{Role: storage.RoleRegular, Reachability: storage.ReachOffline, Activity: storage.ActivityScanning}, []Action{ActionDetach, ActionReconnect}},
		{"pending operation", Facts{Role: storage.RoleRegular, Reachability: storage.ReachActive, Activity: storage.ActivityIdle, PendingOperation: true}, []Action{ActionVerify}},
		{"inaccessible original", Facts{Role: storage.RoleRegular, Reachability: storage.ReachActive, Activity: storage.ActivityIdle, OriginalInaccessible: true}, []Action{ActionVerify, ActionRename, ActionDetach}},
	}
	for _, c := range cases {
		if got := allowed(DeriveActions(c.facts)); !slices.Equal(got, c.want) {
			t.Errorf("%s: admits %v, want %v", c.name, got, c.want)
		}
	}
}

func TestBlockersAreStableCodesAndUnique(t *testing.T) {
	p := DeriveActions(Facts{Role: storage.RolePrimary, Reachability: storage.ReachMaintenance, Activity: storage.ActivityScanning, PendingOperation: true})
	v := p.Verdict(ActionDetach)
	want := []string{"primary_protected", "maintenance", "pending_operation", "repository_busy"}
	if got := Codes(v.Blockers); !slices.Equal(got, want) {
		t.Errorf("detach blockers %v, want %v", got, want)
	}
	if got := Codes(v.Alternatives); !slices.Equal(got, []string{"default_configuration", "wait_for_idle"}) {
		t.Errorf("detach alternatives %v", got)
	}
	if v := p.Verdict("nope"); v.Allowed() {
		t.Error("an unknown action is withheld")
	}
}

func TestLocationPolicy(t *testing.T) {
	ext := LocationFacts{Kind: storage.LocationKindExternal, Status: storage.LocationStatusActive}
	cases := []struct {
		name  string
		facts LocationFacts
		want  map[LocationAction][]string
	}{
		{"empty external online", func() LocationFacts { f := ext; f.Original = OriginalOnline; return f }(),
			map[LocationAction][]string{LocationReconnect: {"original_available"}, LocationDetach: nil}},
		{"empty external offline", func() LocationFacts { f := ext; f.Original = OriginalOffline; return f }(),
			map[LocationAction][]string{LocationReconnect: nil, LocationDetach: nil}},
		{"with repositories", func() LocationFacts { f := ext; f.RepositoryCount = 2; f.Original = OriginalOffline; return f }(),
			map[LocationAction][]string{LocationReconnect: nil, LocationDetach: {"registered_repositories"}}},
		{"default", LocationFacts{Kind: storage.LocationKindDefault, Status: storage.LocationStatusActive},
			map[LocationAction][]string{LocationReconnect: {"default_protected"}, LocationDetach: {"default_protected"}}},
		{"inaccessible", func() LocationFacts { f := ext; f.Original = OriginalInaccessible; return f }(),
			map[LocationAction][]string{LocationReconnect: {"original_inaccessible"}, LocationDetach: nil}},
		{"maintenance and pending", func() LocationFacts {
			f := ext
			f.Status, f.PendingOperation, f.Original = storage.LocationStatusMaintenance, true, OriginalOffline
			return f
		}(), map[LocationAction][]string{LocationReconnect: {"maintenance", "pending_operation"}, LocationDetach: {"maintenance", "pending_operation"}}},
	}
	for _, c := range cases {
		p := DeriveLocationActions(c.facts)
		for a, want := range c.want {
			if got := Codes(p.Verdict(a).Blockers); !slices.Equal(got, want) && (len(got) != 0 || len(want) != 0) {
				t.Errorf("%s %s: blockers %v, want %v", c.name, a, got, want)
			}
		}
	}
}

func TestUnavailableMessageNamesCodesOnly(t *testing.T) {
	e := &Unavailable{Subject: "repository", Action: ActionRename, Blockers: []Blocker{BlockerRepositoryOffline}}
	if got := e.Error(); got != "repository action rename is unavailable: repository_offline" {
		t.Errorf("message %q", got)
	}
}
