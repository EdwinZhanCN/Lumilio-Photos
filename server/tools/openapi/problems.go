package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"server/internal/api/problem"

	"gopkg.in/yaml.v3"
)

// problemReferenceSchema is the name swag gives problem.Reference; every
// reference to it becomes the exact ProblemReference union.
const problemReferenceSchema = "problem.Reference"

// rewriteProblemReferenceSchemas runs before the prefix is dropped, while the
// swag name of problem.Reference still tells it apart.
func rewriteProblemReferenceSchemas(root, schemas *yaml.Node) {
	walkNodes(root, func(current *yaml.Node) {
		if current.Kind == yaml.ScalarNode && current.Value == schemaRefPrefix+problemReferenceSchema {
			current.Value = schemaRefPrefix + "ProblemReference"
		}
	})
	deleteMappingValue(schemas, problemReferenceSchema)
}

// repositoryBusyOperations open a Repository handle while they answer, so a
// Repository under a maintenance barrier answers them with the 503
// repository/busy Problem (api.WriteProblem maps every busy cause to it).
// The response is documented here, once, rather than by an @Failure 503
// annotation on each handler: these operations' busy 503 comes only from
// this list. An operation that already documents a 503 gets the busy case
// added to that response's description.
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

func addRepositoryBusyResponses(paths *yaml.Node) {
	found := 0
	for index := 0; index+1 < len(paths.Content); index += 2 {
		path, pathItem := paths.Content[index].Value, paths.Content[index+1]
		for operationIndex := 0; operationIndex+1 < len(pathItem.Content); operationIndex += 2 {
			method := pathItem.Content[operationIndex].Value
			if !repositoryBusyOperations[method+" "+path] {
				continue
			}
			found++
			responses := mappingValue(pathItem.Content[operationIndex+1], "responses")
			if existing := mappingValueOrNil(responses, "503"); existing != nil {
				description := mappingValue(existing, "description")
				description.Value += "; or " + repositoryBusyDescription
				continue
			}
			// normalizeResponses fills content with the Problem schema.
			setMappingValue(responses, "503", node(map[string]any{"content": map[string]any{}, "description": repositoryBusyDescription}))
		}
	}
	if found != len(repositoryBusyOperations) {
		panic(fmt.Sprintf("repositoryBusyOperations names %d operations, the spec has %d of them", len(repositoryBusyOperations), found))
	}
}

