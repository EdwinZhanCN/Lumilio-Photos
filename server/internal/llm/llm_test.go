package llm

import (
	"errors"
	"strings"
	"testing"
	"testing/quick"
)

func TestProvidersClosedTable(t *testing.T) {
	want := []Descriptor{
		{"ark", true, false}, {"openai", true, false}, {"deepseek", true, false},
		{"ollama", false, true}, {"claude", true, false}, {"gemini", true, false},
		{"qwen", true, true}, {"openrouter", true, false},
	}
	got := Providers()
	if len(got) != len(want) {
		t.Fatalf("len = %d", len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	got[0].ID = "x"
	if Providers()[0].ID != "ark" {
		t.Fatal("Providers is not a copy")
	}
}

func TestLookupNormalises(t *testing.T) {
	for _, raw := range []string{"OpenAI", "  openai\t", "OPENAI"} {
		d, ok := Lookup(raw)
		if !ok || d.ID != OpenAI {
			t.Errorf("Lookup(%q) = %+v, %v", raw, d, ok)
		}
	}
	for _, raw := range []string{"", "gpt", "open ai"} {
		if Supported(raw) {
			t.Errorf("Supported(%q)", raw)
		}
	}
}

func TestValidateCells(t *testing.T) {
	cases := []struct {
		name string
		c    Config
		want string
		kind Missing
	}{
		{"no provider", Config{}, "llm provider is required", MissingProvider},
		{"blank provider", Config{Provider: "  "}, "llm provider is required", MissingProvider},
		{"unknown", Config{Provider: " Foo ", ModelName: "m"}, `unsupported llm provider "foo"`, UnsupportedProvider},
		{"model first", Config{Provider: "qwen"}, "llm model name is required", MissingModel},
		{"blank model", Config{Provider: "openai", ModelName: " ", APIKey: "k"}, "llm model name is required", MissingModel},
		{"ollama url", Config{Provider: "ollama", ModelName: "m"}, "ollama base URL is required", MissingBaseURL},
		{"qwen url before key", Config{Provider: "qwen", ModelName: "m"}, "qwen base URL is required", MissingBaseURL},
		{"qwen key", Config{Provider: "qwen", ModelName: "m", BaseURL: "u"}, `llm API key is required for provider "qwen"`, MissingAPIKey},
		{"openai key", Config{Provider: "OpenAI", ModelName: "m", APIKey: " "}, `llm API key is required for provider "openai"`, MissingAPIKey},
	}
	for _, tc := range cases {
		err := tc.c.Validate()
		var ce *ConfigError
		if !errors.As(err, &ce) || ce.Kind != tc.kind || err.Error() != tc.want {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if tc.c.Configured() {
			t.Errorf("%s: Configured", tc.name)
		}
	}
	ok := []Config{
		{Provider: "ollama", ModelName: "m", BaseURL: "http://h"},
		{Provider: "claude", ModelName: "m", APIKey: "k"},
		{Provider: "qwen", ModelName: "m", APIKey: "k", BaseURL: "u"},
	}
	for _, c := range ok {
		if err := c.Validate(); err != nil || !c.Configured() {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

// Property: a configuration is valid exactly when the descriptor's
// requirements are met by non-blank fields.
func TestValidateProperty(t *testing.T) {
	provs := append(Providers(), Descriptor{ID: "none"})
	f := func(pi uint8, model, key, url string) bool {
		d := provs[int(pi)%len(provs)]
		c := Config{Provider: strings.ToUpper(d.ID), ModelName: model, APIKey: key, BaseURL: url}
		want := d.ID != "none" && strings.TrimSpace(model) != "" &&
			(!d.APIKeyRequired || strings.TrimSpace(key) != "") &&
			(!d.BaseURLRequired || strings.TrimSpace(url) != "")
		return (c.Validate() == nil) == want
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}

const secret = "sk-secret-key"

var (
	errCanceled = errors.New("canceled")
	errDeadline = errors.New("deadline")
)

// Property: whatever the provider error says, the sanitised error shows none of it.
func TestSanitizeLeaksNothing(t *testing.T) {
	f := func(body string) bool {
		raw := errors.New("Authorization: Bearer " + secret + " " + body)
		got := Sanitize("generate", raw)
		return errors.Is(got, ErrProviderRequest) &&
			got.Error() == "llm provider request failed during generate" &&
			!errors.Is(got, raw) && errors.Unwrap(errors.Unwrap(got)) == nil
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSanitizeCases(t *testing.T) {
	if Sanitize("x", nil) != nil {
		t.Fatal("nil")
	}
	wrapped := errors.Join(errors.New("body "+secret), errCanceled)
	if got := Sanitize("x", wrapped, errCanceled, errDeadline); !errors.Is(got, errCanceled) || got.Error() != "canceled" {
		t.Fatalf("canceled = %v", got)
	}
	if got := Sanitize("x", errDeadline, errCanceled, errDeadline); !errors.Is(got, errDeadline) || got.Error() != "deadline" {
		t.Fatalf("deadline = %v", got)
	}
	if got := Sanitize("stream receive", wrapped); strings.Contains(got.Error(), secret) || !errors.Is(got, ErrProviderRequest) {
		t.Fatalf("unkept = %v", got)
	}
}
