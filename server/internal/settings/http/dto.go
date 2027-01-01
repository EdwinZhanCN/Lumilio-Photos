package http

import (
	"time"

	"lumilio.dev/server/internal/httpapi"
)

// The DTOs, field for field and tag for tag the old server's (legacy:
// server/internal/api/system/settings_types.go).

// SystemSettingsDTO is the contract's SystemSettingsDTO.
type SystemSettingsDTO struct {
	LLM          LLMSettingsDTO          `json:"llm"`
	ML           MLSettingsDTO           `json:"ml"`
	Backup       BackupSettingsDTO       `json:"backup"`
	Geocoding    GeocodingSettingsDTO    `json:"geocoding"`
	Registration RegistrationSettingsDTO `json:"registration"`
	Tailscale    TailscaleSettingsDTO    `json:"tailscale"`
	UpdatedAt    time.Time               `json:"updated_at"`
	UpdatedBy    *int32                  `json:"updated_by,omitempty"`
}

// BackupSettingsDTO is the contract's BackupSettingsDTO.
type BackupSettingsDTO struct {
	Enabled       bool  `json:"enabled"`
	IntervalHours int32 `json:"interval_hours" example:"24"`
	KeepLast      int32 `json:"keep_last" example:"14"`
}

// RegistrationSettingsDTO is the contract's RegistrationSettingsDTO.
type RegistrationSettingsDTO struct {
	Open bool `json:"open" doc:"Whether anyone who reaches the server may register an account."`
}

// TailscaleSettingsDTO is the contract's TailscaleSettingsDTO.
type TailscaleSettingsDTO struct {
	Enabled bool `json:"enabled" doc:"Whether the server joins a tailnet and serves there over HTTPS too."`
}

// GeocodingSettingsDTO is the contract's GeocodingSettingsDTO.
type GeocodingSettingsDTO struct {
	Provider          string `json:"provider" example:"disabled" enum:"disabled,nominatim"`
	NominatimEndpoint string `json:"nominatim_endpoint" example:"https://nominatim.openstreetmap.org/reverse"`
	Language          string `json:"language" example:"en"`
	UserAgent         string `json:"user_agent" example:"Lumilio-Photos/1.0"`
}

// LLMSettingsDTO is the contract's LLMSettingsDTO. The key is never in it.
type LLMSettingsDTO struct {
	AgentEnabled       bool                                   `json:"agent_enabled"`
	Provider           string                                 `json:"provider" example:"openai"`
	ModelName          string                                 `json:"model_name" example:"gpt-4.1-mini"`
	BaseURL            string                                 `json:"base_url,omitempty" example:"https://api.openai.com/v1"`
	APIKeyConfigured   bool                                   `json:"api_key_configured"`
	SupportedProviders httpapi.List[LLMProviderDescriptorDTO] `json:"supported_providers"`
}

// LLMProviderDescriptorDTO is the contract's LLMProviderDescriptorDTO.
type LLMProviderDescriptorDTO struct {
	ID              string `json:"id" example:"openai"`
	APIKeyRequired  bool   `json:"api_key_required"`
	BaseURLRequired bool   `json:"base_url_required"`
}

// MLSettingsDTO is the contract's MLSettingsDTO.
type MLSettingsDTO struct {
	SemanticEnabled           bool    `json:"semantic_enabled"`
	BioCLIPEnabled            bool    `json:"bioclip_enabled"`
	OCREnabled                bool    `json:"ocr_enabled"`
	FaceEnabled               bool    `json:"face_enabled"`
	VideoSemanticEnabled      bool    `json:"video_semantic_enabled"`
	VideoMaxFrames            int32   `json:"video_max_frames" example:"8"`
	VideoLongThresholdSeconds int32   `json:"video_long_threshold_seconds" example:"300"`
	VideoSceneThreshold       float64 `json:"video_scene_threshold" example:"0.4"`
}

// UpdateSystemSettingsDTO is the contract's UpdateSystemSettingsDTO.
type UpdateSystemSettingsDTO struct {
	LLM          *UpdateLLMSettingsDTO          `json:"llm,omitempty"`
	ML           *UpdateMLSettingsDTO           `json:"ml,omitempty"`
	Backup       *UpdateBackupSettingsDTO       `json:"backup,omitempty"`
	Geocoding    *UpdateGeocodingSettingsDTO    `json:"geocoding,omitempty"`
	Registration *UpdateRegistrationSettingsDTO `json:"registration,omitempty"`
	Tailscale    *UpdateTailscaleSettingsDTO    `json:"tailscale,omitempty"`
}

