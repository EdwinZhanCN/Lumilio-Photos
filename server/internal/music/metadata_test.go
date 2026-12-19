package music

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
)

func str(s string) *string { return &s }

func TestExtractAudio(t *testing.T) {
	ex, err := ExtractAudio(json.RawMessage(`{"title":" T ","artists":["A","B"],"album":"Al","year":1999,
		"album_artist":"AA","disc_number":2,"compilation":true,"release_id":" r1 ","artist_ids":["x"]}`), "f.mp3")
	if err != nil {
		t.Fatal(err)
	}
	v := ex.Values
	if v.Title != "T" || v.ArtistName != "A" || v.AlbumTitle != "Al" || v.AlbumArtistName != "AA" || !v.Compilation ||
		v.ReleaseDate == nil || *v.ReleaseDate != "1999" || v.ReleasePrecision != "year" ||
		v.DiscNumber == nil || *v.DiscNumber != 2 || v.Designation != Music || ex.ReleaseID != "r1" ||
		!slices.Equal(ex.Artists, []string{"A", "B"}) || !slices.Equal(ex.AlbumArtists, []string{"AA"}) {
		t.Errorf("extract = %+v", ex)
	}
	// Nothing extracted: the title is the file name and the precision unknown.
	for _, raw := range []json.RawMessage{nil, json.RawMessage(`null`), json.RawMessage(`{}`)} {
		ex, err := ExtractAudio(raw, " song.mp3 ")
		if err != nil || ex.Values.Title != "song.mp3" || ex.Values.ReleasePrecision != "unknown" || ex.Values.ReleaseDate != nil {
			t.Errorf("empty document %q: %+v %v", raw, ex, err)
		}
	}
	if _, err := ExtractAudio(json.RawMessage(`[1]`), "x"); err == nil {
		t.Error("a document that is not an object is refused")
	}
}

func TestApplyOverridesCells(t *testing.T) {
	album := id.Nth(7)
	v := Values{Designation: Music, Title: "t", ReleasePrecision: "day", ReleaseDate: str("2020-01-01"),
		DiscNumber: func() *int64 { n := int64(3); return &n }(), Compilation: true}
	ApplyOverrides(&v, []Override{
		{Field: FieldTitle, Value: str("new"), Present: true},
		{Field: FieldGenre, Value: nil, Present: false}, // a cleared text override empties the field
		{Field: FieldReleaseDate, Present: false},
		{Field: FieldReleasePrec, Value: str("year"), Present: true},
		{Field: FieldDesignation, Value: str("other"), Present: true},
		{Field: FieldAlbumID, Value: str(album.String()), Present: true},
		{Field: FieldDiscNumber, Present: false},
		{Field: FieldTrackNumber, Value: str("5"), Present: true},
		{Field: FieldTrackTotal, Value: str("-2"), Present: true},
		{Field: FieldCompilation, Value: str("0"), Present: true},
	})
	if v.Title != "new" || v.Genre != "" || v.ReleaseDate != nil || v.ReleasePrecision != "year" || v.Designation != Other ||
		v.Album != album || v.DiscNumber != nil || v.TrackNumber == nil || *v.TrackNumber != 5 || v.TrackTotal != nil || v.Compilation {
		t.Errorf("values = %+v", v)
	}
	// A designation or precision override with a bad value is ignored.
	w := Values{Designation: Music, ReleasePrecision: "day"}
	ApplyOverrides(&w, []Override{{Field: FieldDesignation, Value: str("podcast"), Present: true}, {Field: FieldReleasePrec, Value: str("century"), Present: true}})
	if w.Designation != Music || w.ReleasePrecision != "day" {
		t.Errorf("bad overrides applied: %+v", w)
	}
}

var textFields = []string{FieldTitle, FieldAlbumTitle, FieldArtistName, FieldAlbumArtistName, FieldGenre, FieldEdition}

func randomExtract(r *lcg) Extract {
	word := func() string { return string(rune('a'+r.Intn(26))) + string(rune('a'+r.Intn(26))) }
	n := func() *int64 {
		if r.Intn(2) == 0 {
			return nil
		}
		v := int64(r.Intn(20) + 1)
		return &v
	}
	artists := []string{}
	for i := r.Intn(3); i > 0; i-- {
		artists = append(artists, word())
	}
	ex := Extract{Artists: artists, AlbumArtists: []string{word()}, ReleaseID: word()}
	ex.Values = Values{Designation: Music, Title: word(), AlbumTitle: word(), ArtistName: First(artists), AlbumArtistName: ex.AlbumArtists[0],
		Genre: word(), ReleasePrecision: "unknown", Edition: word(), DiscNumber: n(), DiscTotal: n(), TrackNumber: n(), TrackTotal: n(), Compilation: r.Intn(2) == 0}
	return ex
}

func randomOverrides(r *lcg) []Override {
	var out []Override
	for _, f := range textFields {
		if r.Intn(2) == 0 {
			out = append(out, Override{Field: f, Value: str("user-" + f), Present: true})
		}
	}
	if r.Intn(2) == 0 {
		out = append(out, Override{Field: FieldDesignation, Value: str("other"), Present: true})
	}
	if r.Intn(2) == 0 {
		out = append(out, Override{Field: FieldTrackNumber, Value: str("9"), Present: true})
	}
	if r.Intn(3) == 0 {
		out = append(out, Override{Field: FieldDiscNumber, Present: false})
	}
	return out
}

