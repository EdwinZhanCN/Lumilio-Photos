package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humagin"
	"github.com/gin-gonic/gin"

	"lumilio.dev/server/internal/kernel/problem"
)

func init() {
	// A Go slice is documented as an array, never `array | null`: the
	// transport sends empty lists (legacy: server/internal/api/httpx/api.go:14-20).
	huma.DefaultArrayNullable = false
	huma.NewError = newHumaError
	huma.NewErrorWithContext = newHumaErrorWithContext
	// Release mode, as the old export tool set it (legacy:
	// server/tools/openapi/main.go:42), which Export ports. The old server's
	// engine (legacy: server/internal/api/router.go:36) ran in gin's default
	// debug mode; the two differ only in gin's [GIN-debug] lines on stdout,
	// not over HTTP.
	gin.SetMode(gin.ReleaseMode)
}

// apiTitle is the title of the OpenAPI document.
const apiTitle = "Lumilio-Photos API"

// The versions of the HTTP API's contract, openapi.json, as major.minor. They
// are not the product's version. A change that breaks a client generated from
// the contract before it bumps the major; an additive one bumps the minor.
const (
	// ContractVersion is the version of the contract, the document's
	// info.version.
	ContractVersion = "1.10"
	// OldestCompatibleContractVersion is the oldest contract version whose
	// clients this server still serves.
	OldestCompatibleContractVersion = "1.0"
)

// OpenAPIPath and DocsPath are where the API serves its live document: the
// OpenAPI document at OpenAPIPath plus ".json" or ".yaml" (and the OpenAPI
// 3.0 downgrade at "-3.0.json" and "-3.0.yaml"), and Swagger UI at DocsPath.
// They are public, served in every mode, behind the global middleware only
// (legacy: server/internal/api/httpx/api.go:28-37).
const (
	OpenAPIPath = "/api/openapi"
	DocsPath    = "/api/docs"
)

// bearerAuth is the security scheme of an operation behind the User guard
// (legacy: server/internal/api/httpx/operation.go:14-15).
const bearerAuth = "BearerAuth"

// humaConfig is the huma configuration of the API, the old httpx.Config
// (legacy: server/internal/api/httpx/api.go:39-66): huma.DefaultConfig
// without its create hook, which would add a `$schema` field and a `Link`
// header to every response, and so without the schema routes those links
// point at; the document at OpenAPIPath and Swagger UI at DocsPath.
func humaConfig() huma.Config {
	c := huma.DefaultConfig(apiTitle, ContractVersion)
	c.CreateHooks = nil
	c.OpenAPIPath = OpenAPIPath
	c.DocsPath = DocsPath
	c.DocsRenderer = huma.DocsRendererSwaggerUI
	c.SchemasPath = ""
	c.Info.Description = "Media management system API with asset features"
	c.Info.Contact = &huma.Contact{Name: "API Support", URL: "http://www.github.com/EdwinZhanCN/Lumilio-Photos"}
	c.Info.License = &huma.License{Name: "GPLv3.0", URL: "https://opensource.org/licenses/GPL-3.0"}
	c.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		bearerAuth: {
			Type:        "apiKey",
			Description: `Type "Bearer" followed by a space and JWT token.`,
			Name:        "Authorization",
			In:          "header",
		},
	}
	return c
}

// API is the huma API of one generation, over its gin engine, or over
// nothing for NewSpecAPI. A unit's http package registers its operations on
// it with Register; a registration that cannot be bound is recorded, and
// Bind and Err report it.
type API struct {
	huma     huma.API
	ops      map[string]*binding
	order    []string
	problems []error
	finished bool
}

// Registration registers the operations of one unit (DESIGN 9.1): the
// unit's http package's Register with its values bound. The wiring hands
// one to the generation (Config.Registrations).
type Registration func(api *API)

func newAPI(adapter huma.Adapter) *API {
	return &API{huma: huma.NewAPI(humaConfig(), adapter), ops: map[string]*binding{}}
}

// NewSpecAPI is an API that records operations and serves nothing, for the
// document alone (legacy: server/internal/api/httpx/api.go:107-113): no gate
// runs and no dependency is touched, so a registration must not use its
// values until a request arrives.
func NewSpecAPI() *API { return newAPI(specAdapter{}) }

// OpenAPI is the document of the registered operations, finished once
// Finish has run.
func (a *API) OpenAPI() *huma.OpenAPI { return a.huma.OpenAPI() }

// Err is every registration this API refused, joined; nil when none was.
func (a *API) Err() error { return errors.Join(a.problems...) }

// Operations are the "METHOD path" of the registered operations, in the
// order they were registered.
func (a *API) Operations() []string { return append([]string(nil), a.order...) }

func (a *API) fail(err error) { a.problems = append(a.problems, err) }

// specAdapter mounts nothing.
type specAdapter struct{}

func (specAdapter) Handle(*huma.Operation, func(huma.Context)) {}
func (specAdapter) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusNotFound)
}

// binding is what the adapter needs of a registered operation: its gate from
// gates.tsv, its access, whether the contract answers it with an event
// stream (its request context then ends with the generation, DESIGN 9.5),
// the limit of its body (maxBody, 0 is none), and whether only a signed-in
// caller reaches its handler (signedInOnly, set by Register from
// unboundedBodies alone; DESIGN 9.1, amendment 571).
type binding struct {
	key          string
	gate         []Guard
	access       Access
	stream       bool
	ownBody      bool
	maxBody      int64
	signedInOnly bool
}