func normalizeResponses(paths *yaml.Node) int {
	count := 0
	for index := 0; index+1 < len(paths.Content); index += 2 {
		path := paths.Content[index].Value
		if !strings.HasPrefix(path, "/api/v1") {
			continue
		}
		pathItem := paths.Content[index+1]
		for operationIndex := 0; operationIndex+1 < len(pathItem.Content); operationIndex += 2 {
			method := pathItem.Content[operationIndex].Value
			if !isHTTPMethod(method) {
				continue
			}
			responses := mappingValueOrNil(pathItem.Content[operationIndex+1], "responses")
			if responses == nil {
				continue
			}
			for responseIndex := 0; responseIndex+1 < len(responses.Content); responseIndex += 2 {
				status, err := strconv.Atoi(responses.Content[responseIndex].Value)
				if err != nil || status < 400 || status > 599 {
					continue
				}
				response := responses.Content[responseIndex+1]
				setMappingValue(response, "content", node(map[string]any{
					problem.MediaType: map[string]any{"schema": map[string]any{"$ref": problemSchemaRef(path, status)}},
				}))
				count++
			}
		}
	}
	return count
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

// installProblemSchemas writes the exact Problem schemas. renamed maps every
// prefix-free schema name to the swag name it came from; a Problem schema may
// replace only a type of package api (whose Go names are these schemas).
func installProblemSchemas(schemas *yaml.Node, renamed map[string]string) {
	registered := problem.Registered()
	union := make([]any, 0, len(registered)+1)
	referenceUnion := make([]any, 0, len(registered))
	discriminator := map[string]any{"about:blank": schemaRefPrefix + "AboutBlankProblem"}
	referenceDiscriminator := make(map[string]any, len(registered))

	setMappingValue(schemas, "AboutBlankProblem", node(problemSchema("about:blank", 0, nil)))
	union = append(union, map[string]any{"$ref": schemaRefPrefix + "AboutBlankProblem"})

	for _, descriptor := range registered {
		name := schemaName(descriptor.Type) + "Problem"
		refName := schemaName(descriptor.Type) + "ProblemReference"
		ref := schemaRefPrefix + name
		referenceRef := schemaRefPrefix + refName
		setProblemSchema(schemas, renamed, name, node(problemSchema(descriptor.Type, descriptor.Status, descriptor.Extensions)))
		setProblemSchema(schemas, renamed, refName, node(referenceSchema(descriptor.Type, descriptor.Extensions)))
		union = append(union, map[string]any{"$ref": ref})
		referenceUnion = append(referenceUnion, map[string]any{"$ref": referenceRef})
		discriminator[descriptor.Type] = ref
		referenceDiscriminator[descriptor.Type] = referenceRef
	}

	setProblemSchema(schemas, renamed, "ProblemResponse", node(map[string]any{
		"oneOf": union,
		"discriminator": map[string]any{
			"propertyName": "type",
			"mapping":      discriminator,
		},
	}))
	setProblemSchema(schemas, renamed, "ProblemReference", node(map[string]any{
		"oneOf": referenceUnion,
		"discriminator": map[string]any{
			"propertyName": "type",
			"mapping":      referenceDiscriminator,
		},
	}))
	setProblemSchema(schemas, renamed, "RateLimitedProblemResponse", node(problemSchema(
		problem.RateLimited.Type, problem.RateLimited.Status, problem.RateLimited.Extensions,
	)))
	setProblemSchema(schemas, renamed, "RepositoryConflictProblemResponse", node(problemSchema(
		problem.RepositoryConflict.Type, problem.RepositoryConflict.Status, problem.RepositoryConflict.Extensions,
	)))
	setProblemSchema(schemas, renamed, "StorageConfirmationRequiredProblemResponse", node(problemSchema(
		problem.StorageConfirmationRequired.Type, problem.StorageConfirmationRequired.Status, problem.StorageConfirmationRequired.Extensions,
	)))
	createUnion := make([]any, 0, len(repositoryCreateProblems))
	createDiscriminator := make(map[string]any, len(repositoryCreateProblems))
	for _, descriptor := range repositoryCreateProblems {
		ref := schemaRefPrefix + schemaName(descriptor.Type) + "Problem"
		createUnion = append(createUnion, map[string]any{"$ref": ref})
		createDiscriminator[descriptor.Type] = ref
	}
	setProblemSchema(schemas, renamed, "RepositoryCreateProblemResponse", node(map[string]any{
		"oneOf": createUnion,
		"discriminator": map[string]any{
			"propertyName": "type",
			"mapping":      createDiscriminator,
		},
	}))
	commandUnion := make([]any, 0, len(repositoryCommandProblems))
	commandDiscriminator := make(map[string]any, len(repositoryCommandProblems))
	for _, descriptor := range repositoryCommandProblems {
		ref := schemaRefPrefix + schemaName(descriptor.Type) + "Problem"
		commandUnion = append(commandUnion, map[string]any{"$ref": ref})
		commandDiscriminator[descriptor.Type] = ref
	}
	setProblemSchema(schemas, renamed, "RepositoryCommandProblemResponse", node(map[string]any{
		"oneOf": commandUnion,
		"discriminator": map[string]any{
			"propertyName": "type",
			"mapping":      commandDiscriminator,
		},
	}))
	candidateUnion := make([]any, 0, len(repositoryCandidateProblems()))
	candidateDiscriminator := make(map[string]any, len(repositoryCandidateProblems()))
	for _, descriptor := range repositoryCandidateProblems() {
		ref := schemaRefPrefix + schemaName(descriptor.Type) + "Problem"
		candidateUnion = append(candidateUnion, map[string]any{"$ref": ref})
		candidateDiscriminator[descriptor.Type] = ref
	}
	setProblemSchema(schemas, renamed, "RepositoryCandidateProblemResponse", node(map[string]any{
		"oneOf": candidateUnion,
		"discriminator": map[string]any{
			"propertyName": "type",
			"mapping":      candidateDiscriminator,
		},
	}))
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

func problemSchema(problemType string, status int, extensions []problem.Extension) map[string]any {
	properties := map[string]any{
		"type":     map[string]any{"type": "string", "format": "uri", "const": problemType},
		"instance": map[string]any{"type": "string", "format": "uri", "pattern": `^urn:lumilio:problem:[0-9a-f]{32}$`},
	}
	if status == 0 {
		properties["status"] = map[string]any{"type": "integer", "minimum": 400, "maximum": 599}
	} else {
		properties["status"] = map[string]any{"type": "integer", "const": status}
	}
	required := []string{"type", "status", "instance"}
	addExtensions(properties, &required, extensions)
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             required,
		"properties":           properties,
	}
}

func referenceSchema(problemType string, extensions []problem.Extension) map[string]any {
	properties := map[string]any{
		"type":      map[string]any{"type": "string", "format": "uri", "const": problemType},
		"instance":  map[string]any{"type": "string", "format": "uri", "pattern": `^urn:lumilio:problem:[0-9a-f]{32}$`},
		"retryable": map[string]any{"type": "boolean"},
	}
	required := []string{"type", "instance"}
	addExtensions(properties, &required, extensions)
	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             required,
		"properties":           properties,
	}
}

