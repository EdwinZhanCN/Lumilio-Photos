package species

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/species"

	"github.com/danielgtaylor/huma/v2"
)

// GetSpeciesReferenceInput names the species to look up.
type GetSpeciesReferenceInput struct {
	ScientificName string `query:"scientific_name" doc:"Scientific name" example:"Rucervus duvaucelii"`
	CommonName     string `query:"common_name" doc:"Common name fallback" example:"Barasingha"`
	Locale         string `query:"locale" doc:"iNaturalist locale for localized common names and wiki summaries" example:"zh"`
}

// GetSpeciesReferenceOutput is the reference found.
type GetSpeciesReferenceOutput struct {
	Body SpeciesReferenceResponseDTO
}

// Register adds the species operations to api. The service is used only
// when a request arrives.
func Register(api huma.API, service species.ReferenceService) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/species/reference",
		Summary:     "Get species reference",
		Description: "Fetch a species wiki summary and reference image from iNaturalist by scientific name, with optional common name fallback.",
		Tags:        []string{"species"},
		Guards:      []httpx.Guard{httpx.Initialized, httpx.OptionalAuth},
		Success:     "Species reference retrieved successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid query"},
			{Status: http.StatusNotFound, Description: "Species reference not found"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *GetSpeciesReferenceInput) (*GetSpeciesReferenceOutput, error) {
		scientificName := strings.TrimSpace(input.ScientificName)
		commonName := strings.TrimSpace(input.CommonName)
		if scientificName == "" && commonName == "" {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("scientific_name or common_name is required")))
		}
		ref, err := service.FetchReference(ctx, species.ReferenceQuery{
			ScientificName: scientificName,
			CommonName:     commonName,
			Locale:         strings.TrimSpace(input.Locale),
		})
		if errors.Is(err, species.ErrReferenceNotFound) {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		if err != nil {
			return nil, err
		}
		return &GetSpeciesReferenceOutput{Body: ToSpeciesReferenceResponseDTO(ref)}, nil
	})
}
