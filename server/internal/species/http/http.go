// Package http is the HTTP edge of the species unit: GET
// /api/v1/species/reference, registered through huma as the old server
// registered it (DESIGN 9.1, amendment 483; legacy:
// server/internal/api/species/species.go). The operation is Read: it touches
// no catalog.
package http

import (
	"errors"
	nethttp "net/http"
	"strings"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/species"
	"lumilio.dev/server/internal/species/ops"
)

// API is what the operation asks of the unit's operations; *ops.Service is it.
type API interface {
	Fetch(dl wait.Deadline, q species.Query) (species.Reference, error)
}

var _ API = (*ops.Service)(nil)

// Register adds the species operation to api (legacy:
// server/internal/api/species/species.go:30-63). Its gate is gates.tsv's:
// Initialized, then OptionalAuth.
func Register(api *httpapi.API, svc API) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/species/reference",
		Summary:     "Get species reference",
		Description: "Fetch a species wiki summary and reference image from iNaturalist by scientific name, with optional common name fallback.",
		Tags:        []string{"species"},
		Access:      httpapi.Read,
		Success:     "Species reference retrieved successfully",
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: "Invalid query"},
			{Status: nethttp.StatusNotFound, Description: "Species reference not found"},
			{Status: nethttp.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(c *httpapi.Call, in *GetSpeciesReferenceInput) (*GetSpeciesReferenceOutput, error) {
		return reference(svc, c, in)
	})
}

// GetSpeciesReferenceInput names the species to look up (legacy:
// server/internal/api/species/species.go:16-21).
type GetSpeciesReferenceInput struct {
	ScientificName string `query:"scientific_name" doc:"Scientific name" example:"Rucervus duvaucelii"`
	CommonName     string `query:"common_name" doc:"Common name fallback" example:"Barasingha"`
	Locale         string `query:"locale" doc:"iNaturalist locale for localized common names and wiki summaries" example:"zh"`
}

// GetSpeciesReferenceOutput is the reference found (legacy:
// server/internal/api/species/species.go:23-26).
type GetSpeciesReferenceOutput struct {
	Body SpeciesReferenceResponseDTO
}

// SpeciesReferenceResponseDTO is the contract's SpeciesReferenceResponseDTO
// (legacy: server/internal/api/species/types.go:5-18).
type SpeciesReferenceResponseDTO struct {
	Provider         string `json:"provider" example:"inaturalist"`
	Query            string `json:"query" example:"Rucervus duvaucelii"`
	TaxonID          int    `json:"taxon_id" example:"75046"`
	ScientificName   string `json:"scientific_name,omitempty" example:"Rucervus duvaucelii"`
	CommonName       string `json:"common_name,omitempty" example:"Barasingha"`
	WikipediaSummary string `json:"wikipedia_summary,omitempty" example:"The barasingha, also called swamp deer, is a deer species distributed in the Indian subcontinent."`
	WikipediaURL     string `json:"wikipedia_url,omitempty" example:"https://en.wikipedia.org/wiki/Rucervus_duvaucelii"`
	ReferenceURL     string `json:"reference_url,omitempty" example:"https://www.inaturalist.org/taxa/75046"`
	ImageURL         string `json:"image_url,omitempty" example:"https://inaturalist-open-data.s3.amazonaws.com/photos/231650420/large.jpeg"`
	ImageAttribution string `json:"image_attribution,omitempty" example:"(c) Ramesh Shenai Jr., some rights reserved (CC BY), uploaded by Ramesh Shenai Jr."`
	ImageLicense     string `json:"image_license,omitempty" example:"cc-by"`
	ImageSourceURL   string `json:"image_source_url,omitempty" example:"https://www.inaturalist.org/photos/231650420"`
}

// reference is the handler (legacy: server/internal/api/species/species.go:45-61):
// both trimmed names empty is the 400, before any provider GET, so the
// service's own no-query refusal is unreachable from here; a lookup that
// found nothing is the 404 and every other failure the 500.
func reference(svc API, c *httpapi.Call, in *GetSpeciesReferenceInput) (*GetSpeciesReferenceOutput, error) {
	q := species.Query{
		ScientificName: strings.TrimSpace(in.ScientificName),
		CommonName:     strings.TrimSpace(in.CommonName),
		Locale:         strings.TrimSpace(in.Locale),
	}
	if q.ScientificName == "" && q.CommonName == "" {
		return nil, httpapi.BadRequest(species.ErrNoQuery)
	}
	// One lookup is at most four provider GETs, each bounded by
	// wait.SpeciesRequest inside ops (DESIGN 6.5, amendment 458).
	ref, err := svc.Fetch(c.Deadline(wait.SpeciesLookup), q)
	switch {
	case errors.Is(err, species.ErrNotFound):
		return nil, problem.Refuse(problem.AboutNotFound, err)
	case err != nil:
		// The old handler returned the error as it was: a 500 with the cause
		// in the log (about/internal-server-error, DESIGN 9.4).
		return nil, err
	}
	return &GetSpeciesReferenceOutput{Body: dto(ref)}, nil
}

func dto(r species.Reference) SpeciesReferenceResponseDTO {
	return SpeciesReferenceResponseDTO{
		Provider: r.Provider, Query: r.Query, TaxonID: r.TaxonID, ScientificName: r.ScientificName, CommonName: r.CommonName,
		WikipediaSummary: r.WikipediaSummary, WikipediaURL: r.WikipediaURL, ReferenceURL: r.ReferenceURL, ImageURL: r.ImageURL,
		ImageAttribution: r.ImageAttribution, ImageLicense: r.ImageLicense, ImageSourceURL: r.ImageSourceURL,
	}
}