// Invariant (INV-59): overrides survive reprocessing. For any two extractions
// of one Asset and any set of overrides, every overridden field holds the user's
// value after a sync of either, every other field follows the extraction, and a
// second sync of the same extraction changes nothing.
func TestOverridesSurviveReprocessing(t *testing.T) {
	r := &lcg{state: 59}
	for i := 0; i < 500; i++ {
		first, second := randomExtract(r), randomExtract(r)
		overrides := randomOverrides(r)
		var stored *Stored
		if r.Intn(2) == 0 {
			stored = &Stored{Designation: Designation([]string{"music", "other"}[r.Intn(2)]), Album: id.Nth(uint64(r.Intn(3)))}
		}
		after1 := Effective(first, stored, overrides, false)
		stored1 := &Stored{Designation: after1.Designation, Album: after1.Album}
		after2 := Effective(second, stored1, overrides, false)
		again := Effective(second, &Stored{Designation: after2.Designation, Album: after2.Album}, overrides, false)
		if valuesKey(after2) != valuesKey(again) {
			t.Fatalf("a repeated sync changed the values:\n%s\n%s", valuesKey(after2), valuesKey(again))
		}
		for _, o := range overrides {
			for _, got := range []Values{after1, after2} {
				switch o.Field {
				case FieldTitle:
					if got.Title != "user-title" {
						t.Fatalf("title override lost: %q", got.Title)
					}
				case FieldGenre:
					if got.Genre != "user-genre" {
						t.Fatalf("genre override lost: %q", got.Genre)
					}
				case FieldArtistName:
					if got.ArtistName != "user-artist_name" {
						t.Fatalf("artist override lost: %q", got.ArtistName)
					}
				case FieldDesignation:
					if got.Designation != Other {
						t.Fatalf("designation override lost: %q", got.Designation)
					}
				case FieldTrackNumber:
					if got.TrackNumber == nil || *got.TrackNumber != 9 {
						t.Fatalf("track number override lost: %v", got.TrackNumber)
					}
				case FieldDiscNumber:
					if got.DiscNumber != nil {
						t.Fatalf("cleared disc number came back: %v", got.DiscNumber)
					}
				}
			}
		}
		// A field with no override follows the newest extraction.
		if !HasOverride(overrides, FieldGenre) && after2.Genre != second.Values.Genre {
			t.Fatalf("genre did not follow the extraction: %q vs %q", after2.Genre, second.Values.Genre)
		}
		if !HasOverride(overrides, FieldArtistName) && after2.ArtistName != First(second.Artists) {
			t.Fatalf("artist did not follow the file: %q", after2.ArtistName)
		}
		// The stored album is never reassigned by a sync.
		if !HasOverride(overrides, FieldAlbumID) && after2.Album != after1.Album {
			t.Fatalf("a sync moved the album: %v -> %v", after1.Album, after2.Album)
		}
		// Without a designation override the stored designation is kept; a
		// reset returns it to music.
		if !HasOverride(overrides, FieldDesignation) && stored != nil && stored.Designation.Valid() && after1.Designation != stored.Designation {
			t.Fatalf("designation changed without an override: %v -> %v", stored.Designation, after1.Designation)
		}
		if reset := Effective(second, stored1, nil, true); reset.Designation != Music {
			t.Fatalf("a reset left designation %v", reset.Designation)
		}
	}
}

func TestNormalizers(t *testing.T) {
	if NormalizeName("  The   BEATLES ") != "the beatles" {
		t.Error("NormalizeName")
	}
	if got := NormalizeCredits([]string{" a ", "", "  ", "b"}); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("NormalizeCredits = %q", got)
	}
	for in, want := range map[string]string{"": "unknown", " YEAR ": "year", "day": "day"} {
		if got, err := ReleasePrecision(in); got != want || err != nil {
			t.Errorf("ReleasePrecision(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ReleasePrecision("century"); err == nil {
		t.Error("century accepted")
	}
}

// lcg is a deterministic source for the property test: the same cases on every
// run and every machine.
type lcg struct{ state uint64 }

func (l *lcg) Intn(n int) int {
	l.state = l.state*6364136223846793005 + 1442695040888963407
	return int((l.state >> 33) % uint64(n))
}

func valuesKey(v Values) string {
	ptr := func(p *int64) string {
		if p == nil {
			return "-"
		}
		return fmt.Sprint(*p)
	}
	date := "-"
	if v.ReleaseDate != nil {
		date = *v.ReleaseDate
	}
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%v", v.Designation, v.Album, v.Title, v.AlbumTitle, v.ArtistName,
		v.AlbumArtistName, v.Genre, date, v.ReleasePrecision, v.Edition, ptr(v.DiscNumber), ptr(v.DiscTotal), ptr(v.TrackNumber), ptr(v.TrackTotal), "", v.Compilation)
}
