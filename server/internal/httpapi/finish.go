package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/kernel/problem"
)

// The document of the registered operations is finished here, so the served
// document and the exported one are one document: every error response is an
// RFC 9457 Problem with the exact union its operation can answer, and the
// Repository busy 503 is documented once (legacy:
// server/internal/api/openapi.go:19-23).

const schemaRefPrefix = "#/components/schemas/"

// humaErrorSchema is the schema huma registers for Error. Every operation
// documents its Problems explicitly, so the schema is referenced only by the
// default response huma adds to an operation that declares no error at all;
// both go (legacy: server/internal/api/openapi.go:27-31).
var humaErrorSchema = reflect.TypeFor[Error]().Name()

// Finish finishes the document of api once every operation is registered
// (legacy: server/internal/api/openapi.go:34-50, documentProblems): the
// default error responses and the Error schema go, the Problem schemas are
// built from problem.TypedRows, the busy 503s are added, and every 4xx and
// 5xx response is its Problem schema. It runs once; a name taken by a Go type
// or a leftover reference to the Error schema is refused.
func Finish(api *API) error {
	if api.finished {
		return errors.New("httpapi: the document is finished already")
	}
	api.finished = true
	openapi := api.huma.OpenAPI()
	schemas := openapi.Components.Schemas.Map()
	errorRef := schemaRefPrefix + humaErrorSchema
	eachOperation(openapi, func(_, _ string, operation *huma.Operation) {
		if response := operation.Responses["default"]; response != nil && referencesSchema(response, errorRef) {
			delete(operation.Responses, "default")
		}
	})
	delete(schemas, humaErrorSchema)
	document, err := json.Marshal(openapi)
	if err != nil {
		return fmt.Errorf("httpapi: the document does not encode: %w", err)
	}
	if strings.Contains(string(document), `"`+errorRef+`"`) {
		return fmt.Errorf("httpapi: an operation still references the %s schema; declare its Problems through Operation.Problems", humaErrorSchema)
	}
	if err := installProblemSchemas(schemas); err != nil {
		return err
	}
	addRepositoryBusyResponses(openapi)
	normalizeProblemResponses(openapi)
	return nil
}

func eachOperation(openapi *huma.OpenAPI, visit func(method, path string, operation *huma.Operation)) {
	for path, item := range openapi.Paths {
		for method, operation := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPut: item.Put, http.MethodPost: item.Post,
			http.MethodDelete: item.Delete, http.MethodOptions: item.Options, http.MethodHead: item.Head,
			http.MethodPatch: item.Patch, http.MethodTrace: item.Trace,
		} {
			if operation != nil {
				visit(method, path, operation)
			}
		}
	}
}

func referencesSchema(response *huma.Response, ref string) bool {
	for _, media := range response.Content {
		if media != nil && media.Schema != nil && media.Schema.Ref == ref {
			return true
		}
	}
	return false
}

// repositoryBusyOperations open a Repository handle while they answer, so a
// Repository under a maintenance barrier answers them with the 503
// repository/busy Problem. The response is documented here, once, rather
// than in each operation's Problems; an operation that already documents a
// 503 gets the busy case added to that response's description (legacy:
// server/internal/api/openapi.go:73-109).
var repositoryBusyOperations = map[string]bool{
	"post /api/v1/assets":                                                 true,
	"post /api/v1/assets/batch":                                           true,
	"post /api/v1/assets/delete-permanently":                              true,
	"post /api/v1/assets/empty-trash":                                     true,
	"post /api/v1/assets/restore":                                         true,
	"post /api/v1/assets/trash":                                           true,
	"delete /api/v1/assets/{id}":                                          true,
	"get /api/v1/assets/{id}/audio/web":                                   true,
	"get /api/v1/assets/{id}/export":                                      true,
	"get /api/v1/assets/{id}/original":                                    true,
	"post /api/v1/assets/{id}/reprocess":                                  true,
	"post /api/v1/assets/{id}/restore":                                    true,
	"get /api/v1/assets/{id}/sidecar":                                     true,
	"put /api/v1/assets/{id}/sidecar":                                     true,
	"get /api/v1/assets/{id}/thumbnail":                                   true,
	"get /api/v1/assets/{id}/video/web":                                   true,
	"post /api/v1/duplicates/groups/{id}/merge":                           true,
	"post /api/v1/duplicates/groups/{id}/undo":                            true,
	"get /api/v1/people/{id}/cover":                                       true,
	"get /api/v1/people/{id}/faces/{faceId}/crop":                         true,
	"get /api/v1/public/shares/{token}/assets/{assetId}/original":         true,
	"get /api/v1/public/shares/{token}/assets/{assetId}/thumbnail":        true,
	"get /api/v1/public/shares/{token}/assets/{assetId}/web-audio":        true,
	"get /api/v1/public/shares/{token}/assets/{assetId}/web-video":        true,
	"post /api/v1/repositories/{id}/cloud/import":                         true,
	"post /api/v1/storage/locations/{id}/detach":                          true,
	"get /api/v1/storage/repositories/{id}/recovery":                      true,
	"delete /api/v1/storage/repositories/{id}/recovery/items/{item}":      true,
	"get /api/v1/storage/repositories/{id}/recovery/items/{item}/content": true,
}

