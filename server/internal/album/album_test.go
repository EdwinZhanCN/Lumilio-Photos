package album_test

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"

	"lumilio.dev/server/internal/album"
	"lumilio.dev/server/internal/kernel/id"
)

func str(s string) *string { return &s }

func TestCheckType(t *testing.T) {
	for in, want := range map[string]error{"": nil, "default": nil, "bio": nil, "smart": album.ErrInvalidType, "film": album.ErrInvalidType, "Bio": album.ErrInvalidType, " bio": album.ErrInvalidType} {
		if err := album.CheckType(&in); !errors.Is(err, want) {
			t.Errorf("CheckType(%q) = %v, want %v", in, err, want)
		}
	}
	if err := album.CheckType(nil); err != nil {
		t.Errorf("CheckType(nil) = %v", err)
	}
}

func TestParseCover(t *testing.T) {
	v4 := "0f8fad5b-d9cb-469f-a165-70867728950e"
	for raw, ok := range map[string]bool{
		v4:                                      true,
		strings.ToUpper(v4):                     false, // uppercase is refused by the old binding
		"nope":                                  false,
		"":                                      false,
		"0f8fad5b-d9cb-169f-a165-70867728950e":  false, // version 1
		"0f8fad5b-d9cb-469f-c165-70867728950e":  false, // variant
		" 0f8fad5b-d9cb-469f-a165-70867728950e": false,
		"0f8fad5bd9cb469fa16570867728950e":      false, // no hyphens
	} {
		got, err := album.ParseCover(raw)
		if (err == nil) != ok {
			t.Errorf("ParseCover(%q) = %v, %v", raw, got, err)
		}
		if err != nil && !errors.Is(err, album.ErrInvalidCover) {
			t.Errorf("ParseCover(%q): %v", raw, err)
		}
		if err == nil && got.String() != raw {
			t.Errorf("ParseCover(%q) = %v", raw, got)
		}
	}
}

// ParseCover accepts exactly the lowercase version 4 spellings: a random v4 id
// passes, its uppercase form and the same id with another version nibble do not.
func TestParseCoverProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 11))
	const hex = "0123456789abcdef"
	for range 500 {
		b := []byte("xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx")
		for i, c := range b {
			switch c {
			case 'x':
				b[i] = hex[r.IntN(16)]
			case 'y':
				b[i] = "89ab"[r.IntN(4)]
			}
		}
		raw := string(b)
		if _, err := album.ParseCover(raw); err != nil {
			t.Fatalf("v4 %s refused: %v", raw, err)
		}
		if up := strings.ToUpper(raw); up != raw {
			if _, err := album.ParseCover(up); err == nil {
				t.Fatalf("upper-case %s accepted", up)
			}
		}
		other := []byte(raw)
		other[14] = "0123567"[r.IntN(7)]
		if _, err := album.ParseCover(string(other)); err == nil {
			t.Fatalf("version %c accepted in %s", other[14], other)
		}
	}
}

func TestParseRepository(t *testing.T) {
	v := id.Nth(4)
	for raw, ok := range map[string]bool{"": true, "   ": true, v.String(): true, " " + v.String() + " ": true, "nope": false, "123": false} {
		got, err := album.ParseRepository(raw)
		if (err == nil) != ok || (err != nil && !errors.Is(err, album.ErrInvalidRepository)) {
			t.Errorf("ParseRepository(%q) = %v, %v", raw, got, err)
		}
		if err == nil && strings.TrimSpace(raw) != "" && got != v {
			t.Errorf("ParseRepository(%q) = %v", raw, got)
		}
		if err == nil && strings.TrimSpace(raw) == "" && !got.IsZero() {
			t.Errorf("a blank repository is %v", got)
		}
	}
}

func TestClampPageTable(t *testing.T) {
	cases := []struct{ limit, offset, wantLimit, wantOffset int64 }{
		{20, 0, 20, 0},
		{0, 0, 20, 0},
		{-1, 0, 20, 0},
		{1, 0, 1, 0},
		{100, 0, 100, 0},
		{101, 0, 100, 0},
		{1000, 5, 100, 5},
		{2, 1, 2, 1},
		{20, -4, 20, 0},
		{500, -4, 100, 0},
	}
	for _, c := range cases {
		l, o := album.ClampPage(c.limit, c.offset)
		if l != c.wantLimit || o != c.wantOffset {
			t.Errorf("ClampPage(%d, %d) = %d, %d, want %d, %d", c.limit, c.offset, l, o, c.wantLimit, c.wantOffset)
		}
	}
}

