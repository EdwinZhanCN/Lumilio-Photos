// Command sqlcgen is the code generator of the store packages: a process
// plugin of sqlc (format json) that turns each query of a store's queries.sql
// into a query constant, a parameter struct, a row struct and one function over
// db.Query or db.Tx (DESIGN 6.2, amendment 482). The generated file imports
// internal/kernel/db and nothing else, so it obeys every rule a hand-written
// store file obeys (purity, tx-capability, sql-case, one-writer).
//
// It is not a module dependency: sqlc runs it as a subprocess. `task sqlc`
// builds it to bin/sqlc-gen-lumilio and runs the pinned sqlc against sqlc.json;
// `task check:sqlc` does the same through `sqlc diff`.
//
// Protocol: sqlc writes the GenerateRequest of protos/plugin/codegen.proto as
// protojson (proto field names) to stdin and reads a GenerateResponse from
// stdout. Only the fields read below are decoded.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
)

func main() {
	if err := run(os.Stdin, os.Stdout, os.ReadFile); err != nil {
		fmt.Fprintln(os.Stderr, "sqlc-gen-lumilio:", err)
		os.Exit(1)
	}
}

func run(in io.Reader, out io.Writer, read func(string) ([]byte, error)) error {
	var req request
	if err := json.NewDecoder(in).Decode(&req); err != nil {
		return fmt.Errorf("decode request: %w", err)
	}
	files, err := generate(req, read)
	if err != nil {
		return err
	}
	resp := response{Files: []respFile{}}
	for _, f := range files {
		resp.Files = append(resp.Files, respFile{Name: f.name, Contents: f.contents})
	}
	return json.NewEncoder(out).Encode(resp)
}

// The request, as protojson writes it with UseProtoNames.

type request struct {
	Settings      settings `json:"settings"`
	Queries       []query  `json:"queries"`
	SQLCVersion   string   `json:"sqlc_version"`
	PluginOptions []byte   `json:"plugin_options"` // protojson writes bytes as base64, which []byte decodes
}

type settings struct {
	Engine  string   `json:"engine"`
	Schema  []string `json:"schema"`
	Codegen struct {
		Out string `json:"out"`
	} `json:"codegen"`
}

type query struct {
	Text     string   `json:"text"`
	Name     string   `json:"name"`
	Cmd      string   `json:"cmd"`
	Columns  []column `json:"columns"`
	Params   []param  `json:"params"`
	Comments []string `json:"comments"`
	Filename string   `json:"filename"`
}

type param struct {
	Number int    `json:"number"`
	Column column `json:"column"`
}

type identifier struct {
	Name string `json:"name"`
}

type column struct {
	Name         string      `json:"name"`
	NotNull      bool        `json:"not_null"`
	IsArray      bool        `json:"is_array"`
	IsNamedParam bool        `json:"is_named_param"`
	IsFuncCall   bool        `json:"is_func_call"`
	Table        *identifier `json:"table"`
	Type         *identifier `json:"type"`
	IsSQLCSlice  bool        `json:"is_sqlc_slice"`
	EmbedTable   *identifier `json:"embed_table"`
	OriginalName string      `json:"original_name"`
}

type response struct {
	Files []respFile `json:"files"`
}

type respFile struct {
	Name     string `json:"name"`
	Contents []byte `json:"contents"` // base64, as protojson reads bytes
}
