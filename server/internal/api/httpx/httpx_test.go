package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"server/internal/api/problem"
	"server/internal/auth"
	"server/internal/storage"

	"github.com/gin-gonic/gin"
)

type echoInput struct {
	Limit int `query:"limit" minimum:"1" maximum:"10"`
	Body  struct {
		Name string `json:"name" minLength:"1"`
	}
}

type echoOutput struct {
	Body struct {
		Name  string `json:"name"`
		Limit int    `json:"limit"`
	}
}

// newTestEngine mounts one operation with the given guards, each of which
// records that it ran, on a gin engine that keeps the request's Problem
// fields for the assertions.
func newTestEngine(t *testing.T, guards []Guard, handler func(context.Context, *echoInput) (*echoOutput, error)) (*gin.Engine, *[]string, *map[string]any) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	ran := []string{}
	logged := map[string]any{}
	engine.Use(func(c *gin.Context) {
		c.Next()
		for _, key := range []string{ProblemInstanceKey, ProblemTypeKey, ProblemCauseKey} {
			if value, ok := c.Get(key); ok {
				logged[key] = value
			}
		}
	})
	middleware := Middleware{}
	for _, guard := range []Guard{Initialized, OptionalAuth, Auth, Admin, TrustedOrigin, AgentAvailable} {
		middleware[guard] = func(c *gin.Context) {
			ran = append(ran, guard.String())
			if guard == Auth {
				c.Request = c.Request.WithContext(WithPrincipal(c.Request.Context(), &auth.UserResponse{UserID: 7, Role: "user"}))
			}
			c.Next()
		}
	}
	Register(NewAPI(engine, middleware), Operation{
		Method: http.MethodPost, Path: "/things/{id}", Guards: guards,
		Problems: []Problem{{Status: http.StatusBadRequest, Description: "Invalid"}},
	}, handler)
	return engine, &ran, &logged
}

func post(engine *gin.Engine, target, body string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(recorder, request)
	return recorder
}

func decodeProblem(t *testing.T, recorder *httptest.ResponseRecorder) problem.Details {
	t.Helper()
	if got := recorder.Header().Get("Content-Type"); got != problem.MediaType {
		t.Fatalf("content type = %q, want %q; body %s", got, problem.MediaType, recorder.Body.String())
	}
	var details problem.Details
	if err := json.Unmarshal(recorder.Body.Bytes(), &details); err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &fields); err != nil {
		t.Fatal(err)
	}
	for key := range fields {
		if key != "type" && key != "status" && key != "instance" {
			t.Fatalf("Problem carries %q beyond the registry: %s", key, recorder.Body.String())
		}
	}
	return details
}

func echo(_ context.Context, input *echoInput) (*echoOutput, error) {
	output := &echoOutput{}
	output.Body.Name, output.Body.Limit = input.Body.Name, input.Limit
	return output, nil
}