// Whatever is asked, the page is within the bounds, and clamping again changes
// nothing.
func TestClampPageProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		l, o := album.ClampPage(r.Int64N(2000)-1000, r.Int64N(2000)-1000)
		if l < 1 || l > album.MaxLimit || o < 0 {
			t.Fatalf("page %d, %d out of bounds", l, o)
		}
		if l2, o2 := album.ClampPage(l, o); l2 != l || o2 != o {
			t.Fatalf("not idempotent: %d, %d -> %d, %d", l, o, l2, o2)
		}
	}
}

func TestDecideCreate(t *testing.T) {
	cover := id.Nth(5)
	row, err := album.DecideCreate(album.NewAlbum{Name: "  x ", Description: str("d"), Cover: cover})
	if err != nil || row.Type != album.Default || row.Name != "  x " || row.Cover != cover || *row.Description != "d" {
		t.Fatalf("default: %+v, %v", row, err)
	}
	if row, err = album.DecideCreate(album.NewAlbum{Name: "b", Type: str("bio")}); err != nil || row.Type != album.Bio {
		t.Fatalf("bio: %+v, %v", row, err)
	}
	for _, bad := range []string{"", "film", "BIO"} {
		if _, err := album.DecideCreate(album.NewAlbum{Name: "b", Type: str(bad)}); !errors.Is(err, album.ErrInvalid) {
			t.Errorf("type %q: %v", bad, err)
		}
	}
}

func TestDecidePatchCells(t *testing.T) {
	cover := id.Nth(7)
	base := album.Album{ID: 1, Owner: 2, Name: "n", Description: str("d"), Cover: id.Nth(3), Type: album.Default}
	bio := base
	bio.Type = album.Bio
	type want struct {
		name           string
		desc           *string
		cover          id.ID
		typ            album.Type
		demote, promot bool
		err            error
	}
	cases := []struct {
		name string
		cur  album.Album
		c    album.Changes
		want want
	}{
		{"nothing", base, album.Changes{}, want{"n", str("d"), id.Nth(3), album.Default, false, false, nil}},
		{"name", base, album.Changes{Name: str("")}, want{"", str("d"), id.Nth(3), album.Default, false, false, nil}},
		{"description", base, album.Changes{Description: str("")}, want{"n", str(""), id.Nth(3), album.Default, false, false, nil}},
		{"cover", base, album.Changes{Cover: cover}, want{"n", str("d"), cover, album.Default, false, false, nil}},
		{"promote", base, album.Changes{Type: str("bio")}, want{"n", str("d"), id.Nth(3), album.Bio, false, true, nil}},
		{"demote", bio, album.Changes{Type: str("default")}, want{"n", str("d"), id.Nth(3), album.Default, true, false, nil}},
		{"bio stays bio", bio, album.Changes{Type: str("bio")}, want{"n", str("d"), id.Nth(3), album.Bio, false, false, nil}},
		{"default stays", base, album.Changes{Type: str("default")}, want{"n", str("d"), id.Nth(3), album.Default, false, false, nil}},
		{"empty type", base, album.Changes{Type: str("")}, want{err: album.ErrInvalid}},
		{"empty type of a bio album", bio, album.Changes{Type: str("")}, want{err: album.ErrInvalid}},
		{"unknown type", base, album.Changes{Type: str("film")}, want{err: album.ErrInvalid}},
		{"smart is the column's", base, album.Changes{Type: str("smart")}, want{"n", str("d"), id.Nth(3), album.Smart, false, false, nil}},
		{"bio to smart is a demotion", bio, album.Changes{Type: str("smart")}, want{"n", str("d"), id.Nth(3), album.Smart, true, false, nil}},
	}
	for _, c := range cases {
		p, err := album.DecidePatch(c.cur, c.c)
		if !errors.Is(err, c.want.err) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want.err)
			continue
		}
		if err != nil {
			continue
		}
		if p.Name != c.want.name || (p.Description == nil) != (c.want.desc == nil) || (p.Description != nil && *p.Description != *c.want.desc) ||
			p.Cover != c.want.cover || p.Type != c.want.typ || p.Demoted != c.want.demote || p.Promoted != c.want.promot {
			t.Errorf("%s: patch = %+v", c.name, p)
		}
	}
}

