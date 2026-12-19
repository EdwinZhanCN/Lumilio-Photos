// Package settings is the domain of the system settings: the LLM, ML and
// backup blocks the administrator changes at run time, the rules a PATCH
// applies to them (clamps, the credential bound to a provider, the agent
// switch) and the read-only runtime info. The geocoding block is the place
// unit's aggregate (amendment 408); a PATCH of it passes through Apply as a
// candidate and is written by place/store.
//
// legacy: server/internal/system/settings.go, server/internal/foundation/settings/settings.go.
package settings

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/llm"
	"lumilio.dev/server/internal/place"
)

// Errors of a PATCH. ErrInvalid is the old ErrInvalidSettings and is answered
// 400. The other three were plain errors of the old service, answered 500: the
// old handler mapped only ErrInvalidSettings (system/settings.go:233-236,
// :344-353, :359, :450; api/system/settings.go:120-126). Each is its own
// BUG(port) row (amendment 457): settings/llm-provider-unsupported,
// settings/llm-agent-incomplete, settings/llm-provider-not-stored.
var (
	ErrInvalid             = errors.New("invalid system settings")
	ErrUnsupportedProvider = errors.New("unsupported llm provider")
	ErrAgentIncomplete     = errors.New("cannot enable Lumilio Agent until an explicit provider, model, and credential have been configured")
	ErrProviderNotStored   = errors.New("llm provider is not one the settings can store")
)

// StoredProviders are the providers the settings column accepts, as the old
// baseline's CHECK did (000001_storage_baseline.up.sql:1300); llm.Providers
// (eight) is what is reported and validated (DESIGN 14, INV-65).
var StoredProviders = []string{llm.Ark, llm.OpenAI, llm.DeepSeek, llm.Ollama}

// CheckStoredProvider is nil for the empty provider and the four stored ones,
// else ErrProviderNotStored wrapped with the provider.
func CheckStoredProvider(p string) error {
	if p == "" || slices.Contains(StoredProviders, p) {
		return nil
	}
	return fmt.Errorf("%w: %q", ErrProviderNotStored, p)
}

// The clamps of the ML and backup knobs (legacy: UpdateSystemSettings). The
// contract's bounds are the same, so a request that reaches Apply is in them;
// the clamp is the old service's own guard.
const (
	MinVideoMaxFrames            = 1
	MaxVideoMaxFrames            = 32
	MinVideoLongThresholdSeconds = 30
	MaxVideoLongThresholdSeconds = 3600
	MinVideoSceneThreshold       = 0.05
	MaxVideoSceneThreshold       = 0.95
	MinBackupIntervalHours       = 1
	MaxBackupIntervalHours       = 24 * 30
	MinBackupKeepLast            = 1
	MaxBackupKeepLast            = 365
)

// Sampling defaults of the video knobs.
const (
	DefaultVideoMaxFrames            = 8
	DefaultVideoLongThresholdSeconds = 300
	DefaultVideoSceneThreshold       = 0.4
)

// LLM is the stored LLM block. The key itself is never part of it.
type LLM struct {
	AgentEnabled  bool
	Provider      string // normalised; "" when unset
	ModelName     string
	BaseURL       string
	KeyConfigured bool
}

// Config is the LLM block as a configuration an llm check can judge. A
// configured key is stood for by a placeholder: only its presence is known.
func (l LLM) Config() llm.Config {
	c := llm.Config{AgentEnabled: l.AgentEnabled, Provider: l.Provider, ModelName: l.ModelName, BaseURL: l.BaseURL}
	if l.KeyConfigured {
		c.APIKey = "configured"
	}
	return c
}

// Configured reports whether provider, model, base URL and credential meet the
// provider's rule (legacy: LLMSettings.IsConfigured).
func (l LLM) Configured() bool { return l.Config().Configured() }

// ML is the ML toggles and the video sampling knobs.
type ML struct {
	SemanticEnabled           bool
	BioCLIPEnabled            bool
	OCREnabled                bool
	FaceEnabled               bool
	VideoSemanticEnabled      bool
	VideoMaxFrames            int32
	VideoLongThresholdSeconds int32
	VideoSceneThreshold       float64
}

