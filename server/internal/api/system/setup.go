package system

import (
	"context"
	"net/http"

	"server/internal/api/httpx"

	"github.com/danielgtaylor/huma/v2"
)

type setupStatusOutput struct{ Body SetupStatusDTO }

type setupPrimaryTargetOutput struct{ Body SetupPrimaryTargetDTO }

func registerSetup(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/setup/status",
		Summary:     "Get system setup status",
		Description: "Report whether the first owner and primary repository have been created. Public and phase-only: it never carries a host path, a marker reading, or a review token; those are the authenticated setup primary target.",
		Tags:        []string{"setup"},
		Success:     "Setup status retrieved successfully",
		Problems:    []httpx.Problem{{Status: http.StatusInternalServerError, Description: "Internal server error"}},
	}, func(ctx context.Context, _ *struct{}) (*setupStatusOutput, error) {
		status, err := deps.Setup.Status(ctx)
		if err != nil {
			return nil, err
		}
		return &setupStatusOutput{Body: ToSetupStatusDTO(status)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/setup/primary-target",
		Summary:     "Review the Primary Repository setup target",
		Description: "Read-only review for the authenticated administrator while first-run setup has not completed: the configured Default Storage Location and its root marker, and the state of its primary/ folder with the actions setup may take (create, adopt the compatible Repository already there, or start fresh elsewhere), the risks to acknowledge, the token those acknowledgements bind to, and the private state an adoption would preserve. Nothing is written. Once setup is complete only setup_complete is reported.",
		Tags:        []string{"setup"},
		Guards:      []httpx.Guard{httpx.Auth, httpx.Admin},
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusForbidden, Description: "Forbidden"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, _ *struct{}) (*setupPrimaryTargetOutput, error) {
		target, err := deps.Setup.PrimaryTarget(ctx)
		if err != nil {
			return nil, err
		}
		return &setupPrimaryTargetOutput{Body: ToSetupPrimaryTargetDTO(target, deps.NativeHost)}, nil
	})
}