// Properties of DecidePatch over random albums and changes: no change keeps
// every field; a demotion and a promotion are never both; each is exactly a
// bio to non-bio and a non-bio to bio move of the stored type; an accepted
// patch always names a type the column holds.
func TestDecidePatchProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	types := []string{"default", "smart", "bio", "", "film"}
	pick := func() *string {
		if r.IntN(3) == 0 {
			return nil
		}
		s := types[r.IntN(len(types))]
		return &s
	}
	for range 3000 {
		cur := album.Album{ID: 1, Name: "n", Type: album.Type(types[r.IntN(3)])}
		if r.IntN(2) == 0 {
			cur.Cover = id.Nth(uint64(r.IntN(9) + 1))
		}
		c := album.Changes{Type: pick()}
		if r.IntN(2) == 0 {
			c.Name = str("renamed")
		}
		if r.IntN(2) == 0 {
			c.Cover = id.Nth(uint64(r.IntN(9) + 20))
		}
		p, err := album.DecidePatch(cur, c)
		if err != nil {
			if !errors.Is(err, album.ErrInvalid) || c.Type == nil || album.Type(*c.Type).Valid() {
				t.Fatalf("unexpected refusal %v for %+v", err, c)
			}
			continue
		}
		if !p.Type.Valid() {
			t.Fatalf("accepted type %q", p.Type)
		}
		if p.Demoted && p.Promoted {
			t.Fatalf("both demoted and promoted: %+v", p)
		}
		if p.Demoted != (cur.Type == album.Bio && p.Type != album.Bio) || p.Promoted != (cur.Type != album.Bio && p.Type == album.Bio) {
			t.Fatalf("cur %q -> %q: %+v", cur.Type, p.Type, p)
		}
		if c.Type == nil && p.Type != cur.Type {
			t.Fatalf("no type asked, %q became %q", cur.Type, p.Type)
		}
		if c.Name == nil && p.Name != cur.Name {
			t.Fatalf("name moved without a change")
		}
		if c.Cover.IsZero() && p.Cover != cur.Cover {
			t.Fatalf("cover moved without a change")
		}
	}
}

func TestDecideAdd(t *testing.T) {
	cases := []struct {
		f    album.AddFacts
		want error
	}{
		{album.AddFacts{AssetOwner: 2, AlbumOwner: 2}, nil},
		{album.AddFacts{AssetOwner: 3, AlbumOwner: 2}, album.ErrCrossUser},
		{album.AddFacts{Admin: true, AssetOwner: 3, AlbumOwner: 2}, nil},
		{album.AddFacts{Admin: true, AssetOwner: 2, AlbumOwner: 2}, nil},
	}
	for _, c := range cases {
		if err := album.DecideAdd(c.f); !errors.Is(err, c.want) {
			t.Errorf("DecideAdd(%+v) = %v, want %v", c.f, err, c.want)
		}
	}
}

func TestDecideRebuild(t *testing.T) {
	cases := []struct {
		typ       album.Type
		available bool
		want      error
	}{
		{album.Default, true, album.ErrNotBio},
		{album.Default, false, album.ErrNotBio}, // the type is checked before availability
		{album.Smart, true, album.ErrNotBio},
		{album.Bio, false, album.ErrBioCLIPUnavailable},
		{album.Bio, true, nil},
	}
	for _, c := range cases {
		if err := album.DecideRebuild(c.typ, c.available); !errors.Is(err, c.want) {
			t.Errorf("DecideRebuild(%s, %v) = %v, want %v", c.typ, c.available, err, c.want)
		}
	}
}

func TestEnrichOnAdd(t *testing.T) {
	for _, typ := range []album.Type{album.Default, album.Smart, album.Bio} {
		for _, photo := range []bool{false, true} {
			for _, avail := range []bool{false, true} {
				want := typ == album.Bio && photo && avail
				if got := album.EnrichOnAdd(typ, photo, avail); got != want {
					t.Errorf("EnrichOnAdd(%s, %v, %v) = %v", typ, photo, avail, got)
				}
			}
		}
	}
}

func TestBatches(t *testing.T) {
	for n, want := range map[int][]int{0: nil, 1: {1}, 64: {64}, 65: {64, 1}, 130: {64, 64, 2}} {
		got := album.Batches(n)
		if len(got) != len(want) {
			t.Errorf("Batches(%d) = %v, want %v", n, got, want)
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("Batches(%d) = %v, want %v", n, got, want)
			}
		}
	}
	// The batches carry every request, none empty, none over the bound.
	for n := range 300 {
		sum := 0
		for _, k := range album.Batches(n) {
			if k < 1 || k > album.EnrichBatch {
				t.Fatalf("Batches(%d) has a batch of %d", n, k)
			}
			sum += k
		}
		if sum != n {
			t.Fatalf("Batches(%d) carries %d", n, sum)
		}
	}
}

func TestTypeValid(t *testing.T) {
	for typ, want := range map[album.Type]bool{album.Default: true, album.Smart: true, album.Bio: true, "": false, "film": false} {
		if typ.Valid() != want {
			t.Errorf("%q.Valid() = %v", typ, !want)
		}
	}
}
