package species

import (
	"strings"
	"testing"
)

// samples are every string of up to four characters over an alphabet that has
// blanks, both cases, the locale separators, a digit and a non-ASCII letter.
func samples() []string {
	alphabet := []string{"a", "Z", " ", "\t", "_", "-", "1", "\u00e9"}
	out := []string{""}
	frontier := []string{""}
	for n := 0; n < 4; n++ {
		var next []string
		for _, p := range frontier {
			for _, c := range alphabet {
				next = append(next, p+c)
			}
		}
		out = append(out, next...)
		frontier = next
	}
	return out
}

func TestCandidatesCells(t *testing.T) {
	cases := []struct {
		name string
		q    Query
		want []string
	}{
		{"none", Query{}, []string{}},
		{"blank", Query{ScientificName: "  ", CommonName: "\t"}, []string{}},
		{"scientific first", Query{ScientificName: " Rucervus duvaucelii ", CommonName: "Barasingha"}, []string{"Rucervus duvaucelii", "Barasingha"}},
		{"common only", Query{CommonName: "Barasingha"}, []string{"Barasingha"}},
		{"repeat without case", Query{ScientificName: "Cat", CommonName: " cAT "}, []string{"Cat"}},
		{"locale alone", Query{Locale: "zh"}, []string{}},
	}
	for _, c := range cases {
		got := Candidates(c.q)
		if strings.Join(got, "|") != strings.Join(c.want, "|") || len(got) != len(c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCandidatesInvariants(t *testing.T) {
	all := samples()[:300]
	for _, a := range all {
		for _, b := range all {
			got := Candidates(Query{ScientificName: a, CommonName: b})
			if len(got) > 2 {
				t.Fatalf("%q %q: %d candidates", a, b, len(got))
			}
			for _, c := range got {
				if c == "" || c != strings.TrimSpace(c) {
					t.Fatalf("%q %q: candidate %q", a, b, c)
				}
			}
			if len(got) == 2 && strings.EqualFold(got[0], got[1]) {
				t.Fatalf("%q %q: repeat %q", a, b, got)
			}
		}
	}
}

func TestNormalizeLocaleCells(t *testing.T) {
	cases := map[string]string{
		"": "", "  ": "", "zh": "zh", " en ": "en", "zh_CN": "zh-CN", "zh-CN": "zh-CN", "eng": "eng",
		"e": "", "english": "", "zh_": "", "zh-C": "", "zh-123456789": "", "en-US-x": "", "zh CN": "", "z1": "",
		"abc-abcdefgh": "abc-abcdefgh", "abc-abcdefghi": "", "ab-cd\n": "ab-cd",
	}
	for in, want := range cases {
		if got := NormalizeLocale(in); got != want {
			t.Errorf("NormalizeLocale(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeLocaleInvariants(t *testing.T) {
	for _, s := range samples() {
		l := NormalizeLocale(s)
		if l == "" {
			continue
		}
		if len(l) > 16 || strings.Contains(l, "_") || NormalizeLocale(l) != l {
			t.Fatalf("NormalizeLocale(%q) = %q", s, l)
		}
	}
}

func TestPhotoURLs(t *testing.T) {
	p := Photo{URL: "u", OriginalURL: " o ", MediumURL: "", LargeURL: " "}
	if got := p.BestURL(); got != "o" {
		t.Errorf("BestURL = %q, want o", got)
	}
	if got := (Photo{}).BestURL(); got != "" {
		t.Errorf("empty BestURL = %q", got)
	}
	if got := (Photo{ID: 9, NativePageURL: " n "}).SourceURL(); got != "n" {
		t.Errorf("SourceURL native = %q", got)
	}
	if got := (Photo{ID: 9}).SourceURL(); got != "https://www.inaturalist.org/photos/9" {
		t.Errorf("SourceURL id = %q", got)
	}
	if got := (Photo{ID: -1}).SourceURL(); got != "" {
		t.Errorf("SourceURL none = %q", got)
	}
}

func TestBestPhotoCells(t *testing.T) {
	def := &Photo{LargeURL: "d"}
	listed := &Photo{LargeURL: "l"}
	cases := []struct {
		name string
		t    Taxon
		want *Photo
	}{
		{"default with url", Taxon{DefaultPhoto: def, TaxonPhotos: []TaxonPhoto{{Photo: listed}}}, def},
		{"default without url", Taxon{DefaultPhoto: &Photo{}, TaxonPhotos: []TaxonPhoto{{}, {Photo: &Photo{}}, {Photo: listed}}}, listed},
		{"no default", Taxon{TaxonPhotos: []TaxonPhoto{{Photo: listed}}}, listed},
		{"none", Taxon{}, nil},
	}
	for _, c := range cases {
		if got := c.t.BestPhoto(); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestFirst(t *testing.T) {
	if _, ok := (TaxaResponse{}).First(); ok {
		t.Error("empty answer has a first")
	}
	if _, ok := (TaxaResponse{Results: []Taxon{{ID: 0, Name: "x"}}}).First(); ok {
		t.Error("id 0 is not found")
	}
	if got, ok := (TaxaResponse{Results: []Taxon{{ID: 3}, {ID: 4}}}).First(); !ok || got.ID != 3 {
		t.Errorf("First = %v %v", got, ok)
	}
}

func TestDescribe(t *testing.T) {
	taxon := Taxon{
		ID: 75046, Name: " Rucervus duvaucelii ", PreferredCommonName: "", WikipediaSummary: "A deer",
		WikipediaURL: " https://en.wikipedia.org/wiki/X ",
		DefaultPhoto: &Photo{ID: 7, LargeURL: "https://img/large.jpeg", Attribution: " (c) me ", LicenseCode: " cc-by "},
	}
	got := Describe(taxon, "Barasingha", Query{ScientificName: "ignored", CommonName: " Barasingha "})
	want := Reference{
		Provider: "inaturalist", Query: "Barasingha", TaxonID: 75046, ScientificName: "Rucervus duvaucelii", CommonName: "Barasingha",
		WikipediaSummary: "A deer", WikipediaURL: "https://en.wikipedia.org/wiki/X", ReferenceURL: "https://www.inaturalist.org/taxa/75046",
		ImageURL: "https://img/large.jpeg", ImageAttribution: "(c) me", ImageLicense: "cc-by", ImageSourceURL: "https://www.inaturalist.org/photos/7",
	}
	if got != want {
		t.Errorf("Describe = %+v\nwant %+v", got, want)
	}
	blank := Describe(Taxon{ID: 1}, "q", Query{ScientificName: " Sci ", CommonName: ""})
	if blank.ScientificName != "Sci" || blank.CommonName != "" || blank.ImageURL != "" {
		t.Errorf("blank describe = %+v", blank)
	}
}

func TestPlanApplyCells(t *testing.T) {
	preds := []Prediction{{Label: "a", Score: 0.5}, {Label: "b", Score: 1}}
	cases := []struct {
		name  string
		inBio bool
		in    []Prediction
		n     int
	}{
		{"in bio album", true, preds, 2},
		{"in no bio album", false, preds, 0},
		{"no predictions in bio album", true, nil, 0},
		{"no predictions outside", false, nil, 0},
	}
	for _, c := range cases {
		if got := PlanApply(c.inBio, c.in); len(got) != c.n {
			t.Errorf("%s: wrote %d, want %d", c.name, len(got), c.n)
		}
	}
}

func TestDisplayName(t *testing.T) {
	for label, want := range map[string]string{
		"Animalia / Chordata / Mammalia / Artiodactyla / Cervidae / Rucervus / duvaucelii / Barasingha": "Barasingha",
		"Animalia/Chordata/Aves/Passeriformes/Corvidae/Pica/pica/*":                                     "Pica pica",
		"Animalia/Chordata/Aves/Passeriformes/Corvidae/*/*/*":                                           "Corvidae",
		"Magpie": "Magpie",
		"":       "",
	} {
		if got := DisplayName(label); got != want {
			t.Errorf("DisplayName(%q) = %q, want %q", label, got, want)
		}
	}
}
