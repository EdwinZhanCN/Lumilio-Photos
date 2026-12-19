// Package ops builds the chat models of the eight providers from a stored
// llm.Config and passes every provider error through llm.Sanitize (INV-65).
//
// legacy: server/internal/llm/chat_model.go, provider_error.go.
package ops

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"lumilio.dev/server/internal/llm"

	"github.com/cloudwego/eino-ext/components/model/ark"
	"github.com/cloudwego/eino-ext/components/model/claude"
	"github.com/cloudwego/eino-ext/components/model/deepseek"
	"github.com/cloudwego/eino-ext/components/model/gemini"
	"github.com/cloudwego/eino-ext/components/model/ollama"
	"github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino-ext/components/model/openrouter"
	"github.com/cloudwego/eino-ext/components/model/qwen"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"google.golang.org/genai"
)

const (
	claudeMaxTokens = 4096

	// The fixed endpoints of the two SDKs that read a base URL from the
	// environment when none is passed (ANTHROPIC_BASE_URL,
	// GOOGLE_GEMINI_BASE_URL). Passing one always keeps INV-65: the endpoint is
	// the stored value or this constant, never the environment.
	claudeDefaultBaseURL = "https://api.anthropic.com"
	geminiDefaultBaseURL = "https://generativelanguage.googleapis.com/"
)

func claudeConfig(apiKey, modelName, baseURL string) *claude.Config {
	if baseURL == "" {
		baseURL = claudeDefaultBaseURL
	}
	return &claude.Config{APIKey: apiKey, Model: modelName, BaseURL: &baseURL, MaxTokens: claudeMaxTokens}
}

func geminiClientConfig(apiKey, baseURL string) *genai.ClientConfig {
	if baseURL == "" {
		baseURL = geminiDefaultBaseURL
	}
	return &genai.ClientConfig{
		APIKey:      apiKey,
		Backend:     genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{BaseURL: baseURL},
	}
}

var (
	_ model.ToolCallingChatModel = (*ark.ChatModel)(nil)
	_ model.ToolCallingChatModel = (*openai.ChatModel)(nil)
	_ model.ToolCallingChatModel = (*deepseek.ChatModel)(nil)
	_ model.ToolCallingChatModel = (*ollama.ChatModel)(nil)
	_ model.ToolCallingChatModel = (*claude.ChatModel)(nil)
	_ model.ToolCallingChatModel = (*gemini.ChatModel)(nil)
	_ model.ToolCallingChatModel = (*qwen.ChatModel)(nil)
	_ model.ToolCallingChatModel = (*openrouter.ChatModel)(nil)
)

// NewChatModel validates cfg, then builds the provider's model. Validation
// comes first: several SDKs accept ambient credentials when a key is empty,
// and Lumilio's credentials are stored settings only. Every error of the
// returned model is sanitised.
//
// TODO(port): the old server could wrap the model in an audit log of prompts
// (a file path given by the host as a single-run operator control). Writing
// that file needs a file operation and the wall clock outside infrastructure
// (rules fs-edge, clock); nothing in the design decides where it lives, so it
// is not ported.
func NewChatModel(ctx context.Context, cfg llm.Config) (model.ToolCallingChatModel, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	inner, err := newProviderChatModel(ctx, cfg)
	if err != nil {
		return nil, sanitize("construct", err)
	}
	return sanitizing{inner: inner}, nil
}

func newProviderChatModel(ctx context.Context, cfg llm.Config) (model.ToolCallingChatModel, error) {
	modelName := strings.TrimSpace(cfg.ModelName)
	baseURL := strings.TrimSpace(cfg.BaseURL)
	apiKey := strings.TrimSpace(cfg.APIKey)

	switch cfg.EffectiveProvider() {
	case llm.OpenAI:
		return openai.NewChatModel(ctx, &openai.ChatModelConfig{APIKey: apiKey, Model: modelName, BaseURL: baseURL})
	case llm.DeepSeek:
		return deepseek.NewChatModel(ctx, &deepseek.ChatModelConfig{APIKey: apiKey, Model: modelName, BaseURL: baseURL})
	case llm.Ark:
		return ark.NewChatModel(ctx, &ark.ChatModelConfig{APIKey: apiKey, Model: modelName, BaseURL: baseURL})
	case llm.Ollama:
		return ollama.NewChatModel(ctx, &ollama.ChatModelConfig{BaseURL: baseURL, Model: modelName})
	case llm.Claude:
		return claude.NewChatModel(ctx, claudeConfig(apiKey, modelName, baseURL))
	case llm.Gemini:
		client, err := genai.NewClient(ctx, geminiClientConfig(apiKey, baseURL))
		if err != nil {
			return nil, err
		}
		return gemini.NewChatModel(ctx, &gemini.Config{Client: client, Model: modelName})
	case llm.Qwen:
		return qwen.NewChatModel(ctx, &qwen.ChatModelConfig{APIKey: apiKey, Model: modelName, BaseURL: baseURL})
	case llm.OpenRouter:
		return openrouter.NewChatModel(ctx, &openrouter.Config{APIKey: apiKey, Model: modelName, BaseURL: baseURL})
	default:
		return nil, errors.New("unsupported or missing llm provider")
	}
}

