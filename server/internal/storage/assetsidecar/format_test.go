package assetsidecar_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"server/internal/storage/assetsidecar"
)

func rating(value int) *int { return &value }

var testContent = assetsidecar.Content{
	HashAlgorithm: assetsidecar.HashAlgorithm, ContentHash: strings.Repeat("0f", 32), Size: 1234,
}

func testRecord() assetsidecar.Record {
	return assetsidecar.Record{
		Content:   testContent,
		Facts:     assetsidecar.Facts{Rating: rating(4), Liked: true, Tags: []string{"sunset", "family", "sunset"}},
		UpdatedAt: time.Date(2026, 11, 29, 18, 11, 12, 345_000_000, time.FixedZone("UTC+8", 8*3600)),
	}
}

// Format 1 is pinned byte for byte: the sidecar outlives this build, and a
// repeated write of the same facts must rewrite the same bytes.
func TestMarshalPinsFormatOne(t *testing.T) {
	t.Parallel()
	data, err := testRecord().Marshal()
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "format": 1,
  "hash_algorithm": "blake3-v1",
  "content_hash": "` + strings.Repeat("0f", 32) + `",
  "size": 1234,
  "rating": 4,
  "liked": true,
  "tags": [
    "family",
    "sunset"
  ],
  "updated_at": "2026-11-29T10:11:12.345Z"
}
`
	if string(data) != want {
		t.Fatalf("format 1 drifted:\n%s\nwant:\n%s", data, want)
	}
	unrated := assetsidecar.Record{Content: testContent, UpdatedAt: time.Unix(1, 0)}
	data, err = unrated.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"rating": null`) || !strings.Contains(string(data), `"tags": []`) || !strings.Contains(string(data), `"liked": false`) {
		t.Fatalf("an unrated record must spell every fact:\n%s", data)
	}
}

func TestParseRoundTripsFormatOne(t *testing.T) {
	t.Parallel()
	data, err := testRecord().Marshal()
	if err != nil {
		t.Fatal(err)
	}
	got, err := assetsidecar.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != assetsidecar.Format || got.Content != testContent || got.Rating == nil || *got.Rating != 4 || !got.Liked ||
		strings.Join(got.Tags, ",") != "family,sunset" || !got.UpdatedAt.Equal(testRecord().UpdatedAt) {
		t.Fatalf("parsed = %+v", got)
	}
	again, err := got.Marshal()
	if err != nil || string(again) != string(data) {
		t.Fatalf("a parsed record does not marshal to the same bytes: %v\n%s", err, again)
	}
}

// Readers tolerate fields a later build adds to format 1, the same rule as
// the Trash info sidecar.
func TestParseAcceptsAddedFieldsInFormatOne(t *testing.T) {
	t.Parallel()
	data := `{"format":1,"hash_algorithm":"blake3-v1","content_hash":"` + strings.Repeat("ab", 32) + `","size":7,
		"rating":2,"liked":false,"tags":["b","a"],"updated_at":"2026-11-29T10:00:00Z",
		"album_names":["Trip"],"people":[{"name":"Ada"}],"note":"added later"}`
	got, err := assetsidecar.Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.Size != 7 || *got.Rating != 2 || strings.Join(got.Tags, ",") != "a,b" {
		t.Fatalf("parsed = %+v", got)
	}
}

func TestParseRefusesWhatIsNotFormatOne(t *testing.T) {
	t.Parallel()
	hash := strings.Repeat("ab", 32)
	valid := func(replace, with string) string {
		data := `{"format":1,"hash_algorithm":"blake3-v1","content_hash":"` + hash + `","size":7,"rating":2,"liked":true,"tags":["a"],"updated_at":"2026-11-29T10:00:00Z"}`
		return strings.Replace(data, replace, with, 1)
	}
	for label, data := range map[string]string{
		"not JSON":             `{"format":1,`,
		"no format":            valid(`"format":1,`, ``),
		"a newer format":       valid(`"format":1`, `"format":2`),
		"a format as text":     valid(`"format":1`, `"format":"1"`),
		"no content hash":      valid(`"content_hash":"`+hash+`",`, ``),
		"an upper-case hash":   valid(hash, strings.ToUpper(hash)),
		"no hash algorithm":    valid(`"hash_algorithm":"blake3-v1",`, ``),
		"a negative size":      valid(`"size":7`, `"size":-1`),
		"a rating above five":  valid(`"rating":2`, `"rating":6`),
		"a negative rating":    valid(`"rating":2`, `"rating":-1`),
		"an empty tag name":    valid(`"tags":["a"]`, `"tags":["a",""]`),
		"tags that are text":   valid(`"tags":["a"]`, `"tags":"a"`),
		"no updated_at":        valid(`,"updated_at":"2026-11-29T10:00:00Z"`, ``),
		"a malformed time":     valid(`2026-11-29T10:00:00Z`, `yesterday`),
		"liked as a number":    valid(`"liked":true`, `"liked":1`),
		"a list, not a record": `[1]`,
	} {
		if got, err := assetsidecar.Parse([]byte(data)); !errors.Is(err, assetsidecar.ErrFormat) {
			t.Errorf("%s: Parse = %+v, %v; want ErrFormat", label, got, err)
		}
	}
}

func TestMarshalRefusesARecordFormatOneCannotHold(t *testing.T) {
	t.Parallel()
	for label, change := range map[string]func(*assetsidecar.Record){
		"no content":     func(r *assetsidecar.Record) { r.Content = assetsidecar.Content{} },
		"rating 6":       func(r *assetsidecar.Record) { r.Rating = rating(6) },
		"an empty tag":   func(r *assetsidecar.Record) { r.Tags = []string{""} },
		"no change time": func(r *assetsidecar.Record) { r.UpdatedAt = time.Time{} },
	} {
		record := testRecord()
		change(&record)
		if _, err := record.Marshal(); !errors.Is(err, assetsidecar.ErrFormat) {
			t.Errorf("%s: Marshal err = %v; want ErrFormat", label, err)
		}
	}
}

func TestFactsAreEmptyOnlyWithoutRatingLikeOrTag(t *testing.T) {
	t.Parallel()
	for label, testCase := range map[string]struct {
		facts assetsidecar.Facts
		empty bool
	}{
		"nothing":     {assetsidecar.Facts{}, true},
		"rating zero": {assetsidecar.Facts{Rating: rating(0), Tags: []string{}}, true},
		"rated":       {assetsidecar.Facts{Rating: rating(1)}, false},
		"liked":       {assetsidecar.Facts{Liked: true}, false},
		"tagged":      {assetsidecar.Facts{Tags: []string{"a"}}, false},
	} {
		if got := testCase.facts.Empty(); got != testCase.empty {
			t.Errorf("%s: Empty = %t", label, got)
		}
	}
}