func TestGuardsRunInTheDeclaredOrderBeforeTheHandler(t *testing.T) {
	var principal *auth.UserResponse
	engine, ran, _ := newTestEngine(t, []Guard{Initialized, OptionalAuth, Auth, Admin}, func(ctx context.Context, input *echoInput) (*echoOutput, error) {
		principal, _ = Principal(ctx)
		return echo(ctx, input)
	})
	recorder := post(engine, "/things/1?limit=3", `{"name":"a"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d %s", recorder.Code, recorder.Body.String())
	}
	if got := strings.Join(*ran, ","); got != "Initialized,OptionalAuth,Auth,Admin" {
		t.Fatalf("guards ran %q", got)
	}
	if principal == nil || principal.UserID != 7 {
		t.Fatalf("principal = %+v, want the one the Auth guard stored", principal)
	}
	if scope := OwnerScope(WithPrincipal(context.Background(), principal)); scope == nil || *scope != 7 {
		t.Fatalf("owner scope = %v, want 7", scope)
	}
}

func TestAMissingGuardImplementationPanicsAtRegistration(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("registering an operation whose guard the router does not supply must panic")
		}
	}()
	Register(NewAPI(gin.New(), Middleware{}), Operation{Method: http.MethodGet, Path: "/x", Guards: []Guard{Auth}},
		func(context.Context, *struct{}) (*struct{}, error) { return nil, nil })
}

// A request Huma rejects is the about:blank 400 Problem, not Huma's 422
// error model, and its cause reaches only the request log.
func TestValidationFailuresAreTheAboutBlank400(t *testing.T) {
	for name, request := range map[string]struct{ target, body string }{
		"query out of range":   {"/things/1?limit=99", `{"name":"a"}`},
		"body field too short": {"/things/1?limit=1", `{"name":""}`},
		"unknown body field":   {"/things/1?limit=1", `{"name":"a","extra":true}`},
		"malformed body":       {"/things/1?limit=1", `{`},
	} {
		t.Run(name, func(t *testing.T) {
			engine, _, logged := newTestEngine(t, nil, echo)
			recorder := post(engine, request.target, request.body)
			if recorder.Code != http.StatusBadRequest {
				t.Fatalf("status = %d %s", recorder.Code, recorder.Body.String())
			}
			details := decodeProblem(t, recorder)
			if details.Type != "about:blank" || details.Status != http.StatusBadRequest || details.Instance == "" {
				t.Fatalf("problem = %+v", details)
			}
			if (*logged)[ProblemInstanceKey] != details.Instance || (*logged)[ProblemCauseKey] == nil {
				t.Fatalf("log fields = %+v, want the instance %q and a cause", *logged, details.Instance)
			}
		})
	}
}

func TestHandlerErrorsAnswerWithTheirProblem(t *testing.T) {
	cases := map[string]struct {
		err        error
		status     int
		problem    string
		retryAfter string
	}{
		"registered problem": {
			err: Fail(context.Background(), problem.New(problem.PermissionDenied, errors.New("not yours"))), status: http.StatusForbidden,
			problem: problem.PermissionDenied.Type,
		},
		"plain error is the about:blank 500": {
			err: errors.New("database is on fire"), status: http.StatusInternalServerError, problem: "about:blank",
		},
		"a busy Repository is repository/busy whatever the handler chose": {
			err:    Fail(context.Background(), problem.About(http.StatusNotFound, fmt.Errorf("open: %w", storage.ErrRepositoryBusy))),
			status: problem.RepositoryBusy.Status, problem: problem.RepositoryBusy.Type, retryAfter: RepositoryBusyRetryAfter,
		},
		"a plain busy error is repository/busy": {
			err:    fmt.Errorf("open: %w", storage.ErrRepositoryBusy),
			status: problem.RepositoryBusy.Status, problem: problem.RepositoryBusy.Type, retryAfter: RepositoryBusyRetryAfter,
		},
	}
	for name, test := range cases {
		t.Run(name, func(t *testing.T) {
			engine, _, logged := newTestEngine(t, nil, func(context.Context, *echoInput) (*echoOutput, error) { return nil, test.err })
			recorder := post(engine, "/things/1?limit=1", `{"name":"a"}`)
			if recorder.Code != test.status {
				t.Fatalf("status = %d, want %d: %s", recorder.Code, test.status, recorder.Body.String())
			}
			details := decodeProblem(t, recorder)
			if details.Type != test.problem || details.Status != test.status {
				t.Fatalf("problem = %+v", details)
			}
			if got := recorder.Header().Get("Retry-After"); got != test.retryAfter {
				t.Fatalf("Retry-After = %q, want %q", got, test.retryAfter)
			}
			if strings.Contains(recorder.Body.String(), "fire") {
				t.Fatalf("the private cause reached the response: %s", recorder.Body.String())
			}
			if (*logged)[ProblemTypeKey] != test.problem || (*logged)[ProblemInstanceKey] != details.Instance {
				t.Fatalf("log fields = %+v", *logged)
			}
		})
	}
}

// An operation with no declared limit reads a body past Huma's 1 MiB
// default, as the gin handlers did.
func TestOperationsHaveNoBodyLimitUnlessTheyDeclareOne(t *testing.T) {
	engine, _, _ := newTestEngine(t, nil, echo)
	name := strings.Repeat("a", 2<<20)
	recorder := post(engine, "/things/1?limit=1", `{"name":"`+name+`"}`)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d %s", recorder.Code, recorder.Body.String()[:min(200, recorder.Body.Len())])
	}
}
