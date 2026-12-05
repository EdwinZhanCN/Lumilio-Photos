package main

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/require"
)

const diffBase = `{
  "paths": {"/a/{id}": {"get": {"responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/dto.Item"}}}}}}}},
  "components": {"schemas": {
    "dto.Item": {"type": "object", "required": ["id"], "properties": {"id": {"type": "string"}}},
    "api.ProblemResponse": {"oneOf": [{"$ref": "#/components/schemas/api.AboutBlankProblem"}]},
    "api.AboutBlankProblem": {"type": "object"}
  }}
}`

func TestDiffContractsCountsAPrefixDropAsARenameOnly(t *testing.T) {
	head := `{
  "paths": {"/a/{id}": {"get": {"responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Item"}}}}}}}},
  "components": {"schemas": {
    "Item": {"type": "object", "required": ["id"], "properties": {"id": {"type": "string"}}},
    "ProblemResponse": {"oneOf": [{"$ref": "#/components/schemas/AboutBlankProblem"}]},
    "AboutBlankProblem": {"type": "object"}
  }}
}`
	report, err := diffContracts([]byte(diffBase), []byte(head))
	require.NoError(t, err)
	require.Equal(t, 3, report.renamed)
	require.Empty(t, report.changes)

	var out bytes.Buffer
	report.write(&out)
	require.Contains(t, out.String(), "3 schema names lost their package prefix")
	require.Contains(t, out.String(), "no contract change")
}

func TestDiffContractsReportsEveryChangeWhereItHappened(t *testing.T) {
	head := `{
  "paths": {
    "/a/{id}": {"get": {"responses": {"200": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/Item"}}}}}}},
    "/b": {"post": {}}
  },
  "components": {"schemas": {
    "Item": {"type": "object", "required": [], "properties": {"id": {"type": "string"}, "name": {"type": "string"}}},
    "ProblemResponse": {"oneOf": [{"$ref": "#/components/schemas/AboutBlankProblem"}]}
  }}
}`
	report, err := diffContracts([]byte(diffBase), []byte(head))
	require.NoError(t, err)
	require.Equal(t, []string{
		`added   /components/schemas/Item/properties/name`,
		`added   /paths/~1b`,
		`changed /components/schemas/Item/required: ["id"] → []`,
		`removed /components/schemas/AboutBlankProblem`,
	}, report.changes)
}

func TestDiffContractsIgnoresSpellingsOfTheSameContract(t *testing.T) {
	base := `{"paths": {"/a": {"post": {
    "parameters": [{"in": "query", "name": "q", "schema": {"type": "string"}}],
    "requestBody": {"content": {"application/json": {"schema": {"oneOf": [{"type": "object"}, {"$ref": "#/components/schemas/dto.In", "summary": "request"}]}}}}}}},
  "components": {"schemas": {"dto.In": {"type": "object", "required": ["b", "a"], "properties": {"l": {"type": "array", "uniqueItems": false}}}}}}`
	head := `{"paths": {"/a": {"post": {
    "parameters": [{"in": "query", "name": "q", "explode": false, "schema": {"type": "string"}}],
    "requestBody": {"content": {"application/json": {"schema": {"$ref": "#/components/schemas/In"}}}}}}},
  "components": {"schemas": {"In": {"type": "object", "required": ["a", "b"], "properties": {"l": {"type": "array"}}}}}}`
	report, err := diffContracts([]byte(base), []byte(head))
	require.NoError(t, err)
	require.Empty(t, report.changes)
}

func TestDiffReportGroupsChangesByKind(t *testing.T) {
	report := contractReport{changes: []string{
		`added   /components/schemas/In/additionalProperties`,
		`added   /components/schemas/In/properties/n/format`,
		`added   /components/schemas/In/required`,
		`added   /paths/~1b`,
		`changed /components/schemas/In/required/0: "a" → "b"`,
		`changed /paths/~1a/get/summary: "x" → "y"`,
	}}
	var out bytes.Buffer
	report.write(&out)
	require.Equal(t, `  6 contract changes:
  other changes (1):
    added   /paths/~1b
  required flags (2):
    added   /components/schemas/In/required
    changed /components/schemas/In/required/0: "a" → "b"
  closed objects (additionalProperties) (1):
    added   /components/schemas/In/additionalProperties
  formats of fields whose type is unchanged (1):
    added   /components/schemas/In/properties/n/format
  documentation (description, summary, examples) (1):
    changed /paths/~1a/get/summary: "x" → "y"
`, out.String())
}