// ValidateChatModel checks the configuration and then asks the provider for
// one reply, which is what the old draft validation did. The provider's error
// is sanitised.
func ValidateChatModel(ctx context.Context, cfg llm.Config) error {
	m, err := NewChatModel(ctx, cfg)
	if err != nil {
		return err
	}
	_, err = m.Generate(ctx, []*schema.Message{
		schema.SystemMessage("Reply with OK only."),
		schema.UserMessage("OK"),
	})
	return err
}

func sanitize(op string, err error) error {
	return llm.Sanitize(op, err, context.Canceled, context.DeadlineExceeded)
}

// sanitizing passes every provider error through llm.Sanitize.
type sanitizing struct{ inner model.ToolCallingChatModel }

func (m sanitizing) GetType() string {
	if typed, ok := m.inner.(interface{ GetType() string }); ok {
		return typed.GetType()
	}
	return ""
}

func (m sanitizing) Generate(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	opts, err := ownToolsOption(opts)
	if err != nil {
		return nil, sanitize("generate", err)
	}
	msg, err := m.inner.Generate(ctx, in, opts...)
	return msg, sanitize("generate", err)
}

func (m sanitizing) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	opts, err := ownToolsOption(opts)
	if err != nil {
		return nil, sanitize("stream", err)
	}
	stream, err := m.inner.Stream(ctx, in, opts...)
	if err != nil {
		return nil, sanitize("stream", err)
	}
	if stream == nil {
		return nil, llm.Sanitize("stream", errors.New("nil stream"))
	}
	return schema.StreamReaderWithConvert(stream,
		func(msg *schema.Message) (*schema.Message, error) { return msg, nil },
		schema.WithErrWrapper(func(err error) error { return sanitize("stream receive", err) })), nil
}

func (m sanitizing) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	own, err := ownTools(tools)
	if err != nil {
		return nil, sanitize("bind tools", err)
	}
	bound, err := m.inner.WithTools(own)
	if err != nil {
		return nil, sanitize("bind tools", err)
	}
	return sanitizing{inner: bound}, nil
}

// ownTools gives the provider a deep copy of the tool infos, so whatever it
// rewrites in place stays its own. The OpenAI-family client (openai, deepseek,
// qwen, openrouter) sorts every object schema's Required list in place on each
// request, while the agent keeps the same ToolInfo values in its graph state
// and serialises that state on interrupt or cancel, concurrently with the
// request. The copy is the JSON form eino itself uses to copy that state.
func ownTools(tools []*schema.ToolInfo) ([]*schema.ToolInfo, error) {
	if tools == nil {
		return nil, nil
	}
	data, err := json.Marshal(tools)
	if err != nil {
		return nil, err
	}
	own := make([]*schema.ToolInfo, 0, len(tools))
	if err := json.Unmarshal(data, &own); err != nil {
		return nil, err
	}
	return own, nil
}

// ownToolsOption replaces the per-call tools (model.WithTools, which the agent
// passes on every turn from its state) with the provider's own copy. A later
// option overrides an earlier one, so appending is enough.
func ownToolsOption(opts []model.Option) ([]model.Option, error) {
	tools := model.GetCommonOptions(nil, opts...).Tools
	if tools == nil {
		return opts, nil
	}
	own, err := ownTools(tools)
	if err != nil {
		return nil, err
	}
	return append(slices.Clip(opts), model.WithTools(own)), nil
}
