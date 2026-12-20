package problem

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
)

func panics(t *testing.T, sub string, f func()) {
	t.Helper()
	defer func() {
		r := recover()
		if r == nil {
			t.Errorf("no panic, want one containing %q", sub)
		} else if !strings.Contains(fmt.Sprint(r), sub) {
			t.Errorf("panic %q does not contain %q", r, sub)
		}
	}()
	f()
}

func TestCodesAreUniqueAndTypedRowsAre43(t *testing.T) {
	seen := map[Code]bool{}
	types := map[string]bool{}
	typed, untyped := 0, 0
	for _, r := range Rows() {
		if seen[r.Code] {
			t.Errorf("duplicate code %s", r.Code)
		}
		seen[r.Code] = true
		if r.Typed {
			typed++
			if types[r.Type] {
				t.Errorf("duplicate type %s", r.Type)
			}
			types[r.Type] = true
		} else {
			untyped++
		}
	}
	if typed != 43 {
		t.Fatalf("%d typed rows, want the contract's 43", typed)
	}
	wantUntyped := []Code{
		CatalogBusy, BootstrapNotImplemented, AssetForbidden, CloudCredentialNotFound,
		AuthPasskeyNotFound, UserAvatarInvalid, StackOwnersDiffer, AlbumInvalid,
		BackupNameUnknown, BackupRestoreIDInvalid, EventAbsorbed, EventOperationFailed,
		ShareEventAllTrashed, SearchRepositoryIDInvalid, PersonMergeIntoSelf, PersonMergeTargetUnknown,
		SettingsLLMProviderUnsupported, SettingsLLMAgentIncomplete, SettingsLLMProviderNotStored, BrowseEventFilterNoOwner,
		AboutBadRequest, AboutUnauthorized, AboutForbidden, AboutNotFound, AboutRequestTimeout,
		AboutConflict, AboutGone, AboutRequestEntityTooLarge, AboutUnsupportedMediaType, AboutUnprocessableEntity, AboutInternalServerError, AboutServiceUnavailable, AboutInsufficientStorage,
	}
	if untyped != len(wantUntyped) {
		t.Fatalf("%d untyped rows, want %d", untyped, len(wantUntyped))
	}
	for _, c := range wantUntyped {
		if r, ok := Lookup(c); !ok || r.Typed {
			t.Errorf("%s: not a registered untyped row", c)
		}
	}
	if len(TypedRows()) != 43 || len(Rows()) != 43+len(wantUntyped) {
		t.Fatal("listings disagree with the count")
	}
}

func TestEveryRowIsWellFormed(t *testing.T) {
	for _, r := range Rows() {
		got, ok := Lookup(r.Code)
		if !ok || got.Code != r.Code {
			t.Fatalf("Lookup(%s)", r.Code)
		}
		if r.Status < 400 || r.Status > 599 {
			t.Errorf("%s: status %d", r.Code, r.Status)
		}
		if r.Typed {
			if r.Type != Namespace+string(r.Code) || r.Title == "" || r.Definition == "" || r.Recovery == "" {
				t.Errorf("%s: incomplete typed row", r.Code)
			}
			if err := r.Entry.Validate(); err != nil {
				t.Errorf("%s: %v", r.Code, err)
			}
			if byType, ok := LookupType(r.Type); !ok || byType.Code != r.Code {
				t.Errorf("%s: not found by type", r.Code)
			}
		} else {
			if r.Type != AboutBlank || len(r.Members) != 0 || r.Recovery != "" || r.Entry != (RecoveryEntry{}) {
				t.Errorf("%s: untyped row carries typed fields", r.Code)
			}
			if _, ok := LookupType(string(r.Code)); ok {
				t.Errorf("%s: an untyped row is found by type", r.Code)
			}
		}
	}
	if _, ok := LookupType(AboutBlank); ok {
		t.Fatal("about:blank is found by type")
	}
	if _, ok := Lookup("no/such"); ok {
		t.Fatal("unknown code found")
	}
}

