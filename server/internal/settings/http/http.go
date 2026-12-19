// Package http is the HTTP edge of the settings unit: the four operations of
// the tag settings that are not backups (GET /api/v1/settings/runtime-info,
// GET and PATCH /api/v1/settings/system, POST
// /api/v1/settings/system/validate-llm), registered through huma as the old
// server registered them (DESIGN 9.1, amendment 483; legacy:
// server/internal/api/system/settings.go). huma has already checked every body
// against the registered types (bounds, types, unknown fields) and the gate of
// gates.tsv (User|Admin|Initialized), so a handler maps its input to the
// operations of internal/settings/ops and the answers to the contract's DTOs.
package http

import (
	"errors"
	nethttp "net/http"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/llm"
	"lumilio.dev/server/internal/settings"
	"lumilio.dev/server/internal/settings/ops"
)

// Reads is what the Read operations ask: the stored settings on the reader of
// the request's own read scope (DESIGN 9.3), and the runtime info. Its
// production value is *ops.Service.
type Reads interface {
	System(r *catalog.Reader, dl wait.Deadline) (ops.View, error)
	RuntimeInfo() settings.RuntimeInfo
}

// Writes is what the Write operations ask: the PATCH and the draft check.
type Writes interface {
	Update(dl wait.Deadline, by owner.UserID, p settings.Patch) (ops.View, error)
	ValidateDraft(dl wait.Deadline, d ops.Draft) error
}

var (
	_ Reads  = (*ops.Service)(nil)
	_ Writes = (*ops.Service)(nil)
)

var settingsTags = []string{"settings"}

func documented(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

// Register adds the four operations to api (legacy:
// server/internal/api/system/settings.go:63-148). Their gates are gates.tsv's.
func Register(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/settings/runtime-info",
		Summary:     "Get runtime info",
		Description: "Read-only effective runtime-immutable configuration (changed only via TOML + restart).",
		Tags:        settingsTags,
		Access:      httpapi.Read,
		Success:     "Runtime info retrieved successfully",
		Problems:    []httpapi.Problem{documented(nethttp.StatusUnauthorized, "Unauthorized")},
	}, read(reads, runtimeInfo))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/settings/system",
		Summary:     "Get system settings",
		Description: "Return persisted system settings without exposing secret values.",
		Tags:        settingsTags,
		Access:      httpapi.Read,
		Success:     "System settings retrieved successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, read(reads, getSystem))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPatch,
		Path:        "/api/v1/settings/system",
		Summary:     "Update system settings",
		Description: "Update persisted system settings. API keys are write-only and never returned.",
		Tags:        settingsTags,
		Access:      httpapi.Write,
		Success:     "System settings updated successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, patchSystem))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/settings/system/validate-llm",
		Summary:     "Validate an LLM settings draft",
		Description: "Validate the supplied provider/model draft without saving it or returning secret material.",
		Tags:        settingsTags,
		Access:      httpapi.Write,
		Success:     "LLM settings draft validated successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "LLM validation failed"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
		},
	}, write(writes, validateLLM))
}

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// RuntimeInfoOutput is the runtime info (legacy: system/settings.go:48).
type RuntimeInfoOutput struct{ Body RuntimeInfoDTO }

// SystemSettingsOutput is the system settings (legacy: system/settings.go:50).
type SystemSettingsOutput struct{ Body SystemSettingsDTO }

// UpdateSystemSettingsInput is the PATCH (legacy: system/settings.go:52).
type UpdateSystemSettingsInput struct{ Body UpdateSystemSettingsDTO }

// ValidateLLMSettingsInput is the draft (legacy: system/settings.go:54).
type ValidateLLMSettingsInput struct{ Body ValidateLLMSettingsRequestDTO }

// ValidateLLMSettingsOutput is the draft's verdict (legacy:
// system/settings.go:56-58).
type ValidateLLMSettingsOutput struct {
	Body ValidateLLMSettingsResponseDTO
}

func runtimeInfo(reads Reads, _ *httpapi.Call, _ *struct{}) (*RuntimeInfoOutput, error) {
	r := reads.RuntimeInfo()
	return &RuntimeInfoOutput{Body: RuntimeInfoDTO{
		Environment: r.Environment, ServerListen: r.ServerListen, TLSMode: r.TLSMode, PasskeyEnabled: r.PasskeyEnabled,
		ACMECertificateHostname: r.Certificate.Hostname, ACMECertificateStatus: r.Certificate.Status,
		ACMECertificateExpiresAt: r.Certificate.ExpiresAt, ACMELastManagedAt: r.Certificate.LastManagedAt,
		LogLevel: r.LogLevel, StorageLocation: r.StorageLocation, HardwareAccel: r.HardwareAccel,
		RepositoryScanIntervalSeconds: r.RepositoryScanIntervalSeconds, LumenDiscoveryEnabled: r.LumenDiscoveryEnabled,
	}}, nil
}

func getSystem(reads Reads, c *httpapi.Call, _ *struct{}) (*SystemSettingsOutput, error) {
	v, err := reads.System(c.Read.Reader, c.Deadline(wait.ReadSnapshot))
	if err != nil {
		return nil, err
	}
	return &SystemSettingsOutput{Body: systemDTO(v)}, nil
}