// HasManualTasksEnabled is true when any ML task can run (legacy:
// ML.HasManualTasksEnabled; the video term is implied by SemanticEnabled).
func (c ML) HasManualTasksEnabled() bool {
	return c.SemanticEnabled || c.BioCLIPEnabled || c.OCREnabled || c.FaceEnabled
}

// EffectiveVideoMaxFrames is a positive frame cap, the default when unset.
func (c ML) EffectiveVideoMaxFrames() int {
	if c.VideoMaxFrames <= 0 {
		return DefaultVideoMaxFrames
	}
	return int(c.VideoMaxFrames)
}

// EffectiveVideoLongThresholdSeconds is the short/long sampling boundary.
func (c ML) EffectiveVideoLongThresholdSeconds() int {
	if c.VideoLongThresholdSeconds <= 0 {
		return DefaultVideoLongThresholdSeconds
	}
	return int(c.VideoLongThresholdSeconds)
}

// EffectiveVideoSceneThreshold is the scene-change threshold, the default
// outside (0, 1).
func (c ML) EffectiveVideoSceneThreshold() float64 {
	if c.VideoSceneThreshold <= 0 || c.VideoSceneThreshold >= 1 {
		return DefaultVideoSceneThreshold
	}
	return c.VideoSceneThreshold
}

// Backup is the run-time backup schedule.
type Backup struct {
	Enabled       bool
	IntervalHours int32
	KeepLast      int32
}

// Settings is the stored system settings other than geocoding.
type Settings struct {
	LLM       LLM
	ML        ML
	Backup    Backup
	UpdatedAt time.Time
	UpdatedBy *owner.UserID
}

// Seed is the fresh state (DESIGN 4.1, amendment 457; there is no default by
// environment). It is what a catalog that has never been patched holds: the column
// defaults of the old baseline's seeded row (every ML toggle off whatever the
// environment, backups on, every 24 hours, keeping 14, updated at the epoch).
func Seed() Settings {
	return Settings{
		ML: ML{
			VideoMaxFrames:            DefaultVideoMaxFrames,
			VideoLongThresholdSeconds: DefaultVideoLongThresholdSeconds,
			VideoSceneThreshold:       DefaultVideoSceneThreshold,
		},
		Backup:    Backup{Enabled: true, IntervalHours: 24, KeepLast: 14},
		UpdatedAt: time.Unix(0, 0).UTC(),
	}
}

// Patch is the body of a PATCH: every field absent is left as it is.
type Patch struct {
	LLM       *LLMPatch
	ML        *MLPatch
	Backup    *BackupPatch
	Geocoding *GeocodingPatch
}

// LLMPatch is the llm block of a PATCH.
type LLMPatch struct {
	AgentEnabled *bool
	Provider     *string
	ModelName    *string
	BaseURL      *string
	APIKey       *string
}

// MLPatch is the ml block of a PATCH.
type MLPatch struct {
	SemanticEnabled           *bool
	BioCLIPEnabled            *bool
	OCREnabled                *bool
	FaceEnabled               *bool
	VideoSemanticEnabled      *bool
	VideoMaxFrames            *int32
	VideoLongThresholdSeconds *int32
	VideoSceneThreshold       *float64
}

// BackupPatch is the backup block of a PATCH.
type BackupPatch struct {
	Enabled       *bool
	IntervalHours *int32
	KeepLast      *int32
}

// GeocodingPatch is the geocoding block of a PATCH.
type GeocodingPatch struct {
	Provider          *string
	NominatimEndpoint *string
	Language          *string
	UserAgent         *string
}

// KeyAction is what a PATCH does to the stored credential.
type KeyAction uint8

const (
	// KeyKeep leaves the stored ciphertext as it is.
	KeyKeep KeyAction = iota
	// KeyClear removes it and the configured flag.
	KeyClear
	// KeySet replaces it with Result.NewKey, sealed by the caller.
	KeySet
)

