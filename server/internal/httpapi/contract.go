// Package httpapi is the HTTP edge: the huma API over gin bound to the
// contract (Register, Operation, Call, Finish, Export), the gates, the
// Problem encoder and the transport's own answers (DESIGN 9, amendment 483).
package httpapi

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

//go:embed openapi.json
var contractJSON []byte

//go:embed gates.tsv
var gatesTSV string

//go:embed read-writes.tsv
var readWritesTSV string

//go:embed skip-validate-body.tsv
var skipValidateBodyTSV string

// ContractDocument is the embedded copy of contract/openapi.json, the
// document Export must write byte for byte (DESIGN 9.1). The caller must not
// change it.
func ContractDocument() []byte { return contractJSON }

// contractOp is one operation of the contract: its method (upper case), its
// path as the contract writes it, the ordered gate of the old registration
// and whether its success response is an event stream (DESIGN 9.1, 9.2, 9.5).
type contractOp struct {
	Method string
	Path   string
	Gate   []Guard
	Stream bool
}

// Key is "METHOD path", the identity of an operation.
func (o contractOp) Key() string { return o.Method + " " + o.Path }

var httpMethods = map[string]bool{
	"get": true, "put": true, "post": true, "delete": true, "options": true,
	"head": true, "patch": true, "trace": true,
}

// contractOps reads the operations of the embedded contract with their
// gates, in path and method order. It fails when an operation has no gate
// row, a gate row names no operation, or a gate is not a list of known
// guards.
func contractOps() ([]contractOp, error) {
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(contractJSON, &doc); err != nil {
		return nil, fmt.Errorf("httpapi: embedded contract: %w", err)
	}
	gates, err := parseGates(gatesTSV)
	if err != nil {
		return nil, err
	}
	var ops []contractOp
	seen := map[string]bool{}
	for path, item := range doc.Paths {
		for method, raw := range item {
			if !httpMethods[method] {
				continue
			}
			op := contractOp{Method: strings.ToUpper(method), Path: path}
			var body struct {
				Responses map[string]struct {
					Content map[string]json.RawMessage `json:"content"`
				} `json:"responses"`
			}
			if err := json.Unmarshal(raw, &body); err != nil {
				return nil, fmt.Errorf("httpapi: embedded contract: %s %s: %w", op.Method, path, err)
			}
			for _, resp := range body.Responses {
				if _, ok := resp.Content["text/event-stream"]; ok {
					op.Stream = true
				}
			}
			g, ok := gates[op.Key()]
			if !ok {
				return nil, fmt.Errorf("httpapi: gates.tsv has no row for %s", op.Key())
			}
			op.Gate = g
			seen[op.Key()] = true
			ops = append(ops, op)
		}
	}
	for k := range gates {
		if !seen[k] {
			return nil, fmt.Errorf("httpapi: gates.tsv names %s, which is not a contract operation", k)
		}
	}
	sort.Slice(ops, func(i, j int) bool {
		if ops[i].Path != ops[j].Path {
			return ops[i].Path < ops[j].Path
		}
		return ops[i].Method < ops[j].Method
	})
	return ops, nil
}

// readWrites is the set of "METHOD path" of the GET routes that write
// (DESIGN 9.3): the rows of read-writes.tsv.
func readWrites() map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(readWritesTSV, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 2 || f[0] == "method" {
			continue
		}
		out[f[0]+" "+f[1]] = true
	}
	return out
}

// parseSkipList reads skip-validate-body.tsv: method, path and why. Its rows
// are the old registrations with SkipValidateBody: true (DESIGN 9.1).
func parseSkipList(tsv string) (map[string]bool, error) {
	out := map[string]bool{}
	for n, line := range strings.Split(tsv, "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) < 2 {
			return nil, fmt.Errorf("httpapi: skip-validate-body.tsv line %d: want method, path and why", n+1)
		}
		if f[0] == "method" {
			continue
		}
		key := f[0] + " " + f[1]
		if out[key] {
			return nil, fmt.Errorf("httpapi: skip-validate-body.tsv line %d: %s is listed twice", n+1, key)
		}
		out[key] = true
	}
	return out, nil
}

// The contract's operations, the gates, the read-writes and the skip list are
// read once, when the package is loaded; they never change.
var (
	loadedOps, loadedOpsErr   = contractOps()
	loadedSkip, loadedSkipErr = parseSkipList(skipValidateBodyTSV)
	loadedReadWrites          = readWrites()
)

// contractIndex is the contract operations by key.
func contractIndex() (map[string]contractOp, error) {
	if loadedOpsErr != nil {
		return nil, loadedOpsErr
	}
	out := make(map[string]contractOp, len(loadedOps))
	for _, op := range loadedOps {
		out[op.Key()] = op
	}
	return out, nil
}
