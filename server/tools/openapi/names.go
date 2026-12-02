package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// packagePrefix is the Go package swag puts before a type name ("dto." in
// "dto.AssetDTO"). Schema names are the Go type names alone.
var packagePrefix = regexp.MustCompile(`^[a-z][a-z0-9_]*\.`)

// bareSchemaName drops the package prefix: "dto.AssetDTO" is "AssetDTO"; a
// name without one is returned unchanged.
func bareSchemaName(name string) string {
	return packagePrefix.ReplaceAllString(name, "")
}

// dropSchemaPackagePrefixes renames every component schema to its bare name
// and rewrites every reference to it. It returns bare name → swag name, and
// fails when two schemas would share a bare name: Go types of one name in
// two packages must be renamed in Go, since Huma, like this tool, names a
// schema after its type alone.
func dropSchemaPackagePrefixes(root *yaml.Node) (map[string]string, error) {
	schemas := mappingValue(mappingValue(root, "components"), "schemas")
	renamed := make(map[string]string, len(schemas.Content)/2)
	var collisions []string
	for index := 0; index+1 < len(schemas.Content); index += 2 {
		key := schemas.Content[index]
		bare := bareSchemaName(key.Value)
		if earlier, ok := renamed[bare]; ok {
			collisions = append(collisions, fmt.Sprintf("%s and %s are both %s", earlier, key.Value, bare))
			continue
		}
		renamed[bare] = key.Value
		key.Value = bare
	}
	if len(collisions) > 0 {
		sort.Strings(collisions)
		return nil, fmt.Errorf("schema name collision: %s", strings.Join(collisions, "; "))
	}
	walkNodes(root, func(current *yaml.Node) {
		if current.Kind == yaml.ScalarNode && strings.HasPrefix(current.Value, schemaRefPrefix) {
			current.Value = schemaRefPrefix + bareSchemaName(strings.TrimPrefix(current.Value, schemaRefPrefix))
		}
	})
	return renamed, nil
}
