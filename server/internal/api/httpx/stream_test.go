package httpx

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"server/internal/api/problem"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/gin-gonic/gin"
)

type streamInput struct {
	Missing bool `query:"missing"`
}

func registerStream(api huma.API) {
	content := bytes.Repeat([]byte("0123456789"), 10)
	Register(api, Operation{
		Method: http.MethodGet, Path: "/files/{name}", Success: "The file",
		Stream:    []string{"text/plain"},
		Responses: []Response{{Status: http.StatusTemporaryRedirect, Description: "Pinned"}},
		Problems:  []Problem{{Status: http.StatusNotFound, Description: "No such file"}},
	}, func(ctx context.Context, input *streamInput) (*huma.StreamResponse, error) {
		if input.Missing {
			return nil, Fail(ctx, problem.About(http.StatusNotFound, errors.New("no such file")))
		}
		return Stream(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			http.ServeContent(w, r, "file.txt", time.Unix(0, 0), bytes.NewReader(content))
		}), nil
	})
}

// A streamed operation writes its own response with the request's Range
// header honoured, both behind the gin engine and under humatest, and a
// failure before the stream is still its Problem.
func TestStreamServesRangesWithTheRequestAndWriter(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	registerStream(NewAPI(engine, Middleware{}))
	_, testAPI := humatest.New(t, Config())
	registerStream(testAPI)

	serve := map[string]func(rangeHeader string, query string) *httptest.ResponseRecorder{
		"gin": func(rangeHeader, query string) *httptest.ResponseRecorder {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/files/a"+query, nil)
			request.Header.Set("Range", rangeHeader)
			engine.ServeHTTP(recorder, request)
			return recorder
		},
		"humatest": func(rangeHeader, query string) *httptest.ResponseRecorder {
			return testAPI.Get("/files/a"+query, "Range: "+rangeHeader)
		},
	}
	for name, get := range serve {
		t.Run(name, func(t *testing.T) {
			partial := get("bytes=10-19", "")
			if partial.Code != http.StatusPartialContent || partial.Body.String() != "0123456789" ||
				partial.Header().Get("Content-Range") != "bytes 10-19/100" || partial.Header().Get("Content-Type") != "text/plain" {
				t.Fatalf("range = %d %q %v", partial.Code, partial.Body.String(), partial.Header())
			}
			missing := get("bytes=0-", "?missing=true")
			if missing.Code != http.StatusNotFound || missing.Header().Get("Content-Type") != "application/problem+json" {
				t.Fatalf("missing = %d %v", missing.Code, missing.Header())
			}
		})
	}
}

func TestStreamOperationsDocumentTheirBodyAndExtraResponses(t *testing.T) {
	api := NewSpecAPI()
	registerStream(api)
	responses := api.OpenAPI().Paths["/files/{name}"].Get.Responses
	ok := responses["200"]
	if ok == nil || ok.Description != "The file" || ok.Content["text/plain"] == nil ||
		ok.Content["text/plain"].Schema.Type != huma.TypeString || ok.Content["text/plain"].Schema.Format != "binary" {
		t.Fatalf("200 = %+v", ok)
	}
	if redirect := responses["307"]; redirect == nil || redirect.Description != "Pinned" || redirect.Content != nil {
		t.Fatalf("307 = %+v", redirect)
	}
}

type acceptedBody struct {
	ID string `json:"id"`
}

// A JSON stream reaches the client, flushed, before its follow-up runs, and
// documents its body as the value's schema.
func TestJSONStreamFlushesTheAnswerBeforeItActs(t *testing.T) {
	register := func(api huma.API, after func()) {
		Register(api, Operation{
			Method: http.MethodPost, Path: "/restores", Status: http.StatusAccepted, Success: "Accepted",
			StreamJSON: acceptedBody{},
		}, func(context.Context, *struct{}) (*huma.StreamResponse, error) {
			return JSONStream(http.StatusAccepted, acceptedBody{ID: "op-1"}, after), nil
		})
	}
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	recorder := httptest.NewRecorder()
	var seen string
	register(NewAPI(engine, Middleware{}), func() {
		if !recorder.Flushed {
			t.Error("the answer was not flushed before the follow-up ran")
		}
		seen = recorder.Body.String()
	})
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/restores", nil))
	if recorder.Code != http.StatusAccepted || recorder.Header().Get("Content-Type") != "application/json" || seen != `{"id":"op-1"}` {
		t.Fatalf("restore = %d %v, follow-up saw %q", recorder.Code, recorder.Header(), seen)
	}

	spec := NewSpecAPI()
	register(spec, func() {})
	accepted := spec.OpenAPI().Paths["/restores"].Post.Responses["202"]
	if accepted == nil || accepted.Description != "Accepted" || accepted.Content["application/json"] == nil ||
		accepted.Content["application/json"].Schema.Ref != "#/components/schemas/AcceptedBody" {
		t.Fatalf("202 = %+v", accepted)
	}
}

type humaContext = huma.Context

// rawContext reaches a request and writer the way Huma's test adapter does.
type rawContext struct {
	humaContext
	r *http.Request
	w http.ResponseWriter
}

func (c rawContext) Context() context.Context { return c.r.Context() }

func (c rawContext) Unwrap() (*http.Request, http.ResponseWriter) { return c.r, c.w }

// An event stream writes each event as one flushed frame with its options'
// headers, and a writer that cannot flush runs Unsupported before the 500.
func TestEventStreamOptionsAddHeadersAndReleaseUnsupportedStreams(t *testing.T) {
	options := EventStreamOptions{Header: http.Header{"X-Accel-Buffering": {"no"}}}
	_, api := humatest.New(t, Config())
	Register(api, Operation{
		Method: http.MethodGet, Path: "/events", Stream: []string{"text/event-stream"},
	}, func(context.Context, *struct{}) (*huma.StreamResponse, error) {
		return options.Stream(func(_ *http.Request, send func(string, any) bool) {
			send("first", map[string]int{"n": 1})
			send("done", struct{}{})
		}), nil
	})
	response := api.Get("/events")
	if response.Code != http.StatusOK || response.Header().Get("Content-Type") != "text/event-stream" ||
		response.Header().Get("Cache-Control") != "no-cache" || response.Header().Get("X-Accel-Buffering") != "no" {
		t.Fatalf("stream = %d %v", response.Code, response.Header())
	}
	if body := response.Body.String(); body != "event: first\ndata: {\"n\":1}\n\nevent: done\ndata: {}\n\n" {
		t.Fatalf("body = %q", body)
	}

	released := false
	options.Unsupported = func(*http.Request) { released = true }
	recorder := httptest.NewRecorder()
	unflushable := struct{ http.ResponseWriter }{recorder}
	stream := options.Stream(func(*http.Request, func(string, any) bool) {
		t.Error("an unsupported stream ran")
	})
	stream.Body(rawContext{r: httptest.NewRequest(http.MethodGet, "/events", nil), w: unflushable})
	if !released || recorder.Code != http.StatusInternalServerError ||
		recorder.Header().Get("Content-Type") != problem.MediaType {
		t.Fatalf("unsupported = released %v, %d %v", released, recorder.Code, recorder.Header())
	}
}
