package words

import (
	"slices"
	"strings"
	"testing"
	"unicode"
)

func TestVocabulary(t *testing.T) {
	all := All()
	broad := 0
	slugs, english, chinese, asked := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]string{}
	for _, c := range all {
		if slugs[c.Slug] || english[c.En] || chinese[c.Zh] {
			t.Errorf("%s (%s, %s) is there twice", c.Slug, c.En, c.Zh)
		}
		slugs[c.Slug], english[c.En], chinese[c.Zh] = true, true, true
		if c.Broad() {
			broad++
		} else if f, ok := Find(c.Family); !ok || !f.Broad() {
			t.Errorf("%s is in no family", c.Slug)
		}
		if n := len(c.Prompts); n < 3 || n > 7 {
			t.Errorf("%s has %d prompts", c.Slug, n)
		}
		if !strings.ContainsFunc(c.Zh, func(r rune) bool { return unicode.Is(unicode.Han, r) }) || len([]rune(c.En)) > 32 {
			t.Errorf("%s is shown as %q, %q", c.Slug, c.En, c.Zh)
		}
		for _, p := range c.Prompts {
			if p != strings.ToLower(p) || strings.Contains(p, "  ") || strings.TrimSpace(p) != p {
				t.Errorf("%s asks %q", c.Slug, p)
			}
			if other, ok := asked[p]; ok {
				t.Errorf("%s and %s both ask %q", c.Slug, other, p)
			}
			asked[p] = c.Slug
		}
	}
	if broad < 60 || broad > 150 || len(all) > 1000 {
		t.Errorf("%d broad concepts of %d", broad, len(all))
	}
	beach, ok := Find("beaches")
	if !ok || beach.Family != "seaside" || !slices.Contains(beach.Prompts, "this is a photo of a sandy beach.") {
		t.Errorf("beaches: %+v", beach)
	}
	if _, ok := Find("nothing"); ok || Digest() == "" {
		t.Error("found nothing")
	}
}

func TestParseRefuses(t *testing.T) {
	for _, bad := range []string{"A | b\n", "  Child | 孩 | a child\n"} {
		if got, err := parse(bad); err == nil {
			t.Errorf("parsed %q as %+v", bad, got)
		}
	}
}
