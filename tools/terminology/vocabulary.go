package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// contractPath is the server's API contract, whose string enums are the
// closed code sets a client renders.
const contractPath = "server/internal/httpapi/openapi.json"

// vocabulary is one closed code set the contract exposes, where the contract
// declares it, and where the client renders each code.
type vocabulary struct {
	Name string
	// Schema and Property name the enum in components.schemas; Items reads
	// the enum of an array property's items.
	Schema   string
	Property string
	Items    bool
	Copies   []copyTarget
}

// copyTarget is a presenter file and the literal shape a covered code takes
// in it: a record key (`code:`) or a switch case (`case "code":`).
type copyTarget struct {
	File    string
	Literal func(code string) string
}

func recordKey(code string) string  { return code + ":" }
func switchCase(code string) string { return `case "` + code + `":` }

const storageCopy = "client/src/features/repositories/storage/"

var contractVocabularies = []vocabulary{
	{
		Name: "repository action", Schema: "StorageRepositoryViewDTO", Property: "actions", Items: true,
		Copies: []copyTarget{{File: storageCopy + "stateCopy.ts", Literal: recordKey}},
	},
	{
		Name: "recovery item class", Schema: "RepositoryRecoveryItemDTO", Property: "class",
		Copies: []copyTarget{{File: storageCopy + "recoveryCopy.ts", Literal: recordKey}},
	},
	{
		Name: "recovery disposition", Schema: "RepositoryRecoveryItemDTO", Property: "disposition",
		Copies: []copyTarget{{File: storageCopy + "recoveryCopy.ts", Literal: recordKey}},
	},
	{
		Name: "scan status", Schema: "RepositoryScanRunDTO", Property: "status",
		Copies: []copyTarget{{File: storageCopy + "scanCopy.ts", Literal: recordKey}},
	},
	{
		Name: "scan mode", Schema: "RepositoryScanRunDTO", Property: "mode",
		Copies: []copyTarget{{File: storageCopy + "scanCopy.ts", Literal: recordKey}},
	},
}

func checkContractEnumCoverage(root string) error {
	violations, err := contractEnumViolations(root, contractVocabularies)
	if err != nil {
		return err
	}
	if len(violations) > 0 {
		return fmt.Errorf(
			"Contract enum coverage check found a code without literal copy:\n%s\nEvery closed vocabulary the contract exposes has an explicit en/zh presenter entry; a new code lands with its copy.",
			strings.Join(violations, "\n"),
		)
	}
	return nil
}

func contractEnumViolations(root string, vocabularies []vocabulary) ([]string, error) {
	contract, err := readContract(filepath.Join(root, filepath.FromSlash(contractPath)))
	if err != nil {
		return nil, err
	}
	var violations []string
	for _, vocab := range vocabularies {
		codes, err := vocabularyCodes(contract, vocab)
		if err != nil {
			return nil, err
		}
		for _, target := range vocab.Copies {
			source, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(target.File)))
			if err != nil {
				return nil, fmt.Errorf("read %s presenter %s: %w", vocab.Name, target.File, err)
			}
			for _, code := range codes {
				if !strings.Contains(string(source), target.Literal(code)) {
					violations = append(violations, fmt.Sprintf("%s %q has no copy in %s", vocab.Name, code, target.File))
				}
			}
		}
	}
	sort.Strings(violations)
	return violations, nil
}

// schemaProperty is the part of an OpenAPI schema property this check reads.
type schemaProperty struct {
	Enum  []string `json:"enum"`
	Items *struct {
		Enum []string `json:"enum"`
	} `json:"items"`
}

type contract struct {
	Components struct {
		Schemas map[string]struct {
			Properties map[string]schemaProperty `json:"properties"`
		} `json:"schemas"`
	} `json:"components"`
}

func readContract(path string) (contract, error) {
	var c contract
	data, err := os.ReadFile(path)
	if err != nil {
		return c, fmt.Errorf("read API contract %s: %w", path, err)
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("parse API contract %s: %w", path, err)
	}
	return c, nil
}

func vocabularyCodes(c contract, vocab vocabulary) ([]string, error) {
	property, ok := c.Components.Schemas[vocab.Schema].Properties[vocab.Property]
	if !ok {
		return nil, fmt.Errorf("%s: the contract has no %s.%s", vocab.Name, vocab.Schema, vocab.Property)
	}
	codes := property.Enum
	if vocab.Items {
		if property.Items == nil {
			return nil, fmt.Errorf("%s: %s.%s is not an array", vocab.Name, vocab.Schema, vocab.Property)
		}
		codes = property.Items.Enum
	}
	if len(codes) == 0 {
		return nil, fmt.Errorf("%s: %s.%s declares no enum", vocab.Name, vocab.Schema, vocab.Property)
	}
	return append([]string(nil), codes...), nil
}
