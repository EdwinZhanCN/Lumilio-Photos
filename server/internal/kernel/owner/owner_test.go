package owner

import "testing"

func TestScopes(t *testing.T) {
	a, b := UserID(1), UserID(2)
	cases := []struct {
		name  string
		s     Scope
		valid bool
		sees  map[UserID]bool
	}{
		{"zero", Scope{}, false, map[UserID]bool{a: false, b: false, 0: false}},
		{"of zero user", Of(0), false, map[UserID]bool{a: false, 0: false}},
		{"of negative user", Of(-3), false, map[UserID]bool{a: false, -3: false, 0: false}},
		{"of a", Of(a), true, map[UserID]bool{a: true, b: false, 0: false}},
		{"everyone", Everyone(), true, map[UserID]bool{a: true, b: true}},
		{"system", System(), true, map[UserID]bool{a: true, b: true}},
	}
	for _, c := range cases {
		if c.s.Valid() != c.valid {
			t.Errorf("%s: Valid = %v", c.name, c.s.Valid())
		}
		for o, want := range c.sees {
			if got := c.s.Sees(o); got != want {
				t.Errorf("%s: Sees(%d) = %v, want %v", c.name, o, got, want)
			}
		}
	}
}

func TestAccessors(t *testing.T) {
	a := UserID(7)
	if u, ok := Of(a).User(); !ok || u != a {
		t.Fatalf("Of(a).User() = %v %v", u, ok)
	}
	for _, s := range []Scope{{}, Everyone(), System()} {
		if _, ok := s.User(); ok {
			t.Errorf("%s has a user", s)
		}
	}
	if !Everyone().IsEveryone() || Everyone().IsSystem() || !System().IsSystem() || System().IsEveryone() {
		t.Fatal("kinds are mixed up")
	}
	if Everyone() == System() || Of(a) == Of(UserID(8)) || (Scope{}) == Everyone() {
		t.Fatal("distinct scopes compare equal")
	}
	if Of(a).String() != "7" || Everyone().String() != "everyone" || System().String() != "system" || (Scope{}).String() != "invalid" {
		t.Fatal("String")
	}
}
