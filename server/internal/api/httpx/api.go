package httpx

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humagin"
	"github.com/gin-gonic/gin"
)

func init() {
	// A Go slice is documented as an array, never `array | null`: the
	// transport sends empty lists, and the Web types them as arrays.
	huma.DefaultArrayNullable = false
	huma.NewError = newHumaError
	huma.NewErrorWithContext = newHumaErrorWithContext
}

// Title and Version are the info block of the OpenAPI document.
const (
	Title   = "Lumilio-Photos API"
	Version = "1.0"
)

// OpenAPIPath and DocsPath are where the Server serves its live contract:
// the OpenAPI document at OpenAPIPath plus ".json" or ".yaml" (and the
// OpenAPI 3.0 downgrade at "-3.0.json" and "-3.0.yaml"), and an API
// reference page at DocsPath. Like the swag UI they replace, they are
// public, served in every mode, and run behind the router's global
// middleware only.
const (
	OpenAPIPath = "/api/openapi"
	DocsPath    = "/api/docs"
)

// Config is the Huma configuration of the API: [huma.DefaultConfig] without
// its create hook, which would add a `$schema` field and a `Link` header to
// every response, and so without the schema routes ([huma.Config.SchemasPath])
// those links point at. It serves the spec at [OpenAPIPath] and Swagger UI at
// [DocsPath].
func Config() huma.Config {
	config := huma.DefaultConfig(Title, Version)
	config.CreateHooks = nil
	config.OpenAPIPath = OpenAPIPath
	config.DocsPath = DocsPath
	config.DocsRenderer = huma.DocsRendererSwaggerUI
	config.SchemasPath = ""
	config.Info.Description = "Media management system API with asset features"
	config.Info.Contact = &huma.Contact{Name: "API Support", URL: "http://www.github.com/EdwinZhanCN/Lumilio-Photos"}
	config.Info.License = &huma.License{Name: "GPLv3.0", URL: "https://opensource.org/licenses/GPL-3.0"}
	config.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		BearerAuth: {
			Type:        "apiKey",
			Description: `Type "Bearer" followed by a space and JWT token.`,
			Name:        "Authorization",
			In:          "header",
		},
	}
	return config
}

// Guard is one gin middleware that runs in front of an operation. An
// operation lists its guards in the order they run.
type Guard int

const (
	// Initialized answers bootstrap/app-not-initialized until first-run
	// setup is complete.
	Initialized Guard = iota + 1
	// OptionalAuth attaches the principal when the request carries a valid
	// session and lets anonymous requests through.
	OptionalAuth
	// Auth requires a valid session.
	Auth
	// Admin requires an administrator; it follows Auth.
	Admin
	// TrustedOrigin requires a trusted Origin or Referer for requests that
	// create, rotate, or destroy a cookie session.
	TrustedOrigin
	// AgentAvailable requires a configured, enabled Agent provider.
	AgentAvailable
)

func (g Guard) String() string {
	switch g {
	case Initialized:
		return "Initialized"
	case OptionalAuth:
		return "OptionalAuth"
	case Auth:
		return "Auth"
	case Admin:
		return "Admin"
	case TrustedOrigin:
		return "TrustedOrigin"
	case AgentAvailable:
		return "AgentAvailable"
	default:
		return fmt.Sprintf("Guard(%d)", int(g))
	}
}

// Middleware supplies the gin implementation of every guard.
type Middleware map[Guard]gin.HandlerFunc

// guardsMetadataKey carries an operation's guards from [Register] to the
// adapter that mounts it on gin.
const guardsMetadataKey = "lumilio.guards"

// NewAPI builds the Huma API over engine. Each operation is mounted with its
// guards from middleware, which must implement every guard an operation
// names: a missing one panics when the operation is registered.
func NewAPI(engine *gin.Engine, middleware Middleware) huma.API {
	return huma.NewAPI(Config(), &ginAdapter{engine: engine, middleware: middleware, strict: true})
}

// NewSpecAPI builds an API that only records operations, for the spec
// export: guards are not mounted and no dependency is touched, so a
// transport package's Register must not use its dependencies until a
// request arrives.
func NewSpecAPI() huma.API {
	return huma.NewAPI(Config(), &ginAdapter{engine: gin.New()})
}

type ginAdapter struct {
	engine     *gin.Engine
	middleware Middleware
	strict     bool
}

func (a *ginAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.engine.ServeHTTP(w, r)
}

func (a *ginAdapter) Handle(op *huma.Operation, handler func(huma.Context)) {
	guards := Guards(op)
	chain := make([]gin.HandlerFunc, 0, len(guards)+1)
	for _, guard := range guards {
		middleware, ok := a.middleware[guard]
		if !ok || middleware == nil {
			if a.strict {
				panic(fmt.Sprintf("httpx: %s %s needs the %s guard, which the router does not supply", op.Method, op.Path, guard))
			}
			continue
		}
		chain = append(chain, middleware)
	}
	chain = append(chain, func(c *gin.Context) {
		c.Request = c.Request.WithContext(context.WithValue(c.Request.Context(), ginContextKey{}, c))
		handler(humagin.NewContext(op, c))
	})
	path := strings.NewReplacer("{", ":", "}", "").Replace(op.Path)
	a.engine.Handle(op.Method, path, chain...)
}

type ginContextKey struct{}

// ginContext returns the gin context of the request ctx belongs to, if any.
func ginContext(ctx context.Context) (*gin.Context, bool) {
	c, ok := ctx.Value(ginContextKey{}).(*gin.Context)
	return c, ok && c != nil
}
