// Command configschema writes the server manifest's JSON Schema
// (config.JSONSchema), which the site publishes at config.SchemaID so that
// TOML editors complete and check a manifest's keys.
//
//	go run ./tools/configschema OUTPUT_FILE
//
// It lives in the server module because the manifest is internal to it.
package main

import (
	"fmt"
	"os"
	"path"
	"path/filepath"

	"lumilio.dev/server/internal/config"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: configschema OUTPUT_FILE")
		os.Exit(2)
	}
	output := filepath.Clean(os.Args[1])
	if want := path.Base(config.SchemaID); filepath.Base(output) != want {
		fmt.Fprintf(os.Stderr, "configschema: the output file must be named %s, the last part of %s\n", want, config.SchemaID)
		os.Exit(2)
	}
	data, err := config.JSONSchema()
	if err != nil {
		fmt.Fprintln(os.Stderr, "configschema:", err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "configschema:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(output, data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "configschema:", err)
		os.Exit(1)
	}
	fmt.Printf("Wrote the manifest schema %s.\n", output)
}
