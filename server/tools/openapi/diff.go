package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"sort"
	"strings"
)

// runDiff compares the contract at base with the working tree's and writes
// the report. It returns the exit status: 0 when the contracts are equal
// apart from schema renames, 1 when they differ, 2 when a spec is unreadable.
func runDiff(base string, out io.Writer) int {
	baseData, err := exec.Command("git", "show", base+":./"+specJSONPath).Output()
	if err != nil {
		fmt.Fprintf(out, "openapi diff: read %s at %s: %v\n", specJSONPath, base, err)
		return 2
	}
	headData, err := os.ReadFile(specJSONPath)
	if err != nil {
		fmt.Fprintf(out, "openapi diff: read %s: %v\n", specJSONPath, err)
		return 2
	}
	report, err := diffContracts(baseData, headData)
	if err != nil {
		fmt.Fprintf(out, "openapi diff: %v\n", err)
		return 2
	}
	fmt.Fprintf(out, "openapi diff: %s → working tree\n", base)
	report.write(out)
	if len(report.changes) > 0 {
		return 1
	}
	return 0
}

// contractReport is the semantic difference of two OpenAPI documents.
type contractReport struct {
	// renamed counts base schemas whose name only lost its package prefix.
	renamed int
	// changes are JSON Pointers into the documents, each with what happened.
	changes []string
}

func (r contractReport) write(out io.Writer) {
	if r.renamed > 0 {
		fmt.Fprintf(out, "  %d schema names lost their package prefix (a rename, not a contract change)\n", r.renamed)
	}
	if len(r.changes) == 0 {
		fmt.Fprintln(out, "  no contract change")
		return
	}
	fmt.Fprintf(out, "  %d contract changes:\n", len(r.changes))
	for _, change := range r.changes {
		fmt.Fprintf(out, "    %s\n", change)
	}
}

// diffContracts decodes both documents, names every schema without its
// package prefix on both sides, and compares them value by value.
func diffContracts(baseData, headData []byte) (contractReport, error) {
	var base, head any
	if err := json.Unmarshal(baseData, &base); err != nil {
		return contractReport{}, fmt.Errorf("base: %w", err)
	}
	if err := json.Unmarshal(headData, &head); err != nil {
		return contractReport{}, fmt.Errorf("working tree: %w", err)
	}
	var report contractReport
	base, report.renamed = canonicalSchemaNames(base)
	head, _ = canonicalSchemaNames(head)
	compareValues("", base, head, &report.changes)
	sort.Strings(report.changes)
	return report, nil
}

// canonicalSchemaNames returns the document with bare schema names and
// references, and how many schema names it had to change.
func canonicalSchemaNames(document any) (any, int) {
	renamed := 0
	if root, ok := document.(map[string]any); ok {
		if components, ok := root["components"].(map[string]any); ok {
			if schemas, ok := components["schemas"].(map[string]any); ok {
				bare := make(map[string]any, len(schemas))
				for name, schema := range schemas {
					if bareSchemaName(name) != name {
						renamed++
					}
					bare[bareSchemaName(name)] = schema
				}
				components["schemas"] = bare
			}
		}
	}
	return canonicalReferences(document), renamed
}

func canonicalReferences(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			typed[key] = canonicalReferences(child)
		}
		return typed
	case []any:
		for index, child := range typed {
			typed[index] = canonicalReferences(child)
		}
		return typed
	case string:
		if strings.HasPrefix(typed, schemaRefPrefix) {
			return schemaRefPrefix + bareSchemaName(strings.TrimPrefix(typed, schemaRefPrefix))
		}
		return typed
	default:
		return value
	}
}

// compareValues records every place the two values differ. Objects are
// compared member by member and arrays element by element, so a change is
// reported where it happened rather than at its operation or schema.
func compareValues(pointer string, base, head any, changes *[]string) {
	baseObject, baseIsObject := base.(map[string]any)
	headObject, headIsObject := head.(map[string]any)
	if baseIsObject && headIsObject {
		keys := make(map[string]bool, len(baseObject)+len(headObject))
		for key := range baseObject {
			keys[key] = true
		}
		for key := range headObject {
			keys[key] = true
		}
		for key := range keys {
			child := pointer + "/" + escapePointer(key)
			baseValue, inBase := baseObject[key]
			headValue, inHead := headObject[key]
			switch {
			case !inHead:
				*changes = append(*changes, "removed "+child)
			case !inBase:
				*changes = append(*changes, "added   "+child)
			default:
				compareValues(child, baseValue, headValue, changes)
			}
		}
		return
	}
	baseArray, baseIsArray := base.([]any)
	headArray, headIsArray := head.([]any)
	if baseIsArray && headIsArray && len(baseArray) == len(headArray) {
		for index := range baseArray {
			compareValues(fmt.Sprintf("%s/%d", pointer, index), baseArray[index], headArray[index], changes)
		}
		return
	}
	if !reflect.DeepEqual(base, head) {
		*changes = append(*changes, fmt.Sprintf("changed %s: %s → %s", pointer, compact(base), compact(head)))
	}
}

func escapePointer(key string) string {
	return strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
}

// compact renders a value on one line, shortened past 120 characters.
func compact(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	if len(data) > 120 {
		return string(data[:117]) + "..."
	}
	return string(data)
}
