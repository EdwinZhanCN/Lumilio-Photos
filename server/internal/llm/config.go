package llm

import (
	"fmt"
	"strings"
)

// Config is the effective LLM setting, including the plaintext key needed to
// build a chat model. Callers that only report state use Configured.
type Config struct {
	AgentEnabled bool
	Provider     string
	APIKey       string
	ModelName    string
	BaseURL      string
}

// Missing names what a configuration lacks.
type Missing int

const (
	MissingProvider Missing = iota + 1
	UnsupportedProvider
	MissingModel
	MissingBaseURL
	MissingAPIKey
)

// ConfigError is a refusal of Validate. Its text is the old server's.
type ConfigError struct {
	Kind     Missing
	Provider string // normalised
}

func (e *ConfigError) Error() string {
	switch e.Kind {
	case MissingProvider:
		return "llm provider is required"
	case UnsupportedProvider:
		return fmt.Sprintf("unsupported llm provider %q", e.Provider)
	case MissingModel:
		return "llm model name is required"
	case MissingBaseURL:
		return fmt.Sprintf("%s base URL is required", e.Provider)
	case MissingAPIKey:
		return fmt.Sprintf("llm API key is required for provider %q", e.Provider)
	}
	return "invalid llm configuration"
}

// EffectiveProvider is the normalised provider name.
func (c Config) EffectiveProvider() string { return Normalize(c.Provider) }

// Validate applies the rule in the old order: provider, model, base URL, key.
// Whitespace-only values count as empty.
func (c Config) Validate() error {
	p := c.EffectiveProvider()
	d, ok := Lookup(p)
	if !ok {
		if p == "" {
			return &ConfigError{Kind: MissingProvider}
		}
		return &ConfigError{Kind: UnsupportedProvider, Provider: p}
	}
	if strings.TrimSpace(c.ModelName) == "" {
		return &ConfigError{Kind: MissingModel, Provider: p}
	}
	if d.BaseURLRequired && strings.TrimSpace(c.BaseURL) == "" {
		return &ConfigError{Kind: MissingBaseURL, Provider: p}
	}
	if d.APIKeyRequired && strings.TrimSpace(c.APIKey) == "" {
		return &ConfigError{Kind: MissingAPIKey, Provider: p}
	}
	return nil
}

// Configured reports whether Validate holds.
func (c Config) Configured() bool { return c.Validate() == nil }