func addExtensions(properties map[string]any, required *[]string, extensions []problem.Extension) {
	for _, extension := range extensions {
		switch extension.Schema {
		case "integer":
			properties[extension.Name] = map[string]any{"type": "integer", "minimum": 1}
			*required = append(*required, extension.Name)
		case "array[string]":
			properties[extension.Name] = map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
			if requiredExtensions[extension.Name] {
				*required = append(*required, extension.Name)
			}
		default:
			properties[extension.Name] = map[string]any{"type": "string"}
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

func schemaName(problemType string) string {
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

func setProblemSchema(schemas *yaml.Node, renamed map[string]string, name string, value *yaml.Node) {
	if original, ok := renamed[name]; ok && !strings.HasPrefix(original, "api.") {
		panic(fmt.Sprintf("schema name collision: Problem schema %s would replace %s", name, original))
	}
	setMappingValue(schemas, name, value)
}

func node(value any) *yaml.Node {
	var encoded yaml.Node
	if err := encoded.Encode(value); err != nil {
		panic(err)
	}
	return &encoded
}

func mappingValue(mapping *yaml.Node, key string) *yaml.Node {
	value := mappingValueOrNil(mapping, key)
	if value == nil {
		panic("missing OpenAPI mapping key: " + key)
	}
	return value
}

func mappingValueOrNil(mapping *yaml.Node, key string) *yaml.Node {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value == key {
			return mapping.Content[index+1]
		}
	}
	return nil
}

func setMappingValue(mapping *yaml.Node, key string, value *yaml.Node) {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value == key {
			mapping.Content[index+1] = value
			return
		}
	}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

func deleteMappingValue(mapping *yaml.Node, key string) {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value == key {
			mapping.Content = append(mapping.Content[:index], mapping.Content[index+2:]...)
			return
		}
	}
}

func isHTTPMethod(value string) bool {
	switch value {
	case "get", "put", "post", "delete", "options", "head", "patch", "trace":
		return true
	default:
		return false
	}
}