// Result is what Apply decided.
type Result struct {
	Settings Settings
	Key      KeyAction
	// NewKey is the trimmed plaintext when Key is KeySet.
	NewKey string
	// Geocoding is the normalised candidate and GeocodingChanged says it differs from the stored one.
	Geocoding        place.Geocoding
	GeocodingChanged bool
}

// normalizeStored is the stored form of a provider: normalised, "" when it is
// not one of the eight (legacy: normalizeStoredLLMProvider).
func normalizeStored(raw string) string {
	p := llm.Normalize(raw)
	if !llm.Supported(p) {
		return ""
	}
	return p
}

func clampInt32(v, lo, hi int32) int32 { return min(max(v, lo), hi) }

func clampFloat(v, lo, hi float64) float64 { return min(max(v, lo), hi) }

// patchProvider is the provider a patch names, normalised, or
// ErrUnsupportedProvider for one that is neither "none" nor a supported
// provider (legacy: system/settings.go:232-236).
func patchProvider(given string) (string, error) {
	raw := llm.Normalize(given)
	if raw != "none" && !llm.Supported(raw) {
		return "", fmt.Errorf("%w %q", ErrUnsupportedProvider, raw)
	}
	return raw, nil
}

// CheckProvider is Apply's first refusal alone: the provider the patch names
// is unsupported. It reads no stored value, so a caller may ask it before
// anything that has a side effect the refusal must not leave, as the old PATCH
// refused the provider before it sealed the key (legacy:
// system/settings.go:232-236 before :253-265).
func CheckProvider(p Patch) error {
	if p.LLM == nil || p.LLM.Provider == nil {
		return nil
	}
	_, err := patchProvider(*p.LLM.Provider)
	return err
}

