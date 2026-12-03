package system

import (
	"context"
	"errors"
	"net/http"
	"sync"

	"server/config"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/system"

	"github.com/danielgtaylor/huma/v2"
)

// RuntimeInfo holds the runtime-immutable configuration snapshot and, once
// the transport has started, the provider of its certificate state.
type RuntimeInfo struct {
	mu          sync.RWMutex
	base        RuntimeInfoDTO
	certificate func() CertificateRuntimeInfo
}

// NewRuntimeInfo snapshots the runtime-immutable configuration.
func NewRuntimeInfo(cfg config.AppConfig) *RuntimeInfo {
	return &RuntimeInfo{base: NewRuntimeInfoDTO(cfg)}
}

// SetCertificateProvider reports the managed certificate from now on.
func (r *RuntimeInfo) SetCertificateProvider(provider func() CertificateRuntimeInfo) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.certificate = provider
}

// Snapshot returns the configuration with the current certificate state.
func (r *RuntimeInfo) Snapshot() RuntimeInfoDTO {
	r.mu.RLock()
	info, provider := r.base, r.certificate
	r.mu.RUnlock()
	if provider != nil {
		info.ApplyCertificateRuntime(provider())
	}
	return info
}

type runtimeInfoOutput struct{ Body RuntimeInfoDTO }

type systemSettingsOutput struct{ Body SystemSettingsDTO }

type updateSystemSettingsInput struct{ Body UpdateSystemSettingsDTO }

type validateLLMSettingsInput struct{ Body ValidateLLMSettingsRequestDTO }

type validateLLMSettingsOutput struct {
	Body ValidateLLMSettingsResponseDTO
}

// settingsGuards are the guards of the settings group, in order.
var settingsGuards = []httpx.Guard{httpx.Auth, httpx.Admin, httpx.Initialized}

func registerSettings(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/settings/runtime-info",
		Summary:     "Get runtime info",
		Description: "Read-only effective runtime-immutable configuration (changed only via TOML + restart).",
		Tags:        []string{"settings"},
		Guards:      settingsGuards,
		Success:     "Runtime info retrieved successfully",
		Problems:    []httpx.Problem{{Status: http.StatusUnauthorized, Description: "Unauthorized"}},
	}, func(context.Context, *struct{}) (*runtimeInfoOutput, error) {
		return &runtimeInfoOutput{Body: deps.RuntimeInfo.Snapshot()}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/settings/system",
		Summary:     "Get system settings",
		Description: "Return persisted system settings without exposing secret values.",
		Tags:        []string{"settings"},
		Guards:      settingsGuards,
		Success:     "System settings retrieved successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, _ *struct{}) (*systemSettingsOutput, error) {
		settings, err := deps.Settings.GetSystemSettings(ctx)
		if err != nil {
			return nil, err
		}
		return &systemSettingsOutput{Body: ToSystemSettingsDTO(settings)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPatch,
		Path:        "/api/v1/settings/system",
		Summary:     "Update system settings",
		Description: "Update persisted system settings. API keys are write-only and never returned.",
		Tags:        []string{"settings"},
		Guards:      settingsGuards,
		Success:     "System settings updated successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *updateSystemSettingsInput) (*systemSettingsOutput, error) {
		user, ok := httpx.Principal(ctx)
		if !ok {
			return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, errors.New("user id not found in context")))
		}
		updatedBy := int32(user.UserID)
		update, err := input.Body.ToServiceInput(&updatedBy)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		settings, err := deps.Settings.UpdateSystemSettings(ctx, update)
		if errors.Is(err, system.ErrInvalidSettings) {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		if err != nil {
			return nil, err
		}
		return &systemSettingsOutput{Body: ToSystemSettingsDTO(settings)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/settings/system/validate-llm",
		Summary:     "Validate an LLM settings draft",
		Description: "Validate the supplied provider/model draft without saving it or returning secret material.",
		Tags:        []string{"settings"},
		Guards:      settingsGuards,
		Success:     "LLM settings draft validated successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "LLM validation failed"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
		},
	}, func(ctx context.Context, input *validateLLMSettingsInput) (*validateLLMSettingsOutput, error) {
		if err := deps.Settings.ValidateLLMDraft(ctx, input.Body.ToServiceInput()); err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		return &validateLLMSettingsOutput{Body: ValidateLLMSettingsResponseDTO{Valid: true}}, nil
	})
}
