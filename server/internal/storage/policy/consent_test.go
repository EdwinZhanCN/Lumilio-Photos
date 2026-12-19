package policy

import (
	"errors"
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
)

func assessed(risky bool) Assessment {
	f := good()
	f.Removable = risky
	a := Assess(IntentCreateRepository, id.Nth(1), "default", "photos", f, "", "")
	a.Token = "v1.aaaa"
	return a
}

func refusalOf(t *testing.T, err error) *Refusal {
	t.Helper()
	var r *Refusal
	if !errors.As(err, &r) {
		t.Fatalf("not a Refusal: %v", err)
	}
	return r
}

func TestAssessMountChange(t *testing.T) {
	f := good()
	cases := []struct {
		name                      string
		intent                    Intent
		kind, registered, current string
		facts                     TargetFacts
		want                      []Risk
	}{
		{"open, changed", IntentOpenRepository, "default", "m1", "m2", f, []Risk{RiskMountChanged}},
		{"open, same", IntentOpenRepository, "default", "m1", "m1", f, nil},
		{"open, nothing registered", IntentOpenRepository, "default", "", "m2", f, nil},
		{"open, nothing current", IntentOpenRepository, "default", "m1", "", f, nil},
		{"create ignores the mount", IntentCreateRepository, "default", "m1", "m2", f, nil},
		{"open, a classification problem", IntentOpenRepository, "default", "m1", "m2", func() TargetFacts { x := f; x.Placeholder = true; return x }(), nil},
		{"open, after the class risks", IntentOpenRepository, "external", "m1", "m2", func() TargetFacts { x := f; x.Removable = true; return x }(), []Risk{RiskRemovable, RiskNonDefault, RiskMountChanged}},
	}
	for _, c := range cases {
		a := Assess(c.intent, id.Nth(1), c.kind, "d", c.facts, c.registered, c.current)
		if !slices.Equal(a.Risks, c.want) {
			t.Errorf("%s: risks %v, want %v", c.name, a.Risks, c.want)
		}
	}
	f.Access = AccessAbsent
	a := Assess(IntentCreateRepository, id.Nth(1), "external", "d", f, "", "")
	if !a.Class.CanCreate || a.Class.Support != Supported || len(a.Risks) != 1 || a.Risks[0] != RiskNonDefault {
		t.Errorf("an external Location is the non_default_location risk: %+v", a)
	}
}

func TestDecideRiskRules(t *testing.T) {
	risky, plain := assessed(true), assessed(false)
	cases := []struct {
		name    string
		consent Consent
		a       Assessment
		stage   string // "" admitted
		code    problem.Code
		risks   []Risk
		token   string
	}{
		{"1 a support problem", Consent{}, func() Assessment {
			a := assessed(false)
			a.Class.Problem = problem.StorageUnsupportedFilesystem
			return a
		}(), "storage_support", problem.StorageUnsupportedFilesystem, nil, ""},
		{"1 beats a missing token", Consent{TokenRequired: true}, func() Assessment {
			a := assessed(true)
			a.Class.Problem = problem.StoragePermissionDenied
			return a
		}(), "storage_support", problem.StoragePermissionDenied, nil, ""},
		{"2 no risk: no token", Consent{}, plain, "", "", nil, ""},
		{"2 no risk: a forged token", Consent{Token: "v1.forged"}, plain, "", "", nil, ""},
		{"2 no risk: another target's token", Consent{Token: "v1.bbbb", Acknowledged: []string{"x"}}, plain, "", "", nil, ""},
		{"2 no risk: unlisted acknowledgements", Consent{Acknowledged: []string{"removable_storage"}}, plain, "", "", nil, ""},
		{"3 risk, no token", Consent{}, risky, "risk_confirmation", problem.StorageConfirmationRequired, risky.Risks, "v1.aaaa"},
		{"3 risk, a blank token", Consent{Token: " \t"}, risky, "risk_confirmation", problem.StorageConfirmationRequired, risky.Risks, "v1.aaaa"},
		{"3 required token on a plain target", Consent{TokenRequired: true}, plain, "risk_confirmation", problem.StorageConfirmationRequired, nil, "v1.aaaa"},
		{"4 stale token", Consent{Token: "v1.old", Acknowledged: []string{"removable_storage"}}, risky, "assessment_stale", problem.StorageAssessmentStale, risky.Risks, ""},
		{"4 required token, wrong", Consent{Token: "v1.old", TokenRequired: true}, plain, "assessment_stale", problem.StorageAssessmentStale, nil, ""},
		{"5 missing acknowledgement", Consent{Token: "v1.aaaa"}, risky, "risk_confirmation", problem.StorageConfirmationRequired, risky.Risks, "v1.aaaa"},
		{"5 wrong acknowledgement", Consent{Token: "v1.aaaa", Acknowledged: []string{"non_default_location"}}, risky, "risk_confirmation", problem.StorageConfirmationRequired, risky.Risks, "v1.aaaa"},
		{"6 admitted", Consent{Token: "v1.aaaa", Acknowledged: []string{"removable_storage"}}, risky, "", "", risky.Risks, ""},
		{"6 trimmed token and codes", Consent{Token: "  v1.aaaa\n", Acknowledged: []string{" removable_storage "}}, risky, "", "", risky.Risks, ""},
		{"6 extra and unknown acknowledgements ignored", Consent{Token: "v1.aaaa", Acknowledged: []string{"nonsense", "removable_storage", "cloud_sync_directory"}}, risky, "", "", risky.Risks, ""},
		{"6 required token on a plain target", Consent{Token: "v1.aaaa", TokenRequired: true}, plain, "", "", nil, ""},
	}
	for _, c := range cases {
		got, err := DecideRisk(c.consent, c.a)
		if c.stage == "" {
			if err != nil || !slices.Equal(got, c.risks) {
				t.Errorf("%s: got %v, %v; want admitted with %v", c.name, got, err, c.risks)
			}
			continue
		}
		if got != nil {
			t.Errorf("%s: a refusal admits no risk, got %v", c.name, got)
		}
		r := refusalOf(t, err)
		if r.Stage != c.stage || r.Problem != c.code || !slices.Equal(r.Risks, c.risks) || r.Token != c.token {
			t.Errorf("%s: refusal %+v, want stage %s problem %s risks %v token %q", c.name, *r, c.stage, c.code, c.risks, c.token)
		}
	}
}

