// Package http is the HTTP edge of the classifier unit: POST
// /api/v1/classifiers/preview, registered through huma as the old server
// registered it (DESIGN 9.1, amendment 483; legacy:
// server/internal/api/search/search.go:225-262). huma has already checked the
// gates of gates.tsv (Auth, Admin, Initialized) and the body (the form and
// minItems of positive_prompts). The operation is Write: it embeds the prompts
// on the inference node (DESIGN 9.3), though it writes nothing.
package http

import (
	"errors"
	"fmt"
	nethttp "net/http"

	"lumilio.dev/server/internal/classifier"
	"lumilio.dev/server/internal/classifier/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/search"
)

// API is what the operation asks of the unit's service; *ops.Service is it.
type API interface {
	Preview(dl wait.Deadline, sc owner.Scope, req ops.PreviewRequest) ([]classifier.Match, error)
}

var _ API = (*ops.Service)(nil)

// Register adds the preview to api (legacy: search.go:225-240).
func Register(api *httpapi.API, svc API) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/classifiers/preview",
		Summary:     "Preview a zero-shot classifier",
		Description: "Embed positive/negative prompts with Image Semantic Analysis and return catalog assets whose contrastive score exceeds the threshold. Used to tune prompts and thresholds before persisting a smart album. Requires the semantic embedding pipeline and a reachable semantic text-embed task.",
		Tags:        []string{"classifiers"},
		Access:      httpapi.Write,
		Success:     "Preview matches retrieved successfully",
		Problems: []httpapi.Problem{
			{Status: nethttp.StatusBadRequest, Description: "Invalid request data"},
			{Status: nethttp.StatusUnauthorized, Description: "Unauthorized"},
			{Status: nethttp.StatusServiceUnavailable, Description: "Classification unavailable"},
			{Status: nethttp.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(c *httpapi.Call, in *PreviewClassifierInput) (*PreviewClassifierOutput, error) {
		return preview(svc, c, in)
	})
}

// PreviewClassifierInput is the classifier to evaluate (legacy: search.go:57-60).
type PreviewClassifierInput struct {
	Body ClassifierPreviewRequestDTO
}

// PreviewClassifierOutput is the ranked result (legacy: search.go:62-65).
type PreviewClassifierOutput struct {
	Body ClassifierPreviewResponseDTO
}

// ClassifierPreviewRequestDTO is the contract's ClassifierPreviewRequestDTO
// (legacy: server/internal/api/search/types.go:59-66).
type ClassifierPreviewRequestDTO struct {
	PositivePrompts []string `json:"positive_prompts" minItems:"1" doc:"At least one prompt; none may be empty"`
	NegativePrompts []string `json:"negative_prompts" required:"false"`
	Threshold       float64  `json:"threshold" required:"false"`
	Limit           int      `json:"limit" required:"false"`
}

// ClassifierPreviewMatchDTO is the contract's ClassifierPreviewMatchDTO
// (legacy: types.go:68-72).
type ClassifierPreviewMatchDTO struct {
	AssetID string  `json:"asset_id"`
	Score   float64 `json:"score"`
}

// ClassifierPreviewResponseDTO is the contract's ClassifierPreviewResponseDTO
// (legacy: types.go:74-78).
type ClassifierPreviewResponseDTO struct {
	Count   int                         `json:"count"`
	Matches []ClassifierPreviewMatchDTO `json:"matches"`
}

// preview is the handler (legacy: search.go:240-261), after huma's checks: an
// empty string among the positive prompts is the 400 (a blank one passes);
// then the service, whose semantic unavailability is the 503 and every other
// failure the 500. Its deadline is wait.SearchRequest (DESIGN 6.5, amendment
// 565), handed to every embed; each catalog read waits within ReadSnapshot
// of it. The vectors are read in the caller's scope, Principal.Scope(): the
// Admin gate makes it owner.Everyone(), every owner's, as the old query read
// them (INV-07, amendment 461: not a counted use).
func preview(svc API, c *httpapi.Call, in *PreviewClassifierInput) (*PreviewClassifierOutput, error) {
	req := in.Body
	for i, p := range req.PositivePrompts {
		if p == "" {
			return nil, httpapi.BadRequest(fmt.Errorf("positive_prompts[%d] is empty", i))
		}
	}
	if c.Principal == nil {
		return nil, problem.Refuse(problem.AboutUnauthorized, errors.New("unauthorized"))
	}
	matches, err := svc.Preview(c.Deadline(wait.SearchRequest), c.Principal.Scope(), ops.PreviewRequest{
		Positive: req.PositivePrompts, Negative: req.NegativePrompts, Threshold: req.Threshold, Limit: req.Limit,
	})
	if err != nil {
		if errors.Is(err, search.ErrSemanticUnavailable) {
			return nil, problem.Refuse(problem.AboutServiceUnavailable, err)
		}
		return nil, err
	}
	out := ClassifierPreviewResponseDTO{Count: len(matches), Matches: make([]ClassifierPreviewMatchDTO, 0, len(matches))}
	for _, m := range matches {
		out.Matches = append(out.Matches, ClassifierPreviewMatchDTO{AssetID: m.Asset, Score: m.Score})
	}
	return &PreviewClassifierOutput{Body: out}, nil
}
