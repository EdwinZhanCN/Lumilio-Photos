package httpx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"server/internal/api/problem"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
)

type uploadInput struct {
	RequestBody
}

type uploadOutput struct {
	Body struct {
		Read int `json:"read"`
	}
}

// registerUpload adds an operation that reads its body itself, through
// next once a part of it was read, with a limit of 16 bytes.
func registerUpload(api huma.API, next func()) {
	Register(api, Operation{
		Method: http.MethodPost, Path: "/uploads", Success: "Read",
		Request: &huma.RequestBody{Content: map[string]*huma.MediaType{
			"application/octet-stream": {Schema: &huma.Schema{Type: huma.TypeString, Format: "binary"}},
		}},
		Problems:     []Problem{{Status: http.StatusRequestEntityTooLarge, Description: "Too large"}},
		MaxBodyBytes: 16,
	}, func(ctx context.Context, input *uploadInput) (*uploadOutput, error) {
		body := input.Request().Body
		first := make([]byte, 4)
		if _, err := io.ReadFull(body, first); err != nil {
			return nil, err
		}
		next()
		rest, err := io.ReadAll(body)
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, Fail(ctx, problem.About(http.StatusRequestEntityTooLarge, err))
		}
		if err != nil {
			return nil, err
		}
		output := &uploadOutput{}
		output.Body.Read = len(first) + len(rest)
		return output, nil
	})
}

// An operation that reads its own body gets it as the client sends it: it
// runs before the body is complete, and the operation's MaxBodyBytes still
// limits what it can read.
func TestRequestBodyStreamsTheBodyWithinTheLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	reading := make(chan struct{}, 1)
	registerUpload(NewAPI(engine, Middleware{}), func() { reading <- struct{}{} })

	body, client := io.Pipe()
	recorder := httptest.NewRecorder()
	served := make(chan struct{})
	go func() {
		defer close(served)
		engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/uploads", body))
	}()
	_, _ = client.Write([]byte("abcd"))
	<-reading // the operation runs while the client is still sending
	_, _ = client.Write([]byte("efgh"))
	_ = client.Close()
	<-served
	if recorder.Code != http.StatusOK || strings.TrimSpace(recorder.Body.String()) != `{"read":8}` {
		t.Fatalf("streamed = %d %s", recorder.Code, recorder.Body.String())
	}

	recorder = httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/uploads", bytes.NewReader(make([]byte, 17))))
	<-reading
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized = %d %s", recorder.Code, recorder.Body.String())
	}
}

// The body is documented as written, and Huma neither reads it nor derives
// a schema for it.
func TestRequestBodyIsDocumentedAsWritten(t *testing.T) {
	api := NewSpecAPI()
	registerUpload(api, func() {})
	operation := api.OpenAPI().Paths["/uploads"].Post
	if operation.RequestBody == nil || operation.RequestBody.Content["application/octet-stream"] == nil {
		t.Fatalf("request body = %+v", operation.RequestBody)
	}
	if len(operation.RequestBody.Content) != 1 {
		t.Fatalf("request body media types = %v", operation.RequestBody.Content)
	}
}

type eventsInput struct {
	Fail bool `query:"fail"`
}

func registerEvents(api huma.API) {
	Register(api, Operation{
		Method: http.MethodGet, Path: "/events", Success: "Events",
		Stream: []string{"text/event-stream"},
	}, func(ctx context.Context, input *eventsInput) (*huma.StreamResponse, error) {
		if input.Fail {
			return nil, Fail(ctx, problem.About(http.StatusBadRequest, errors.New("bad request")))
		}
		return EventStream(func(_ *http.Request, send func(string, any) bool) {
			send("progress", map[string]int{"done": 1})
			send("done", map[string]int{"done": 2})
		}), nil
	})
}

// flushRecorder counts the flushes of a response.
type flushRecorder struct {
	*httptest.ResponseRecorder
	flushes int
}

func (r *flushRecorder) Flush() {
	r.flushes++
	r.ResponseRecorder.Flush()
}

// Each event is written and flushed as it is sent, and a failure before the
// stream is still its Problem.
func TestEventStreamFlushesEachEvent(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	registerEvents(NewAPI(engine, Middleware{}))

	recorder := &flushRecorder{ResponseRecorder: httptest.NewRecorder()}
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/events", nil))
	want := "event: progress\ndata: {\"done\":1}\n\nevent: done\ndata: {\"done\":2}\n\n"
	if recorder.Code != http.StatusOK || recorder.Body.String() != want {
		t.Fatalf("events = %d %q", recorder.Code, recorder.Body.String())
	}
	if recorder.Header().Get("Content-Type") != "text/event-stream" || recorder.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("headers = %v", recorder.Header())
	}
	if recorder.flushes < 2 {
		t.Fatalf("flushes = %d, want one per event", recorder.flushes)
	}

	failed := httptest.NewRecorder()
	engine.ServeHTTP(failed, httptest.NewRequest(http.MethodGet, "/events?fail=true", nil))
	if failed.Code != http.StatusBadRequest || failed.Header().Get("Content-Type") != problem.MediaType {
		t.Fatalf("failed = %d %v", failed.Code, failed.Header())
	}
}