const repositoryBusyDescription = "Repository busy: a storage command holds the Repository; retry after Retry-After"

// addRepositoryBusyResponses documents the busy 503 of every listed operation
// that is registered (legacy: server/internal/api/openapi.go:113-132). The
// old one refused a document without all 28; the transition registers the
// units one by one (DESIGN 9.1), so the ones not registered yet are passed
// over, and TestSpecIsTheContract holds the whole document.
func addRepositoryBusyResponses(openapi *huma.OpenAPI) {
	eachOperation(openapi, func(method, path string, operation *huma.Operation) {
		if !repositoryBusyOperations[strings.ToLower(method)+" "+path] {
			return
		}
		if existing := operation.Responses["503"]; existing != nil {
			existing.Description += "; or " + repositoryBusyDescription
			return
		}
		// normalizeProblemResponses gives it the Problem schema.
		operation.Responses["503"] = &huma.Response{Description: repositoryBusyDescription}
	})
}

// normalizeProblemResponses documents every 4xx and 5xx response as
// application/problem+json with its exact Problem schema (legacy:
// server/internal/api/openapi.go:134-146).
func normalizeProblemResponses(openapi *huma.OpenAPI) {
	eachOperation(openapi, func(_, path string, operation *huma.Operation) {
		for code, response := range operation.Responses {
			status, err := strconv.Atoi(code)
			if err != nil || status < 400 || status > 599 {
				continue
			}
			response.Content = map[string]*huma.MediaType{
				problem.MediaType: {Schema: &huma.Schema{Ref: problemSchemaRef(path, status)}},
			}
		}
	})
}

// problemSchemaRef is the Problem schema of a status of a path (legacy:
// server/internal/api/openapi.go:148-167).
func problemSchemaRef(path string, status int) string {
	if status == 429 {
		return schemaRefPrefix + "RateLimitedProblemResponse"
	}
	if status == 409 && (path == "/api/v1/storage/repositories" || path == "/api/v1/setup/primary-repository") {
		return schemaRefPrefix + "RepositoryCreateProblemResponse"
	}
	if status == 409 && path == "/api/v1/storage/assessments" {
		return schemaRefPrefix + "RepositoryConflictProblemResponse"
	}
	if status == 409 && repositoryCandidatePaths[path] {
		return schemaRefPrefix + "RepositoryCandidateProblemResponse"
	}
	if status == 409 && repositoryCommandPaths[path] {
		return schemaRefPrefix + "RepositoryCommandProblemResponse"
	}
	return schemaRefPrefix + "ProblemResponse"
}

