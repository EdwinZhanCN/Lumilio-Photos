package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"server/config"
	"server/internal/api/httporigin"
	"server/internal/api/httpx"
	"server/internal/api/problem"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
	"gopkg.in/yaml.v3"
)

// finishedSpec is the OpenAPI document the Server serves, decoded.
func finishedSpec(t *testing.T) map[string]any {
	t.Helper()
	spec := httpx.NewSpecAPI()
	RegisterOperations(spec, Operations{})
	data, err := json.Marshal(spec.OpenAPI())
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, json.Unmarshal(data, &document))
	return document
}

func object(t *testing.T, value any, path ...string) map[string]any {
	t.Helper()
	for _, key := range path {
		parent, ok := value.(map[string]any)
		require.Truef(t, ok, "%s is not an object", key)
		value = parent[key]
	}
	result, ok := value.(map[string]any)
	require.Truef(t, ok, "%v is not an object", path)
	return result
}

func TestSpecErrorsUseOnlyProblemJSON(t *testing.T) {
	paths := object(t, finishedSpec(t), "paths")
	checked := 0
	for path, item := range paths {
		for method, operation := range object(t, item) {
			for code, response := range object(t, operation, "responses") {
				if code == "default" {
					t.Errorf("%s %s keeps Huma's default error response", method, path)
					continue
				}
				if code < "400" || code > "599" {
					continue
				}
				content := object(t, response, "content")
				require.Lenf(t, content, 1, "%s %s response %s has multiple media types", method, path, code)
				ref := object(t, content, problem.MediaType, "schema")["$ref"]
				require.Contains(t, []any{
					"#/components/schemas/ProblemResponse",
					"#/components/schemas/RateLimitedProblemResponse",
					"#/components/schemas/RepositoryConflictProblemResponse",
					"#/components/schemas/RepositoryCreateProblemResponse",
					"#/components/schemas/RepositoryCommandProblemResponse",
					"#/components/schemas/RepositoryCandidateProblemResponse",
				}, ref)
				checked++
			}
		}
	}
	require.Greater(t, checked, 0)
}

func TestSpecProblemUnionsAreExactAndCoverRegistry(t *testing.T) {
	schemas := object(t, finishedSpec(t), "components", "schemas")
	require.NotContains(t, schemas, humaErrorSchema)
	require.Len(t, object(t, schemas, "ProblemResponse")["oneOf"], len(problem.Registered())+1)
	require.Len(t, object(t, schemas, "ProblemReference")["oneOf"], len(problem.Registered()))
	for _, descriptor := range problem.Registered() {
		requireProblemSchema(t, schemas, problemSchemaName(descriptor.Type)+"Problem", descriptor.Type, true)
		requireProblemSchema(t, schemas, problemSchemaName(descriptor.Type)+"ProblemReference", descriptor.Type, false)
	}
	requireProblemSchema(t, schemas, "AboutBlankProblem", "about:blank", true)
}

func requireProblemSchema(t *testing.T, schemas map[string]any, name, problemType string, httpProblem bool) {
	t.Helper()
	schema := object(t, schemas, name)
	require.Equal(t, false, schema["additionalProperties"])
	properties := object(t, schema, "properties")
	require.Equal(t, problemType, object(t, properties, "type")["const"])
	for _, forbidden := range []string{"title", "detail", "code", "error_code", "message", "error"} {
		require.NotContainsf(t, properties, forbidden, "%s contains forbidden member %s", name, forbidden)
	}
	if httpProblem {
		require.Contains(t, properties, "status")
	} else {
		require.NotContains(t, properties, "status")
	}
}

// Every operation that opens a Repository handle documents the busy 503.
func TestRepositoryBusyOperationsDocumentTheBusyResponse(t *testing.T) {
	paths := object(t, finishedSpec(t), "paths")
	for operation := range repositoryBusyOperations {
		method, path, _ := strings.Cut(operation, " ")
		busy := object(t, paths, path, method, "responses", "503")
		require.Containsf(t, busy["description"], repositoryBusyDescription, "%s 503", operation)
	}
}

// The live spec and Swagger UI answer as the swag UI did: on the router's
// global middleware only, with no session, before setup, and ahead of the
// SPA fallback. The served document is the finished one.
func TestRouterServesTheLiveSpecAndDocsPublicly(t *testing.T) {
	gin.SetMode(gin.TestMode)
	policy, err := httporigin.New(config.ServerConfig{TLS: config.TLSConfig{Mode: config.TLSModeOff}}, config.PasskeyConfig{})
	require.NoError(t, err)
	refuse := func(c *gin.Context) {
		c.AbortWithStatus(http.StatusServiceUnavailable)
	}
	router := NewRouter(NewAuthGuards(tokenAuthenticator{}), refuse, refuse, policy, zap.NewNop(), Operations{})
	RegisterSPA(router, writeSPABundle(t))

	get := func(path string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "http://localhost:6680"+path, nil)
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}

	// A guarded operation is refused without a session (the guards run)…
	require.Equal(t, http.StatusUnauthorized, get("/api/v1/users").Code)

	// …while the spec and docs answer anonymously and before setup.
	served := get(httpx.OpenAPIPath + ".json")
	require.Equal(t, http.StatusOK, served.Code)
	require.Equal(t, "application/openapi+json", served.Header().Get("Content-Type"))
	var document map[string]any
	require.NoError(t, json.Unmarshal(served.Body.Bytes(), &document))
	require.Equal(t, finishedSpec(t), document)

	yamlSpec := get(httpx.OpenAPIPath + ".yaml")
	require.Equal(t, http.StatusOK, yamlSpec.Code)
	var decoded map[string]any
	require.NoError(t, yaml.Unmarshal(yamlSpec.Body.Bytes(), &decoded))
	require.Contains(t, object(t, decoded, "components", "schemas"), "ProblemResponse")

	docs := get(httpx.DocsPath)
	require.Equal(t, http.StatusOK, docs.Code)
	require.Equal(t, "text/html", docs.Header().Get("Content-Type"))
	require.Contains(t, docs.Body.String(), `data-url="`+httpx.OpenAPIPath+`.json"`)

	// The swag UI is gone; its path is an ordinary client-side route.
	require.Equal(t, "INDEX", get("/swagger").Body.String())
}