func TestRecordedStatusesAndRetryAfter(t *testing.T) {
	want := map[Code]struct {
		status int
		retry  RetryAfter
	}{
		RepositoryBusy:             {503, RetryAfter{Kind: RetryFixed, Seconds: 5}},
		CatalogBusy:                {503, RetryAfter{Kind: RetryFixed, Seconds: 5}},
		AuthRateLimited:            {429, RetryAfter{Kind: RetryMember, Member: "retry_after_seconds"}},
		BootstrapNotImplemented:    {501, RetryAfter{}},
		AssetForbidden:             {403, RetryAfter{}},
		AuthInvalidCredentials:     {401, RetryAfter{}},
		AuthPasskeyUnavailable:     {400, RetryAfter{}},
		MediaInvalidRequest:        {422, RetryAfter{}},
		AboutBadRequest:            {400, RetryAfter{}},
		AboutUnauthorized:          {401, RetryAfter{}},
		AboutForbidden:             {403, RetryAfter{}},
		AboutNotFound:              {404, RetryAfter{}},
		AboutRequestTimeout:        {408, RetryAfter{}},
		AboutConflict:              {409, RetryAfter{}},
		AboutGone:                  {410, RetryAfter{}},
		AboutRequestEntityTooLarge: {413, RetryAfter{}},
		AboutUnsupportedMediaType:  {415, RetryAfter{}},
		AboutUnprocessableEntity:   {422, RetryAfter{}},
		AboutInternalServerError:   {500, RetryAfter{}},
		AboutServiceUnavailable:    {503, RetryAfter{}},
		AboutInsufficientStorage:   {507, RetryAfter{}},
		// The client errors of one site each answer 4xx; a known provider the
		// settings cannot store is still the internal error.
		CloudCredentialNotFound:        {404, RetryAfter{}},
		AuthPasskeyNotFound:            {404, RetryAfter{}},
		UserAvatarInvalid:              {400, RetryAfter{}},
		StackOwnersDiffer:              {400, RetryAfter{}},
		AlbumInvalid:                   {400, RetryAfter{}},
		BackupNameUnknown:              {404, RetryAfter{}},
		BackupRestoreIDInvalid:         {404, RetryAfter{}},
		EventAbsorbed:                  {409, RetryAfter{}},
		EventOperationFailed:           {409, RetryAfter{}},
		ShareEventAllTrashed:           {400, RetryAfter{}},
		SearchRepositoryIDInvalid:      {400, RetryAfter{}},
		SettingsLLMProviderUnsupported: {400, RetryAfter{}},
		SettingsLLMAgentIncomplete:     {400, RetryAfter{}},
		SettingsLLMProviderNotStored:   {500, RetryAfter{}},
		BrowseEventFilterNoOwner:       {400, RetryAfter{}},
		PersonMergeIntoSelf:            {400, RetryAfter{}},
		PersonMergeTargetUnknown:       {400, RetryAfter{}},
	}
	for code, w := range want {
		r, _ := Lookup(code)
		if r.Status != w.status || r.RetryAfter != w.retry {
			t.Errorf("%s: status %d retry %+v", code, r.Status, r.RetryAfter)
		}
	}
	for _, r := range Rows() {
		if _, listed := want[r.Code]; !listed && r.RetryAfter != (RetryAfter{}) {
			t.Errorf("%s sets a Retry-After", r.Code)
		}
	}
	if r, _ := Lookup(CatalogBusy); r.Typed {
		t.Fatal("catalog/busy is typed")
	}
	if r, _ := Lookup(BootstrapNotImplemented); r.Typed {
		t.Fatal("bootstrap/not-implemented is typed")
	}
}

func valid() Row {
	return typed("x/y", 409, retry(ActorUser), "T", "D")
}

func TestRegisterPanics(t *testing.T) {
	_ = Register(valid())
	mod := func(f func(*Row)) Row { r := valid(); f(&r); return r }
	panics(t, "recovery entry", func() { Register(mod(func(r *Row) { r.Entry = RecoveryEntry{} })) })
	panics(t, "recovery entry", func() { Register(mod(func(r *Row) { r.Entry.Kind = RecoveryRoute })) })
	panics(t, "recovery", func() { Register(mod(func(r *Row) { r.Recovery = "" })) })
	panics(t, "duplicate code", func() { Register(valid(), valid()) })
	panics(t, "no code", func() { Register(mod(func(r *Row) { r.Code = "" })) })
	panics(t, "status", func() { Register(mod(func(r *Row) { r.Status = 200 })) })
	panics(t, "status", func() { Register(mod(func(r *Row) { r.Status = 600 })) })
	panics(t, "namespace", func() { Register(mod(func(r *Row) { r.Type = "https://x/y" })) })
	panics(t, "title", func() { Register(mod(func(r *Row) { r.Title = "" })) })
	panics(t, "declared twice", func() {
		Register(mod(func(r *Row) { r.Members = []Member{{Name: "a"}, {Name: "a"}} }))
	})
	panics(t, "Retry-After", func() { Register(mod(func(r *Row) { r.RetryAfter = RetryAfter{Kind: RetryMember, Member: "nope"} })) })
	panics(t, "Retry-After", func() { Register(mod(func(r *Row) { r.RetryAfter = RetryAfter{Kind: RetryFixed} })) })
	panics(t, "Retry-After", func() { Register(mod(func(r *Row) { r.RetryAfter = RetryAfter{Seconds: 3} })) })
	panics(t, "Retry-After", func() { Register(mod(func(r *Row) { r.RetryAfter = RetryAfter{Kind: 9} })) })

	u := func(f func(*Row)) Row { r := untyped("a/b", 500, RetryAfter{}); f(&r); return r }
	_ = Register(u(func(*Row) {}))
	panics(t, "about:blank", func() { Register(u(func(r *Row) { r.Type = Namespace + "a/b" })) })
	panics(t, "no member", func() { Register(u(func(r *Row) { r.Members = []Member{{Name: "m"}} })) })
	panics(t, "no member", func() { Register(u(func(r *Row) { r.Entry = retry(ActorUser) })) })
	panics(t, "no member", func() { Register(u(func(r *Row) { r.Recovery = "x" })) })
	panics(t, "member", func() { Register(u(func(r *Row) { r.RetryAfter = RetryAfter{Kind: RetryMember, Member: "m"} })) })
	panics(t, "status", func() { Register(u(func(r *Row) { r.Status = 399 })) })
}