// installProblemSchemas adds the exact Problem schemas, from the typed rows
// of the registry in their order (legacy: server/internal/api/openapi.go:169-213).
// No Go type may already own one of their names.
func installProblemSchemas(schemas map[string]*huma.Schema) error {
	var taken []error
	set := func(name string, s *huma.Schema) {
		if _, ok := schemas[name]; ok {
			taken = append(taken, fmt.Errorf("httpapi: schema name collision: Problem schema %s would replace a Go type's schema", name))
			return
		}
		schemas[name] = s
	}
	rows := problem.TypedRows()
	union := make([]*huma.Schema, 0, len(rows)+1)
	referenceUnion := make([]*huma.Schema, 0, len(rows))
	discriminator := map[string]string{problem.AboutBlank: schemaRefPrefix + "AboutBlankProblem"}
	referenceDiscriminator := make(map[string]string, len(rows))

	set("AboutBlankProblem", problemSchema(problem.AboutBlank, 0, nil))
	union = append(union, &huma.Schema{Ref: schemaRefPrefix + "AboutBlankProblem"})

	for _, row := range rows {
		name := problemSchemaName(row.Type) + "Problem"
		refName := problemSchemaName(row.Type) + "ProblemReference"
		set(name, problemSchema(row.Type, row.Status, row.Members))
		set(refName, referenceSchema(row.Type, row.Members))
		union = append(union, &huma.Schema{Ref: schemaRefPrefix + name})
		referenceUnion = append(referenceUnion, &huma.Schema{Ref: schemaRefPrefix + refName})
		discriminator[row.Type] = schemaRefPrefix + name
		referenceDiscriminator[row.Type] = schemaRefPrefix + refName
	}

	set("ProblemResponse", &huma.Schema{
		OneOf:         union,
		Discriminator: &huma.Discriminator{PropertyName: "type", Mapping: discriminator},
	})
	set("ProblemReference", &huma.Schema{
		OneOf:         referenceUnion,
		Discriminator: &huma.Discriminator{PropertyName: "type", Mapping: referenceDiscriminator},
	})
	for name, code := range map[string]problem.Code{
		"RateLimitedProblemResponse":        problem.AuthRateLimited,
		"RepositoryConflictProblemResponse": problem.RepositoryConflict,
	} {
		row, ok := problem.Lookup(code)
		if !ok || !row.Typed {
			taken = append(taken, fmt.Errorf("httpapi: %s: the registry has no typed row %s", name, code))
			continue
		}
		set(name, problemSchema(row.Type, row.Status, row.Members))
	}
	for name, codes := range map[string][]problem.Code{
		"RepositoryCreateProblemResponse":    repositoryCreateProblems,
		"RepositoryCommandProblemResponse":   repositoryCommandProblems,
		"RepositoryCandidateProblemResponse": repositoryCandidateProblems(),
	} {
		s, err := problemUnion(codes)
		if err != nil {
			taken = append(taken, fmt.Errorf("httpapi: %s: %w", name, err))
			continue
		}
		set(name, s)
	}
	return errors.Join(taken...)
}

// problemUnion is the discriminated union of the Problem schemas of codes,
// in their order (legacy: server/internal/api/openapi.go:215-230).
func problemUnion(codes []problem.Code) (*huma.Schema, error) {
	union := make([]*huma.Schema, 0, len(codes))
	discriminator := make(map[string]string, len(codes))
	for _, code := range codes {
		row, ok := problem.Lookup(code)
		if !ok || !row.Typed {
			return nil, fmt.Errorf("the registry has no typed row %s", code)
		}
		ref := schemaRefPrefix + problemSchemaName(row.Type) + "Problem"
		union = append(union, &huma.Schema{Ref: ref})
		discriminator[row.Type] = ref
	}
	return &huma.Schema{
		OneOf:         union,
		Discriminator: &huma.Discriminator{PropertyName: "type", Mapping: discriminator},
	}, nil
}

// repositoryCandidatePaths are the Docker and standalone candidate commands:
// admitted by the create-target assessment and executed as Repository
// commands, so their 409 is the union of both vocabularies (legacy:
// server/internal/api/openapi.go:231-237).
var repositoryCandidatePaths = map[string]bool{
	"/api/v1/storage/candidates/open":    true,
	"/api/v1/storage/candidates/resolve": true,
}

// repositoryCandidateProblems is the create vocabulary then the command
// vocabulary, each code once (legacy: server/internal/api/openapi.go:239-252).
func repositoryCandidateProblems() []problem.Code {
	seen := make(map[problem.Code]bool, len(repositoryCreateProblems)+len(repositoryCommandProblems))
	union := make([]problem.Code, 0, len(repositoryCreateProblems)+len(repositoryCommandProblems))
	for _, code := range append(append([]problem.Code(nil), repositoryCreateProblems...), repositoryCommandProblems...) {
		if seen[code] {
			continue
		}
		seen[code] = true
		union = append(union, code)
	}
	return union
}