// UpdateBackupSettingsDTO is the contract's UpdateBackupSettingsDTO.
type UpdateBackupSettingsDTO struct {
	Enabled       *bool  `json:"enabled,omitempty"`
	IntervalHours *int32 `json:"interval_hours,omitempty" minimum:"1" maximum:"720"`
	KeepLast      *int32 `json:"keep_last,omitempty" minimum:"1" maximum:"365"`
}

// UpdateRegistrationSettingsDTO is the contract's UpdateRegistrationSettingsDTO.
type UpdateRegistrationSettingsDTO struct {
	Open *bool `json:"open,omitempty"`
}

// UpdateTailscaleSettingsDTO is the contract's UpdateTailscaleSettingsDTO.
type UpdateTailscaleSettingsDTO struct {
	Enabled *bool `json:"enabled,omitempty"`
}

// UpdateGeocodingSettingsDTO is the contract's UpdateGeocodingSettingsDTO.
type UpdateGeocodingSettingsDTO struct {
	Provider          *string `json:"provider,omitempty" enum:"disabled,nominatim"`
	NominatimEndpoint *string `json:"nominatim_endpoint,omitempty"`
	Language          *string `json:"language,omitempty"`
	UserAgent         *string `json:"user_agent,omitempty"`
}

// UpdateLLMSettingsDTO is the contract's UpdateLLMSettingsDTO. APIKey is write-only.
type UpdateLLMSettingsDTO struct {
	AgentEnabled *bool   `json:"agent_enabled,omitempty"`
	Provider     *string `json:"provider,omitempty"`
	ModelName    *string `json:"model_name,omitempty"`
	BaseURL      *string `json:"base_url,omitempty"`
	APIKey       *string `json:"api_key,omitempty"`
}

// UpdateMLSettingsDTO is the contract's UpdateMLSettingsDTO.
type UpdateMLSettingsDTO struct {
	SemanticEnabled           *bool    `json:"semantic_enabled,omitempty"`
	BioCLIPEnabled            *bool    `json:"bioclip_enabled,omitempty"`
	OCREnabled                *bool    `json:"ocr_enabled,omitempty"`
	FaceEnabled               *bool    `json:"face_enabled,omitempty"`
	VideoSemanticEnabled      *bool    `json:"video_semantic_enabled,omitempty"`
	VideoMaxFrames            *int32   `json:"video_max_frames,omitempty" minimum:"1" maximum:"32"`
	VideoLongThresholdSeconds *int32   `json:"video_long_threshold_seconds,omitempty" minimum:"30" maximum:"3600"`
	VideoSceneThreshold       *float64 `json:"video_scene_threshold,omitempty" minimum:"0.05" maximum:"0.95"`
}

// ValidateLLMSettingsRequestDTO is the contract's ValidateLLMSettingsRequestDTO.
type ValidateLLMSettingsRequestDTO struct {
	Provider        string `json:"provider" minLength:"1" example:"openai"`
	ModelName       string `json:"model_name" minLength:"1" example:"gpt-4.1-mini"`
	BaseURL         string `json:"base_url,omitempty" example:"https://api.openai.com/v1"`
	APIKey          string `json:"api_key,omitempty"`
	UseStoredAPIKey bool   `json:"use_stored_api_key,omitempty"`
}

// ValidateLLMSettingsResponseDTO is the contract's ValidateLLMSettingsResponseDTO.
type ValidateLLMSettingsResponseDTO struct {
	Valid bool `json:"valid"`
}

// RuntimeInfoDTO is the contract's RuntimeInfoDTO.
type RuntimeInfoDTO struct {
	Environment                   string `json:"environment" example:"production"`
	ServerListen                  string `json:"server_listen" example:"0.0.0.0:6680"`
	PasskeyEnabled                bool   `json:"passkey_enabled" example:"true"`
	LogLevel                      string `json:"log_level" example:"info"`
	StorageLocation               string `json:"storage_location" example:"/data/storage"`
	HardwareAccel                 string `json:"hardware_accel" example:"none"`
	RepositoryScanIntervalSeconds int    `json:"repository_scan_interval_seconds" example:"300"`
	LumenDiscoveryEnabled         bool   `json:"lumen_discovery_enabled" example:"true"`
}
