package main

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// The committed spec is the export of the registered operations: `task
// dto` was run after the last contract change.
func TestCommittedSpecIsTheExport(t *testing.T) {
	document, err := spec()
	require.NoError(t, err)
	committed, err := os.ReadFile("../../" + specPath)
	require.NoError(t, err)
	require.Equal(t, string(committed), string(document.yaml), "server/docs/swagger.yaml is stale; run task dto")
	committedJSON, err := os.ReadFile("../../" + specJSONPath)
	require.NoError(t, err)
	require.Equal(t, string(committedJSON), string(document.json), "server/docs/swagger.json is stale; run task dto")
}

// The exported spec names every schema after its Go type without a package
// prefix, and every reference names a schema it defines.
func TestExportedSpecNamesSchemasWithoutPackage(t *testing.T) {
	document, err := spec()
	require.NoError(t, err)
	var root map[string]any
	require.NoError(t, yaml.Unmarshal(document.yaml, &root))
	schemas := root["components"].(map[string]any)["schemas"].(map[string]any)
	for name := range schemas {
		require.Equalf(t, name, bareSchemaName(name), "schema %s keeps its package prefix", name)
	}
	var walk func(any)
	walk = func(value any) {
		switch typed := value.(type) {
		case map[string]any:
			for _, child := range typed {
				walk(child)
			}
		case []any:
			for _, child := range typed {
				walk(child)
			}
		case string:
			if name, ok := strings.CutPrefix(typed, schemaRefPrefix); ok {
				require.Equalf(t, name, bareSchemaName(name), "reference %s keeps its package prefix", typed)
				require.Containsf(t, schemas, name, "reference %s names no schema", typed)
			}
		}
	}
	walk(root)
}