// repositoryCommandPaths are the Repository commands whose 409 is the exact
// command vocabulary (legacy: server/internal/api/openapi.go:255-260).
var repositoryCommandPaths = map[string]bool{
	"/api/v1/storage/repositories/{id}/rename": true,
	"/api/v1/storage/repositories/{id}/detach": true,
}

// repositoryCommandProblems is the exact 409 vocabulary of the Repository
// commands (legacy: server/internal/api/openapi.go:262-275).
var repositoryCommandProblems = []problem.Code{
	problem.StorageActionUnavailable,
	problem.StorageBusy,
	problem.StorageOwnershipUnavailable,
	problem.StorageIdentityMismatch,
	problem.StorageOriginalOnline,
	problem.StorageVolumeUnqualified,
	problem.StorageNameCollision,
}

// repositoryCreateProblems is the exact 409 vocabulary of the Repository
// create commands (legacy: server/internal/api/openapi.go:277-288).
var repositoryCreateProblems = []problem.Code{
	problem.RepositoryConflict,
	problem.StorageConfirmationRequired,
	problem.StorageAssessmentStale,
	problem.StorageUnsupportedFilesystem,
	problem.StorageNotAMountedVolume,
	problem.StorageObservationUnknown,
	problem.StoragePermissionDenied,
	problem.StorageMaterializationNeeded,
}

const problemInstancePattern = `^urn:lumilio:problem:[0-9a-f]{32}$`

// problemSchema is the schema of a Problem with its members (legacy:
// server/internal/api/openapi.go:292-306). A member is required when its row
// says so, which is the old rule (every integer member, and the members the
// old wire structs marked required, :319-343).
func problemSchema(problemType string, status int, members []problem.Member) *huma.Schema {
	properties := map[string]*huma.Schema{
		"type":     {Type: huma.TypeString, Format: "uri", Const: problemType},
		"instance": {Type: huma.TypeString, Format: "uri", Pattern: problemInstancePattern},
	}
	if status == 0 {
		minimum, maximum := 400.0, 599.0
		properties["status"] = &huma.Schema{Type: huma.TypeInteger, Minimum: &minimum, Maximum: &maximum}
	} else {
		properties["status"] = &huma.Schema{Type: huma.TypeInteger, Const: status}
	}
	required := []string{"type", "status", "instance"}
	addMembers(properties, &required, members)
	return &huma.Schema{Type: huma.TypeObject, AdditionalProperties: false, Required: required, Properties: properties}
}

// referenceSchema is the schema of a Problem reference (legacy:
// server/internal/api/openapi.go:308-317).
func referenceSchema(problemType string, members []problem.Member) *huma.Schema {
	properties := map[string]*huma.Schema{
		"type":      {Type: huma.TypeString, Format: "uri", Const: problemType},
		"instance":  {Type: huma.TypeString, Format: "uri", Pattern: problemInstancePattern},
		"retryable": {Type: huma.TypeBoolean},
	}
	required := []string{"type", "instance"}
	addMembers(properties, &required, members)
	return &huma.Schema{Type: huma.TypeObject, AdditionalProperties: false, Required: required, Properties: properties}
}

// addMembers documents a row's members (legacy:
// server/internal/api/openapi.go:319-341, addExtensions).
func addMembers(properties map[string]*huma.Schema, required *[]string, members []problem.Member) {
	for _, m := range members {
		switch m.Schema {
		case "integer":
			minimum := 1.0
			properties[m.Name] = &huma.Schema{Type: huma.TypeInteger, Minimum: &minimum}
		case "array[string]":
			properties[m.Name] = &huma.Schema{Type: huma.TypeArray, Items: &huma.Schema{Type: huma.TypeString}}
		default:
			properties[m.Name] = &huma.Schema{Type: huma.TypeString}
		}
		if m.Required {
			*required = append(*required, m.Name)
		}
	}
	sort.Strings(*required)
}

// problemSchemaName is the schema name of a Problem type: "…/storage/busy"
// is "StorageBusy" (legacy: server/internal/api/openapi.go:345-364).
func problemSchemaName(problemType string) string {
	path := strings.TrimPrefix(problemType, problem.Namespace)
	var result strings.Builder
	upper := true
	for _, char := range path {
		if char == '/' || char == '-' {
			upper = true
			continue
		}
		if upper {
			char = unicode.ToUpper(char)
			upper = false
		}
		result.WriteRune(char)
	}
	return result.String()
}