func TestRecoveryEntryValidate(t *testing.T) {
	good := []RecoveryEntry{
		retry(ActorUser), signIn(), operator(), hostAction(HostActionLocateRepository),
		route(ActorAdmin, PhaseSetup, RouteBootstrap),
		{Actor: ActorAdmin, Phase: PhaseAny, Kind: RecoveryNone},
	}
	for _, e := range good {
		if err := e.Validate(); err != nil {
			t.Errorf("%+v: %v", e, err)
		}
	}
	bad := []RecoveryEntry{
		{},
		{Actor: "x", Phase: PhaseAny, Kind: RecoveryNone},
		{Actor: ActorUser, Phase: "x", Kind: RecoveryNone},
		{Actor: ActorUser, Phase: PhaseAny, Kind: "x"},
		{Actor: ActorUser, Phase: PhaseAny, Kind: RecoveryRoute},
		{Actor: ActorUser, Phase: PhaseAny, Kind: RecoverySignIn},
		{Actor: ActorUser, Phase: PhaseAny, Kind: RecoveryRetry, Route: "/x"},
		{Actor: ActorUser, Phase: PhaseAny, Kind: RecoveryOperator, HostAction: "x"},
		{Actor: ActorUser, Phase: PhaseAny, Kind: RecoveryHostAction, Route: "/x"},
		{Actor: ActorUser, Phase: PhaseAny, Kind: RecoveryHostAction, HostAction: "x"},
		{Actor: ActorUser, Phase: PhaseAny, Kind: RecoveryRoute, Route: "/x", HostAction: "x"},
	}
	for _, e := range bad {
		if e.Validate() == nil {
			t.Errorf("%+v validated", e)
		}
	}
}

// A refusal filled with exactly the members its row declares passes Check,
// for every row; one more member, or one fewer required member, does not.
func TestRefusalMembersAgreeWithRows(t *testing.T) {
	fill := func(code Code, names []string) Refusal {
		r := Refusal{Code: code}
		for _, n := range names {
			switch n {
			case "retry_after_seconds":
				r.RetryAfterSeconds = 7
			case "conflict_type":
				r.ConflictType = Str("c")
			case "repository_id":
				r.RepositoryID = "r"
			case "actions":
				r.Actions = []string{"a"}
			case "risks":
				r.Risks = []string{"a"}
			case "assessment_token":
				r.AssessmentToken = Str("t")
			case "action":
				r.Action = Str("a")
			case "blockers":
				r.Blockers = []string{"b"}
			case "alternatives":
				r.Alternatives = []string{"b"}
			case "collision_count":
				r.CollisionCount = 1
			case "collisions":
				r.Collisions = []NamePair{{"a", "A"}}
			default:
				t.Fatalf("no field for member %q", n)
			}
		}
		return r
	}
	allNames := []string{"retry_after_seconds", "conflict_type", "repository_id", "actions", "risks", "assessment_token", "action", "blockers", "alternatives", "collision_count", "collisions"}
	for _, row := range Rows() {
		var all, required []string
		declared := map[string]bool{}
		for _, m := range row.Members {
			all = append(all, m.Name)
			declared[m.Name] = true
			if m.Required {
				required = append(required, m.Name)
			}
		}
		if err := fill(row.Code, all).Check(); err != nil {
			t.Errorf("%s: full refusal: %v", row.Code, err)
		}
		if err := fill(row.Code, required).Check(); err != nil {
			t.Errorf("%s: required-only refusal: %v", row.Code, err)
		}
		for _, n := range allNames {
			if !declared[n] {
				if fill(row.Code, append(append([]string(nil), all...), n)).Check() == nil {
					t.Errorf("%s: undeclared member %s accepted", row.Code, n)
				}
			}
		}
		for _, n := range required {
			var rest []string
			for _, a := range all {
				if a != n {
					rest = append(rest, a)
				}
			}
			if fill(row.Code, rest).Check() == nil {
				t.Errorf("%s: missing required %s accepted", row.Code, n)
			}
		}
	}
	if (Refusal{Code: "no/such"}).Check() == nil || (Refusal{}).Check() == nil {
		t.Fatal("unregistered code checks")
	}
	if (Refusal{Code: AuthRateLimited, RetryAfterSeconds: -1}).Check() == nil {
		t.Fatal("negative retry_after_seconds checks")
	}
}

