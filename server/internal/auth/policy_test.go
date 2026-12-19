package auth

import (
	"errors"
	"testing"
)

func TestNormalizeUsername(t *testing.T) {
	valid := map[string]string{
		"alex": "alex", "Alex.Dev": "alex.dev", "alex_dev": "alex_dev", "alex-2026": "alex-2026", "  Lumilio ": "lumilio",
	}
	for in, want := range valid {
		got, err := NormalizeUsername(in)
		if err != nil || got != want {
			t.Errorf("NormalizeUsername(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"ab", "1alex", ".alex", "alex-", "alex__dev", "alex..dev", "alex-_dev", "alex dev", "用户", "", "a2345678901234567890123456789012345"} {
		if _, err := NormalizeUsername(in); !errors.Is(err, ErrInvalidUsernameFormat) {
			t.Errorf("NormalizeUsername(%q) = %v, want ErrInvalidUsernameFormat", in, err)
		}
	}
}

func TestNormalizeDisplayName(t *testing.T) {
	for _, in := range []string{"", "Alex", "张子豪", "山田 太郎", "Привет"} {
		if _, err := NormalizeDisplayName(in); err != nil {
			t.Errorf("NormalizeDisplayName(%q) = %v", in, err)
		}
	}
	if got, _ := NormalizeDisplayName("  Alex  "); got != "Alex" {
		t.Errorf("not trimmed: %q", got)
	}
	long := ""
	for range 65 {
		long += "x"
	}
	for _, in := range []string{"hello\nworld", long} {
		if _, err := NormalizeDisplayName(in); !errors.Is(err, ErrInvalidDisplayName) {
			t.Errorf("NormalizeDisplayName(%q) = %v", in, err)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	for _, in := range []string{"Lumilio2026", "PasskeyFlow9"} {
		if err := ValidatePassword(in); err != nil {
			t.Errorf("ValidatePassword(%q) = %v", in, err)
		}
	}
	long := "Aa1"
	for len(long) <= 72 {
		long += "x"
	}
	for _, in := range []string{"short9A", "alllowercase2026", "ALLUPPERCASE2026", "NoDigitsHere", long} {
		if err := ValidatePassword(in); !errors.Is(err, ErrWeakPassword) {
			t.Errorf("ValidatePassword(%q) = %v", in, err)
		}
	}
}

func TestRoles(t *testing.T) {
	for in, want := range map[string]Role{"admin": RoleAdmin, " ADMIN ": RoleAdmin, "user": RoleUser, "": RoleUser, "root": RoleUser} {
		if got := NormalizeRole(in); got != want {
			t.Errorf("NormalizeRole(%q) = %q", in, got)
		}
	}
	if len(PermissionsForRole(RoleAdmin)) != 5 || len(PermissionsForRole(RoleUser)) != 3 {
		t.Error("permission lists changed")
	}
}

func TestUserStateAndName(t *testing.T) {
	cases := []struct {
		active, flag bool
		want         AcctState
	}{{true, false, AcctActive}, {true, true, AcctActivePwchange}, {false, false, AcctDisabled}, {false, true, AcctDisabledPwchange}}
	for _, c := range cases {
		u := User{IsActive: c.active, PasswordChangeRequired: c.flag, Username: "u", DisplayName: "  "}
		if u.State() != c.want {
			t.Errorf("State(%v,%v) = %s", c.active, c.flag, u.State())
		}
		if u.Usable() != (c.active && !c.flag) {
			t.Errorf("Usable(%v,%v)", c.active, c.flag)
		}
		if u.ShownName() != "u" {
			t.Errorf("a blank display name falls back to the username, got %q", u.ShownName())
		}
	}
}
