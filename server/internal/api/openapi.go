package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"server/internal/api/httpx"
	"server/internal/api/problem"

	"github.com/danielgtaylor/huma/v2"
)

// The OpenAPI document of the registered operations is finished here, so
// the live spec ([httpx.OpenAPIPath]) and the exported one
// (server/docs/swagger.yaml, written by tools/openapi) are one document.
// Every error response becomes an RFC 9457 Problem with the exact union its
// operation can answer, and the Repository busy 503 is documented once.

const schemaRefPrefix = "#/components/schemas/"

// humaErrorSchema is the schema Huma registers for the error type httpx
// installs. Every operation documents its Problems explicitly, so the
// schema is referenced only by the `default` response Huma adds to an
// operation that declares no error at all; both are dropped.
var humaErrorSchema = reflect.TypeFor[httpx.Error]().Name()

// documentProblems finishes openapi once every operation is registered.
func documentProblems(openapi *huma.OpenAPI) {
	schemas := openapi.Components.Schemas.Map()
	errorRef := schemaRefPrefix + humaErrorSchema
	eachOperation(openapi, func(_, _ string, operation *huma.Operation) {
		if response := operation.Responses["default"]; response != nil && referencesSchema(response, errorRef) {
			delete(operation.Responses, "default")
		}
	})
	delete(schemas, humaErrorSchema)
	if document, err := json.Marshal(openapi); err != nil || strings.Contains(string(document), `"`+errorRef+`"`) {
		panic(fmt.Sprintf("a Huma operation still references the %s schema; declare its Problems through httpx (%v)", humaErrorSchema, err))
	}
	installProblemSchemas(schemas)
	addRepositoryBusyResponses(openapi)
	normalizeProblemResponses(openapi)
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
// repository/busy Problem (httpx maps every busy cause to it). The response
// is documented here, once, rather than in each operation's Problems: these
// operations' busy 503 comes only from this list. An operation that already
// documents a 503 gets the busy case added to that response's description.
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

func addRepositoryBusyResponses(openapi *huma.OpenAPI) {
	found := 0
	eachOperation(openapi, func(method, path string, operation *huma.Operation) {
		if !repositoryBusyOperations[strings.ToLower(method)+" "+path] {
			return
		}
		found++
		if existing := operation.Responses["503"]; existing != nil {
			existing.Description += "; or " + repositoryBusyDescription
			return
		}
		// normalizeProblemResponses gives it the Problem schema.
		operation.Responses["503"] = &huma.Response{Description: repositoryBusyDescription}
	})
	if found != len(repositoryBusyOperations) {
		panic(fmt.Sprintf("repositoryBusyOperations names %d operations, the spec has %d of them", len(repositoryBusyOperations), found))
	}
}

// normalizeProblemResponses documents every 4xx and 5xx response as
// application/problem+json with its exact Problem schema.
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

// installProblemSchemas adds the exact Problem schemas. No Go type may
// already own one of their names.
func installProblemSchemas(schemas map[string]*huma.Schema) {
	set := func(name string, schema *huma.Schema) {
		if _, taken := schemas[name]; taken {
			panic(fmt.Sprintf("schema name collision: Problem schema %s would replace a Go type's schema", name))
		}
		schemas[name] = schema
	}
	registered := problem.Registered()
	union := make([]*huma.Schema, 0, len(registered)+1)
	referenceUnion := make([]*huma.Schema, 0, len(registered))
	discriminator := map[string]string{"about:blank": schemaRefPrefix + "AboutBlankProblem"}
	referenceDiscriminator := make(map[string]string, len(registered))

	set("AboutBlankProblem", problemSchema("about:blank", 0, nil))
	union = append(union, &huma.Schema{Ref: schemaRefPrefix + "AboutBlankProblem"})

	for _, descriptor := range registered {
		name := problemSchemaName(descriptor.Type) + "Problem"
		refName := problemSchemaName(descriptor.Type) + "ProblemReference"
		set(name, problemSchema(descriptor.Type, descriptor.Status, descriptor.Extensions))
		set(refName, referenceSchema(descriptor.Type, descriptor.Extensions))
		union = append(union, &huma.Schema{Ref: schemaRefPrefix + name})
		referenceUnion = append(referenceUnion, &huma.Schema{Ref: schemaRefPrefix + refName})
		discriminator[descriptor.Type] = schemaRefPrefix + name
		referenceDiscriminator[descriptor.Type] = schemaRefPrefix + refName
	}

	set("ProblemResponse", &huma.Schema{
		OneOf:         union,
		Discriminator: &huma.Discriminator{PropertyName: "type", Mapping: discriminator},
	})
	set("ProblemReference", &huma.Schema{
		OneOf:         referenceUnion,
		Discriminator: &huma.Discriminator{PropertyName: "type", Mapping: referenceDiscriminator},
	})
	set("RateLimitedProblemResponse", problemSchema(
		problem.RateLimited.Type, problem.RateLimited.Status, problem.RateLimited.Extensions,
	))
	set("RepositoryConflictProblemResponse", problemSchema(
		problem.RepositoryConflict.Type, problem.RepositoryConflict.Status, problem.RepositoryConflict.Extensions,
	))
	set("RepositoryCreateProblemResponse", problemUnion(repositoryCreateProblems))
	set("RepositoryCommandProblemResponse", problemUnion(repositoryCommandProblems))
	set("RepositoryCandidateProblemResponse", problemUnion(repositoryCandidateProblems()))
}

// problemUnion is the discriminated union of the HTTP Problem schemas of
// descriptors, in their order.
func problemUnion(descriptors []problem.Descriptor) *huma.Schema {
	union := make([]*huma.Schema, 0, len(descriptors))
	discriminator := make(map[string]string, len(descriptors))
	for _, descriptor := range descriptors {
		ref := schemaRefPrefix + problemSchemaName(descriptor.Type) + "Problem"
		union = append(union, &huma.Schema{Ref: ref})
		discriminator[descriptor.Type] = ref
	}
	return &huma.Schema{
		OneOf:         union,
		Discriminator: &huma.Discriminator{PropertyName: "type", Mapping: discriminator},
	}
}

// repositoryCandidatePaths are the Docker and standalone candidate commands:
// admitted by the create-target assessment and executed as Repository
// commands, so their 409 is the union of both vocabularies.
var repositoryCandidatePaths = map[string]bool{
	"/api/v1/storage/candidates/open":    true,
	"/api/v1/storage/candidates/resolve": true,
}

// repositoryCandidateProblems is the exact 409 vocabulary of the candidate
// commands: every create refusal (the consent gate and the typed storage
// refusals, a Repository conflict) and every Repository command refusal.
func repositoryCandidateProblems() []problem.Descriptor {
	seen := make(map[string]bool, len(repositoryCreateProblems)+len(repositoryCommandProblems))
	union := make([]problem.Descriptor, 0, len(repositoryCreateProblems)+len(repositoryCommandProblems))
	for _, descriptor := range append(append([]problem.Descriptor(nil), repositoryCreateProblems...), repositoryCommandProblems...) {
		if seen[descriptor.Type] {
			continue
		}
		seen[descriptor.Type] = true
		union = append(union, descriptor)
	}
	return union
}

// repositoryCommandPaths are the Repository commands whose 409 is the exact
// command vocabulary below.
var repositoryCommandPaths = map[string]bool{
	"/api/v1/storage/repositories/{id}/rename": true,
	"/api/v1/storage/repositories/{id}/detach": true,
}

// repositoryCommandProblems is the exact 409 vocabulary of the Repository
// commands: a role-aware action refusal, a held barrier, ownership held
// elsewhere, an identity mismatch, an original that is still online, a
// destination volume whose name rules could not be qualified, or indexed
// names the destination volume cannot tell apart.
var repositoryCommandProblems = []problem.Descriptor{
	problem.StorageActionUnavailable,
	problem.StorageBusy,
	problem.StorageOwnershipUnavailable,
	problem.StorageIdentityMismatch,
	problem.StorageOriginalOnline,
	problem.StorageVolumeUnqualified,
	problem.StorageNameCollision,
}

// repositoryCreateProblems is the exact 409 vocabulary of the Repository
// create commands: a Repository conflict or one typed storage refusal.
var repositoryCreateProblems = []problem.Descriptor{
	problem.RepositoryConflict,
	problem.StorageConfirmationRequired,
	problem.StorageAssessmentStale,
	problem.StorageUnsupportedFilesystem,
	problem.StorageNotMountedVolume,
	problem.StorageObservationUnknown,
	problem.StoragePermissionDenied,
	problem.StorageMaterializationRequired,
}

const problemInstancePattern = `^urn:lumilio:problem:[0-9a-f]{32}$`

func problemSchema(problemType string, status int, extensions []problem.Extension) *huma.Schema {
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
	addExtensions(properties, &required, extensions)
	return &huma.Schema{Type: huma.TypeObject, AdditionalProperties: false, Required: required, Properties: properties}
}

func referenceSchema(problemType string, extensions []problem.Extension) *huma.Schema {
	properties := map[string]*huma.Schema{
		"type":      {Type: huma.TypeString, Format: "uri", Const: problemType},
		"instance":  {Type: huma.TypeString, Format: "uri", Pattern: problemInstancePattern},
		"retryable": {Type: huma.TypeBoolean},
	}
	required := []string{"type", "instance"}
	addExtensions(properties, &required, extensions)
	return &huma.Schema{Type: huma.TypeObject, AdditionalProperties: false, Required: required, Properties: properties}
}

func addExtensions(properties map[string]*huma.Schema, required *[]string, extensions []problem.Extension) {
	for _, extension := range extensions {
		switch extension.Schema {
		case "integer":
			minimum := 1.0
			properties[extension.Name] = &huma.Schema{Type: huma.TypeInteger, Minimum: &minimum}
			*required = append(*required, extension.Name)
		case "array[string]":
			properties[extension.Name] = &huma.Schema{Type: huma.TypeArray, Items: &huma.Schema{Type: huma.TypeString}}
			if requiredExtensions[extension.Name] {
				*required = append(*required, extension.Name)
			}
		default:
			properties[extension.Name] = &huma.Schema{Type: huma.TypeString}
			if requiredExtensions[extension.Name] {
				*required = append(*required, extension.Name)
			}
		}
	}
	sort.Strings(*required)
}

// requiredExtensions are the typed members a subtype always carries; the
// registry's wire structs mark them binding:"required" as well.
var requiredExtensions = map[string]bool{"conflict_type": true, "risks": true, "assessment_token": true, "action": true, "blockers": true}

// problemSchemaName is the schema name of a Problem type:
// "…/storage/busy" is "StorageBusy".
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