// bindingKey carries an operation's binding from Register to the adapter
// that mounts it on gin, as the old guards did (legacy:
// server/internal/api/httpx/api.go:99-101).
const bindingKey = "lumilio.binding"

// ginPath is a contract path in gin's syntax: `{x}` is `:x` (legacy:
// server/internal/api/httpx/api.go:154).
func ginPath(p string) string { return strings.NewReplacer("{", ":", "}", "").Replace(p) }

// ginAdapter is the old adapter (legacy: server/internal/api/httpx/api.go:115-157)
// over the edge's engine: an operation's gate runs as gin handlers in front
// of huma's, in gates.tsv order; huma's own routes (the served document and
// its page) are mounted behind the global middleware only.
type ginAdapter struct{ e *edge }

func (a *ginAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) { a.e.engine.ServeHTTP(w, r) }

func (a *ginAdapter) Handle(op *huma.Operation, handler func(huma.Context)) {
	b, _ := op.Metadata[bindingKey].(*binding)
	if b == nil {
		a.e.handle(op.Method, op.Path, func(gc *gin.Context) { handler(humagin.NewContext(op, gc)) })
		return
	}
	chain := append(a.e.front(b), func(gc *gin.Context) {
		if !a.e.admitCall(gc, b) {
			// Refused before huma's handler: nothing of the request past
			// the gate is decoded and no body byte is read.
			gc.Abort()
			return
		}
		handler(humagin.NewContext(op, gc))
	})
	a.e.handle(op.Method, op.Path, chain...)
}

// front is the handlers in front of an operation's own: the Call of the
// request (its context joined to the generation's stop when the contract
// answers the operation with an event stream), then each guard of its gate.
func (e *edge) front(b *binding) []gin.HandlerFunc {
	chain := []gin.HandlerFunc{func(gc *gin.Context) { e.beginCall(gc, b) }}
	for _, g := range b.gate {
		chain = append(chain, e.guardHandler(g))
	}
	return chain
}

// beginCall puts the request's Call into its context and runs the rest of
// the chain.
func (e *edge) beginCall(gc *gin.Context, b *binding) {
	r := gc.Request
	if b.stream && e.cfg.Stop != nil {
		// Every event stream is joined to the generation's stop context, so
		// a handler cannot leave it out (amendment 160).
		ctx, cancel := context.WithCancel(r.Context())
		stop := context.AfterFunc(e.cfg.Stop, cancel)
		defer func() { stop(); cancel() }()
		r = r.WithContext(ctx)
	}
	c := &Call{W: gc.Writer, clock: e.cfg.Clock}
	if st := stateOf(r.Context()); st != nil && st.resolved {
		c.Origin = st.origin
	}
	r = r.WithContext(context.WithValue(r.Context(), callKey{}, c))
	c.R = r
	gc.Request = r
	gc.Next()
}

// guardHandler runs one guard: the first that refuses answers and stops the
// chain (DESIGN 9.2).
func (e *edge) guardHandler(g Guard) gin.HandlerFunc {
	return func(gc *gin.Context) {
		c := callOf(gc.Request.Context())
		if c == nil {
			WriteProblem(gc.Writer, gc.Request, *refusal(problem.AboutInternalServerError, errors.New("no call before the gate")))
			gc.Abort()
			return
		}
		if r := e.guard(c, g); r != nil {
			WriteProblem(gc.Writer, gc.Request, *r)
			gc.Abort()
		}
	}
}

// admitCall fills what the gate let through: the ReadScope of a Read
// operation and the limit of a body the operation reads itself (legacy:
// server/internal/api/httpx/request.go:24-31). The body's read deadline is
// bodyEdge's (amendment 570).
//
// On an operation of unboundedBodies (b.signedInOnly) it first refuses a Call
// with no Principal, an invalid or expired token included, with
// RequirePrincipal's refusal, 401 auth/authentication-required, written as a
// guard writes its own, and reports false: the adapter then does not call
// huma's handler, so huma decodes nothing and not one byte of the body is
// read, parsed, staged or quarantined (DESIGN 9.1, amendment 571, B-566b).
// It reports true when the request goes on to huma's handler.
func (e *edge) admitCall(gc *gin.Context, b *binding) bool {
	c := callOf(gc.Request.Context())
	if c == nil {
		return true
	}
	if b.signedInOnly && c.Principal == nil {
		WriteProblem(gc.Writer, gc.Request, authenticationRequired())
		return false
	}
	if b.access == Read {
		c.Read = ReadScope{Reader: e.cfg.Reader, Reads: e.cfg.Reads, Clock: e.cfg.Clock}
		if c.Principal != nil {
			c.Read.Scope = c.Principal.Scope()
		}
	}
	if b.ownBody && c.R.Body != nil && b.maxBody > 0 {
		c.R.Body = http.MaxBytesReader(gc.Writer, c.R.Body, b.maxBody)
	}
	return true
}

// handle mounts a chain on the engine. gin refuses a route it cannot add
// with a panic; that is a refusal of Bind here.
func (e *edge) handle(method, path string, chain ...gin.HandlerFunc) {
	defer func() {
		if p := recover(); p != nil {
			e.problems = append(e.problems, fmt.Errorf("%s %s: the router refuses the route: %v", method, path, p))
		}
	}()
	e.engine.Handle(method, ginPath(path), chain...)
}
