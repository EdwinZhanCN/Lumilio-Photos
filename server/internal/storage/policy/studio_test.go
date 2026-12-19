package policy

import (
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

func hash(n int) *string { s := strings.Repeat("a", n); return &s }

func decoded() StudioRecord {
	return StudioRecord{Decoded: true, Hash: hash(64), FileSize: 10, SourcePath: "2026/a.jpg"}
}

func TestStudioRecordContent(t *testing.T) {
	upper := strings.Repeat("AB", 32)
	cases := []struct {
		name string
		r    StudioRecord
		ok   bool
		hash string
	}{
		{"ok", decoded(), true, strings.Repeat("a", 64)},
		{"lower-cased", StudioRecord{Decoded: true, Hash: &upper}, true, strings.ToLower(upper)},
		{"not decoded", StudioRecord{Hash: hash(64)}, false, ""},
		{"no hash", StudioRecord{Decoded: true}, false, ""},
		{"short hash", StudioRecord{Decoded: true, Hash: hash(63)}, false, ""},
		{"long hash", StudioRecord{Decoded: true, Hash: hash(65)}, false, ""},
		{"negative size", StudioRecord{Decoded: true, Hash: hash(64), FileSize: -1}, false, ""},
		{"zero size", StudioRecord{Decoded: true, Hash: hash(64)}, true, strings.Repeat("a", 64)},
	}
	for _, c := range cases {
		h, _, ok := c.r.Content()
		if ok != c.ok || h != c.hash {
			t.Errorf("%s: %q %v, want %q %v", c.name, h, ok, c.hash, c.ok)
		}
	}
}

func TestMatchStudioRules(t *testing.T) {
	a, b := id.Nth(1), id.Nth(2)
	cases := []struct {
		name    string
		r       StudioRecord
		content []ContentEntry
		src     SourceEntry
		want    StudioOutcome
		detail  string
		asset   id.ID
		path    string
	}{
		{"1 not decoded", StudioRecord{}, []ContentEntry{{a, "x"}}, SourceEntry{}, StudioUnreadable, "not a Studio record this build reads", id.ID{}, ""},
		{"2 no content key", StudioRecord{Decoded: true}, []ContentEntry{{a, "x"}}, SourceEntry{}, StudioAmbiguous, "the record names no content hash", id.ID{}, ""},
		{"3 no entry", decoded(), nil, SourceEntry{}, StudioAmbiguous, "no present file in the Repository has the record's content", id.ID{}, ""},
		{"3 entries bound to no Asset", decoded(), []ContentEntry{{id.ID{}, "x"}}, SourceEntry{}, StudioAmbiguous, "no present file in the Repository has the record's content", id.ID{}, ""},
		{"3 two Assets", decoded(), []ContentEntry{{a, "x"}, {b, "y"}}, SourceEntry{}, StudioAmbiguous, "the record's content is bound to more than one Asset", id.ID{}, ""},
		{"3 one Asset at two paths: the first", decoded(), []ContentEntry{{a, "x"}, {a, "y"}}, SourceEntry{}, StudioReassociate, "", a, "x"},
		{"3 an unbound entry is ignored", decoded(), []ContentEntry{{id.ID{}, "w"}, {a, "x"}}, SourceEntry{}, StudioReassociate, "", a, "x"},
		{"4 another Asset at the source", decoded(), []ContentEntry{{a, "x"}}, SourceEntry{Live: true, File: true, Asset: b}, StudioAmbiguous, "the file at the record's source path has different content", id.ID{}, ""},
		{"4 the same Asset at the source", decoded(), []ContentEntry{{a, "x"}}, SourceEntry{Live: true, File: true, Asset: a}, StudioReassociate, "", a, "x"},
		{"4 a directory at the source", decoded(), []ContentEntry{{a, "x"}}, SourceEntry{Live: true, File: false, Asset: b}, StudioReassociate, "", a, "x"},
		{"4 an unbound file at the source", decoded(), []ContentEntry{{a, "x"}}, SourceEntry{Live: true, File: true}, StudioReassociate, "", a, "x"},
		{"4 nothing live at the source", decoded(), []ContentEntry{{a, "x"}}, SourceEntry{File: true, Asset: b}, StudioReassociate, "", a, "x"},
		{"5 reassociate", decoded(), []ContentEntry{{a, "x"}}, SourceEntry{}, StudioReassociate, "", a, "x"},
	}
	for _, c := range cases {
		got := MatchStudio(c.r, c.content, c.src)
		if got.Outcome != c.want || got.Detail != c.detail || got.Asset != c.asset || got.Path != c.path {
			t.Errorf("%s: %+v, want outcome %d detail %q asset %v path %q", c.name, got, c.want, c.detail, c.asset, c.path)
		}
	}
}

func TestStudioProven(t *testing.T) {
	rec := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	done := ScanFacts{Found: true, Completed: true, FinishedAt: rec.Add(time.Minute)}
	cases := []struct {
		name    string
		f       ScanFacts
		pending bool
		want    bool
	}{
		{"proven", done, false, true},
		{"finished at the receipt's instant", ScanFacts{Found: true, Completed: true, FinishedAt: rec}, false, true},
		{"finished before the receipt", ScanFacts{Found: true, Completed: true, FinishedAt: rec.Add(-time.Nanosecond)}, false, false},
		{"no scan", ScanFacts{}, false, false},
		{"scan not completed", ScanFacts{Found: true, FinishedAt: rec.Add(time.Hour)}, false, false},
		{"completed but no finish time", ScanFacts{Found: true, Completed: true}, false, false},
		{"an entry waits for its hash", done, true, false},
	}
	for _, c := range cases {
		if got := StudioProven(c.f, rec, c.pending); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
