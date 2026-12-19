package browse

import (
	"strings"
	"testing"
)

func TestNormalizeFolderPath(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "/": "", ".": "", "inbox": "inbox", "/inbox/": "inbox", "inbox/2026/05": "inbox/2026/05", "inbox//2026///05/": "inbox/2026/05",
		`inbox\2026\05`: "inbox/2026/05", "./inbox": "inbox", "inbox/./a": "inbox/a", "inbox/a/..": "inbox", "a/../..": "..", "//": "",
	} {
		if got := NormalizeFolderPath(in); got != want {
			t.Errorf("NormalizeFolderPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// A normalized path has no empty segment, no edge slash and no backslash, and
// normalizing it again changes nothing.
func TestNormalizeFolderPathInvariants(t *testing.T) {
	rng := newRng(7)
	alphabet := []string{"a", "bb", "..", ".", "/", "\\", "//", " ", "é"}
	for i := 0; i < 2000; i++ {
		var b strings.Builder
		for n := rng.Intn(8); n > 0; n-- {
			b.WriteString(alphabet[rng.Intn(len(alphabet))])
		}
		got := NormalizeFolderPath(b.String())
		if strings.HasPrefix(got, "/") || strings.HasSuffix(got, "/") || strings.Contains(got, "//") || strings.Contains(got, "\\") {
			t.Fatalf("%q normalizes to %q", b.String(), got)
		}
		if again := NormalizeFolderPath(got); again != got {
			t.Fatalf("%q is not stable: %q then %q", b.String(), got, again)
		}
	}
}

func TestFolderNames(t *testing.T) {
	if FolderDepth("") != 0 || FolderDepth("a") != 1 || FolderDepth("a/b/c") != 3 {
		t.Error("depth")
	}
	if FolderDisplayName("") != "" || FolderDisplayName("a") != "a" || FolderDisplayName("a/b/c") != "c" {
		t.Error("display name")
	}
	if JoinFolder("", "x") != "x" || JoinFolder("a/b", "x") != "a/b/x" {
		t.Error("join")
	}
	for _, p := range []string{"a", "a/b", "a/b/c"} {
		if got := JoinFolder(p[:max(0, strings.LastIndex(p, "/"))], FolderDisplayName(p)); got != p {
			t.Errorf("join of the parts of %q = %q", p, got)
		}
	}
}