// Apply is the old UpdateSystemSettings without its storage: the current
// settings and geocoding aggregate and a patch give the next ones, or a
// refusal that changes nothing. The order of the old function holds, and it
// decides which refusal a patch with several faults meets: the llm block (an
// unsupported provider), then ml and backup (clamped, never refused), then the
// geocoding candidate (ErrInvalid), then the agent switch (ErrAgentIncomplete).
//
// A provider that differs from the stored one drops the credential unless the
// same patch sets one; a blank key clears it; no provider at all clears the
// agent, model, base URL and key.
func Apply(cur Settings, geo place.Geocoding, p Patch, now time.Time, by *owner.UserID) (Result, error) {
	next := cur
	next.LLM.Provider = normalizeStored(cur.LLM.Provider)
	next.LLM.ModelName = strings.TrimSpace(cur.LLM.ModelName)
	next.LLM.BaseURL = strings.TrimSpace(cur.LLM.BaseURL)
	res := Result{Key: KeyKeep}

	if l := p.LLM; l != nil {
		if l.AgentEnabled != nil {
			next.LLM.AgentEnabled = *l.AgentEnabled
		}
		if l.Provider != nil {
			raw, err := patchProvider(*l.Provider)
			if err != nil {
				return Result{}, err
			}
			previous := next.LLM.Provider
			next.LLM.Provider = normalizeStored(raw)
			if next.LLM.Provider != previous && l.APIKey == nil {
				res.Key = KeyClear
				next.LLM.KeyConfigured = false
			}
		}
		if l.ModelName != nil {
			next.LLM.ModelName = strings.TrimSpace(*l.ModelName)
		}
		if l.BaseURL != nil {
			next.LLM.BaseURL = strings.TrimSpace(*l.BaseURL)
		}
		if l.APIKey != nil {
			if key := strings.TrimSpace(*l.APIKey); key == "" {
				res.Key = KeyClear
				next.LLM.KeyConfigured = false
			} else {
				res.Key, res.NewKey = KeySet, key
				next.LLM.KeyConfigured = true
			}
		}
		if next.LLM.Provider == "" {
			next.LLM = LLM{}
			res.Key, res.NewKey = KeyClear, ""
		}
	}

	if m := p.ML; m != nil {
		set := func(dst *bool, v *bool) {
			if v != nil {
				*dst = *v
			}
		}
		set(&next.ML.SemanticEnabled, m.SemanticEnabled)
		set(&next.ML.BioCLIPEnabled, m.BioCLIPEnabled)
		set(&next.ML.OCREnabled, m.OCREnabled)
		set(&next.ML.FaceEnabled, m.FaceEnabled)
		set(&next.ML.VideoSemanticEnabled, m.VideoSemanticEnabled)
		if m.VideoMaxFrames != nil {
			next.ML.VideoMaxFrames = clampInt32(*m.VideoMaxFrames, MinVideoMaxFrames, MaxVideoMaxFrames)
		}
		if m.VideoLongThresholdSeconds != nil {
			next.ML.VideoLongThresholdSeconds = clampInt32(*m.VideoLongThresholdSeconds, MinVideoLongThresholdSeconds, MaxVideoLongThresholdSeconds)
		}
		if m.VideoSceneThreshold != nil {
			next.ML.VideoSceneThreshold = clampFloat(*m.VideoSceneThreshold, MinVideoSceneThreshold, MaxVideoSceneThreshold)
		}
	}

	if b := p.Backup; b != nil {
		if b.Enabled != nil {
			next.Backup.Enabled = *b.Enabled
		}
		if b.IntervalHours != nil {
			next.Backup.IntervalHours = clampInt32(*b.IntervalHours, MinBackupIntervalHours, MaxBackupIntervalHours)
		}
		if b.KeepLast != nil {
			next.Backup.KeepLast = clampInt32(*b.KeepLast, MinBackupKeepLast, MaxBackupKeepLast)
		}
	}

	res.Geocoding = geo
	if g := p.Geocoding; g != nil {
		cand := geo
		if g.Provider != nil {
			cand.Provider = *g.Provider
		}
		if g.NominatimEndpoint != nil {
			cand.NominatimEndpoint = *g.NominatimEndpoint
		}
		if g.Language != nil {
			cand.Language = *g.Language
		}
		if g.UserAgent != nil {
			cand.UserAgent = *g.UserAgent
		}
		norm, err := cand.Normalize()
		if err != nil {
			return Result{}, fmt.Errorf("%w: %w", ErrInvalid, err)
		}
		res.Geocoding = norm
		res.GeocodingChanged = norm != geo
	}

	if next.LLM.AgentEnabled && !next.LLM.Configured() {
		return Result{}, ErrAgentIncomplete
	}

	next.UpdatedAt = now
	next.UpdatedBy = by
	res.Settings = next
	return res, nil
}

// DraftKeyBelongs is the rule of a draft that asks for the stored key: it
// belongs to the draft's provider and exists (legacy: ValidateLLMDraft).
func DraftKeyBelongs(storedProvider, draftProvider string, hasKey bool) bool {
	return hasKey && llm.Normalize(storedProvider) == llm.Normalize(draftProvider)
}

// ErrDraftKey is the refusal of a stored key that is not the draft provider's.
var ErrDraftKey = errors.New("the stored API key does not belong to the selected provider")

// Certificate is the TLS certificate state of a managed transport.
type Certificate struct {
	Hostname      string
	Status        string
	ExpiresAt     *time.Time
	LastManagedAt *time.Time
}

// RuntimeInfo is the read-only snapshot of the runtime-immutable
// configuration.
type RuntimeInfo struct {
	Environment                   string
	ServerListen                  string
	TLSMode                       string
	PasskeyEnabled                bool
	LogLevel                      string
	StorageLocation               string
	HardwareAccel                 string
	RepositoryScanIntervalSeconds int
	LumenDiscoveryEnabled         bool
	// ACMECertificateStatus before the transport reports one: "initializing"
	// in acme mode, "not_applicable" otherwise.
	Certificate Certificate
}

// WithCertificate is the info with the transport's certificate state.
func (r RuntimeInfo) WithCertificate(c Certificate) RuntimeInfo {
	r.Certificate = c
	return r
}
