// Command openapi writes the exported OpenAPI document and compares
// contracts.
//
//	go run ./tools/openapi export
//	go run ./tools/openapi diff --base <git ref>
//
// export runs inside `task dto`: it registers every Huma operation
// (server/internal/api.RegisterOperations, which also finishes the document
// with its Problem schemas) without touching a dependency, and writes the
// document the Server serves at /api/openapi.json to docs/swagger.yaml and
// docs/swagger.json, with every mapping in key order so the files are
// stable.
//
// diff compares the contract at a git ref with the working tree, field by
// field, and exits 1 when they differ. A schema whose name only lost its
// package prefix is counted as a rename, not a change. Run it from server/.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"

	"server/internal/api"
	"server/internal/api/httpx"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gopkg.in/yaml.v3"
)

const (
	specPath     = "docs/swagger.yaml"
	specJSONPath = "docs/swagger.json"
	// schemaRefPrefix starts every reference to a component schema.
	schemaRefPrefix = "#/components/schemas/"
)

func main() {
	gin.SetMode(gin.ReleaseMode)
	if len(os.Args) < 2 {
		usage()
	}
	switch os.Args[1] {
	case "export":
		export()
	case "diff":
		flags := flag.NewFlagSet("diff", flag.ExitOnError)
		base := flags.String("base", "", "git ref whose server/docs/swagger.json is the base contract")
		_ = flags.Parse(os.Args[2:])
		if *base == "" {
			usage()
		}
		os.Exit(runDiff(*base, os.Stdout))
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: openapi export | openapi diff --base <git ref>")
	os.Exit(2)
}

func export() {
	document, err := spec()
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile(specPath, document.yaml, 0o644); err != nil {
		panic(err)
	}
	if err := os.WriteFile(specJSONPath, document.json, 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("Wrote %d operations and %d schemas to %s and %s.\n", document.operations, document.schemas, specPath, specJSONPath)
}

// exported is the OpenAPI document as the files hold it.
type exported struct {
	yaml, json          []byte
	operations, schemas int
}

// spec registers every operation, as the Server does but with no
// dependencies, and renders the finished document.
func spec() (exported, error) {
	humaAPI := httpx.NewSpecAPI()
	api.RegisterOperations(humaAPI, api.Operations{})
	openapi := humaAPI.OpenAPI()
	data, err := json.Marshal(openapi)
	if err != nil {
		return exported{}, err
	}
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return exported{}, err
	}
	root := document.Content[0]
	sortMappingKeys(root)
	walkNodes(root, func(current *yaml.Node) { current.Style = 0 })
	yamlDocument, err := yaml.Marshal(&document)
	if err != nil {
		return exported{}, err
	}
	var decoded map[string]any
	if err := yaml.Unmarshal(yamlDocument, &decoded); err != nil {
		return exported{}, err
	}
	jsonDocument, err := json.MarshalIndent(decoded, "", "    ")
	if err != nil {
		return exported{}, err
	}
	operations := 0
	for _, item := range openapi.Paths {
		for _, operation := range []*huma.Operation{item.Get, item.Put, item.Post, item.Delete, item.Options, item.Head, item.Patch, item.Trace} {
			if operation != nil {
				operations++
			}
		}
	}
	return exported{
		yaml:       yamlDocument,
		json:       append(jsonDocument, '\n'),
		operations: operations,
		schemas:    len(openapi.Components.Schemas.Map()),
	}, nil
}

func walkNodes(current *yaml.Node, visit func(*yaml.Node)) {
	visit(current)
	for _, child := range current.Content {
		walkNodes(child, visit)
	}
}

// sortMappingKeys orders every mapping by key, so the exported document is
// stable.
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
