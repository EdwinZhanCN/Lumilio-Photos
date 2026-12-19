package config

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Load strictly loads one complete manifest. It never searches for files,
// reads the environment, fills a missing key, or writes anything: the file's
// bytes and modification time are as they were (INV-04, INV-06).
func Load(path string) (Config, error) {
	if strings.TrimSpace(path) == "" {
		return Config{}, errors.New("config path is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return Config{}, fmt.Errorf("resolve config path %q: %w", path, err)
	}
	abs = filepath.Clean(abs)
	data, err := os.ReadFile(abs)
	if err != nil {
		return Config{}, fmt.Errorf("read runtime manifest %s: %w", abs, err)
	}
	return Parse(abs, data)
}

// Parse is Load over bytes: manifestPath is the identity of the manifest and
// the base directory of its relative paths.
func Parse(manifestPath string, data []byte) (Config, error) {
	if strings.TrimSpace(manifestPath) == "" {
		return Config{}, errors.New("config path is required")
	}
	abs, err := filepath.Abs(manifestPath)
	if err != nil {
		return Config{}, fmt.Errorf("resolve config path %q: %w", manifestPath, err)
	}
	abs = filepath.Clean(abs)
	if err := checkManifestVersion(data, SchemaVersion); err != nil {
		return Config{}, fmt.Errorf("runtime manifest %s: %w", abs, err)
	}
	var raw manifest
	dec := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields()
	if err := dec.Decode(&raw); err != nil {
		return Config{}, fmt.Errorf("decode runtime manifest %s: %w", abs, err)
	}
	if problems := validateManifestPresence(raw); len(problems) != 0 {
		return Config{}, invalidManifest(problems)
	}
	cfg, problems := resolveManifest(raw, filepath.Dir(abs))
	if len(problems) != 0 {
		return Config{}, invalidManifest(problems)
	}
	sum := sha256.Sum256(data)
	cfg.SchemaVersion = *raw.SchemaVersion
	cfg.ManifestPath = abs
	cfg.ManifestSHA256 = fmt.Sprintf("%x", sum)
	return cfg, nil
}

var (
	// ErrManifestUpgradeRequired marks a manifest an older build wrote.
	ErrManifestUpgradeRequired = errors.New("runtime manifest needs an upgrade")
	// ErrManifestIncompatible marks a manifest written by a newer build or a
	// pre-release one: refused, nothing rewritten (INV-06).
	ErrManifestIncompatible = errors.New("runtime manifest is incompatible with this build")
)

// readSchemaVersion reads only the top-level schema_version. ok is false when
// the file is not TOML or the key is absent or not an integer.
func readSchemaVersion(data []byte) (version int, ok bool) {
	var tree map[string]any
	if err := toml.Unmarshal(data, &tree); err != nil {
		return 0, false
	}
	v, isInt := tree["schema_version"].(int64)
	if !isInt {
		return 0, false
	}
	return int(v), true
}

// checkManifestVersion runs before the strict decode, so a manifest from an
// older or newer build is reported as such and not as unknown keys.
func checkManifestVersion(data []byte, current int) error {
	v, ok := readSchemaVersion(data)
	if !ok {
		return nil
	}
	if v < current && v >= 1 {
		return fmt.Errorf("%w: schema_version = %d is older than this build (%d): run `lumilio-server config upgrade --config <this file>` to upgrade it; the current file is kept as a .bak copy",
			ErrManifestUpgradeRequired, v, current)
	}
	return checkVersion(v, current)
}

func checkVersion(version, current int) error {
	if version > current {
		return fmt.Errorf("%w: schema_version = %d is newer than this build supports (%d): the file was written for a newer Lumilio Photos, or by a pre-release build whose configuration is not migrated (create a new one with `config init`)",
			ErrManifestIncompatible, version, current)
	}
	if version < 1 {
		return fmt.Errorf("schema_version = %d is invalid; versions start at 1", version)
	}
	return nil
}
