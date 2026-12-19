package httpapi

import (
	"encoding/json"
	"errors"
	"sort"

	"gopkg.in/yaml.v3"
)

// Export writes the document of api as the old export pipeline wrote
// contract/openapi.json (legacy: server/tools/openapi/main.go:89-130, spec):
// the document as JSON, read back as YAML with every mapping in key order
// and every node in plain style, written as YAML and read back as a map,
// then JSON indented with four spaces and a final newline. Run Finish first.
func Export(api *API) ([]byte, error) {
	data, err := json.Marshal(api.huma.OpenAPI())
	if err != nil {
		return nil, err
	}
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return nil, err
	}
	if len(document.Content) == 0 {
		return nil, errors.New("httpapi: the document is empty")
	}
	sortMappingKeys(document.Content[0])
	walk(document.Content[0], func(n *yaml.Node) { n.Style = 0 })
	y, err := yaml.Marshal(&document)
	if err != nil {
		return nil, err
	}
	var decoded map[string]any
	if err := yaml.Unmarshal(y, &decoded); err != nil {
		return nil, err
	}
	j, err := json.MarshalIndent(decoded, "", "    ")
	if err != nil {
		return nil, err
	}
	return append(j, '\n'), nil
}

// walk visits n and every node under it (legacy: server/tools/openapi/main.go:132-139, walkNodes).
func walk(n *yaml.Node, visit func(*yaml.Node)) {
	visit(n)
	for _, c := range n.Content {
		walk(c, visit)
	}
}

// sortMappingKeys puts every mapping under n in key order (legacy:
// server/tools/openapi/main.go:141-160).
func sortMappingKeys(n *yaml.Node) {
	for _, c := range n.Content {
		sortMappingKeys(c)
	}
	if n.Kind != yaml.MappingNode {
		return
	}
	pairs := make([][2]*yaml.Node, 0, len(n.Content)/2)
	for i := 0; i+1 < len(n.Content); i += 2 {
		pairs = append(pairs, [2]*yaml.Node{n.Content[i], n.Content[i+1]})
	}
	sort.SliceStable(pairs, func(i, j int) bool { return pairs[i][0].Value < pairs[j][0].Value })
	n.Content = n.Content[:0]
	for _, p := range pairs {
		n.Content = append(n.Content, p[0], p[1])
	}
}
