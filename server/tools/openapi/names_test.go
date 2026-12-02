package main

import (
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func parseSpec(t *testing.T, text string) *yaml.Node {
	t.Helper()
	var document yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(text), &document))
	return document.Content[0]
}

func TestDropSchemaPackagePrefixesRenamesSchemasAndReferences(t *testing.T) {
	root := parseSpec(t, `
paths:
  /a:
    get:
      responses:
        "200":
          content:
            application/json:
              schema: {$ref: "#/components/schemas/dto.AssetDTO"}
components:
  schemas:
    dto.AssetDTO:
      properties:
        kind: {$ref: "#/components/schemas/dbtypes.AssetType"}
    dbtypes.AssetType: {type: string}
    Bare: {type: string}
`)
	renamed, err := dropSchemaPackagePrefixes(root)
	require.NoError(t, err)
	require.Equal(t, map[string]string{
		"AssetDTO": "dto.AssetDTO", "AssetType": "dbtypes.AssetType", "Bare": "Bare",
	}, renamed)

	out, err := yaml.Marshal(root)
	require.NoError(t, err)
	require.NotContains(t, string(out), "dto.")
	require.NotContains(t, string(out), "dbtypes.")
	require.Contains(t, string(out), `"#/components/schemas/AssetDTO"`)
	require.Contains(t, string(out), `"#/components/schemas/AssetType"`)
}

func TestDropSchemaPackagePrefixesFailsOnCollision(t *testing.T) {
	root := parseSpec(t, `
components:
  schemas:
    dto.Summary: {type: object}
    processing.Summary: {type: object}
`)
	_, err := dropSchemaPackagePrefixes(root)
	require.ErrorContains(t, err, "dto.Summary and processing.Summary are both Summary")
}

func TestProblemSchemaMayReplaceOnlyAnAPIType(t *testing.T) {
	schemas := parseSpec(t, `{ProblemResponse: {type: object}, AboutBlankProblem: {type: object}}`)
	value := node(map[string]any{"type": "object"})

	require.NotPanics(t, func() {
		setProblemSchema(schemas, map[string]string{"ProblemResponse": "api.ProblemResponse"}, "ProblemResponse", value)
	})
	require.PanicsWithValue(t,
		"schema name collision: Problem schema AboutBlankProblem would replace dto.AboutBlankProblem",
		func() {
			setProblemSchema(schemas, map[string]string{"AboutBlankProblem": "dto.AboutBlankProblem"}, "AboutBlankProblem", value)
		})
}

// The committed spec is normalized: no schema name or reference keeps a
// package prefix.
func TestGeneratedSpecNamesSchemasWithoutPackage(t *testing.T) {
	root := loadGeneratedSpec(t)
	schemas := mappingValue(mappingValue(root, "components"), "schemas")
	for index := 0; index < len(schemas.Content); index += 2 {
		name := schemas.Content[index].Value
		require.Equalf(t, name, bareSchemaName(name), "schema %s keeps its package prefix", name)
	}
	walkNodes(root, func(current *yaml.Node) {
		if current.Kind == yaml.ScalarNode && len(current.Value) > len(schemaRefPrefix) &&
			current.Value[:len(schemaRefPrefix)] == schemaRefPrefix {
			name := current.Value[len(schemaRefPrefix):]
			require.Equalf(t, name, bareSchemaName(name), "reference %s keeps its package prefix", current.Value)
			require.NotNilf(t, mappingValueOrNil(schemas, name), "reference %s names no schema", current.Value)
		}
	})
}
