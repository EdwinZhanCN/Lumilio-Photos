package ops

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"lumilio.dev/server/internal/llm"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

const (
	secretKey    = "provider-error-secret"
	secretPrompt = "private prompt reflected by provider"
)

func assertSanitized(t *testing.T, err error) {
	t.Helper()
	if err == nil || errors.Is(err, io.EOF) {
		t.Fatalf("err = %v, want sanitised failure", err)
	}
	if !errors.Is(err, llm.ErrProviderRequest) {
		t.Fatalf("err = %v, want ErrProviderRequest", err)
	}
	for _, bad := range []string{secretKey, secretPrompt, "Authorization", "raw body"} {
		if strings.Contains(err.Error(), bad) {
			t.Fatalf("error exposed %q: %v", bad, err)
		}
	}
}

func TestHTTPErrorBodyNotExposed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Authorization: Bearer "+secretKey+"; prompt="+secretPrompt, http.StatusUnauthorized)
	}))
	defer srv.Close()
	cfg := llm.Config{Provider: "OpenAI", APIKey: secretKey, ModelName: "fixture", BaseURL: srv.URL}
	m, err := NewChatModel(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Generate(t.Context(), []*schema.Message{schema.UserMessage(secretPrompt)})
	assertSanitized(t, err)
	assertSanitized(t, ValidateChatModel(t.Context(), cfg))
}

type failingModel struct{ err error }

func (m failingModel) Generate(context.Context, []*schema.Message, ...model.Option) (*schema.Message, error) {
	return nil, m.err
}

func (m failingModel) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	r, w := schema.Pipe[*schema.Message](1)
	w.Send(nil, m.err)
	w.Close()
	return r, nil
}

func (m failingModel) WithTools([]*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return nil, m.err
}

func TestStreamReceiveErrorSanitized(t *testing.T) {
	m := sanitizing{inner: failingModel{err: errors.New("raw body: " + secretKey + "; " + secretPrompt)}}
	stream, err := m.Stream(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	_, err = stream.Recv()
	assertSanitized(t, err)
	_, err = m.WithTools(nil)
	assertSanitized(t, err)
}

func TestCancellationPassesThrough(t *testing.T) {
	m := sanitizing{inner: failingModel{err: context.Canceled}}
	if _, err := m.Generate(t.Context(), nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	m = sanitizing{inner: failingModel{err: context.DeadlineExceeded}}
	if _, err := m.Generate(t.Context(), nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

// unsortedTool has Required lists out of order at the top level, in a nested
// object and in an array's item object: every place the OpenAI-family client
// sorts in place.
const unsortedTool = `{"name":"t","desc":"d","has_params_one_of":true,"json_schema":{
	"type":"object",
	"properties":{
		"zeta":{"type":"string"},
		"alpha":{"type":"string"},
		"inner":{"type":"object","properties":{"y":{"type":"string"},"b":{"type":"string"}},"required":["y","b"]},
		"list":{"type":"array","items":{"type":"object","properties":{"q":{"type":"string"},"c":{"type":"string"}},"required":["q","c"]}}
	},
	"required":["zeta","alpha","inner","list"]}}`

func requiredLists(t *testing.T, ti *schema.ToolInfo) [][]string {
	t.Helper()
	sc, err := ti.ToJSONSchema()
	if err != nil {
		t.Fatal(err)
	}
	inner, _ := sc.Properties.Get("inner")
	list, _ := sc.Properties.Get("list")
	return [][]string{sc.Required, inner.Required, list.Items.Required}
}

// The agent passes the ToolInfos held in its graph state to the model and
// serialises that state on interrupt or cancel while the request runs, so the
// provider must not write to them (a data race seen in internal/app).
func TestProviderDoesNotMutateCallerTools(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	m, err := NewChatModel(t.Context(), llm.Config{Provider: "OpenAI", APIKey: "k", ModelName: "fixture", BaseURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	ti := &schema.ToolInfo{}
	if err := ti.UnmarshalJSON([]byte(unsortedTool)); err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"zeta", "alpha", "inner", "list"}, {"y", "b"}, {"q", "c"}}
	check := func(step string) {
		t.Helper()
		got := requiredLists(t, ti)
		for i := range want {
			if !slices.Equal(got[i], want[i]) {
				t.Fatalf("after %s: Required = %v, want %v", step, got, want)
			}
		}
	}
	msgs := []*schema.Message{schema.UserMessage("hi")}
	tools := []*schema.ToolInfo{ti}

	_, _ = m.Generate(t.Context(), msgs, model.WithTools(tools))
	check("Generate with per-call tools")

	if stream, err := m.Stream(t.Context(), msgs, model.WithTools(tools)); err == nil {
		stream.Close()
	}
	check("Stream with per-call tools")

	bound, err := m.WithTools(tools)
	if err != nil {
		t.Fatal(err)
	}
	check("WithTools")
	if stream, err := bound.Stream(t.Context(), msgs); err == nil {
		stream.Close()
	}
	check("Stream on bound model")
}
