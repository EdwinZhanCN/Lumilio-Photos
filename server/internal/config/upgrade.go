package config

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/pelletier/go-toml/v2"
)

// manifestStep upgrades a parsed manifest tree from schema_version From to
// From+1. The runner stamps schema_version.
type manifestStep struct {
	From  int
	Apply func(tree map[string]any) error
}

// manifestSteps is empty until the first schema_version after 1.
var manifestSteps []manifestStep

// ManifestUpgrade is the result of UpgradeManifest; Data is nil when the
// manifest is already current.
type ManifestUpgrade struct {
	From, To int
	Data     []byte
}

// UpgradeManifest rewrites a manifest of an older supported schema_version.
// It never touches a file; the `upgrade` subcommand owns the write.
func UpgradeManifest(data []byte) (ManifestUpgrade, error) {
	return upgradeManifest(data, manifestSteps, SchemaVersion)
}

func upgradeManifest(data []byte, steps []manifestStep, current int) (ManifestUpgrade, error) {
	var tree map[string]any
	if err := toml.Unmarshal(data, &tree); err != nil {
		return ManifestUpgrade{}, fmt.Errorf("parse runtime manifest: %w", err)
	}
	rawVersion, ok := tree["schema_version"].(int64)
	if !ok {
		return ManifestUpgrade{}, errors.New("runtime manifest has no integer schema_version")
	}
	from := int(rawVersion)
	if err := checkVersion(from, current); err != nil {
		return ManifestUpgrade{}, err
	}
	if from == current {
		return ManifestUpgrade{From: from, To: current}, nil
	}
	for version := from; version < current; version++ {
		var step *manifestStep
		for i := range steps {
			if steps[i].From == version {
				step = &steps[i]
			}
		}
		if step == nil {
			return ManifestUpgrade{}, fmt.Errorf("no upgrade step from schema_version %d", version)
		}
		if err := step.Apply(tree); err != nil {
			return ManifestUpgrade{}, fmt.Errorf("upgrade schema_version %d to %d: %w", version, version+1, err)
		}
		tree["schema_version"] = int64(version + 1)
	}
	encoded, err := toml.Marshal(tree)
	if err != nil {
		return ManifestUpgrade{}, fmt.Errorf("encode upgraded manifest: %w", err)
	}
	var raw manifest
	if err := toml.NewDecoder(bytes.NewReader(encoded)).DisallowUnknownFields().Decode(&raw); err != nil {
		return ManifestUpgrade{}, fmt.Errorf("upgraded manifest does not match schema v%d: %w", current, err)
	}
	if problems := validateManifestPresence(raw); len(problems) != 0 {
		return ManifestUpgrade{}, fmt.Errorf("upgraded manifest is incomplete: %w", invalidManifest(problems))
	}
	rendered, err := encodeUpgraded(raw, from, current)
	if err != nil {
		return ManifestUpgrade{}, err
	}
	return ManifestUpgrade{From: from, To: current, Data: rendered}, nil
}
