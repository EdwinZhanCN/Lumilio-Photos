package main

import (
	"encoding/json"
	"fmt"
	"path"
	"reflect"
	"sort"
	"strings"

	"server/internal/api"
	"server/internal/api/httpx"

	"github.com/danielgtaylor/huma/v2"
	"gopkg.in/yaml.v3"
)

// humaErrorSchema is the schema Huma registers for the error type httpx
// installs. Every operation documents its Problems explicitly, so the
// schema is referenced only by the `default` response Huma adds to an
// operation that declares no error at all; both are dropped.
var humaErrorSchema = reflect.TypeFor[httpx.Error]().Name()

// mergeHumaOperations adds the operations registered through Huma to the
// swag document. It runs before the schema names lose their package prefix,
// so a swag name still says which Go package its type is in.
//
// An operation documented by both fails the export. A schema of one name in
// both is allowed only when both name the same Go type (a type that a gin
// handler and a Huma operation still share until its last gin handler
// moves); Huma's schema then replaces swag's.
func mergeHumaOperations(root *yaml.Node) (int, error) {
	humaAPI := httpx.NewSpecAPI()
	api.RegisterOperations(humaAPI, api.Operations{})
	openapi := humaAPI.OpenAPI()
	registry := openapi.Components.Schemas

	data, err := json.Marshal(openapi)
	if err != nil {
		return 0, err
	}
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return 0, err
	}
	humaRoot := document.Content[0]
	sortMappingKeys(humaRoot)
	walkNodes(humaRoot, func(current *yaml.Node) { current.Style = 0 })
	humaPaths := mappingValue(humaRoot, "paths")
	humaSchemas := mappingValue(mappingValue(humaRoot, "components"), "schemas")

	errorRef := schemaRefPrefix + humaErrorSchema
	for index := 1; index < len(humaPaths.Content); index += 2 {
		pathItem := humaPaths.Content[index]
		for operationIndex := 1; operationIndex < len(pathItem.Content); operationIndex += 2 {
			responses := mappingValue(pathItem.Content[operationIndex], "responses")
			if defaultResponse := mappingValueOrNil(responses, "default"); defaultResponse != nil && references(defaultResponse, errorRef) {
				deleteMappingValue(responses, "default")
			}
		}
	}
	deleteMappingValue(humaSchemas, humaErrorSchema)
	if references(humaRoot, errorRef) {
		return 0, fmt.Errorf("a Huma operation still references the %s schema; declare its Problems through httpx", humaErrorSchema)
	}

	// With every operation on Huma, swag documents no path and no schema.
	paths := mappingValue(root, "paths")
	paths.Style = 0
	for index := 0; index+1 < len(humaPaths.Content); index += 2 {
		route, humaItem := humaPaths.Content[index].Value, humaPaths.Content[index+1]
		swagItem := mappingValueOrNil(paths, route)
		if swagItem == nil {
			insertSorted(paths, route, humaItem)
			continue
		}
		for operationIndex := 0; operationIndex+1 < len(humaItem.Content); operationIndex += 2 {
			method := humaItem.Content[operationIndex].Value
			if mappingValueOrNil(swagItem, method) != nil {
				return 0, fmt.Errorf("%s %s is documented by both swag and Huma", strings.ToUpper(method), route)
			}
			insertSorted(swagItem, method, humaItem.Content[operationIndex+1])
		}
	}

	components := mappingValue(root, "components")
	schemas := mappingValueOrNil(components, "schemas")
	if schemas == nil {
		schemas = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		insertSorted(components, "schemas", schemas)
	}
	swagNames := make(map[string]string, len(schemas.Content)/2)
	for index := 0; index+1 < len(schemas.Content); index += 2 {
		swagNames[bareSchemaName(schemas.Content[index].Value)] = schemas.Content[index].Value
	}
	var collisions []string
	for index := 0; index+1 < len(humaSchemas.Content); index += 2 {
		name, schema := humaSchemas.Content[index].Value, humaSchemas.Content[index+1]
		swagName, shared := swagNames[name]
		if !shared {
			insertSorted(schemas, name, schema)
			continue
		}
		goType := registry.TypeFromRef(schemaRefPrefix + name)
		if goType == nil || swagName != path.Base(goType.PkgPath())+"."+name {
			collisions = append(collisions, fmt.Sprintf("%s (swag %s, Huma %v)", name, swagName, goType))
			continue
		}
		setMappingValue(schemas, swagName, schema)
	}
	if len(collisions) > 0 {
		sort.Strings(collisions)
		return 0, fmt.Errorf("schema names defined by both swag and Huma for different Go types: %s", strings.Join(collisions, "; "))
	}
	return humaOperationCount(openapi), nil
}

// humaOperationCount reports how many operations Huma documents.
func humaOperationCount(openapi *huma.OpenAPI) int {
	count := 0
	for _, item := range openapi.Paths {
		for _, operation := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete, item.Options, item.Head, item.Patch, item.Trace} {
			if operation != nil {
				count++
			}
		}
	}
	return count
}

func references(current *yaml.Node, ref string) bool {
	found := false
	walkNodes(current, func(child *yaml.Node) {
		if child.Kind == yaml.ScalarNode && child.Value == ref {
			found = true
		}
	})
	return found
}

// sortMappingKeys orders every mapping by key, as swag writes them, so the
// merged document is stable.
func sortMappingKeys(current *yaml.Node) {
	for _, child := range current.Content {
		sortMappingKeys(child)
	}
	if current.Kind != yaml.MappingNode {
		return
	}
	pairs := make([][2]*yaml.Node, 0, len(current.Content)/2)
	for index := 0; index+1 < len(current.Content); index += 2 {
		pairs = append(pairs, [2]*yaml.Node{current.Content[index], current.Content[index+1]})
	}
	sort.SliceStable(pairs, func(i, j int) bool { return pairs[i][0].Value < pairs[j][0].Value })
	current.Content = current.Content[:0]
	for _, pair := range pairs {
		current.Content = append(current.Content, pair[0], pair[1])
	}
}

// insertSorted adds key to a mapping whose keys are in order.
func insertSorted(mapping *yaml.Node, key string, value *yaml.Node) {
	position := len(mapping.Content)
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value > key {
			position = index
			break
		}
	}
	keyNode := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}
	mapping.Content = append(mapping.Content[:position], append([]*yaml.Node{keyNode, value}, mapping.Content[position:]...)...)
}