// B9 (QUESTIONS.md): a target with no risk admits whatever token it is given,
// because the old gate returned before it read it. This test pins the bug.
func TestDecideRiskB9NoTokenIsEverRead(t *testing.T) {
	plain := assessed(false)
	for _, tok := range []string{"", "v1.aaaa", "v1.zzzz", "garbage", "\x00"} {
		if _, err := DecideRisk(Consent{Token: tok, Acknowledged: []string{"a", "b"}}, plain); err != nil {
			t.Errorf("token %q refused: %v", tok, err)
		}
	}
}

func TestFingerprintBindsEachFact(t *testing.T) {
	base := func() Assessment {
		f := good()
		f.RootMarker, f.RepoMarker = Marker{State: "valid", ID: "r"}, Marker{State: "absent"}
		f.Device, f.MountID, f.MountSource, f.CloudProvider = "d", "m", "s", "c"
		return Assess(IntentCreateRepository, id.Nth(1), "external", "photos", f, "", "")
	}
	want := Fingerprint(base())
	if Fingerprint(base()) != want {
		t.Fatal("the fingerprint is not deterministic")
	}
	mutations := map[string]func(*Assessment){
		"intent":      func(a *Assessment) { a.Intent = IntentOpenRepository },
		"location":    func(a *Assessment) { a.Location = id.Nth(2) },
		"kind":        func(a *Assessment) { a.LocationKind = "default" },
		"directory":   func(a *Assessment) { a.Directory = "other" },
		"path":        func(a *Assessment) { a.Facts.Path = "/data/b" },
		"support":     func(a *Assessment) { a.Class.Support = Unknown },
		"problem":     func(a *Assessment) { a.Class.Problem = problem.StorageMaterializationNeeded },
		"risks":       func(a *Assessment) { a.Risks = append(a.Risks, RiskMountChanged) },
		"access":      func(a *Assessment) { a.Facts.Access = AccessAbsent },
		"empty":       func(a *Assessment) { a.Facts.Empty = true },
		"placeholder": func(a *Assessment) { a.Facts.Placeholder = true },
		"filesystem":  func(a *Assessment) { a.Facts.Filesystem = "xfs" },
		"platform":    func(a *Assessment) { a.Facts.Platform = "darwin" },
		"mount id":    func(a *Assessment) { a.Facts.MountID = "m2" },
		"mount src":   func(a *Assessment) { a.Facts.MountSource = "s2" },
		"mount path":  func(a *Assessment) { a.Facts.MountPath = "/other" },
		"device":      func(a *Assessment) { a.Facts.Device = "d2" },
		"remote":      func(a *Assessment) { a.Facts.Remote = true },
		"removable":   func(a *Assessment) { a.Facts.Removable = true },
		"cloud":       func(a *Assessment) { a.Facts.CloudProvider = "c2" },
		"root state":  func(a *Assessment) { a.Facts.RootMarker.State = "absent" },
		"root id":     func(a *Assessment) { a.Facts.RootMarker.ID = "r2" },
		"repo state":  func(a *Assessment) { a.Facts.RepoMarker.State = "corrupt" },
		"repo id":     func(a *Assessment) { a.Facts.RepoMarker.ID = "x" },
	}
	for name, mutate := range mutations {
		a := base()
		mutate(&a)
		if Fingerprint(a) == want {
			t.Errorf("the fingerprint ignores %s", name)
		}
	}
	// Not in it: the token, the sample, the failures and the sampled directory.
	ignored := map[string]func(*Assessment){
		"token":       func(a *Assessment) { a.Token = "v1.x" },
		"sample path": func(a *Assessment) { a.Facts.SamplePath = "/elsewhere" },
		"class risks": func(a *Assessment) { a.Class.Risks = []Risk{RiskCloudSync} },
		"can create":  func(a *Assessment) { a.Class.CanCreate = !a.Class.CanCreate },
	}
	for name, mutate := range ignored {
		a := base()
		mutate(&a)
		if Fingerprint(a) != want {
			t.Errorf("the fingerprint binds %s", name)
		}
	}
	// The risks are sorted: their order does not matter.
	a, b := base(), base()
	a.Risks, b.Risks = []Risk{RiskRemovable, RiskNonDefault}, []Risk{RiskNonDefault, RiskRemovable}
	if Fingerprint(a) != Fingerprint(b) {
		t.Error("the fingerprint depends on the order of the risks")
	}
}