func TestRetryAfterOfARefusal(t *testing.T) {
	if s, ok := Refuse(RepositoryBusy, nil).RetryAfter(); !ok || s != 5 {
		t.Fatalf("repository/busy: %d %v", s, ok)
	}
	if s, ok := Refuse(CatalogBusy, nil).RetryAfter(); !ok || s != 5 {
		t.Fatalf("catalog/busy: %d %v", s, ok)
	}
	if s, ok := RateLimited(nil, 42).RetryAfter(); !ok || s != 42 {
		t.Fatalf("rate-limited: %d %v", s, ok)
	}
	if r := RateLimited(nil, 0); r.RetryAfterSeconds != 1 {
		t.Fatalf("rate-limited clamps to %d", r.RetryAfterSeconds)
	}
	if _, ok := Refuse(AuthRateLimited, nil).RetryAfter(); ok {
		t.Fatal("rate-limited without its member has a Retry-After")
	}
	if _, ok := Refuse(AssetMissing, nil).RetryAfter(); ok {
		t.Fatal("asset/missing has a Retry-After")
	}
	if _, ok := Refuse("no/such", nil).RetryAfter(); ok {
		t.Fatal("an unknown code has a Retry-After")
	}
}

func TestRefusalIsAnError(t *testing.T) {
	cause := errors.New("disk")
	r := Refuse(StorageBusy, cause)
	var err error = r
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), "storage/busy") || !strings.Contains(err.Error(), "disk") {
		t.Fatalf("%v", err)
	}
	var back Refusal
	if !errors.As(fmt.Errorf("wrap: %w", err), &back) || back.Code != StorageBusy {
		t.Fatal("errors.As")
	}
	if Refuse(StorageBusy, nil).Error() != "refused storage/busy" {
		t.Fatal("no-cause text")
	}
}

var instanceRe = regexp.MustCompile(`^urn:lumilio:problem:[0-9a-f]{32}$`)

func TestInstances(t *testing.T) {
	var seq id.Sequence
	a, b := Instance(seq.New()), Instance(seq.New())
	if !instanceRe.MatchString(a) || a == b {
		t.Fatalf("%s %s", a, b)
	}
	if !instanceRe.MatchString(Instance(id.Random().New())) {
		t.Fatal("random instance")
	}
	s1 := StableInstance(StorageBusy, "op-1")
	if !instanceRe.MatchString(s1) || s1 != StableInstance(StorageBusy, "op-1") {
		t.Fatalf("stable: %s", s1)
	}
	if s1 == StableInstance(StorageBusy, "op-2") || s1 == StableInstance(RepositoryBusy, "op-1") {
		t.Fatal("stable instances collide")
	}
	if u := StableInstance(CatalogBusy, "op-1"); !instanceRe.MatchString(u) || u == StableInstance(AssetForbidden, "op-1") {
		t.Fatalf("untyped stable: %s", u)
	}
	if strings.Contains(s1, "op-1") {
		t.Fatal("identity embedded")
	}
}

// Legacy sends required members even when empty (storage/problems.go:25,155,157;
// problem.go:453-466,606-628): they pass Check, an absent one does not.
func TestEmptyRequiredMembersArePresent(t *testing.T) {
	ok := []Refusal{
		{Code: StorageConfirmationRequired, Risks: []string{}, AssessmentToken: Str("")},
		{Code: StorageConfirmationRequired, Risks: []string{"r"}, AssessmentToken: Str("")},
		{Code: StorageActionUnavailable, Action: Str("verify"), Blockers: []string{}},
		{Code: StorageNameCollision, CollisionCount: 1, Collisions: []NamePair{}},
		{Code: RepositoryConflict, ConflictType: Str("")},
	}
	for _, r := range ok {
		if err := r.Check(); err != nil {
			t.Errorf("%s: %v", r.Code, err)
		}
	}
	bad := []Refusal{
		{Code: StorageConfirmationRequired, AssessmentToken: Str("")},
		{Code: StorageConfirmationRequired, Risks: []string{}},
		{Code: StorageActionUnavailable, Action: Str("verify")},
		{Code: StorageActionUnavailable, Blockers: []string{}},
		{Code: RepositoryConflict},
	}
	for _, r := range bad {
		if r.Check() == nil {
			t.Errorf("%s: a missing required member passed: %+v", r.Code, r)
		}
	}
	if (Refusal{Code: AuthRateLimited, RetryAfterSeconds: 1, Risks: []string{}}).Check() == nil {
		t.Error("an undeclared empty member passed")
	}
}