// systemDTO is the old ToSystemSettingsDTO (legacy: settings_types.go:179-223).
func systemDTO(v ops.View) SystemSettingsDTO {
	s := v.Settings
	providers := llm.Providers()
	ds := make(httpapi.List[LLMProviderDescriptorDTO], 0, len(providers))
	for _, p := range providers {
		ds = append(ds, LLMProviderDescriptorDTO{ID: p.ID, APIKeyRequired: p.APIKeyRequired, BaseURLRequired: p.BaseURLRequired})
	}
	out := SystemSettingsDTO{
		LLM: LLMSettingsDTO{
			AgentEnabled: s.LLM.AgentEnabled, Provider: s.LLM.Provider, ModelName: s.LLM.ModelName, BaseURL: s.LLM.BaseURL,
			APIKeyConfigured: s.LLM.KeyConfigured, SupportedProviders: ds,
		},
		ML: MLSettingsDTO{
			SemanticEnabled: s.ML.SemanticEnabled, BioCLIPEnabled: s.ML.BioCLIPEnabled, OCREnabled: s.ML.OCREnabled,
			FaceEnabled: s.ML.FaceEnabled, VideoSemanticEnabled: s.ML.VideoSemanticEnabled,
			VideoMaxFrames: s.ML.VideoMaxFrames, VideoLongThresholdSeconds: s.ML.VideoLongThresholdSeconds,
			VideoSceneThreshold: s.ML.VideoSceneThreshold,
		},
		Backup: BackupSettingsDTO{Enabled: s.Backup.Enabled, IntervalHours: s.Backup.IntervalHours, KeepLast: s.Backup.KeepLast},
		Geocoding: GeocodingSettingsDTO{
			Provider: v.Geocoding.Provider, NominatimEndpoint: v.Geocoding.NominatimEndpoint,
			Language: v.Geocoding.Language, UserAgent: v.Geocoding.UserAgent,
		},
		UpdatedAt: s.UpdatedAt,
	}
	if s.UpdatedBy != nil {
		u := int32(*s.UpdatedBy)
		out.UpdatedBy = &u
	}
	return out
}

// patch is the old ToServiceInput (legacy: settings_types.go:225-271).
func (d UpdateSystemSettingsDTO) patch() settings.Patch {
	var p settings.Patch
	if l := d.LLM; l != nil {
		p.LLM = &settings.LLMPatch{AgentEnabled: l.AgentEnabled, Provider: l.Provider, ModelName: l.ModelName, BaseURL: l.BaseURL, APIKey: l.APIKey}
	}
	if m := d.ML; m != nil {
		p.ML = &settings.MLPatch{
			SemanticEnabled: m.SemanticEnabled, BioCLIPEnabled: m.BioCLIPEnabled, OCREnabled: m.OCREnabled, FaceEnabled: m.FaceEnabled,
			VideoSemanticEnabled: m.VideoSemanticEnabled, VideoMaxFrames: m.VideoMaxFrames,
			VideoLongThresholdSeconds: m.VideoLongThresholdSeconds, VideoSceneThreshold: m.VideoSceneThreshold,
		}
	}
	if b := d.Backup; b != nil {
		p.Backup = &settings.BackupPatch{Enabled: b.Enabled, IntervalHours: b.IntervalHours, KeepLast: b.KeepLast}
	}
	if g := d.Geocoding; g != nil {
		p.Geocoding = &settings.GeocodingPatch{Provider: g.Provider, NominatimEndpoint: g.NominatimEndpoint, Language: g.Language, UserAgent: g.UserAgent}
	}
	return p
}

// patchSystem is the PATCH (legacy: system/settings.go:110-127). Only
// settings.ErrInvalid was a 400 in the old handler.
func patchSystem(writes Writes, c *httpapi.Call, in *UpdateSystemSettingsInput) (*SystemSettingsOutput, error) {
	if c.Principal == nil {
		return nil, problem.Refuse(problem.AboutUnauthorized, errors.New("user id not found in context"))
	}
	v, err := writes.Update(c.Deadline(wait.WriteForeground), c.Principal.User, in.Body.patch())
	// BUG(port): an unsupported provider, an incomplete agent configuration and
	// a provider the column cannot store were plain errors in the old service
	// and answered 500 (judge scenarios settings-patch-errors "unknown llm
	// provider", settings-llm-key-lifecycle "enable agent still missing key" and
	// "switch provider and new key together"); each is its own row (amendment
	// 457), the wire unchanged.
	switch {
	case err == nil:
	case errors.Is(err, settings.ErrInvalid):
		return nil, httpapi.BadRequest(err)
	case errors.Is(err, settings.ErrUnsupportedProvider):
		return nil, problem.Refuse(problem.SettingsLLMProviderUnsupported, err)
	case errors.Is(err, settings.ErrAgentIncomplete):
		return nil, problem.Refuse(problem.SettingsLLMAgentIncomplete, err)
	case errors.Is(err, settings.ErrProviderNotStored):
		return nil, problem.Refuse(problem.SettingsLLMProviderNotStored, err)
	default:
		return nil, err
	}
	return &SystemSettingsOutput{Body: systemDTO(v)}, nil
}

// validateLLM checks a draft (legacy: system/settings.go:142-147). Every
// failure, the provider's and the catalog's alike, is a 400 with no detail
// (legacy: :143-145).
func validateLLM(writes Writes, c *httpapi.Call, in *ValidateLLMSettingsInput) (*ValidateLLMSettingsOutput, error) {
	b := in.Body
	if err := writes.ValidateDraft(c.Deadline(wait.ProviderValidation), ops.Draft{
		Provider: b.Provider, ModelName: b.ModelName, BaseURL: b.BaseURL, APIKey: b.APIKey, UseStoredAPIKey: b.UseStoredAPIKey,
	}); err != nil {
		return nil, httpapi.BadRequest(err)
	}
	return &ValidateLLMSettingsOutput{Body: ValidateLLMSettingsResponseDTO{Valid: true}}, nil
}
