// Package llm is the closed set of chat-model providers and the rule a
// provider configuration must meet (INV-65). Every field comes from the stored
// settings; nothing here, or in ops, falls back to the environment.
//
// legacy: server/internal/foundation/settings/llm_provider.go, settings.go:143-181.
package llm

import "strings"

// The eight provider identifiers, as stored and as the contract publishes them.
const (
	Ark        = "ark"
	OpenAI     = "openai"
	DeepSeek   = "deepseek"
	Ollama     = "ollama"
	Claude     = "claude"
	Gemini     = "gemini"
	Qwen       = "qwen"
	OpenRouter = "openrouter"
)

// Descriptor is the server-owned contract for one provider (LLMProviderDescriptorDTO).
// BaseURLRequired false means the adapter owns a deterministic endpoint, never
// that ambient configuration may fill the field.
type Descriptor struct {
	ID              string
	APIKeyRequired  bool
	BaseURLRequired bool
}

var providers = [...]Descriptor{
	{ID: Ark, APIKeyRequired: true},
	{ID: OpenAI, APIKeyRequired: true},
	{ID: DeepSeek, APIKeyRequired: true},
	{ID: Ollama, BaseURLRequired: true},
	{ID: Claude, APIKeyRequired: true},
	{ID: Gemini, APIKeyRequired: true},
	{ID: Qwen, APIKeyRequired: true, BaseURLRequired: true},
	{ID: OpenRouter, APIKeyRequired: true},
}

// Providers returns the table in product order. It is a copy: the table is closed.
func Providers() []Descriptor {
	out := make([]Descriptor, len(providers))
	copy(out, providers[:])
	return out
}

// Normalize is the form a stored or submitted provider name is compared in.
func Normalize(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// Lookup finds a provider by raw name.
func Lookup(raw string) (Descriptor, bool) {
	id := Normalize(raw)
	for _, d := range providers {
		if d.ID == id {
			return d, true
		}
	}
	return Descriptor{}, false
}

// Supported reports whether raw names one of the eight providers.
func Supported(raw string) bool {
	_, ok := Lookup(raw)
	return ok
}
