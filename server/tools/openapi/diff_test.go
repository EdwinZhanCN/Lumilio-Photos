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
