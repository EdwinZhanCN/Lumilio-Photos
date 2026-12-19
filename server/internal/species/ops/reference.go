// Package ops is the effect side of the species unit: the lookup of a
// species reference at iNaturalist (legacy: species/reference.go).
package ops

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/species"
)

// DefaultBaseURL is the provider's API.
const DefaultBaseURL = "https://api.inaturalist.org/v1"

var htmlTag = regexp.MustCompile(`<[^>]+>`)

const (
	userAgent = "Lumilio-Photos/1.0 (+https://github.com/EdwinZhanCN/Lumilio-Photos)"
	// maxBody is the largest answer read (legacy: 4 MiB).
	maxBody = 4 << 20
)

// Service looks references up. It holds no catalog and no state.
type Service struct {
	base   string
	client *http.Client
}

// New returns the service for the provider at base ("" is DefaultBaseURL).
// The client carries no Timeout: each GET is bounded by wait.SpeciesRequest
// (the old client's 8 s) and the whole lookup by the deadline it is handed
// (DESIGN 6.5, amendment 458; legacy: species/reference.go:62,68).
func New(base string, client *http.Client) *Service {
	if strings.TrimSpace(base) == "" {
		base = DefaultBaseURL
	}
	if client == nil {
		client = &http.Client{}
	}
	return &Service{base: strings.TrimRight(base, "/"), client: client}
}

// Fetch finds the reference of q: for each candidate name in order, the first
// species the provider ranks for it, then that taxon's record. A candidate the
// provider has no match for (or answers 404 for) is skipped and the next one
// tried; any other failure ends the lookup. species.ErrNoQuery when there is
// no name, species.ErrNotFound when no candidate matched.
func (s *Service) Fetch(dl wait.Deadline, q species.Query) (species.Reference, error) {
	candidates := species.Candidates(q)
	if len(candidates) == 0 {
		return species.Reference{}, species.ErrNoQuery
	}
	loc := species.NormalizeLocale(q.Locale)
	lastErr := species.ErrNotFound
	for _, candidate := range candidates {
		taxon, err := s.taxon(dl, candidate, loc)
		if errors.Is(err, species.ErrNotFound) {
			lastErr = err
			continue
		}
		if err != nil {
			return species.Reference{}, err
		}
		taxon.WikipediaSummary = cleanHTML(taxon.WikipediaSummary)
		return species.Describe(taxon, candidate, q), nil
	}
	return species.Reference{}, lastErr
}

func (s *Service) taxon(dl wait.Deadline, candidate, loc string) (species.Taxon, error) {
	values := url.Values{}
	values.Set("q", candidate)
	values.Set("rank", "species")
	values.Set("per_page", "1")
	if loc != "" {
		values.Set("locale", loc)
	}
	var found species.TaxaResponse
	if err := s.get(dl, "/taxa?"+values.Encode(), &found); err != nil {
		return species.Taxon{}, err
	}
	hit, ok := found.First()
	if !ok {
		return species.Taxon{}, species.ErrNotFound
	}
	path := fmt.Sprintf("/taxa/%d", hit.ID)
	if loc != "" {
		path += "?" + url.Values{"locale": {loc}}.Encode()
	}
	var record species.TaxaResponse
	if err := s.get(dl, path, &record); err != nil {
		return species.Taxon{}, err
	}
	taxon, ok := record.First()
	if !ok {
		return species.Taxon{}, species.ErrNotFound
	}
	return taxon, nil
}

func (s *Service) get(dl wait.Deadline, path string, target any) error {
	ctx, cancel := dl.Within(wait.SpeciesRequest).Context()
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return species.ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("iNaturalist API returned status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(target); err != nil {
		return fmt.Errorf("decode iNaturalist response: %w", err)
	}
	return nil
}

// cleanHTML removes tags, decodes entities and collapses white space
// (legacy: cleanHTMLText).
func cleanHTML(raw string) string {
	cleaned := htmlTag.ReplaceAllString(raw, "")
	cleaned = html.UnescapeString(cleaned)
	return strings.Join(strings.Fields(cleaned), " ")
}
