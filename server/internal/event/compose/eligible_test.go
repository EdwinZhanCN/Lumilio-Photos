package compose

import (
	"regexp"
	"strings"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/event"
)

// TestEligibleKinds holds INV-21 across the move of the facts to queries.sql:
// the media kinds a read names are exactly those event.Eligible admits, in
// every `media_kind IN (...)` of every statement that filters on kind, so the
// predicate of the events and the predicate of the SQL cannot differ.
func TestEligibleKinds(t *testing.T) {
	var kinds []string
	for _, k := range []asset.MediaKind{asset.KindPhoto, asset.KindVideo, asset.KindAudio, asset.KindLivePhoto} {
		if !k.Valid() {
			t.Fatalf("kind %q is not a media kind", k)
		}
		if event.Eligible(k) {
			kinds = append(kinds, "'"+string(k)+"'")
		}
	}
	want := strings.Join(kinds, ", ")
	in := regexp.MustCompile(`media_kind IN \(([^)]*)\)`)
	for name, stmt := range map[string]struct {
		sql   string
		lists int
	}{
		"OwnerCandidates":  {ownerCandidatesSQL, 1},
		"OwnerConstraints": {ownerConstraintsSQL, 2},
		"OwnerPrior":       {ownerPriorSQL, 1},
	} {
		got := in.FindAllStringSubmatch(stmt.sql, -1)
		if len(got) != stmt.lists {
			t.Errorf("%s: %d kind lists, want %d", name, len(got), stmt.lists)
		}
		for _, m := range got {
			if m[1] != want {
				t.Errorf("%s: media_kind IN (%s), want (%s)", name, m[1], want)
			}
		}
	}
}
