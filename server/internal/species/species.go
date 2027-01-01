// Package species is the model of the species unit: the reference of a
// species (a wiki summary and an image found at iNaturalist by name) and the
// species labels the classifier gives an Asset. Everything here is a pure
// function of its arguments (legacy: server/internal/species).
package species

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// Provider is the one reference provider.
const Provider = "inaturalist"

var (
	// ErrNoQuery is a lookup with neither a scientific nor a common name.
	ErrNoQuery = errors.New("scientific_name or common_name is required")
	// ErrNotFound is a lookup no candidate name matched.
	ErrNotFound = errors.New("species reference not found")
)

var (
	locale = regexp.MustCompile(`^[A-Za-z]{2,3}([-_][A-Za-z0-9]{2,8})?$`)
)

// Query names the species to look up. The names are as the caller wrote them;
// Candidates trims them.
type Query struct {
	ScientificName string
	CommonName     string
	Locale         string
}

// Reference is the reference found.
type Reference struct {
	Provider         string
	Query            string
	TaxonID          int
	ScientificName   string
	CommonName       string
	WikipediaSummary string
	WikipediaURL     string
	ReferenceURL     string
	ImageURL         string
	ImageAttribution string
	ImageLicense     string
	ImageSourceURL   string
}

// Candidates are the names to try, in order: the scientific name, then the
// common name, each trimmed, blank ones and a repeat (compared without case)
// left out.
func Candidates(q Query) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, 2)
	for _, raw := range []string{q.ScientificName, q.CommonName} {
		c := strings.TrimSpace(raw)
		if c == "" {
			continue
		}
		key := strings.ToLower(c)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, c)
	}
	return out
}

// NormalizeLocale is the locale the provider is asked for: the trimmed input
// when it is a language of two or three letters with an optional region of up
// to eight characters (and at most 16 in all), with "_" written "-"; "" when
// it is anything else, which sends no locale.
func NormalizeLocale(raw string) string {
	l := strings.TrimSpace(raw)
	if l == "" || len(l) > 16 || !locale.MatchString(l) {
		return ""
	}
	return strings.ReplaceAll(l, "_", "-")
}

// Photo is one photo of a taxon as the provider describes it.
type Photo struct {
	ID            int    `json:"id"`
	URL           string `json:"url"`
	MediumURL     string `json:"medium_url"`
	LargeURL      string `json:"large_url"`
	OriginalURL   string `json:"original_url"`
	NativePageURL string `json:"native_page_url"`
	Attribution   string `json:"attribution"`
	LicenseCode   string `json:"license_code"`
}

// TaxonPhoto wraps a photo of the taxon's own list.
type TaxonPhoto struct {
	Photo *Photo `json:"photo"`
}

// Taxon is one result of the provider's taxa answer.
type Taxon struct {
	ID                  int          `json:"id"`
	Name                string       `json:"name"`
	PreferredCommonName string       `json:"preferred_common_name"`
	WikipediaSummary    string       `json:"wikipedia_summary"`
	WikipediaURL        string       `json:"wikipedia_url"`
	DefaultPhoto        *Photo       `json:"default_photo"`
	TaxonPhotos         []TaxonPhoto `json:"taxon_photos"`
}

// TaxaResponse is the provider's answer to a search or a taxon fetch.
type TaxaResponse struct {
	Results []Taxon `json:"results"`
}

// First is the first result of an answer, and false when there is none or
// its id is 0 (the legacy "not found").
func (r TaxaResponse) First() (Taxon, bool) {
	if len(r.Results) == 0 || r.Results[0].ID == 0 {
		return Taxon{}, false
	}
	return r.Results[0], true
}

// BestURL is the first non-blank of the large, medium, original and plain
// url, trimmed.
func (p Photo) BestURL() string {
	for _, raw := range []string{p.LargeURL, p.MediumURL, p.OriginalURL, p.URL} {
		if v := strings.TrimSpace(raw); v != "" {
			return v
		}
	}
	return ""
}

// SourceURL is the photo's own page: the native page when given, else the
// iNaturalist page of its id, else "".
func (p Photo) SourceURL() string {
	if v := strings.TrimSpace(p.NativePageURL); v != "" {
		return v
	}
	if p.ID > 0 {
		return fmt.Sprintf("https://www.inaturalist.org/photos/%d", p.ID)
	}
	return ""
}

// BestPhoto is the default photo when it has a url, else the first photo of
// the taxon's list that has one, else nil.
func (t Taxon) BestPhoto() *Photo {
	if t.DefaultPhoto != nil && t.DefaultPhoto.BestURL() != "" {
		return t.DefaultPhoto
	}
	for _, item := range t.TaxonPhotos {
		if item.Photo != nil && item.Photo.BestURL() != "" {
			return item.Photo
		}
	}
	return nil
}

// Describe is the reference of t found by the name candidate; q supplies the
// names the provider left blank (trimmed). The summary is as t holds it: the
// caller has cleaned it of markup (ops.cleanHTML, which needs the standard
// entity table that a pure package may not import).
func Describe(t Taxon, candidate string, q Query) Reference {
	ref := Reference{
		Provider:         Provider,
		Query:            candidate,
		TaxonID:          t.ID,
		ScientificName:   strings.TrimSpace(t.Name),
		CommonName:       strings.TrimSpace(t.PreferredCommonName),
		WikipediaSummary: t.WikipediaSummary,
		WikipediaURL:     strings.TrimSpace(t.WikipediaURL),
		ReferenceURL:     fmt.Sprintf("https://www.inaturalist.org/taxa/%d", t.ID),
	}
	if p := t.BestPhoto(); p != nil {
		ref.ImageURL = p.BestURL()
		ref.ImageAttribution = strings.TrimSpace(p.Attribution)
		ref.ImageLicense = strings.TrimSpace(p.LicenseCode)
		ref.ImageSourceURL = p.SourceURL()
	}
	if ref.ScientificName == "" {
		ref.ScientificName = strings.TrimSpace(q.ScientificName)
	}
	if ref.CommonName == "" {
		ref.CommonName = strings.TrimSpace(q.CommonName)
	}
	return ref
}

// Prediction is one species label the classifier gave an Asset, with its
// confidence score. The score is a float32 as the classifier gave it and is
// stored widened to a float64 (legacy: apply_predictions.go).
type Prediction struct {
	Label string  `json:"label"`
	Score float32 `json:"score"`
}

// PlanApply is the predictions an apply writes once the Asset's old ones are
// removed: none when the Asset is in no bio album, otherwise all of them. The
// caller reads the membership in the same transaction (albumstore.InBioAlbum),
// not this package (DESIGN 6.3, amendment 459).
func PlanApply(inBioAlbum bool, predictions []Prediction) []Prediction {
	if !inBioAlbum || len(predictions) == 0 {
		return nil
	}
	return predictions
}

// DisplayName is what a label calls its species. A label is its taxonomy, kingdom
// to species, and its common name, parted by "/", with "*" for what is not known:
// the common name, else the scientific one, else the narrowest rank there is.
func DisplayName(label string) string {
	slots := make([]string, 8)
	last := ""
	for i, s := range strings.Split(label, "/") {
		if s = strings.TrimSpace(s); i < len(slots) && s != "" && s != "*" {
			slots[i], last = s, s
		}
	}
	switch genus, name, common := slots[5], slots[6], slots[7]; {
	case common != "":
		return common
	case genus != "" && name != "":
		return genus + " " + name
	}
	return last
}
